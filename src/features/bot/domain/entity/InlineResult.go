package entity

// CachedMediaKind is the kind of media stored in the media cache
type CachedMediaKind string

const (
	CachedMediaKindVideo CachedMediaKind = "video"
	CachedMediaKindPhoto CachedMediaKind = "photo"
)

// CachedMedia is a cached Telegram file for a normalized media link
type CachedMedia struct {
	Link   string // normalized link (core.NormalizeLink)
	FileID string
	Kind   CachedMediaKind
}

// InlineResultKind is the kind of an inline query result
type InlineResultKind string

const (
	InlineResultKindPlaceholder InlineResultKind = "placeholder"
	InlineResultKindCachedVideo InlineResultKind = "cachedVideo"
	InlineResultKindCachedPhoto InlineResultKind = "cachedPhoto"
)

// InlineResult is a single result returned to an inline query
type InlineResult struct {
	ID          string
	Kind        InlineResultKind
	Title       string
	Description string // placeholder only
	Text        string // placeholder only: message text
	Link        string // placeholder only: URL of the "Source" button
	FileID      string // cached kinds only
}

// InlineMedia is a cached media file referenced by an inline result
type InlineMedia struct {
	FileID string
	Kind   CachedMediaKind
}
