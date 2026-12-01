package service

import "tg-downloader/src/features/bot/domain/entity"

type IBotService interface {
	UpdateCommandsForUser(userID int64, userName string) error
	UpdateCommandsForGroupUser(chatID int64, userID int64, userName string) error
	GetBotEvents() entity.BotEvents
	ActivateGroup(groupID int64, userID int64, userName string) error
	DeactivateGroup(groupID int64, userID int64, userName string) error
	DeleteGroup(groupID int64, userID int64, userName string) error
	GetAllGroups(userID int64, userName string) error
	GetServerLoad(userID int64, userName string) error
	GetDirectCommands(userID int64, userName string) error
	GetGroupCommands(groupID int64, userID int64, userName string) error
	HandleDirectError(userID int64, userName string, message string) error
	HandleGroupError(groupID int64, message string) error
	LoadResource(groupID int64, link string) (messageID int, canProcess bool, err error)
	HandleMediaUploadStarted(groupID int64, messageID int) error
	HandleMediaProcessSuccess(groupID int64, messageID int) error
	HandleMediaProcessFailure(groupID int64, messageID int, errorMessage string) error
	HandleInlineQuery(queryID string, userName string, link string) error
	HandleInlineResultChosen(resultID string, inlineMessageID string, userName string, link string) (canProcess bool, err error)
	HandleInlineMediaReady(inlineMessageID string, link string, fileID string, kind entity.CachedMediaKind) error
	HandleInlineMediaFailure(inlineMessageID string, errorMessage string) error
}
