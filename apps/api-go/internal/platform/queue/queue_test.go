package queue

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRuntimeInMemoryFallbackAndRetries(t *testing.T) {
	rt := NewRuntime(&config.Config{MaxConcurrentJobs: 2, JobRetryAttempts: 2}, nil)
	require.NoError(t, rt.Start(context.Background()))
	defer func() { _ = rt.Close() }()

	var attempts atomic.Int32
	done := make(chan struct{})
	rt.RegisterHandler("test:job", func(_ context.Context, payload []byte) error {
		var data map[string]string
		require.NoError(t, json.Unmarshal(payload, &data))
		assert.Equal(t, "ok", data["val"])
		if attempts.Add(1) == 1 {
			return errors.New("transient")
		}
		close(done)
		return nil
	})

	require.NoError(t, rt.Enqueue(context.Background(), QueueAutomation, "test:job", map[string]string{"val": "ok"}))

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for retried job completion")
	}

	health := rt.Health()
	assert.Equal(t, "in-memory", health.Backend)
	assert.Equal(t, int64(1), health.Stats.TotalJobs)
	assert.Equal(t, int64(1), health.Stats.CompletedJobs)
	assert.Equal(t, int64(1), health.Stats.FailedJobs)
	assert.Contains(t, health.Queues, QueueAutomation)
	assert.NotEmpty(t, health.Timestamp)
}

func TestQueueHTTPHandlersAndBasicAuth(t *testing.T) {
	rt := NewRuntime(&config.Config{MaxConcurrentJobs: 1, JobRetryAttempts: 1}, nil)
	require.NoError(t, rt.Start(context.Background()))
	defer func() { _ = rt.Close() }()

	r := chi.NewRouter()
	MountRoutes(r, rt, "admin@orbito.dev", "s3cr3t")

	req := httptest.NewRequest(http.MethodGet, "/health/queue", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)

	testReq := httptest.NewRequest(http.MethodGet, "/queues/test", nil)
	testRec := httptest.NewRecorder()
	r.ServeHTTP(testRec, testReq)
	assert.Equal(t, http.StatusOK, testRec.Code)

	redirReq := httptest.NewRequest(http.MethodGet, "/queues/health", nil)
	redirRec := httptest.NewRecorder()
	r.ServeHTTP(redirRec, redirReq)
	assert.Equal(t, http.StatusTemporaryRedirect, redirRec.Code)
	assert.Equal(t, "/api/health/queue", redirRec.Header().Get("Location"))

	unauthReq := httptest.NewRequest(http.MethodGet, "/queues/", nil)
	unauthRec := httptest.NewRecorder()
	r.ServeHTTP(unauthRec, unauthReq)
	assert.Equal(t, http.StatusUnauthorized, unauthRec.Code)

	authReq := httptest.NewRequest(http.MethodGet, "/queues/", nil)
	creds := base64.StdEncoding.EncodeToString([]byte("admin@orbito.dev:s3cr3t"))
	authReq.Header.Set("Authorization", "Basic "+creds)
	authRec := httptest.NewRecorder()
	r.ServeHTTP(authRec, authReq)
	assert.Equal(t, http.StatusOK, authRec.Code)
}

type memoryOutboxRec struct {
	job        OutboxJob
	status     string
	nextRunAt  time.Time
	lockedAt   time.Time
	lastError  string
}

type memoryOutboxStore struct {
	mu      sync.Mutex
	records []*memoryOutboxRec
	keys    map[string]bool
}

func newMemoryOutboxStore() *memoryOutboxStore {
	return &memoryOutboxStore{keys: make(map[string]bool)}
}

func (m *memoryOutboxStore) InsertJob(_ context.Context, idempotencyKey, queueName, taskType string, payload []byte, maxAttempts int) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if idempotencyKey != "" && m.keys[idempotencyKey] {
		return false, nil
	}
	if idempotencyKey != "" {
		m.keys[idempotencyKey] = true
	}
	m.records = append(m.records, &memoryOutboxRec{
		job: OutboxJob{
			ID:             uuid.New(),
			IdempotencyKey: idempotencyKey,
			QueueName:      queueName,
			TaskType:       taskType,
			Payload:        append([]byte(nil), payload...),
			MaxAttempts:    safeInt32(maxAttempts),
		},
		status:    "PENDING",
		nextRunAt: time.Now().UTC(),
	})
	return true, nil
}

func (m *memoryOutboxStore) ClaimDueJobs(_ context.Context, limit int32, staleLease time.Duration) ([]OutboxJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	staleCutoff := now.Add(-staleLease)
	var claimed []OutboxJob
	for _, r := range m.records {
		if int32(len(claimed)) >= limit {
			break
		}
		duePending := r.status == "PENDING" && !r.nextRunAt.After(now)
		staleProc := r.status == "PROCESSING" && !r.lockedAt.IsZero() && r.lockedAt.Before(staleCutoff)
		if duePending || staleProc {
			r.status = "PROCESSING"
			r.lockedAt = now
			claimed = append(claimed, r.job)
		}
	}
	return claimed, nil
}

func (m *memoryOutboxStore) ClaimPendingForRedis(_ context.Context, limit int32) ([]OutboxJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	var claimed []OutboxJob
	for _, r := range m.records {
		if int32(len(claimed)) >= limit {
			break
		}
		if r.status == "PENDING" && !r.nextRunAt.After(now) {
			r.status = "DISPATCHED_REDIS"
			claimed = append(claimed, r.job)
		}
	}
	return claimed, nil
}

func (m *memoryOutboxStore) CompleteJob(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.records {
		if r.job.ID == id {
			r.status = "COMPLETED"
			r.job.Attempts++
			r.lockedAt = time.Time{}
		}
	}
	return nil
}

func (m *memoryOutboxStore) ScheduleRetry(_ context.Context, id uuid.UUID, nextRunAt time.Time, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.records {
		if r.job.ID == id {
			r.job.Attempts++
			r.nextRunAt = nextRunAt
			r.lastError = errMsg
			r.lockedAt = time.Time{}
			if r.job.Attempts >= r.job.MaxAttempts {
				r.status = "DEAD"
			} else {
				r.status = "PENDING"
			}
		}
	}
	return nil
}

func (m *memoryOutboxStore) MarkDead(_ context.Context, id uuid.UUID, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.records {
		if r.job.ID == id {
			r.job.Attempts++
			r.status = "DEAD"
			r.lastError = errMsg
			r.lockedAt = time.Time{}
		}
	}
	return nil
}

func (m *memoryOutboxStore) Stats(_ context.Context) (OutboxStats, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var s OutboxStats
	for _, r := range m.records {
		switch r.status {
		case "PENDING":
			s.Pending++
		case "PROCESSING":
			s.Processing++
		case "COMPLETED":
			s.Completed++
		case "DEAD":
			s.Dead++
		}
	}
	return s, nil
}

func TestPermanentFailureSkipsRetries(t *testing.T) {
	rt := NewRuntime(&config.Config{MaxConcurrentJobs: 1, JobRetryAttempts: 3}, nil)
	require.NoError(t, rt.Start(context.Background()))
	defer func() { _ = rt.Close() }()

	var attempts atomic.Int32
	rt.RegisterHandler("test:perm", func(_ context.Context, _ []byte) error {
		attempts.Add(1)
		return Permanent(errors.New("invalid payload schema"))
	})

	require.NoError(t, rt.Enqueue(context.Background(), QueueEmailSync, "test:perm", map[string]string{"x": "y"}))
	time.Sleep(150 * time.Millisecond)

	assert.Equal(t, int32(1), attempts.Load())
	assert.Contains(t, rt.Health().Queues, QueueEmailSync)
}

func TestDurableOutboxCrashRestartAndRedisRecovery(t *testing.T) {
	outbox := newMemoryOutboxStore()

	// Seed a stale PROCESSING job simulating a worker process crash before completion.
	crashedID := uuid.New()
	outbox.records = append(outbox.records, &memoryOutboxRec{
		job: OutboxJob{
			ID:          crashedID,
			QueueName:   QueueAutomation,
			TaskType:    "test:recover",
			Payload:     []byte(`{"step":"reclaim"}`),
			MaxAttempts: 3,
		},
		status:    "PROCESSING",
		lockedAt:  time.Now().UTC().Add(-5 * time.Minute),
		nextRunAt: time.Now().UTC().Add(-5 * time.Minute),
	})

	rt := NewRuntime(&config.Config{MaxConcurrentJobs: 2, JobRetryAttempts: 3}, nil)
	rt.staleOutboxLease = time.Minute
	rt.outboxPollInterval = 20 * time.Millisecond
	rt.AttachOutbox(outbox)

	var handled atomic.Int32
	rt.RegisterHandler("test:recover", func(_ context.Context, _ []byte) error {
		handled.Add(1)
		return nil
	})
	rt.RegisterHandler("test:perm-outbox", func(_ context.Context, _ []byte) error {
		return Permanent(errors.New("bad input"))
	})

	require.NoError(t, rt.Start(context.Background()))
	defer func() { _ = rt.Close() }()

	// Duplicate idempotency keys must only insert once.
	require.NoError(t, rt.EnqueueWithKey(context.Background(), QueueAutomation, "test:recover", "dedupe-1", map[string]string{"step": "new"}))
	require.NoError(t, rt.EnqueueWithKey(context.Background(), QueueAutomation, "test:recover", "dedupe-1", map[string]string{"step": "new"}))
	require.NoError(t, rt.EnqueueWithKey(context.Background(), QueueAutomation, "test:perm-outbox", "perm-1", map[string]string{}))

	require.Eventually(t, func() bool {
		st, _ := outbox.Stats(context.Background())
		return st.Completed == 2 && st.Dead == 1
	}, 2*time.Second, 20*time.Millisecond)

	assert.Equal(t, int32(2), handled.Load())

	// Simulate Redis monitor outage -> recovery transition cleanly under -race.
	var redisErr atomic.Bool
	redisErr.Store(true)
	rt.mu.Lock()
	rt.cfg = &config.Config{RedisHost: "mock-redis"}
	rt.redisAvailable = true
	rt.backend = "redis"
	rt.redisPingFn = func(_ context.Context) error {
		if redisErr.Load() {
			return errors.New("connection refused")
		}
		return nil
	}
	rt.mu.Unlock()

	rt.checkRedisHealthAndRecover(context.Background())
	assert.False(t, rt.Health().RedisAvailable)
	assert.Equal(t, "in-memory", rt.Health().Backend)

	redisErr.Store(false)
	rt.checkRedisHealthAndRecover(context.Background())
	assert.True(t, rt.Health().RedisAvailable)
	assert.Equal(t, "redis", rt.Health().Backend)
}
