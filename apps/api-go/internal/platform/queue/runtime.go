package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hibiken/asynq"
	"github.com/orbito/api-go/internal/config"
	"github.com/redis/go-redis/v9"
)

const (
	// QueueAutomation is the background queue name for automation rules.
	QueueAutomation = "automation"
	// QueueBulkTaskImport is the background queue name for bulk task imports.
	QueueBulkTaskImport = "bulk-task-import"
	// QueueEmailSync is the background queue name for project inbox IMAP synchronization.
	QueueEmailSync = "email-sync"
	// TaskExecuteAutomationRule is the task type handled by the automation processor.
	TaskExecuteAutomationRule = "automation:execute-rule"
	// TaskBulkImportTasks is the task type handled by the bulk task import processor.
	TaskBulkImportTasks = "tasks:bulk-import"
	// TaskSyncProjectInbox is the task type handled by the project inbox email sync processor.
	TaskSyncProjectInbox = "inbox:sync-project"

	defaultInMemoryBuffer       = 256
	defaultOutboxPollInterval   = time.Second
	defaultRedisMonitorInterval = 5 * time.Second
	defaultStaleOutboxLease     = 2 * time.Minute
	defaultAsynqShutdownTimeout = 10 * time.Second
)

// HandlerFunc processes a background job payload.
type HandlerFunc func(ctx context.Context, payload []byte) error

type memoryJob struct {
	queueName string
	taskType  string
	payload   []byte
	attempt   int
}

// HealthStats holds aggregated queue execution counters.
type HealthStats struct {
	TotalJobs     int64   `json:"totalJobs"`
	CompletedJobs int64   `json:"completedJobs"`
	FailedJobs    int64   `json:"failedJobs"`
	ActiveJobs    int64   `json:"activeJobs"`
	SuccessRate   float64 `json:"successRate"`
}

// HealthResponse mirrors NestJS QueueHealthController output.
type HealthResponse struct {
	Backend          string       `json:"backend"`
	RequestedBackend string       `json:"requestedBackend"`
	FallbackOccurred bool         `json:"fallbackOccurred"`
	RedisAvailable   bool         `json:"redisAvailable"`
	Queues           []string     `json:"queues"`
	Stats            HealthStats  `json:"stats"`
	Outbox           *OutboxStats `json:"outbox,omitempty"`
	Timestamp        string       `json:"timestamp"`
}

// Runtime manages asynq/Redis background queues with durable DB outbox fallback and live Redis recovery.
type Runtime struct {
	cfg              *config.Config
	log              *slog.Logger
	backend          string
	requestedBackend string
	fallbackOccurred bool
	redisAvailable   bool
	maxConcurrent    int
	maxRetries       int

	outboxPollInterval   time.Duration
	redisMonitorInterval time.Duration
	staleOutboxLease     time.Duration
	redisPingFn          func(ctx context.Context) error

	mu       sync.RWMutex
	queues   map[string]struct{}
	handlers map[string]HandlerFunc
	outbox   OutboxStore

	redisClient *redis.Client
	asynqClient *asynq.Client
	asynqServer *asynq.Server
	asynqMux    *asynq.ServeMux

	memCh        chan memoryJob
	outboxWakeCh chan struct{}
	memWg        sync.WaitGroup
	memCtx       context.Context
	memStop      context.CancelFunc
	started      atomic.Bool
	closed       atomic.Bool

	totalJobs     atomic.Int64
	completedJobs atomic.Int64
	failedJobs    atomic.Int64
	activeJobs    atomic.Int64
}

// NewRuntime initializes Redis/asynq when available and falls back to durable outbox / in-memory workers otherwise.
func NewRuntime(cfg *config.Config, log *slog.Logger) *Runtime {
	if log == nil {
		log = slog.Default()
	}
	workers := 5
	retries := 3
	if cfg != nil && cfg.MaxConcurrentJobs > 0 {
		workers = cfg.MaxConcurrentJobs
	}
	if cfg != nil && cfg.JobRetryAttempts > 0 {
		retries = cfg.JobRetryAttempts
	}

	rt := &Runtime{
		cfg:                  cfg,
		log:                  log,
		maxConcurrent:        workers,
		maxRetries:           retries,
		outboxPollInterval:   defaultOutboxPollInterval,
		redisMonitorInterval: defaultRedisMonitorInterval,
		staleOutboxLease:     defaultStaleOutboxLease,
		queues: map[string]struct{}{
			QueueAutomation:     {},
			QueueBulkTaskImport: {},
			QueueEmailSync:      {},
		},
		handlers:     make(map[string]HandlerFunc),
		memCh:        make(chan memoryJob, defaultInMemoryBuffer),
		outboxWakeCh: make(chan struct{}, 1),
	}

	rt.initRedisOrFallback(cfg)
	return rt
}

// AttachOutbox binds a PostgreSQL-backed outbox store used to persist jobs across Redis outages and restarts.
func (r *Runtime) AttachOutbox(store OutboxStore) {
	r.mu.Lock()
	r.outbox = store
	r.mu.Unlock()
	r.wakeOutbox()
}

func (r *Runtime) getOutbox() OutboxStore {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.outbox
}

func (r *Runtime) wakeOutbox() {
	select {
	case r.outboxWakeCh <- struct{}{}:
	default:
	}
}

func (r *Runtime) initRedisOrFallback(cfg *config.Config) {
	if cfg == nil || cfg.RedisHost == "" {
		r.mu.Lock()
		r.backend = "in-memory"
		r.requestedBackend = "in-memory"
		r.mu.Unlock()
		return
	}

	r.mu.Lock()
	r.requestedBackend = "redis"
	r.mu.Unlock()

	if err := r.connectRedisLocked(cfg); err != nil {
		r.mu.Lock()
		r.backend = "in-memory"
		r.fallbackOccurred = true
		r.redisAvailable = false
		r.mu.Unlock()
		r.log.Warn("Redis unavailable; using durable outbox/in-memory fallback", slog.String("error", err.Error()))
		return
	}
}

func (r *Runtime) connectRedisLocked(cfg *config.Config) error {
	port := cfg.RedisPort
	if port <= 0 {
		port = 6379
	}
	addr := fmt.Sprintf("%s:%d", cfg.RedisHost, port)
	client := redis.NewClient(&redis.Options{
		Addr:        addr,
		Password:    cfg.RedisPassword,
		DB:          cfg.RedisDB,
		DialTimeout: time.Second,
	})

	pingCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if pingErr := client.Ping(pingCtx).Err(); pingErr != nil {
		_ = client.Close()
		return pingErr
	}

	opt := asynq.RedisClientOpt{
		Addr:     addr,
		Password: cfg.RedisPassword,
		DB:       cfg.RedisDB,
	}
	mux := asynq.NewServeMux()
	srv := asynq.NewServer(opt, asynq.Config{
		Concurrency:     r.maxConcurrent,
		ShutdownTimeout: defaultAsynqShutdownTimeout,
		Queues: map[string]int{
			QueueAutomation:     5,
			QueueBulkTaskImport: 3,
			QueueEmailSync:      3,
			"default":           1,
		},
	})
	asynqClient := asynq.NewClient(opt)

	r.mu.Lock()
	for taskType, h := range r.handlers {
		r.bindAsynqHandler(mux, taskType, h)
	}
	r.redisClient = client
	r.asynqClient = asynqClient
	r.asynqMux = mux
	r.asynqServer = srv
	r.backend = "redis"
	r.redisAvailable = true
	r.mu.Unlock()

	r.log.Info("Redis/asynq queue runtime initialized", slog.String("addr", addr))
	return nil
}

func (r *Runtime) bindAsynqHandler(mux *asynq.ServeMux, taskType string, handler HandlerFunc) {
	mux.HandleFunc(taskType, func(ctx context.Context, t *asynq.Task) error {
		return r.executeWithMetrics(ctx, t.Type(), t.Payload(), handler)
	})
}

func (r *Runtime) markRedisDown() {
	r.mu.Lock()
	r.redisAvailable = false
	r.fallbackOccurred = true
	r.backend = "in-memory"
	r.mu.Unlock()
}

// RegisterQueue records a queue name in the health registry.
func (r *Runtime) RegisterQueue(name string) {
	if name == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.queues[name] = struct{}{}
}

// RegisterHandler binds a task type processor both for asynq and the outbox/in-memory fallback pool.
func (r *Runtime) RegisterHandler(taskType string, handler HandlerFunc) {
	if taskType == "" || handler == nil {
		return
	}
	r.mu.Lock()
	r.handlers[taskType] = handler
	mux := r.asynqMux
	r.mu.Unlock()

	if mux != nil {
		r.bindAsynqHandler(mux, taskType, handler)
	}
}

// Start launches the asynq worker server (if Redis is connected), in-memory pool, DB outbox worker, and Redis monitor.
func (r *Runtime) Start(ctx context.Context) error {
	if !r.started.CompareAndSwap(false, true) {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	r.memCtx, r.memStop = context.WithCancel(ctx)
	for i := 0; i < r.maxConcurrent; i++ {
		r.memWg.Add(1)
		go r.runMemoryWorker()
	}

	r.mu.RLock()
	srv := r.asynqServer
	mux := r.asynqMux
	hasOutbox := r.outbox != nil
	hasRedisCfg := r.cfg != nil && r.cfg.RedisHost != ""
	r.mu.RUnlock()

	if srv != nil && mux != nil {
		if err := srv.Start(mux); err != nil {
			r.log.Warn("Failed to start asynq server; relying on fallback queue", slog.String("error", err.Error()))
			r.markRedisDown()
		}
	}

	if hasOutbox || !hasRedisCfg {
		r.memWg.Add(1)
		go r.runOutboxWorker()
	}
	if hasRedisCfg {
		r.memWg.Add(1)
		go r.runRedisMonitor()
	}
	return nil
}

// Close gracefully drains in-memory workers, retries, outbox loops, and asynq/Redis connections.
func (r *Runtime) Close() error {
	if !r.closed.CompareAndSwap(false, true) {
		return nil
	}
	if r.memStop != nil {
		r.memStop()
	}
	r.memWg.Wait()

	r.mu.Lock()
	srv := r.asynqServer
	client := r.asynqClient
	rc := r.redisClient
	r.asynqServer = nil
	r.asynqClient = nil
	r.redisClient = nil
	r.mu.Unlock()

	var firstErr error
	if srv != nil {
		srv.Shutdown()
	}
	if client != nil {
		if err := client.Close(); err != nil {
			firstErr = err
		}
	}
	if rc != nil {
		if err := rc.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// Enqueue schedules a background job on Redis/asynq or falls back cleanly to durable outbox / in-memory workers.
func (r *Runtime) Enqueue(ctx context.Context, queueName, taskType string, payload any) error {
	return r.EnqueueWithKey(ctx, queueName, taskType, "", payload)
}

// EnqueueWithKey schedules a background job with an optional deduplication/idempotency key.
func (r *Runtime) EnqueueWithKey(ctx context.Context, queueName, taskType, idempotencyKey string, payload any) error {
	if r.closed.Load() {
		return fmt.Errorf("queue runtime is closed")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	r.RegisterQueue(queueName)

	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal job payload: %w", err)
	}
	r.totalJobs.Add(1)

	r.mu.RLock()
	redisUp := r.redisAvailable
	client := r.asynqClient
	outbox := r.outbox
	r.mu.RUnlock()

	if redisUp && client != nil {
		if enqErr := r.enqueueAsynqRaw(ctx, client, queueName, taskType, idempotencyKey, raw); enqErr == nil {
			return nil
		} else {
			r.log.Warn("asynq enqueue failed; failing over to durable outbox/in-memory queue", slog.String("task", taskType), slog.String("error", enqErr.Error()))
			r.markRedisDown()
		}
	}

	if outbox != nil {
		inserted, insErr := outbox.InsertJob(ctx, idempotencyKey, queueName, taskType, raw, r.maxRetries)
		if insErr != nil {
			r.failedJobs.Add(1)
			return fmt.Errorf("persist outbox fallback job: %w", insErr)
		}
		if inserted {
			r.wakeOutbox()
		}
		return nil
	}

	if !r.started.Load() {
		if startErr := r.Start(context.Background()); startErr != nil {
			return startErr
		}
	}

	job := memoryJob{queueName: queueName, taskType: taskType, payload: raw}
	select {
	case r.memCh <- job:
		return nil
	case <-ctx.Done():
		r.failedJobs.Add(1)
		return ctx.Err()
	}
}

func (r *Runtime) enqueueAsynqRaw(ctx context.Context, client *asynq.Client, queueName, taskType, idempotencyKey string, raw []byte) error {
	opts := []asynq.Option{asynq.MaxRetry(r.maxRetries)}
	if queueName != "" {
		opts = append(opts, asynq.Queue(queueName))
	}
	if idempotencyKey != "" {
		opts = append(opts, asynq.TaskID(idempotencyKey))
	}
	_, err := client.EnqueueContext(ctx, asynq.NewTask(taskType, raw), opts...)
	if err != nil && (errors.Is(err, asynq.ErrTaskIDConflict) || errors.Is(err, asynq.ErrDuplicateTask)) {
		return nil
	}
	return err
}

func (r *Runtime) runMemoryWorker() {
	defer r.memWg.Done()
	for {
		select {
		case <-r.memCtx.Done():
			return
		case job := <-r.memCh:
			r.handleMemoryJob(job)
		}
	}
}

func (r *Runtime) handleMemoryJob(job memoryJob) {
	r.mu.RLock()
	handler := r.handlers[job.taskType]
	r.mu.RUnlock()

	if handler == nil {
		r.failedJobs.Add(1)
		r.log.Warn("No handler registered for task", slog.String("task", job.taskType))
		return
	}

	err := r.executeWithMetrics(r.memCtx, job.taskType, job.payload, handler)
	if err == nil {
		return
	}
	if IsPermanent(err) {
		r.log.Error("Background job failed permanently (non-retryable)", slog.String("task", job.taskType), slog.Int("attempt", job.attempt+1), slog.String("error", err.Error()))
		return
	}
	if job.attempt+1 < r.maxRetries && r.memCtx.Err() == nil {
		next := job
		next.attempt++
		r.memWg.Add(1)
		go r.requeueWithBackoff(next)
		return
	}
	r.log.Error("Background job exhausted retry budget", slog.String("task", job.taskType), slog.Int("attempt", job.attempt+1), slog.String("error", err.Error()))
}

func (r *Runtime) requeueWithBackoff(job memoryJob) {
	defer r.memWg.Done()
	delay := time.Duration(job.attempt) * 200 * time.Millisecond
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-r.memCtx.Done():
		return
	case <-timer.C:
	}
	select {
	case r.memCh <- job:
	case <-r.memCtx.Done():
	}
}

func (r *Runtime) runOutboxWorker() {
	defer r.memWg.Done()
	interval := r.outboxPollInterval
	if interval <= 0 {
		interval = defaultOutboxPollInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		r.processOutboxBatch(r.memCtx)
		select {
		case <-r.memCtx.Done():
			return
		case <-r.outboxWakeCh:
		case <-ticker.C:
		}
	}
}

func (r *Runtime) processOutboxBatch(ctx context.Context) {
	outbox := r.getOutbox()
	if outbox == nil || ctx.Err() != nil {
		return
	}
	jobs, err := outbox.ClaimDueJobs(ctx, int32(max(1, r.maxConcurrent*2)), r.staleOutboxLease)
	if err != nil || len(jobs) == 0 {
		return
	}

	var batchWg sync.WaitGroup
	for _, job := range jobs {
		j := job
		batchWg.Add(1)
		go func() {
			defer batchWg.Done()
			r.executeOutboxJob(ctx, outbox, j)
		}()
	}
	batchWg.Wait()
}

func (r *Runtime) executeOutboxJob(ctx context.Context, outbox OutboxStore, job OutboxJob) {
	r.mu.RLock()
	handler := r.handlers[job.TaskType]
	r.mu.RUnlock()

	if handler == nil {
		r.failedJobs.Add(1)
		_ = outbox.MarkDead(context.Background(), job.ID, "missing handler for task type "+job.TaskType)
		return
	}

	err := r.executeWithMetrics(ctx, job.TaskType, job.Payload, handler)
	if err == nil {
		_ = outbox.CompleteJob(context.Background(), job.ID)
		return
	}
	if IsPermanent(err) {
		_ = outbox.MarkDead(context.Background(), job.ID, err.Error())
		return
	}
	backoffSeconds := 1 << min(int(job.Attempts), 5)
	nextRun := time.Now().UTC().Add(time.Duration(backoffSeconds) * time.Second)
	_ = outbox.ScheduleRetry(context.Background(), job.ID, nextRun, err.Error())
}

func (r *Runtime) runRedisMonitor() {
	defer r.memWg.Done()
	interval := r.redisMonitorInterval
	if interval <= 0 {
		interval = defaultRedisMonitorInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-r.memCtx.Done():
			return
		case <-ticker.C:
			r.checkRedisHealthAndRecover(r.memCtx)
		}
	}
}

func (r *Runtime) checkRedisHealthAndRecover(ctx context.Context) {
	r.mu.RLock()
	cfg := r.cfg
	rc := r.redisClient
	currentlyUp := r.redisAvailable
	pingFn := r.redisPingFn
	r.mu.RUnlock()

	if cfg == nil || cfg.RedisHost == "" {
		return
	}

	pingErr := error(nil)
	if pingFn != nil {
		pingErr = pingFn(ctx)
	} else if rc != nil {
		pCtx, cancel := context.WithTimeout(ctx, time.Second)
		pingErr = rc.Ping(pCtx).Err()
		cancel()
	} else {
		pingErr = r.connectRedisLocked(cfg)
		if pingErr == nil {
			r.mu.RLock()
			srv := r.asynqServer
			mux := r.asynqMux
			r.mu.RUnlock()
			if srv != nil && mux != nil {
				if err := srv.Start(mux); err != nil {
					r.log.Warn("Failed to start recovered asynq server", slog.String("error", err.Error()))
					r.markRedisDown()
					return
				}
			}
			r.drainOutboxToRedis(ctx)
			return
		}
	}

	if pingErr != nil {
		if currentlyUp {
			r.log.Warn("Redis connection lost; failing over to DB outbox/in-memory", slog.String("error", pingErr.Error()))
			r.markRedisDown()
		}
		return
	}

	if !currentlyUp {
		r.mu.Lock()
		r.redisAvailable = true
		r.backend = "redis"
		srv := r.asynqServer
		mux := r.asynqMux
		r.mu.Unlock()
		if srv != nil && mux != nil {
			_ = srv.Start(mux)
		}
		r.log.Info("Redis connection recovered; resuming asynq delivery")
		r.drainOutboxToRedis(ctx)
	}
}

func (r *Runtime) drainOutboxToRedis(ctx context.Context) {
	outbox := r.getOutbox()
	if outbox == nil {
		return
	}
	r.mu.RLock()
	client := r.asynqClient
	up := r.redisAvailable
	r.mu.RUnlock()
	if !up || client == nil {
		return
	}
	jobs, err := outbox.ClaimPendingForRedis(ctx, 50)
	if err != nil || len(jobs) == 0 {
		return
	}
	for _, job := range jobs {
		if enqErr := r.enqueueAsynqRaw(ctx, client, job.QueueName, job.TaskType, job.IdempotencyKey, job.Payload); enqErr != nil {
			_, _ = outbox.InsertJob(ctx, "", job.QueueName, job.TaskType, job.Payload, int(job.MaxAttempts))
		}
	}
}

func (r *Runtime) executeWithMetrics(ctx context.Context, taskType string, payload []byte, handler HandlerFunc) error {
	r.activeJobs.Add(1)
	defer r.activeJobs.Add(-1)

	err := handler(ctx, payload)
	if err != nil {
		r.failedJobs.Add(1)
		r.log.Debug("Queue job attempt failed", slog.String("task", taskType), slog.String("error", err.Error()))
		return err
	}
	r.completedJobs.Add(1)
	return nil
}

// Health returns queue availability, active backend, registered queues, and execution stats.
func (r *Runtime) Health() HealthResponse {
	r.mu.RLock()
	queues := make([]string, 0, len(r.queues))
	for name := range r.queues {
		queues = append(queues, name)
	}
	backend := r.backend
	requested := r.requestedBackend
	fallback := r.fallbackOccurred
	redisUp := r.redisAvailable
	outbox := r.outbox
	r.mu.RUnlock()
	slices.Sort(queues)

	var outboxStats *OutboxStats
	if outbox != nil {
		if st, err := outbox.Stats(context.Background()); err == nil {
			outboxStats = &st
		}
	}

	total := r.totalJobs.Load()
	completed := r.completedJobs.Load()
	failed := r.failedJobs.Load()
	active := r.activeJobs.Load()

	var successRate float64
	if settled := completed + failed; settled > 0 {
		successRate = float64(completed) * 100.0 / float64(settled)
	}

	return HealthResponse{
		Backend:          backend,
		RequestedBackend: requested,
		FallbackOccurred: fallback,
		RedisAvailable:   redisUp,
		Queues:           queues,
		Stats: HealthStats{
			TotalJobs:     total,
			CompletedJobs: completed,
			FailedJobs:    failed,
			ActiveJobs:    active,
			SuccessRate:   successRate,
		},
		Outbox:    outboxStats,
		Timestamp: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}
}
