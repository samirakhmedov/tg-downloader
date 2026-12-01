package app_test

import (
	"context"
	"sync"
	"testing"

	"tg-downloader/env"
	"tg-downloader/src"
	"tg-downloader/src/core/logger"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"go.uber.org/fx/fxtest"
)

// fakeController counts lifecycle calls of the bot controller.
type fakeController struct {
	mu          sync.Mutex
	initialized int
	disposed    int
}

func (f *fakeController) Initialize() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initialized++
}

func (f *fakeController) Dispose() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.disposed++
}

func (f *fakeController) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.initialized, f.disposed
}

func newTestLogger() *logger.Logger {
	return src.NewLogger(src.NewLoggerStrategies(env.TGDownloader{Debug: false}))
}

func TestStartBotLifecycle(t *testing.T) {
	lc := fxtest.NewLifecycle(t)
	fake := &fakeController{}

	src.StartBot(lc, fake, newTestLogger())

	if init, disp := fake.counts(); init != 0 || disp != 0 {
		t.Fatalf("before start: initialize=%d dispose=%d, want 0 and 0", init, disp)
	}

	lc.RequireStart()

	if init, disp := fake.counts(); init != 1 || disp != 0 {
		t.Fatalf("after start: initialize=%d dispose=%d, want 1 and 0", init, disp)
	}

	lc.RequireStop()

	if init, disp := fake.counts(); init != 1 || disp != 1 {
		t.Fatalf("after stop: initialize=%d dispose=%d, want 1 and 1", init, disp)
	}
}

func TestNewDatabaseMigratesAndCloses(t *testing.T) {
	// The DSN is a relative path, so run inside a temporary directory to keep database.db out of the repository.
	t.Chdir(t.TempDir())

	lc := fxtest.NewLifecycle(t)
	cfg := env.TGDownloader{Debug: false}

	client := src.NewDatabase(cfg, newTestLogger(), lc)
	if client == nil {
		t.Fatal("NewDatabase returned nil client")
	}

	lc.RequireStart()

	count, err := client.Task.Query().Count(context.Background())
	if err != nil {
		t.Fatalf("query after migration failed: %v", err)
	}
	if count != 0 {
		t.Fatalf("task count = %d, want 0 on a fresh database", count)
	}

	lc.RequireStop()

	if _, err := client.Task.Query().Count(context.Background()); err == nil {
		t.Fatal("query after stop succeeded, want an error from the closed client")
	}
}

func TestConstructorsReturnNonNil(t *testing.T) {
	cfg := env.TGDownloader{}
	log := newTestLogger()
	lc := fxtest.NewLifecycle(t)

	botRepo := src.NewBotRepository(cfg, nil)
	cacheRepo := src.NewBotCacheRepository(nil)
	sysRepo := src.NewSystemRepository()
	potChecker := src.NewPOTokenChecker(cfg, lc, log)
	taskRepo := src.NewTaskRepository(nil)
	mediaCacheRepo := src.NewMediaCacheRepository(nil)
	downloadRepo := src.NewMediaDownloadRepository(cfg, log)
	uploadRepo := src.NewMediaUploadRepository(&tgbotapi.BotAPI{}, cfg)

	tests := []struct {
		name string
		make func() any
	}{
		{"NewBotRepository", func() any { return botRepo }},
		{"NewBotCacheRepository", func() any { return cacheRepo }},
		{"NewSystemRepository", func() any { return sysRepo }},
		{"NewPOTokenChecker", func() any { return potChecker }},
		{"NewTaskRepository", func() any { return taskRepo }},
		{"NewMediaCacheRepository", func() any { return mediaCacheRepo }},
		{"NewMediaDownloadRepository", func() any { return downloadRepo }},
		{"NewMediaUploadRepository", func() any { return uploadRepo }},
		{"NewBotService", func() any {
			return src.NewBotService(botRepo, cacheRepo, mediaCacheRepo, sysRepo, potChecker, cfg, log)
		}},
		{"NewMediaService", func() any {
			return src.NewMediaService(cfg, taskRepo, downloadRepo, uploadRepo, log)
		}},
		{"NewBotController", func() any {
			botSvc := src.NewBotService(botRepo, cacheRepo, mediaCacheRepo, sysRepo, potChecker, cfg, log)
			mediaSvc := src.NewMediaService(cfg, taskRepo, downloadRepo, uploadRepo, log)
			return src.NewBotController(botSvc, mediaSvc, log)
		}},
		{"NewLoggerStrategies", func() any { return src.NewLoggerStrategies(cfg) }},
		{"NewLogger", func() any { return src.NewLogger(nil) }},
		{"NewFxLogger", func() any { return src.NewFxLogger(log) }},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.make(); got == nil {
				t.Fatalf("%s returned nil", tc.name)
			}
		})
	}

	// With no provider URL the PO token checker registers no hooks, so start and stop are no-ops.
	lc.RequireStart()
	lc.RequireStop()
}
