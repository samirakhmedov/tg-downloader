package core

import "time"

const (
	DownloaderConfigPath = "config/Config.pkl"
	DatabaseDriver       = "sqlite3"
	DatabaseSource       = "file:database.db?_fk=1&_journal_mode=WAL"
	ActivateCommandKey   = "activateGroup"
	DeactivateCommandKey = "deactivateGroup"
	GetBotCommandsKey    = "getBotCommands"
	GetServerLoadKey     = "getServerLoad"
	LoadResourceKey      = "loadResource"
	GetAllGroupsKey      = "getAllGroups"
	DeleteGroupKey       = "deleteGroup"
	StartBotKey          = "start"

	URLRegexPattern = `^https?://[^\s/$.?#].[^\s]*$`
)

const (
	InlineCacheTimeSeconds        = 1
	InlineQueueSize               = 16
	InlineResultPlaceholderPrefix = "dl:"
	InlineResultCachedPrefix      = "cm:"
	InlinePlaceholderText         = "⏳ Downloading..."
	InlineErrNotSingleMedia       = "Only a single video or photo can be sent inline."
	InlineErrEditFailed           = "❌ Could not attach the media. Send the link again."

	MediaCacheTTL = 30 * 24 * time.Hour
)

var (
	BotAllowedUpdates = []string{
		"message",
		"inline_query",
		"chosen_inline_result",
	}
)
