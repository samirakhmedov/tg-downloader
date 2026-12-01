package service

import (
	"errors"

	"tg-downloader/src/features/media/domain/entity"
)

type MediaProcessCallback func(groupID int64, success bool, result string)

// ErrInlineQueueFull is returned by ProcessInlineMedia when no more inline jobs can be queued.
var ErrInlineQueueFull = errors.New("inline queue is full")

type IMediaService interface {
	StartWorkers()
	StopWorkers()
	ProcessMedia(link string, groupID int64, messageID int) error
	IsTaskExistsForGroup(link string, groupID int64) bool
	GetMediaEvents() entity.MediaEvents
	ProcessInlineMedia(link string, inlineMessageID string) error
}
