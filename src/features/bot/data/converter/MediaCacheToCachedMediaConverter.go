package converter

import (
	"tg-downloader/ent"
	"tg-downloader/src/core"
	"tg-downloader/src/features/bot/domain/entity"
)

type MediaCacheToCachedMediaConverter struct{}

func NewMediaCacheToCachedMediaConverter() *MediaCacheToCachedMediaConverter {
	return &MediaCacheToCachedMediaConverter{}
}

func (c *MediaCacheToCachedMediaConverter) Convert() core.Codec[ent.MediaCache, entity.CachedMedia] {
	return &MediaCacheToCachedMediaCodec{}
}

func (c *MediaCacheToCachedMediaConverter) Parse() core.Codec[entity.CachedMedia, ent.MediaCache] {
	return &CachedMediaToMediaCacheCodec{}
}

type MediaCacheToCachedMediaCodec struct{}

func (c *MediaCacheToCachedMediaCodec) Convert(source ent.MediaCache) entity.CachedMedia {
	return entity.CachedMedia{
		Link:   source.Link,
		FileID: source.FileID,
		Kind:   entity.CachedMediaKind(source.MediaKind),
	}
}

type CachedMediaToMediaCacheCodec struct{}

func (c *CachedMediaToMediaCacheCodec) Convert(source entity.CachedMedia) ent.MediaCache {
	return ent.MediaCache{
		// ID and timestamps are left zero; the database assigns them on insert
		Link:      source.Link,
		FileID:    source.FileID,
		MediaKind: string(source.Kind),
	}
}
