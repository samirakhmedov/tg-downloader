package core

import (
	"crypto/sha256"
	"encoding/hex"

	"tg-downloader/env"
)

const inlineResultHashLength = 32

func InlineResultID(prefix, normalizedLink string) string {
	sum := sha256.Sum256([]byte(normalizedLink))
	return prefix + hex.EncodeToString(sum[:])[:inlineResultHashLength]
}

func CacheChatID(cfg env.TGDownloader) (int64, bool) {
	v := cfg.TelegramConfiguration.CacheChatId
	if v == nil {
		return 0, false
	}
	return int64(*v), true
}
