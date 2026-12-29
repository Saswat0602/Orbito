package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/orbito/api-go/internal/config"
	"github.com/orbito/api-go/internal/middleware"
	"github.com/orbito/api-go/internal/modules/activity_log"
	"github.com/orbito/api-go/internal/modules/ai_chat"
	"github.com/orbito/api-go/internal/modules/auth"
	"github.com/orbito/api-go/internal/modules/automation"
	"github.com/orbito/api-go/internal/modules/email"
	"github.com/orbito/api-go/internal/modules/inbox"
	"github.com/orbito/api-go/internal/modules/invitations"
	"github.com/orbito/api-go/internal/modules/notifications"
	"github.com/orbito/api-go/internal/modules/public"
	"github.com/orbito/api-go/internal/modules/scheduler"
	"github.com/orbito/api-go/internal/modules/settings"
	"github.com/orbito/api-go/internal/platform/crypto"
	"github.com/orbito/api-go/internal/platform/database"
	"github.com/orbito/api-go/internal/platform/database/sqlc"
	"github.com/orbito/api-go/internal/platform/events"
	"github.com/orbito/api-go/internal/platform/mailer"
	"github.com/orbito/api-go/internal/platform/queue"
	"github.com/orbito/api-go/internal/platform/storage"
)

type notifEmailAdapter struct {
	emailSvc *email.Service
}

func (a *notifEmailAdapter) SendAsync(to, subject, template string, data map[string]any) {
	if a.emailSvc == nil {
		return
	}
	_ = a.emailSvc.SendEmail(context.Background(), email.SendEmailDTO{
		To:       to,
		Subject:  subject,
		Template: template,
		Data:     data,
		Priority: "HIGH",
	})
}

type automationNotifAdapter struct {
	notifSvc notifications.Service
}

func (a *automationNotifAdapter) CreateAutomationNotification(ctx context.Context, userID uuid.UUID, title, message string) error {
	if a.notifSvc == nil {
		return nil
	}
	_, err := a.notifSvc.CreateNotification(ctx, notifications.CreateInput{
		UserID:  userID,
		Title:   title,
		Message: message,
		Type:    sqlc.NotificationTypeTASKASSIGNED,
	})
	return err
}

type platformDeps struct {
	cfg              *config.Config
	db               *database.DB
	appLog           *slog.Logger
	frontendURL      string
	settingsSvc      *settings.Service
	emailSvc         *email.Service
	authSvc          *auth.Service
	authMw           func(http.Handler) http.Handler
	rbacResolver     middleware.RBACResolver
	eventsGW         *events.Gateway
	activitySvc      activity_log.Service
	notificationsSvc notifications.Service
	commentHooks     *notifications.CommentHooks
	storageMgr       *storage.Manager
	storeProvider    storage.Provider
	queueRt          *queue.Runtime
	automationSvc    automation.Service
	cronSched        *scheduler.Scheduler
	inboxSvc         inbox.Service
	aiChatSvc        ai_chat.Service
	publicSvc        public.Service
	invitationsSvc   invitations.Service
}

func initRepo[T any](db *database.DB, ctor func(*database.DB) T) T {
	var zero T
	if db == nil {
		return zero
	}
	return ctor(db)
}

func resolveFrontendURL(cfg *config.Config) string {
	if cfg != nil && strings.TrimSpace(cfg.FrontendURL) != "" {
		return strings.TrimRight(strings.TrimSpace(cfg.FrontendURL), "/")
	}
	if cfg != nil && len(cfg.CORSOrigins) > 0 && strings.TrimSpace(cfg.CORSOrigins[0]) != "" {
		return strings.TrimRight(strings.TrimSpace(cfg.CORSOrigins[0]), "/")
	}
	return "http://localhost:3001"
}

func buildPlatformDeps(cfg *config.Config, db *database.DB, appLog *slog.Logger) *platformDeps {
	frontendURL := resolveFrontendURL(cfg)
	fieldCrypto, fcErr := crypto.NewFieldCrypto(cfg.EncryptionKey)
	if fcErr != nil {
		if cfg.IsProduction() {
			panic(fmt.Sprintf("CRITICAL CONFIG ERROR: invalid ENCRYPTION_KEY: %v", fcErr))
		}
		if appLog != nil {
			appLog.Warn("Invalid ENCRYPTION_KEY in non-production environment", slog.String("error", fcErr.Error()))
		}
	}
	settingsSvc := settings.NewService(initRepo(db, settings.NewRepository), fieldCrypto)

	mailerClient := mailer.New(mailer.Config{
		Host: cfg.SMTPHost, Port: cfg.SMTPPort, User: cfg.SMTPUser,
		Pass: cfg.SMTPPass, From: cfg.SMTPFrom,
		Insecure:           !cfg.IsProduction(),
		RequireTLS:         cfg.IsProduction(),
		FailOnUnconfigured: cfg.IsProduction(),
	})
	emailSvc := email.NewService(mailerClient, 2)

	tokenSvc := auth.NewTokenService(cfg.JWTSecret, cfg.JWTRefreshSecret, cfg.JWTExpiresIn, cfg.JWTRefreshExpiresIn)
	authRepo := initRepo(db, auth.NewRepository)
	var userChecker middleware.UserChecker
	var sessionChecker middleware.SessionChecker
	if authRepo != nil {
		userChecker = authRepo.GetUserByID
		if sr, ok := authRepo.(auth.SessionRepository); ok {
			sessionChecker = auth.NewSessionChecker(sr)
		}
	}

	rbacResolver := middleware.NewDBResolver(db)
	eventsTokenVal := buildEventTokenValidator(tokenSvc, sessionChecker)
	eventsGW := events.NewGateway(eventsTokenVal, userChecker, events.NewRoomAuthorizer(db), cfg.CORSOrigins, appLog)
	eventsGW.SetSessionTokenValidator(tokenSvc)
	activitySvc := activity_log.NewService(initRepo(db, activity_log.NewRepository), rbacResolver)
	notifRepo := initRepo(db, notifications.NewRepository)
	notifSvc := notifications.NewService(notifRepo, eventsGW)

	var storageMgr *storage.Manager
	var storeProvider storage.Provider
	if mgr, err := storage.NewManager(context.Background(), cfg, appLog); err == nil {
		storageMgr = mgr
		storeProvider = mgr
	} else if appLog != nil {
		appLog.Warn("failed to initialize storage manager", "err", err)
	}

	queueRt := queue.NewRuntime(cfg, appLog)
	if db != nil {
		queueRt.AttachOutbox(queue.NewOutboxStore(db))
	}
	autoRepo := initRepo(db, automation.NewRepository)
	automationSvc := automation.NewService(autoRepo, queueRt, eventsGW, &automationNotifAdapter{notifSvc: notifSvc}, appLog)
	if db != nil {
		automation.RegisterProcessor(queueRt, automationSvc)
	}

	var cronSched *scheduler.Scheduler
	if db != nil {
		cronSched = scheduler.New(initRepo(db, scheduler.NewRepository), notifSvc, emailSvc, appLog)
		scheduler.AttachAutomation(cronSched, automationSvc)
	}

	var queueEnq inbox.QueueEnqueuer
	if queueRt != nil {
		queueEnq = queueRt
	}
	inboxSvc := inbox.NewService(initRepo(db, inbox.NewRepository), fieldCrypto, queueEnq, appLog)
	if storageMgr != nil {
		inbox.AttachStorage(inboxSvc, storageMgr)
	}
	if db != nil && queueRt != nil {
		inbox.RegisterProcessor(queueRt, inboxSvc)
	}
	if cronSched != nil {
		cronSched.RegisterJob("*/5 * * * *", "inbox-email-sync", inboxSvc.SyncAllInboxes)
	}

	aiChatSvc := ai_chat.NewService(initRepo(db, ai_chat.NewRepository), settingsSvc, cfg, appLog)

	var urlResolver public.URLResolver
	if storageMgr != nil {
		urlResolver = storageMgr
	}
	publicSvc := public.NewService(initRepo(db, public.NewRepository), urlResolver)

	return &platformDeps{
		cfg: cfg, db: db, appLog: appLog, frontendURL: frontendURL,
		settingsSvc: settingsSvc, emailSvc: emailSvc,
		authSvc: func() *auth.Service {
			svc := auth.NewService(authRepo, tokenSvc, emailSvc, settingsSvc, frontendURL)
			svc.SetSessionDisconnectHook(eventsGW)
			return svc
		}(),
		authMw: middleware.RequireAuthWithSessions(tokenSvc, userChecker, sessionChecker),
		rbacResolver:     rbacResolver,
		eventsGW:         eventsGW,
		activitySvc:      activitySvc,
		notificationsSvc: notifSvc,
		commentHooks:     notifications.NewCommentHooks(notifSvc, notifRepo, &notifEmailAdapter{emailSvc: emailSvc}, frontendURL),
		storageMgr:       storageMgr,
		storeProvider:    storeProvider,
		queueRt:          queueRt,
		automationSvc:    automationSvc,
		cronSched:        cronSched,
		inboxSvc:         inboxSvc,
		aiChatSvc:        aiChatSvc,
		publicSvc:        publicSvc,
	}
}

func (d *platformDeps) StartBackground(ctx context.Context) {
	if d.queueRt != nil {
		if err := d.queueRt.Start(ctx); err != nil && d.appLog != nil {
			d.appLog.Warn("Failed to start queue runtime", "err", err)
		}
	}
	if d.cronSched != nil {
		if err := d.cronSched.Start(); err != nil && d.appLog != nil {
			d.appLog.Warn("Failed to start cron scheduler", "err", err)
		}
	}
}

func (d *platformDeps) Close() {
	if d.cronSched != nil {
		d.cronSched.Stop()
	}
	if d.queueRt != nil {
		_ = d.queueRt.Close()
	}
	if d.emailSvc != nil {
		d.emailSvc.Close()
	}
	if d.eventsGW != nil {
		d.eventsGW.Close()
	}
}
