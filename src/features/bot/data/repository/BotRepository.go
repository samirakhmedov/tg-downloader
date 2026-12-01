package repository

import (
	"fmt"
	"strings"
	"tg-downloader/env"
	"tg-downloader/src/core"
	"tg-downloader/src/features/bot/data/converter"
	"tg-downloader/src/features/bot/domain/entity"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// TelegramAPI is the subset of the Telegram bot client used by BotRepository.
type TelegramAPI interface {
	Request(c tgbotapi.Chattable) (*tgbotapi.APIResponse, error)
	Send(c tgbotapi.Chattable) (tgbotapi.Message, error)
	GetChat(config tgbotapi.ChatInfoConfig) (tgbotapi.Chat, error)
	GetUpdatesChan(config tgbotapi.UpdateConfig) tgbotapi.UpdatesChannel
}

var _ TelegramAPI = (*tgbotapi.BotAPI)(nil)

// inlineSourceButtonLabel is the label of the URL button on placeholder inline results.
const inlineSourceButtonLabel = "Source"

type BotRepository struct {
	environment      env.TGDownloader
	botApi           TelegramAPI
	converter        *converter.UpdateToBotEventConverter
	commandConverter *converter.CommandToBotCommandConverter
	chatConverter    *converter.ChatToChatInfoConverter
}

func NewBotRepository(environment env.TGDownloader, botApi *tgbotapi.BotAPI) *BotRepository {
	return NewBotRepositoryWithAPI(environment, botApi)
}

func NewBotRepositoryWithAPI(environment env.TGDownloader, botApi TelegramAPI) *BotRepository {
	return &BotRepository{
		environment:      environment,
		botApi:           botApi,
		converter:        converter.NewUpdateToBotEventConverter(environment),
		commandConverter: converter.NewCommandToBotCommandConverter(),
		chatConverter:    converter.NewChatToChatInfoConverter(),
	}
}

func (r *BotRepository) ReceiveEvents() entity.BotEvents {
	ch := make(chan entity.BotEvent, r.environment.TelegramConfiguration.UpdateLimit)

	go func() {
		u := tgbotapi.NewUpdate(r.environment.TelegramConfiguration.UpdateOffset)
		u.Timeout = r.environment.TelegramConfiguration.UpdateTimeout
		u.AllowedUpdates = core.BotAllowedUpdates
		u.Limit = r.environment.TelegramConfiguration.UpdateLimit

		channel := r.botApi.GetUpdatesChan(u)

		for update := range channel {
			codec := r.converter.Convert()
			botEvent := codec.Convert(update)

			if botEvent != nil {
				ch <- botEvent
			}
		}
	}()

	return ch
}

func (r *BotRepository) IsAdmin(userName string) (bool, error) {
	formattedName := strings.ToLower(strings.TrimSpace(userName))
	for _, v := range r.environment.AuthConfiguration.Admininstrators {
		formattedAdminName := strings.ToLower(strings.TrimSpace(v.UserName))

		if formattedName == formattedAdminName {
			return true, nil
		}
	}

	return false, nil
}

func (r *BotRepository) SetCommandsForDirectMessages(userID int64, commands []entity.Command) error {
	botCommands := r.convertCommands(commands)

	setCommands := tgbotapi.NewSetMyCommandsWithScope(
		tgbotapi.NewBotCommandScopeChat(userID),
		botCommands...,
	)

	_, err := r.botApi.Request(setCommands)
	return err
}

func (r *BotRepository) SetCommandsForChatMember(chatID int64, userID int64, commands []entity.Command) error {
	botCommands := r.convertCommands(commands)

	setCommands := tgbotapi.NewSetMyCommandsWithScope(
		tgbotapi.NewBotCommandScopeChatMember(chatID, userID),
		botCommands...,
	)

	_, err := r.botApi.Request(setCommands)
	return err
}

func (r *BotRepository) convertCommands(commands []entity.Command) []tgbotapi.BotCommand {
	codec := r.commandConverter.Convert()
	botCommands := make([]tgbotapi.BotCommand, len(commands))

	for i, cmd := range commands {
		botCommands[i] = codec.Convert(cmd)
	}

	return botCommands
}

func (r *BotRepository) SendDirectMessage(userID int64, message string) error {
	msg := tgbotapi.NewMessage(userID, message)
	_, err := r.botApi.Send(msg)
	return err
}

func (r *BotRepository) SendGroupMessage(chatID int64, message string) error {
	msg := tgbotapi.NewMessage(chatID, message)
	_, err := r.botApi.Send(msg)
	return err
}

func (r *BotRepository) SendGroupMessageWithID(chatID int64, message string) (int, error) {
	msg := tgbotapi.NewMessage(chatID, message)
	sentMsg, err := r.botApi.Send(msg)
	if err != nil {
		return 0, err
	}
	return sentMsg.MessageID, nil
}

func (r *BotRepository) UpdateDirectMessage(userID int64, messageID int, newText string) error {
	edit := tgbotapi.NewEditMessageText(userID, messageID, newText)
	_, err := r.botApi.Send(edit)
	return err
}

func (r *BotRepository) UpdateGroupMessage(chatID int64, messageID int, newText string) error {
	edit := tgbotapi.NewEditMessageText(chatID, messageID, newText)
	_, err := r.botApi.Send(edit)
	return err
}

func (r *BotRepository) DeleteGroupMessage(chatID int64, messageID int) error {
	deleteConfig := tgbotapi.NewDeleteMessage(chatID, messageID)
	_, err := r.botApi.Request(deleteConfig)
	return err
}

// AnswerInlineQuery answers an inline query with the given results.
// An unknown result kind returns an error before anything is sent.
func (r *BotRepository) AnswerInlineQuery(queryID string, results []entity.InlineResult) error {
	out := make([]interface{}, 0, len(results))

	for _, result := range results {
		converted, err := convertInlineResult(result)
		if err != nil {
			return err
		}

		out = append(out, converted)
	}

	_, err := r.botApi.Request(tgbotapi.InlineConfig{InlineQueryID: queryID, Results: out, IsPersonal: true, CacheTime: core.InlineCacheTimeSeconds})
	return err
}

func convertInlineResult(result entity.InlineResult) (interface{}, error) {
	switch result.Kind {
	case entity.InlineResultKindPlaceholder:
		article := tgbotapi.NewInlineQueryResultArticle(result.ID, result.Title, result.Text)
		article.Description = result.Description

		markup := tgbotapi.NewInlineKeyboardMarkup(
			tgbotapi.NewInlineKeyboardRow(
				tgbotapi.NewInlineKeyboardButtonURL(inlineSourceButtonLabel, result.Link),
			),
		)
		article.ReplyMarkup = &markup

		return article, nil
	case entity.InlineResultKindCachedVideo:
		video := tgbotapi.NewInlineQueryResultCachedVideo(result.ID, result.FileID, result.Title)
		video.Description = result.Description

		return video, nil
	case entity.InlineResultKindCachedPhoto:
		photo := tgbotapi.NewInlineQueryResultCachedPhoto(result.ID, result.FileID)
		photo.Title = result.Title
		photo.Description = result.Description

		return photo, nil
	default:
		return nil, fmt.Errorf("unknown inline result kind: %q", result.Kind)
	}
}

// EditInlineMedia replaces the media of an inline message.
// An unknown media kind returns an error before anything is sent.
func (r *BotRepository) EditInlineMedia(inlineMessageID string, media entity.InlineMedia) error {
	var m interface{}

	switch media.Kind {
	case entity.CachedMediaKindVideo:
		v := tgbotapi.NewInputMediaVideo(tgbotapi.FileID(media.FileID))
		v.SupportsStreaming = true
		m = v
	case entity.CachedMediaKindPhoto:
		m = tgbotapi.NewInputMediaPhoto(tgbotapi.FileID(media.FileID))
	default:
		return fmt.Errorf("unknown inline media kind: %q", media.Kind)
	}

	_, err := r.botApi.Request(tgbotapi.EditMessageMediaConfig{
		BaseEdit: tgbotapi.BaseEdit{InlineMessageID: inlineMessageID},
		Media:    m,
	})
	return err
}

// EditInlineText replaces the text of an inline message.
func (r *BotRepository) EditInlineText(inlineMessageID string, text string) error {
	_, err := r.botApi.Request(tgbotapi.EditMessageTextConfig{
		BaseEdit: tgbotapi.BaseEdit{InlineMessageID: inlineMessageID},
		Text:     text,
	})
	return err
}

func (r *BotRepository) GetChatInfo(chatID int64) (*entity.ChatInfo, error) {
	chatConfig := tgbotapi.ChatInfoConfig{
		ChatConfig: tgbotapi.ChatConfig{
			ChatID: chatID,
		},
	}

	chat, err := r.botApi.GetChat(chatConfig)
	if err != nil {
		return nil, err
	}

	codec := r.chatConverter.Convert()
	chatInfo := codec.Convert(chat)
	return &chatInfo, nil
}
