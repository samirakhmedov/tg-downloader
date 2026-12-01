package repository

import (
	"context"

	mediaEntity "tg-downloader/src/features/media/domain/entity"
)

// IMediaUploadRepository defines Telegram media upload operations (video, photo, album).
// The WithFileID variants additionally return the Telegram file id of the uploaded media.
type IMediaUploadRepository interface {
	UploadVideo(ctx context.Context, filePath string, groupID int64) error
	UploadPhoto(ctx context.Context, filePath string, groupID int64) error
	UploadAlbum(ctx context.Context, items []mediaEntity.MediaItem, groupID int64) error
	UploadVideoWithFileID(ctx context.Context, filePath string, chatID int64) (string, error)
	UploadPhotoWithFileID(ctx context.Context, filePath string, chatID int64) (string, error)
}
