package schema

import (
	"fmt"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/field"
)

// MediaCache holds the schema definition for the MediaCache entity.
type MediaCache struct {
	ent.Schema
}

// Fields of the MediaCache.
func (MediaCache) Fields() []ent.Field {
	return []ent.Field{
		field.String("link").NotEmpty().Unique(),
		field.String("fileID").NotEmpty(),
		field.String("mediaKind").NotEmpty().Validate(validateMediaKind),
		field.Time("createdAt").Default(time.Now).Immutable(),
		field.Time("updatedAt").Default(time.Now).UpdateDefault(time.Now),
	}
}

// Edges of the MediaCache.
func (MediaCache) Edges() []ent.Edge {
	// No edges.
	return nil
}

// validateMediaKind accepts only the media kinds the bot can re-send.
func validateMediaKind(kind string) error {
	switch kind {
	case "video", "photo":
		return nil
	}
	return fmt.Errorf("mediaKind must be video or photo, got %q", kind)
}
