package repository_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql/schema"

	"tg-downloader/ent"
	"tg-downloader/ent/mediacache"
	"tg-downloader/ent/migrate"
	"tg-downloader/src/core"
	"tg-downloader/src/features/bot/data/repository"
	"tg-downloader/src/features/bot/domain/entity"
	domainrepo "tg-downloader/src/features/bot/domain/repository"
)

// mediaCacheFixedNow is a fixed UTC instant used as the repository clock.
func mediaCacheFixedNow() time.Time {
	return time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
}

// newMediaCacheRepo builds a repository whose clock always returns now.
func newMediaCacheRepo(client *ent.Client, now time.Time) domainrepo.IMediaCacheRepository {
	return repository.NewMediaCacheRepositoryWithClock(client, func() time.Time { return now })
}

// seedMediaCache inserts a row with explicit UTC timestamps through the ent client.
func seedMediaCache(t *testing.T, client *ent.Client, link, fileID string, createdAt, updatedAt time.Time) {
	t.Helper()

	_, err := client.MediaCache.Create().
		SetLink(link).
		SetFileID(fileID).
		SetMediaKind(string(entity.CachedMediaKindVideo)).
		SetCreatedAt(createdAt).
		SetUpdatedAt(updatedAt).
		Save(context.Background())
	if err != nil {
		t.Fatalf("seed %s: %v", link, err)
	}
}

func countMediaCache(t *testing.T, client *ent.Client, link string) int {
	t.Helper()

	count, err := client.MediaCache.Query().Where(mediacache.Link(link)).Count(context.Background())
	if err != nil {
		t.Fatalf("count %s: %v", link, err)
	}
	return count
}

func TestMediaCacheRepository_SaveThenFind(t *testing.T) {
	repo := newMediaCacheRepo(newTestClient(t), mediaCacheFixedNow())

	media := &entity.CachedMedia{Link: "https://example.com/v/1", FileID: "F1", Kind: entity.CachedMediaKindVideo}
	if err := repo.Save(media); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := repo.FindByLink(media.Link, core.MediaCacheTTL)
	if err != nil {
		t.Fatalf("FindByLink: %v", err)
	}
	if got.FileID != "F1" || got.Kind != entity.CachedMediaKindVideo {
		t.Fatalf("unexpected media: %+v", got)
	}
}

func TestMediaCacheRepository_FindByLink_Unknown_ReturnsMiss(t *testing.T) {
	repo := newMediaCacheRepo(newTestClient(t), mediaCacheFixedNow())

	got, err := repo.FindByLink("https://example.com/unknown", core.MediaCacheTTL)
	if !errors.Is(err, domainrepo.ErrMediaCacheMiss) {
		t.Fatalf("expected ErrMediaCacheMiss, got media=%v err=%v", got, err)
	}
}

func TestMediaCacheRepository_Save_TwiceLeavesOneRow(t *testing.T) {
	client := newTestClient(t)
	repo := newMediaCacheRepo(client, mediaCacheFixedNow())
	link := "https://example.com/v/2"

	if err := repo.Save(&entity.CachedMedia{Link: link, FileID: "F1", Kind: entity.CachedMediaKindVideo}); err != nil {
		t.Fatalf("first Save: %v", err)
	}
	if err := repo.Save(&entity.CachedMedia{Link: link, FileID: "F2", Kind: entity.CachedMediaKindPhoto}); err != nil {
		t.Fatalf("second Save: %v", err)
	}

	if count := countMediaCache(t, client, link); count != 1 {
		t.Fatalf("expected one row, got %d", count)
	}
	got, err := repo.FindByLink(link, core.MediaCacheTTL)
	if err != nil {
		t.Fatalf("FindByLink: %v", err)
	}
	if got.FileID != "F2" || got.Kind != entity.CachedMediaKindPhoto {
		t.Fatalf("unexpected media: %+v", got)
	}
}

func TestMediaCacheRepository_DeleteByLink_Absent(t *testing.T) {
	repo := newMediaCacheRepo(newTestClient(t), mediaCacheFixedNow())

	if err := repo.DeleteByLink("https://example.com/absent"); err != nil {
		t.Fatalf("DeleteByLink: %v", err)
	}
}

func TestMediaCacheRepository_DeleteByLink_Existing(t *testing.T) {
	client := newTestClient(t)
	repo := newMediaCacheRepo(client, mediaCacheFixedNow())
	link := "https://example.com/v/3"

	if err := repo.Save(&entity.CachedMedia{Link: link, FileID: "F1", Kind: entity.CachedMediaKindVideo}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := repo.DeleteByLink(link); err != nil {
		t.Fatalf("DeleteByLink: %v", err)
	}

	if count := countMediaCache(t, client, link); count != 0 {
		t.Fatalf("expected no rows, got %d", count)
	}
	if _, err := repo.FindByLink(link, core.MediaCacheTTL); !errors.Is(err, domainrepo.ErrMediaCacheMiss) {
		t.Fatalf("expected ErrMediaCacheMiss, got %v", err)
	}
}

func TestMediaCacheRepository_Save_KeepsCreatedAtRefreshesUpdatedAt(t *testing.T) {
	client := newTestClient(t)
	fixedNow := mediaCacheFixedNow()
	current := fixedNow
	repo := repository.NewMediaCacheRepositoryWithClock(client, func() time.Time { return current })
	link := "https://example.com/v/4"
	media := &entity.CachedMedia{Link: link, FileID: "F1", Kind: entity.CachedMediaKindVideo}

	if err := repo.Save(media); err != nil {
		t.Fatalf("first Save: %v", err)
	}
	current = fixedNow.Add(time.Hour)
	if err := repo.Save(media); err != nil {
		t.Fatalf("second Save: %v", err)
	}

	row, err := client.MediaCache.Query().Where(mediacache.Link(link)).Only(context.Background())
	if err != nil {
		t.Fatalf("query row: %v", err)
	}
	if !row.CreatedAt.Equal(fixedNow) {
		t.Fatalf("CreatedAt = %v, want %v", row.CreatedAt, fixedNow)
	}
	if !row.UpdatedAt.Equal(fixedNow.Add(time.Hour)) {
		t.Fatalf("UpdatedAt = %v, want %v", row.UpdatedAt, fixedNow.Add(time.Hour))
	}
}

func TestMediaCacheRepository_Save_FirstSaveStampsBothTimestamps(t *testing.T) {
	client := newTestClient(t)
	fixedNow := mediaCacheFixedNow()
	repo := newMediaCacheRepo(client, fixedNow)
	link := "https://example.com/v/5"

	if err := repo.Save(&entity.CachedMedia{Link: link, FileID: "F1", Kind: entity.CachedMediaKindVideo}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	row, err := client.MediaCache.Query().Where(mediacache.Link(link)).Only(context.Background())
	if err != nil {
		t.Fatalf("query row: %v", err)
	}
	if !row.CreatedAt.Equal(fixedNow) {
		t.Fatalf("CreatedAt = %v, want %v", row.CreatedAt, fixedNow)
	}
	if !row.UpdatedAt.Equal(fixedNow) {
		t.Fatalf("UpdatedAt = %v, want %v", row.UpdatedAt, fixedNow)
	}
}

// seedAgeRows seeds four rows aged 29d, 30d, 30d+1s and 31d relative to now (UTC)
// and returns their links in that order.
func seedAgeRows(t *testing.T, client *ent.Client, now time.Time) []string {
	t.Helper()

	ages := []time.Duration{
		29 * 24 * time.Hour,
		30 * 24 * time.Hour,
		30*24*time.Hour + time.Second,
		31 * 24 * time.Hour,
	}
	links := []string{
		"https://example.com/age/29d",
		"https://example.com/age/30d",
		"https://example.com/age/30d1s",
		"https://example.com/age/31d",
	}
	for i, age := range ages {
		ts := now.UTC().Add(-age)
		seedMediaCache(t, client, links[i], "F", ts, ts)
	}
	return links
}

func assertAgeOutcomes(t *testing.T, repo domainrepo.IMediaCacheRepository, links []string) {
	t.Helper()

	wantHit := []bool{true, true, false, false}
	for i, link := range links {
		_, err := repo.FindByLink(link, core.MediaCacheTTL)
		if wantHit[i] {
			if err != nil {
				t.Errorf("%s: expected hit, got %v", link, err)
			}
			continue
		}
		if !errors.Is(err, domainrepo.ErrMediaCacheMiss) {
			t.Errorf("%s: expected ErrMediaCacheMiss, got %v", link, err)
		}
	}
}

func TestMediaCacheRepository_FindByLink_AgeBoundary(t *testing.T) {
	client := newTestClient(t)
	fixedNow := mediaCacheFixedNow()
	links := seedAgeRows(t, client, fixedNow)

	assertAgeOutcomes(t, newMediaCacheRepo(client, fixedNow), links)
}

func TestMediaCacheRepository_FindByLink_NonPositiveMaxAgeDisablesCheck(t *testing.T) {
	client := newTestClient(t)
	fixedNow := mediaCacheFixedNow()
	links := seedAgeRows(t, client, fixedNow)
	repo := newMediaCacheRepo(client, fixedNow)

	for _, maxAge := range []time.Duration{0, -time.Hour} {
		if _, err := repo.FindByLink(links[3], maxAge); err != nil {
			t.Errorf("maxAge %v: expected hit, got %v", maxAge, err)
		}
	}
}

func TestMediaCacheRepository_FindByLink_DoesNotDeleteExpiredRow(t *testing.T) {
	client := newTestClient(t)
	fixedNow := mediaCacheFixedNow()
	links := seedAgeRows(t, client, fixedNow)
	repo := newMediaCacheRepo(client, fixedNow)

	if _, err := repo.FindByLink(links[3], core.MediaCacheTTL); !errors.Is(err, domainrepo.ErrMediaCacheMiss) {
		t.Fatalf("expected ErrMediaCacheMiss, got %v", err)
	}
	if count := countMediaCache(t, client, links[3]); count != 1 {
		t.Fatalf("expected the expired row to remain, got %d rows", count)
	}
}

func TestMediaCacheRepository_Save_ReplacesExpiredRow(t *testing.T) {
	client := newTestClient(t)
	fixedNow := mediaCacheFixedNow()
	link := "https://example.com/v/expired"
	seededCreatedAt := fixedNow.Add(-31 * 24 * time.Hour)
	seedMediaCache(t, client, link, "F1", seededCreatedAt, seededCreatedAt)
	repo := newMediaCacheRepo(client, fixedNow)

	if err := repo.Save(&entity.CachedMedia{Link: link, FileID: "F2", Kind: entity.CachedMediaKindVideo}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if count := countMediaCache(t, client, link); count != 1 {
		t.Fatalf("expected one row, got %d", count)
	}
	row, err := client.MediaCache.Query().Where(mediacache.Link(link)).Only(context.Background())
	if err != nil {
		t.Fatalf("query row: %v", err)
	}
	if row.FileID != "F2" {
		t.Fatalf("FileID = %q, want F2", row.FileID)
	}
	if !row.CreatedAt.Equal(seededCreatedAt) {
		t.Fatalf("CreatedAt = %v, want %v", row.CreatedAt, seededCreatedAt)
	}
	if !row.UpdatedAt.Equal(fixedNow) {
		t.Fatalf("UpdatedAt = %v, want %v", row.UpdatedAt, fixedNow)
	}
	if _, err := repo.FindByLink(link, core.MediaCacheTTL); err != nil {
		t.Fatalf("expected hit after Save, got %v", err)
	}
}

func TestMediaCacheRepository_FindByLink_NonUTCClock(t *testing.T) {
	client := newTestClient(t)
	fixedNow := mediaCacheFixedNow()
	links := seedAgeRows(t, client, fixedNow)
	shifted := fixedNow.In(time.FixedZone("UTC+5", 5*3600))

	assertAgeOutcomes(t, newMediaCacheRepo(client, shifted), links)
}

func TestMediaCacheRepository_Schema_PreservesExistingGroups(t *testing.T) {
	ctx := context.Background()
	dsn := "file:" + filepath.Join(t.TempDir(), "test.db") + "?_fk=1"

	client, err := ent.Open("sqlite3", dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	if err := migrate.Create(ctx, client.Schema, []*schema.Table{migrate.DbGroupsTable}); err != nil {
		t.Fatalf("create existing table: %v", err)
	}
	if _, err := client.DbGroup.Create().SetIdentificator("g1").SetAdminUserName("admin").Save(ctx); err != nil {
		t.Fatalf("insert group: %v", err)
	}
	if _, err := client.MediaCache.Query().Count(ctx); err == nil {
		t.Fatal("expected an error querying media_caches before migration")
	}

	if err := client.Schema.Create(ctx); err != nil {
		t.Fatalf("additive migration: %v", err)
	}

	count, err := client.DbGroup.Query().Count(ctx)
	if err != nil {
		t.Fatalf("count groups: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected the group row to be preserved, got %d", count)
	}

	repo := newMediaCacheRepo(client, mediaCacheFixedNow())
	link := "https://example.com/v/migrated"
	if err := repo.Save(&entity.CachedMedia{Link: link, FileID: "F1", Kind: entity.CachedMediaKindPhoto}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := repo.FindByLink(link, core.MediaCacheTTL)
	if err != nil {
		t.Fatalf("FindByLink: %v", err)
	}
	if got.FileID != "F1" || got.Kind != entity.CachedMediaKindPhoto {
		t.Fatalf("unexpected media: %+v", got)
	}
}

func TestMediaCacheRepository_NilClockFallsBackToNow(t *testing.T) {
	client := newTestClient(t)
	repo := repository.NewMediaCacheRepositoryWithClock(client, nil)
	link := "https://example.com/v/nil-clock"

	before := time.Now()
	if err := repo.Save(&entity.CachedMedia{Link: link, FileID: "F1", Kind: entity.CachedMediaKindVideo}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	after := time.Now()

	if _, err := repo.FindByLink(link, core.MediaCacheTTL); err != nil {
		t.Fatalf("FindByLink: %v", err)
	}
	row, err := client.MediaCache.Query().Where(mediacache.Link(link)).Only(context.Background())
	if err != nil {
		t.Fatalf("query row: %v", err)
	}
	if row.UpdatedAt.Before(before) || row.UpdatedAt.After(after) {
		t.Fatalf("UpdatedAt = %v, want between %v and %v", row.UpdatedAt, before, after)
	}
}

func TestMediaCacheRepository_Ent_RejectsInvalidMediaKind(t *testing.T) {
	client := newTestClient(t)
	ctx := context.Background()
	create := func(link, kind string) error {
		_, err := client.MediaCache.Create().SetLink(link).SetFileID("F").SetMediaKind(kind).Save(ctx)
		return err
	}

	if err := create("https://example.com/kind/audio", "audio"); err == nil {
		t.Fatal("expected an error for media kind audio")
	}
	if err := create("https://example.com/kind/video", "video"); err != nil {
		t.Fatalf("video: %v", err)
	}
	if err := create("https://example.com/kind/photo", "photo"); err != nil {
		t.Fatalf("photo: %v", err)
	}
}
