package service

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"tg-downloader/env"
	"tg-downloader/src/core/logger"
	botEntity "tg-downloader/src/features/bot/domain/entity"
	mediaDataRepo "tg-downloader/src/features/media/data/repository"
	mediaService "tg-downloader/src/features/media/data/service"
	"tg-downloader/src/features/media/domain/entity"
	"tg-downloader/src/features/media/domain/repository"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

const (
	placeholderText = "⏳ Downloading…"
	sourceButton    = "🔗 Source"
)

// InlineAPI is the subset of the Telegram client used by InlineService.
type InlineAPI interface {
	Request(c tgbotapi.Chattable) (*tgbotapi.APIResponse, error)
	Send(c tgbotapi.Chattable) (tgbotapi.Message, error)
}

var _ InlineAPI = (*tgbotapi.BotAPI)(nil)

// InlineService implements Telegram inline mode: `@bot <link>` in any chat.
//
// Flow: inline query -> placeholder article -> (user picks it) -> download ->
// upload to the cache chat to obtain a file_id -> editMessageMedia on the inline
// message. Telegram cannot upload new files into inline messages, hence the cache chat.
// Inline messages hold a single media item, so multi-item posts send the first item.
type InlineService struct {
	api          InlineAPI
	downloadRepo repository.IMediaDownloadRepository
	cacheChatID  *int64
	slots        chan struct{}
	logger       *logger.Logger
}

func NewInlineService(
	environment env.TGDownloader,
	api InlineAPI,
	downloadRepo repository.IMediaDownloadRepository,
	logger *logger.Logger,
) *InlineService {
	var cacheChatID *int64
	if id := environment.TelegramConfiguration.InlineCacheChatId; id != nil {
		v := int64(*id)
		cacheChatID = &v
	}

	workers := environment.WorkerConfiguration.WorkerCount
	if workers < 1 {
		workers = 1
	}

	return &InlineService{
		api:          api,
		downloadRepo: downloadRepo,
		cacheChatID:  cacheChatID,
		slots:        make(chan struct{}, workers),
		logger:       logger,
	}
}

// HandleInlineQuery answers with a single placeholder article for a supported link.
func (s *InlineService) HandleInlineQuery(event botEntity.InlineQueryReceived) {
	results := []interface{}{}

	if s.cacheChatID != nil && event.Link != "" {
		sum := sha256.Sum256([]byte(event.Link))
		article := tgbotapi.NewInlineQueryResultArticle(hex.EncodeToString(sum[:16]), "Download media", placeholderText)
		article.Description = event.Link
		// A reply markup is required for Telegram to report inline_message_id on selection.
		markup := tgbotapi.NewInlineKeyboardMarkup(
			tgbotapi.NewInlineKeyboardRow(tgbotapi.NewInlineKeyboardButtonURL(sourceButton, event.Link)),
		)
		article.ReplyMarkup = &markup
		results = append(results, article)
	}

	_, err := s.api.Request(tgbotapi.InlineConfig{
		InlineQueryID: event.QueryID,
		Results:       results,
		IsPersonal:    true,
		CacheTime:     0,
	})
	if err != nil {
		s.logger.Error(fmt.Sprintf("Failed to answer inline query: %v", err))
	}
}

// HandleInlineResultChosen downloads the media and swaps it into the inline message.
func (s *InlineService) HandleInlineResultChosen(event botEntity.InlineResultChosen) {
	if s.cacheChatID == nil {
		return
	}

	s.slots <- struct{}{}
	defer func() { <-s.slots }()

	item, err := s.fetch(event.Link)
	if err != nil {
		s.logger.Debug(fmt.Sprintf("Inline download failed for %s: %v", event.Link, err))
		s.editText(event.InlineMessageID, "❌ "+err.Error())
		return
	}
	defer os.RemoveAll(item.dir)

	fileID, err := s.cache(item.MediaItem)
	if err != nil {
		s.logger.Error(fmt.Sprintf("Inline cache upload failed: %v", err))
		s.editText(event.InlineMessageID, "❌ Upload failed. Please try again later.")
		return
	}

	if err := s.editMedia(event.InlineMessageID, item.Type, fileID, event.Link); err != nil {
		s.logger.Error(fmt.Sprintf("Inline media edit failed: %v", err))
		s.editText(event.InlineMessageID, "❌ Could not attach the media. Please try again later.")
	}
}

type fetchedItem struct {
	entity.MediaItem
	dir string
}

// fetch downloads the link and returns the first media item (caller removes dir).
func (s *InlineService) fetch(link string) (*fetchedItem, error) {
	isValid, platform, err := s.downloadRepo.ValidateURL(link)
	if err != nil || !isValid {
		return nil, errors.New("This URL is not supported.")
	}

	dir, err := os.MkdirTemp("", "tg-dl-inline-*")
	if err != nil {
		return nil, errors.New("Internal error. Please try again later.")
	}

	result, err := s.downloadRepo.DownloadMedia(link, dir, platform)
	if err != nil || result == nil || !result.Success {
		os.RemoveAll(dir)
		var cause error = err
		if result != nil && result.Error != nil {
			cause = result.Error
		}
		return nil, errors.New(mediaService.ClassifyDownloadError(cause))
	}

	items, scanErr := mediaDataRepo.ClassifyOutputDir(dir)
	if scanErr != nil || len(items) == 0 {
		os.RemoveAll(dir)
		return nil, errors.New(mediaService.ClassifyDownloadError(nil))
	}

	return &fetchedItem{MediaItem: items[0], dir: dir}, nil
}

// cache uploads the file to the cache chat and returns its Telegram file_id.
func (s *InlineService) cache(item entity.MediaItem) (string, error) {
	if item.Type == entity.MediaTypeVideo {
		video := tgbotapi.NewVideo(*s.cacheChatID, tgbotapi.FilePath(item.FilePath))
		video.SupportsStreaming = true
		msg, err := s.api.Send(video)
		if err != nil {
			return "", err
		}
		if msg.Video == nil {
			return "", errors.New("no video in upload response")
		}
		return msg.Video.FileID, nil
	}

	msg, err := s.api.Send(tgbotapi.NewPhoto(*s.cacheChatID, tgbotapi.FilePath(item.FilePath)))
	if err != nil {
		return "", err
	}
	if len(msg.Photo) == 0 {
		return "", errors.New("no photo in upload response")
	}
	return msg.Photo[len(msg.Photo)-1].FileID, nil
}

func (s *InlineService) editMedia(inlineMessageID string, mediaType entity.MediaType, fileID, link string) error {
	var media interface{}
	if mediaType == entity.MediaTypeVideo {
		v := tgbotapi.NewInputMediaVideo(tgbotapi.FileID(fileID))
		v.SupportsStreaming = true
		media = v
	} else {
		media = tgbotapi.NewInputMediaPhoto(tgbotapi.FileID(fileID))
	}

	markup := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(tgbotapi.NewInlineKeyboardButtonURL(sourceButton, link)),
	)
	_, err := s.api.Request(tgbotapi.EditMessageMediaConfig{
		BaseEdit: tgbotapi.BaseEdit{InlineMessageID: inlineMessageID, ReplyMarkup: &markup},
		Media:    media,
	})
	return err
}

func (s *InlineService) editText(inlineMessageID, text string) {
	_, err := s.api.Request(tgbotapi.EditMessageTextConfig{
		BaseEdit: tgbotapi.BaseEdit{InlineMessageID: inlineMessageID},
		Text:     text,
	})
	if err != nil {
		s.logger.Error(fmt.Sprintf("Failed to edit inline message: %v", err))
	}
}
