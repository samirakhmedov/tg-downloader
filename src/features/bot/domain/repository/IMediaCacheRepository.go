package repository

import (
	"errors"
	"time"

	"tg-downloader/src/features/bot/domain/entity"
)

var ErrMediaCacheMiss = errors.New("media cache miss")

type IMediaCacheRepository interface {
	// FindByLink returns the row for link when it exists and its updatedAt is not older
	// than maxAge (now - updatedAt <= maxAge). An absent row and an expired row both
	// return ErrMediaCacheMiss. maxAge <= 0 disables the age check. Expired rows are
	// not deleted by this call.
	FindByLink(link string, maxAge time.Duration) (*entity.CachedMedia, error)
	// Save is an upsert keyed on Link; it sets fileID and mediaKind and refreshes
	// updatedAt to the repository clock's current time (time.Now in production),
	// whether the row is new, fresh or expired.
	Save(media *entity.CachedMedia) error
	DeleteByLink(link string) error // no error when absent
}
