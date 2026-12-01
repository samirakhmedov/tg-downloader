package core_test

import (
	"reflect"
	"testing"
	"time"

	"tg-downloader/env"
	"tg-downloader/src/core"
)

func TestCacheChatID_Nil(t *testing.T) {
	id, ok := core.CacheChatID(env.TGDownloader{})
	if id != 0 || ok {
		t.Fatalf("CacheChatID = (%d, %v), expected (0, false)", id, ok)
	}
}

func TestCacheChatID_Set(t *testing.T) {
	id := -1001234567890
	cfg := env.TGDownloader{}
	cfg.TelegramConfiguration.CacheChatId = &id

	actual, ok := core.CacheChatID(cfg)
	if !ok || actual != -1001234567890 {
		t.Fatalf("CacheChatID = (%d, %v), expected (-1001234567890, true)", actual, ok)
	}
}

func TestInlineMediaCacheTTL(t *testing.T) {
	if core.MediaCacheTTL != 30*24*time.Hour {
		t.Fatalf("MediaCacheTTL = %v, expected %v", core.MediaCacheTTL, 30*24*time.Hour)
	}
}

func TestInlineConstants(t *testing.T) {
	if core.InlineCacheTimeSeconds != 1 {
		t.Errorf("InlineCacheTimeSeconds = %d, expected 1", core.InlineCacheTimeSeconds)
	}
	if core.InlineQueueSize != 16 {
		t.Errorf("InlineQueueSize = %d, expected 16", core.InlineQueueSize)
	}
	if core.InlineResultPlaceholderPrefix != "dl:" {
		t.Errorf("InlineResultPlaceholderPrefix = %q, expected %q", core.InlineResultPlaceholderPrefix, "dl:")
	}
	if core.InlineResultCachedPrefix != "cm:" {
		t.Errorf("InlineResultCachedPrefix = %q, expected %q", core.InlineResultCachedPrefix, "cm:")
	}
	if core.InlinePlaceholderText != "⏳ Downloading..." {
		t.Errorf("InlinePlaceholderText = %q", core.InlinePlaceholderText)
	}
	if core.InlineErrNotSingleMedia != "Only a single video or photo can be sent inline." {
		t.Errorf("InlineErrNotSingleMedia = %q", core.InlineErrNotSingleMedia)
	}
	if core.InlineErrEditFailed != "❌ Could not attach the media. Send the link again." {
		t.Errorf("InlineErrEditFailed = %q", core.InlineErrEditFailed)
	}

	expectedUpdates := []string{"message", "inline_query", "chosen_inline_result"}
	if !reflect.DeepEqual(core.BotAllowedUpdates, expectedUpdates) {
		t.Errorf("BotAllowedUpdates = %v, expected %v", core.BotAllowedUpdates, expectedUpdates)
	}
}
