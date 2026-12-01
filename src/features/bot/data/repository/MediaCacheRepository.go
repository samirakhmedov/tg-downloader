package repository

import (
	"context"
	"time"

	"tg-downloader/ent"
	"tg-downloader/ent/mediacache"
	"tg-downloader/src/features/bot/data/converter"
	"tg-downloader/src/features/bot/domain/entity"
	"tg-downloader/src/features/bot/domain/repository"
)

// MediaCacheRepository stores Telegram file IDs keyed by source link.
// The clock is a struct field so tests can inject a fixed time without any
// package-level state.
type MediaCacheRepository struct {
	database  *ent.Client
	converter *converter.MediaCacheToCachedMediaConverter
	now       func() time.Time
}

func NewMediaCacheRepository(database *ent.Client) repository.IMediaCacheRepository {
	return NewMediaCacheRepositoryWithClock(database, time.Now)
}

// NewMediaCacheRepositoryWithClock builds the repository with an injected clock.
// A nil clock falls back to time.Now.
func NewMediaCacheRepositoryWithClock(database *ent.Client, now func() time.Time) repository.IMediaCacheRepository {
	if now == nil {
		now = time.Now
	}
	return &MediaCacheRepository{
		database:  database,
		converter: converter.NewMediaCacheToCachedMediaConverter(),
		now:       now,
	}
}

// FindByLink returns the cached row for link when it is not older than maxAge.
// The cutoff is normalized to UTC: go-sqlite3 stores times as text with an
// embedded offset, so a single offset keeps the UpdatedAtGTE comparison correct.
// Expired rows are reported as a miss and are not deleted.
func (r *MediaCacheRepository) FindByLink(link string, maxAge time.Duration) (*entity.CachedMedia, error) {
	query := r.database.MediaCache.Query().Where(mediacache.Link(link))
	if maxAge > 0 {
		query = query.Where(mediacache.UpdatedAtGTE(r.now().UTC().Add(-maxAge)))
	}

	row, err := query.Only(context.Background())
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, repository.ErrMediaCacheMiss
		}
		return nil, err
	}

	media := r.converter.Convert().Convert(*row)
	return &media, nil
}

// Save upserts the row keyed on link. The clock is read once so createdAt and
// updatedAt of a new row are identical; the time is normalized to UTC for the
// same reason as in FindByLink. The update never filters on age.
func (r *MediaCacheRepository) Save(media *entity.CachedMedia) error {
	ctx := context.Background()
	ts := r.now().UTC()
	row := r.converter.Parse().Convert(*media)

	update := func() (int, error) {
		return r.database.MediaCache.Update().
			Where(mediacache.Link(row.Link)).
			SetFileID(row.FileID).
			SetMediaKind(row.MediaKind).
			SetUpdatedAt(ts).
			Save(ctx)
	}

	affected, err := update()
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}

	_, err = r.database.MediaCache.Create().
		SetLink(row.Link).
		SetFileID(row.FileID).
		SetMediaKind(row.MediaKind).
		SetCreatedAt(ts).
		SetUpdatedAt(ts).
		Save(ctx)
	if err != nil && ent.IsConstraintError(err) {
		// A concurrent insert won the race; update the row it created.
		_, err = update()
	}
	return err
}

// DeleteByLink removes the row for link; a missing row is not an error.
func (r *MediaCacheRepository) DeleteByLink(link string) error {
	_, err := r.database.MediaCache.Delete().Where(mediacache.Link(link)).
		Exec(context.Background())
	return err
}
