package src

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"tg-downloader/ent"
	"tg-downloader/env"
	"tg-downloader/src/core"
	"tg-downloader/src/core/logger"
	"tg-downloader/src/features/bot/data/repository"
	i "tg-downloader/src/features/bot/domain/repository"
	"tg-downloader/src/features/bot/domain/service"
	controller "tg-downloader/src/features/bot/interface"
	inlineService "tg-downloader/src/features/inline/data/service"
	mediaRepo "tg-downloader/src/features/media/data/repository"
	mediaService "tg-downloader/src/features/media/data/service"
	iMediaRepo "tg-downloader/src/features/media/domain/repository"
	iMediaService "tg-downloader/src/features/media/domain/service"
	"time"

	potTokenRepo "tg-downloader/src/features/pottoken/data/repository"
	iPotTokenRepo "tg-downloader/src/features/pottoken/domain/repository"
	systemRepo "tg-downloader/src/features/system/data/repository"
	iSystemRepo "tg-downloader/src/features/system/domain/repository"

	"entgo.io/ent/dialect/sql"
	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	_ "github.com/mattn/go-sqlite3"
	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
)

func NewBotConfiguration() env.TGDownloader {
	cfg, err := env.LoadFromPath(context.Background(), core.DownloaderConfigPath)

	if err != nil {
		log.Fatal("Failed to load configuration of bot. Error: ", err)
	}

	return cfg
}

func NewDatabase(cfg env.TGDownloader, logger *logger.Logger, lc fx.Lifecycle) *ent.Client {
	drv, err := sql.Open(core.DatabaseDriver, core.DatabaseSource)

	if err != nil {
		logger.Error(fmt.Sprintf("Failed opening connection to %s: %v", core.DatabaseDriver, err))
	}

	var client = ent.NewClient(ent.Driver(drv))

	if cfg.Debug {
		client = client.Debug()
	}

	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			logger.Info("Running migrations...")

			return client.Schema.Create(context.Background())
		},
		OnStop: func(ctx context.Context) error {
			logger.Info("Closing database connection...")
			return client.Close()
		},
	})

	return client
}

// newTokenRedactingWriter builds a stderr writer that masks the bot token. It lives at
// file scope because NewBotAPI shadows the logger package with its parameter.
func newTokenRedactingWriter(token string) *logger.RedactingWriter {
	return logger.NewRedactingWriter(os.Stderr, token)
}

func NewBotAPI(cfg env.TGDownloader, lc fx.Lifecycle, logger *logger.Logger) *tgbotapi.BotAPI {
	w := newTokenRedactingWriter(cfg.TelegramConfiguration.TgBotApiKey)
	log.SetOutput(w)

	if err := tgbotapi.SetLogger(log.New(w, "", log.LstdFlags)); err != nil {
		logger.Error(fmt.Sprintf("Failed to set bot logger. Error: %s", err))
	}

	bot, err := tgbotapi.NewBotAPI(cfg.TelegramConfiguration.TgBotApiKey)

	if err != nil {
		logger.Error(fmt.Sprintf("Failed to create bot instance. Error: %s", err))
	}

	bot.Debug = cfg.Debug

	lc.Append(fx.Hook{
		OnStop: func(ctx context.Context) error {
			logger.Info("Stopping bot updates...")
			bot.StopReceivingUpdates()
			return nil
		},
	})

	return bot
}

func NewBotRepository(cfg env.TGDownloader, botApi *tgbotapi.BotAPI) i.IBotRepository {
	repo := repository.NewBotRepository(cfg, botApi)

	return repo
}

func NewBotCacheRepository(database *ent.Client) i.IBotCacheRepository {
	repo := repository.NewBotCacheRepository(database)

	return repo
}

func NewSystemRepository() iSystemRepo.ISystemRepository {
	return systemRepo.NewSystemRepository()
}

func NewPOTokenChecker(cfg env.TGDownloader, lc fx.Lifecycle, log *logger.Logger) iPotTokenRepo.IPOTokenRepository {
	return potTokenRepo.NewPOTokenChecker(cfg, lc, log)
}

func NewBotService(botRepo i.IBotRepository, cacheRepo i.IBotCacheRepository, systemRepo iSystemRepo.ISystemRepository, potTokenChecker iPotTokenRepo.IPOTokenRepository, cfg env.TGDownloader, logger *logger.Logger) service.IBotService {
	return service.NewBotService(botRepo, cacheRepo, systemRepo, potTokenChecker, cfg, logger)
}

func NewTaskRepository(database *ent.Client) i.ITaskRepository {
	return repository.NewTaskRepository(database)
}

func NewMediaDownloadRepository(cfg env.TGDownloader, log *logger.Logger) iMediaRepo.IMediaDownloadRepository {
	return mediaRepo.NewMediaDownloadRepository(cfg, log)
}

func NewMediaUploadRepository(botApi *tgbotapi.BotAPI, cfg env.TGDownloader) iMediaRepo.IMediaUploadRepository {
	return mediaRepo.NewMediaUploadRepository(botApi, cfg.VideoDownloaderConfiguration.UploadTimeoutSeconds)
}

func NewMediaService(cfg env.TGDownloader, taskRepo i.ITaskRepository, downloadRepo iMediaRepo.IMediaDownloadRepository, mediaUploadRepo iMediaRepo.IMediaUploadRepository, logger *logger.Logger) iMediaService.IMediaService {
	return mediaService.NewMediaService(cfg, taskRepo, downloadRepo, mediaUploadRepo, logger)
}

func NewInlineService(cfg env.TGDownloader, botApi *tgbotapi.BotAPI, downloadRepo iMediaRepo.IMediaDownloadRepository, logger *logger.Logger) *inlineService.InlineService {
	// Dedicated client copy with the long upload timeout (the cache-chat upload can be large).
	uploadClient := *botApi
	uploadClient.Client = &http.Client{
		Timeout: time.Duration(cfg.VideoDownloaderConfiguration.UploadTimeoutSeconds) * time.Second,
	}
	return inlineService.NewInlineService(cfg, &uploadClient, downloadRepo, logger)
}

func NewBotController(botService service.IBotService, mediaSvc iMediaService.IMediaService, inlineSvc *inlineService.InlineService, logger *logger.Logger) controller.IBotController {
	return controller.NewBotController(botService, mediaSvc, logger).WithInlineHandler(inlineSvc)
}

// NewLoggerStrategies creates a list of logger strategies.
// Currently includes only the debug logger strategy, but can be extended with additional strategies.
func NewLoggerStrategies(cfg env.TGDownloader) []logger.ILoggerStrategy {
	return []logger.ILoggerStrategy{logger.NewDebugLoggerStrategy(cfg.Debug)}
}

// NewLogger creates a new Logger with the provided list of strategies.
// The logger will delegate all log calls to each strategy in the list.
func NewLogger(strategies []logger.ILoggerStrategy) *logger.Logger {
	return logger.NewLogger(strategies)
}

// NewFxLogger creates a new FX event logger that uses our custom Logger
func NewFxLogger(logger *logger.Logger) fxevent.Logger {
	return logger.NewFxLogger(logger)
}
