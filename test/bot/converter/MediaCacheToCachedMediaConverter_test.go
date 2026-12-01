package converter_test

import (
	"testing"

	"tg-downloader/ent"
	"tg-downloader/src/features/bot/data/converter"
	"tg-downloader/src/features/bot/domain/entity"
)

func TestMediaCacheToCachedMediaConverter_Convert(t *testing.T) {
	codec := converter.NewMediaCacheToCachedMediaConverter().Convert()

	tests := []struct {
		name string
		row  ent.MediaCache
		want entity.CachedMedia
	}{
		{
			name: "video",
			row:  ent.MediaCache{ID: 1, Link: "https://example.com/v", FileID: "F1", MediaKind: "video"},
			want: entity.CachedMedia{Link: "https://example.com/v", FileID: "F1", Kind: entity.CachedMediaKindVideo},
		},
		{
			name: "photo",
			row:  ent.MediaCache{ID: 2, Link: "https://example.com/p", FileID: "F2", MediaKind: "photo"},
			want: entity.CachedMedia{Link: "https://example.com/p", FileID: "F2", Kind: entity.CachedMediaKindPhoto},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := codec.Convert(tt.row); got != tt.want {
				t.Fatalf("Convert() = %+v, want %+v", got, tt.want)
			}
		})
	}

	t.Run("pointer row", func(t *testing.T) {
		row := &ent.MediaCache{ID: 3, Link: "https://example.com/pv", FileID: "F3", MediaKind: "video"}
		want := entity.CachedMedia{Link: "https://example.com/pv", FileID: "F3", Kind: entity.CachedMediaKindVideo}
		if got := codec.Convert(*row); got != want {
			t.Fatalf("Convert() = %+v, want %+v", got, want)
		}
	})
}

func TestMediaCacheToCachedMediaConverter_Parse(t *testing.T) {
	codec := converter.NewMediaCacheToCachedMediaConverter().Parse()

	tests := []struct {
		name      string
		media     entity.CachedMedia
		link      string
		fileID    string
		mediaKind string
	}{
		{
			name:      "video",
			media:     entity.CachedMedia{Link: "https://example.com/v", FileID: "F1", Kind: entity.CachedMediaKindVideo},
			link:      "https://example.com/v",
			fileID:    "F1",
			mediaKind: "video",
		},
		{
			name:      "photo",
			media:     entity.CachedMedia{Link: "https://example.com/p", FileID: "F2", Kind: entity.CachedMediaKindPhoto},
			link:      "https://example.com/p",
			fileID:    "F2",
			mediaKind: "photo",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := codec.Convert(tt.media)
			if got.Link != tt.link {
				t.Errorf("Link = %q, want %q", got.Link, tt.link)
			}
			if got.FileID != tt.fileID {
				t.Errorf("FileID = %q, want %q", got.FileID, tt.fileID)
			}
			if got.MediaKind != tt.mediaKind {
				t.Errorf("MediaKind = %q, want %q", got.MediaKind, tt.mediaKind)
			}
			if got.ID != 0 {
				t.Errorf("ID = %d, want 0", got.ID)
			}
			if !got.CreatedAt.IsZero() {
				t.Errorf("CreatedAt = %v, want zero", got.CreatedAt)
			}
			if !got.UpdatedAt.IsZero() {
				t.Errorf("UpdatedAt = %v, want zero", got.UpdatedAt)
			}
		})
	}
}

func TestMediaCacheToCachedMediaConverter_RoundTrip(t *testing.T) {
	conv := converter.NewMediaCacheToCachedMediaConverter()
	toMedia := conv.Convert()
	toRow := conv.Parse()

	rows := []ent.MediaCache{
		{ID: 7, Link: "https://example.com/v", FileID: "F1", MediaKind: "video"},
		{ID: 8, Link: "https://example.com/p", FileID: "F2", MediaKind: "photo"},
	}

	for _, row := range rows {
		t.Run(row.MediaKind, func(t *testing.T) {
			back := toRow.Convert(toMedia.Convert(row))
			if back.Link != row.Link {
				t.Errorf("Link = %q, want %q", back.Link, row.Link)
			}
			if back.FileID != row.FileID {
				t.Errorf("FileID = %q, want %q", back.FileID, row.FileID)
			}
			if back.MediaKind != row.MediaKind {
				t.Errorf("MediaKind = %q, want %q", back.MediaKind, row.MediaKind)
			}
		})
	}
}
