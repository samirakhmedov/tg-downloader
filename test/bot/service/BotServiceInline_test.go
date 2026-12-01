package service_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"tg-downloader/env"
	"tg-downloader/src/core"
	"tg-downloader/src/core/logger"
	"tg-downloader/src/features/bot/domain/entity"
	"tg-downloader/src/features/bot/domain/repository"
	"tg-downloader/src/features/bot/domain/service"
)

// inlineNow is the fixed clock of the media cache fake.
var inlineNow = time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)

const (
	inlineTestLink    = "https://www.instagram.com/reel/ABC123/"
	inlineTestUser    = "alice"
	inlineTestQueryID = "query-1"
	inlineTestMsgID   = "inline-msg-1"
	day               = 24 * time.Hour
)

// --- Media cache fake ---

type inlineRow struct {
	media     entity.CachedMedia
	updatedAt time.Time
}

type findCall struct {
	link   string
	maxAge time.Duration
}

// fakeMediaCacheRepo is an in-memory media cache with a fixed clock that honours maxAge.
type fakeMediaCacheRepo struct {
	mu  sync.Mutex
	now time.Time

	rows map[string]*inlineRow

	findCalls   []findCall
	saveCalls   []entity.CachedMedia
	deleteCalls []string

	findErr   error
	saveErr   error
	deleteErr error

	// onSave runs outside the lock at the start of every Save call.
	onSave func()
}

func newFakeMediaCacheRepo(now time.Time) *fakeMediaCacheRepo {
	return &fakeMediaCacheRepo{now: now, rows: map[string]*inlineRow{}}
}

func (f *fakeMediaCacheRepo) seed(link, fileID string, kind entity.CachedMediaKind, age time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows[link] = &inlineRow{
		media:     entity.CachedMedia{Link: link, FileID: fileID, Kind: kind},
		updatedAt: f.now.Add(-age),
	}
}

func (f *fakeMediaCacheRepo) FindByLink(link string, maxAge time.Duration) (*entity.CachedMedia, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.findCalls = append(f.findCalls, findCall{link: link, maxAge: maxAge})
	if f.findErr != nil {
		return nil, f.findErr
	}
	row, ok := f.rows[link]
	if !ok {
		return nil, repository.ErrMediaCacheMiss
	}
	if maxAge > 0 && f.now.Sub(row.updatedAt) > maxAge {
		return nil, repository.ErrMediaCacheMiss
	}
	media := row.media
	return &media, nil
}

func (f *fakeMediaCacheRepo) Save(media *entity.CachedMedia) error {
	f.mu.Lock()
	hook := f.onSave
	f.mu.Unlock()
	if hook != nil {
		hook()
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveCalls = append(f.saveCalls, *media)
	if f.saveErr != nil {
		return f.saveErr
	}
	f.rows[media.Link] = &inlineRow{media: *media, updatedAt: f.now}
	return nil
}

func (f *fakeMediaCacheRepo) DeleteByLink(link string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteCalls = append(f.deleteCalls, link)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	delete(f.rows, link)
	return nil
}

func (f *fakeMediaCacheRepo) finds() []findCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]findCall(nil), f.findCalls...)
}

func (f *fakeMediaCacheRepo) saves() []entity.CachedMedia {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]entity.CachedMedia(nil), f.saveCalls...)
}

func (f *fakeMediaCacheRepo) deletes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.deleteCalls...)
}

func (f *fakeMediaCacheRepo) rowCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.rows)
}

func (f *fakeMediaCacheRepo) row(link string) (entity.CachedMedia, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, ok := f.rows[link]
	if !ok {
		return entity.CachedMedia{}, false
	}
	return r.media, true
}

// --- Capturing logger ---

type logEntry struct {
	level string
	text  string
}

type capturingStrategy struct {
	mu      sync.Mutex
	entries []logEntry
}

func (c *capturingStrategy) add(level, text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = append(c.entries, logEntry{level: level, text: text})
}

func (c *capturingStrategy) Debug(message string) { c.add("debug", message) }
func (c *capturingStrategy) Info(message string)  { c.add("info", message) }
func (c *capturingStrategy) Warn(message string)  { c.add("warn", message) }
func (c *capturingStrategy) Error(message string) { c.add("error", message) }

func (c *capturingStrategy) snapshot() []logEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]logEntry(nil), c.entries...)
}

// severe counts the entries at Warn or Error level.
func (c *capturingStrategy) severe() int {
	n := 0
	for _, e := range c.snapshot() {
		if e.level == "warn" || e.level == "error" {
			n++
		}
	}
	return n
}

// --- Inline helpers ---

type inlineFixture struct {
	*fixture
	log *capturingStrategy
}

func inlineConfig() env.TGDownloader {
	cfg := testConfig(instagramLink())
	id := -100123
	cfg.TelegramConfiguration.CacheChatId = &id
	return cfg
}

func newInlineFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t, inlineConfig())
	f.bot.isAdmin = true
	return f
}

func newInlineFixtureWithConfig(t *testing.T, cfg env.TGDownloader) *inlineFixture {
	t.Helper()
	cs := &capturingStrategy{}
	f := &fixture{
		bot:        &fakeBotRepo{isAdmin: true},
		cache:      newFakeCache(),
		mediaCache: newFakeMediaCacheRepo(inlineNow),
		sys:        &fakeSystemRepo{},
		pot:        &fakePOTokenRepo{},
	}
	f.svc = service.NewBotService(f.bot, f.cache, f.mediaCache, f.sys, f.pot, cfg, logger.NewLogger([]logger.ILoggerStrategy{cs}))
	return &inlineFixture{fixture: f, log: cs}
}

func newInlineFixtureWithLog(t *testing.T) *inlineFixture {
	t.Helper()
	return newInlineFixtureWithConfig(t, inlineConfig())
}

func newDisabledInlineFixture(t *testing.T) *inlineFixture {
	t.Helper()
	cfg := inlineConfig()
	cfg.TelegramConfiguration.CacheChatId = nil
	return newInlineFixtureWithConfig(t, cfg)
}

func placeholderID(link string) string {
	return core.InlineResultID(core.InlineResultPlaceholderPrefix, core.NormalizeLink(link))
}

func cachedID(link string) string {
	return core.InlineResultID(core.InlineResultCachedPrefix, core.NormalizeLink(link))
}

func assertCount(t *testing.T, what string, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("%s = %d, want %d", what, got, want)
	}
}

// assertNoMediaCacheAccess asserts that the media cache fake was not touched at all.
func assertNoMediaCacheAccess(t *testing.T, mc *fakeMediaCacheRepo) {
	t.Helper()
	assertCount(t, "FindByLink calls", len(mc.finds()), 0)
	assertCount(t, "Save calls", len(mc.saves()), 0)
	assertCount(t, "DeleteByLink calls", len(mc.deletes()), 0)
}

func assertNoMediaCacheMutation(t *testing.T, mc *fakeMediaCacheRepo) {
	t.Helper()
	assertCount(t, "Save calls", len(mc.saves()), 0)
	assertCount(t, "DeleteByLink calls", len(mc.deletes()), 0)
}

func assertOneFind(t *testing.T, mc *fakeMediaCacheRepo, norm string) {
	t.Helper()
	finds := mc.finds()
	assertCount(t, "FindByLink calls", len(finds), 1)
	if finds[0].link != norm {
		t.Fatalf("FindByLink link = %q, want %q", finds[0].link, norm)
	}
	if finds[0].maxAge != core.MediaCacheTTL {
		t.Fatalf("FindByLink maxAge = %v, want %v", finds[0].maxAge, core.MediaCacheTTL)
	}
}

// answeredResults asserts exactly one AnswerInlineQuery for queryID and returns its results.
func answeredResults(t *testing.T, bot *fakeBotRepo, queryID string) []entity.InlineResult {
	t.Helper()
	answers := bot.named("AnswerInlineQuery")
	assertCount(t, "AnswerInlineQuery calls", len(answers), 1)
	if answers[0].text != queryID {
		t.Fatalf("AnswerInlineQuery query id = %q, want %q", answers[0].text, queryID)
	}
	return answers[0].results
}

func assertCachedResult(t *testing.T, res entity.InlineResult, link, fileID string, kind entity.InlineResultKind) {
	t.Helper()
	if res.Kind != kind {
		t.Fatalf("result kind = %q, want %q", res.Kind, kind)
	}
	if want := cachedID(link); res.ID != want {
		t.Fatalf("result id = %q, want %q", res.ID, want)
	}
	if res.FileID != fileID {
		t.Fatalf("result file id = %q, want %q", res.FileID, fileID)
	}
}

func assertPlaceholderResult(t *testing.T, res entity.InlineResult, link string) {
	t.Helper()
	if res.Kind != entity.InlineResultKindPlaceholder {
		t.Fatalf("result kind = %q, want placeholder", res.Kind)
	}
	if want := placeholderID(link); res.ID != want {
		t.Fatalf("result id = %q, want %q", res.ID, want)
	}
	if !strings.HasPrefix(res.ID, core.InlineResultPlaceholderPrefix) {
		t.Fatalf("result id %q lacks the placeholder prefix", res.ID)
	}
	if res.Text != core.InlinePlaceholderText {
		t.Fatalf("result text = %q, want %q", res.Text, core.InlinePlaceholderText)
	}
	if res.Link != link || res.Description != link {
		t.Fatalf("result link/description = %q/%q, want %q", res.Link, res.Description, link)
	}
	if res.Title != "Download" {
		t.Fatalf("result title = %q, want Download", res.Title)
	}
	if res.FileID != "" {
		t.Fatalf("placeholder carries file id %q", res.FileID)
	}
}

func cachedKindFor(kind entity.CachedMediaKind) entity.InlineResultKind {
	if kind == entity.CachedMediaKindPhoto {
		return entity.InlineResultKindCachedPhoto
	}
	return entity.InlineResultKindCachedVideo
}

// --- Query ---

func assertCachedQuery(t *testing.T, kind entity.CachedMediaKind) {
	t.Helper()
	f := newInlineFixtureWithLog(t)
	norm := core.NormalizeLink(inlineTestLink)
	f.mediaCache.seed(norm, "seeded-file-id", kind, 0)

	if err := f.svc.HandleInlineQuery(inlineTestQueryID, inlineTestUser, inlineTestLink); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	results := answeredResults(t, f.bot, inlineTestQueryID)
	assertCount(t, "results", len(results), 1)
	assertCachedResult(t, results[0], inlineTestLink, "seeded-file-id", cachedKindFor(kind))
	assertOneFind(t, f.mediaCache, norm)
	assertNoMediaCacheMutation(t, f.mediaCache)
	assertCount(t, "IsAdmin calls", len(f.bot.named("IsAdmin")), 1)
	assertCount(t, "bot calls", f.bot.callCount(), 2)
}

func TestInlineQuery_CachedVideo(t *testing.T) {
	assertCachedQuery(t, entity.CachedMediaKindVideo)
}

func TestInlineQuery_CachedPhoto(t *testing.T) {
	assertCachedQuery(t, entity.CachedMediaKindPhoto)
}

func TestInlineQuery_Miss(t *testing.T) {
	f := newInlineFixtureWithLog(t)

	if err := f.svc.HandleInlineQuery(inlineTestQueryID, inlineTestUser, inlineTestLink); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	results := answeredResults(t, f.bot, inlineTestQueryID)
	assertCount(t, "results", len(results), 1)
	assertPlaceholderResult(t, results[0], inlineTestLink)
	assertOneFind(t, f.mediaCache, core.NormalizeLink(inlineTestLink))
	assertNoMediaCacheMutation(t, f.mediaCache)
}

func TestInlineQuery_LookupError(t *testing.T) {
	f := newInlineFixtureWithLog(t)
	f.mediaCache.findErr = errBoom

	if err := f.svc.HandleInlineQuery(inlineTestQueryID, inlineTestUser, inlineTestLink); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	results := answeredResults(t, f.bot, inlineTestQueryID)
	assertCount(t, "results", len(results), 1)
	assertPlaceholderResult(t, results[0], inlineTestLink)
	assertNoMediaCacheMutation(t, f.mediaCache)
	if f.log.severe() < 1 {
		t.Fatalf("lookup failure was not logged at warn or error: %+v", f.log.snapshot())
	}
}

func TestInlineQuery_EmptyAnswer(t *testing.T) {
	cases := []struct {
		name       string
		disabled   bool
		isAdmin    bool
		isAdminErr error
		userName   string
		link       string
		adminCalls int // -1 means unchecked
		wantLog    bool
	}{
		{name: "nil cache chat id", disabled: true, isAdmin: true, userName: inlineTestUser, link: inlineTestLink, adminCalls: -1},
		{name: "empty user name", isAdmin: true, userName: "", link: inlineTestLink, adminCalls: 0},
		{name: "whitespace user name", isAdmin: true, userName: "  \t", link: inlineTestLink, adminCalls: 0},
		{name: "non-admin", isAdmin: false, userName: inlineTestUser, link: inlineTestLink, adminCalls: -1},
		{name: "admin check error", isAdmin: true, isAdminErr: errBoom, userName: inlineTestUser, link: inlineTestLink, adminCalls: -1, wantLog: true},
		{name: "empty link", isAdmin: true, userName: inlineTestUser, link: "", adminCalls: -1},
		{name: "not a url", isAdmin: true, userName: inlineTestUser, link: "hello", adminCalls: -1},
		{name: "unsupported url", isAdmin: true, userName: inlineTestUser, link: "https://example.com/x", adminCalls: -1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var f *inlineFixture
			if tc.disabled {
				f = newDisabledInlineFixture(t)
			} else {
				f = newInlineFixtureWithLog(t)
			}
			f.bot.isAdmin = tc.isAdmin
			f.bot.isAdminErr = tc.isAdminErr
			// A fresh row exists, so any lookup would produce a cached result.
			f.mediaCache.seed(core.NormalizeLink(inlineTestLink), "seeded-file-id", entity.CachedMediaKindVideo, 0)

			if err := f.svc.HandleInlineQuery(inlineTestQueryID, tc.userName, tc.link); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			results := answeredResults(t, f.bot, inlineTestQueryID)
			assertCount(t, "results", len(results), 0)
			assertNoMediaCacheAccess(t, f.mediaCache)
			if tc.adminCalls >= 0 {
				assertCount(t, "IsAdmin calls", len(f.bot.named("IsAdmin")), tc.adminCalls)
			}
			if tc.wantLog && f.log.severe() < 1 {
				t.Fatalf("admin check failure was not logged at warn or error: %+v", f.log.snapshot())
			}
		})
	}
}

func TestInlineQuery_AnswerError(t *testing.T) {
	f := newInlineFixtureWithLog(t)
	f.bot.answerInlineErr = errBoom

	err := f.svc.HandleInlineQuery(inlineTestQueryID, inlineTestUser, inlineTestLink)

	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want %v", err, errBoom)
	}
}

// --- Chosen ---

func TestInlineChosen_EmptyInlineMessageID(t *testing.T) {
	f := newInlineFixtureWithLog(t)
	f.mediaCache.seed(core.NormalizeLink(inlineTestLink), "seeded-file-id", entity.CachedMediaKindVideo, 0)

	canProcess, err := f.svc.HandleInlineResultChosen(placeholderID(inlineTestLink), "", inlineTestUser, inlineTestLink)

	if err != nil || canProcess {
		t.Fatalf("got (%v, %v), want (false, nil)", canProcess, err)
	}
	assertCount(t, "FindByLink calls", len(f.mediaCache.finds()), 0)
	assertCount(t, "bot calls", f.bot.callCount(), 0)
}

func TestInlineChosen_Rejected(t *testing.T) {
	cases := []struct {
		name       string
		disabled   bool
		isAdmin    bool
		isAdminErr error
		resultID   string
		userName   string
		link       string
		wantLog    bool
	}{
		{name: "cached result id", isAdmin: true, resultID: cachedID(inlineTestLink), userName: inlineTestUser, link: inlineTestLink},
		{name: "non-admin", isAdmin: false, resultID: placeholderID(inlineTestLink), userName: inlineTestUser, link: inlineTestLink},
		{name: "admin check error", isAdmin: true, isAdminErr: errBoom, resultID: placeholderID(inlineTestLink), userName: inlineTestUser, link: inlineTestLink, wantLog: true},
		{name: "whitespace user name", isAdmin: true, resultID: placeholderID(inlineTestLink), userName: "  ", link: inlineTestLink},
		{name: "nil cache chat id", disabled: true, isAdmin: true, resultID: placeholderID(inlineTestLink), userName: inlineTestUser, link: inlineTestLink},
		{name: "empty link", isAdmin: true, resultID: placeholderID(inlineTestLink), userName: inlineTestUser, link: ""},
		{name: "unsupported link", isAdmin: true, resultID: placeholderID(inlineTestLink), userName: inlineTestUser, link: "https://example.com/x"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var f *inlineFixture
			if tc.disabled {
				f = newDisabledInlineFixture(t)
			} else {
				f = newInlineFixtureWithLog(t)
			}
			f.bot.isAdmin = tc.isAdmin
			f.bot.isAdminErr = tc.isAdminErr
			f.mediaCache.seed(core.NormalizeLink(inlineTestLink), "seeded-file-id", entity.CachedMediaKindVideo, 0)

			canProcess, err := f.svc.HandleInlineResultChosen(tc.resultID, inlineTestMsgID, tc.userName, tc.link)

			if err != nil || canProcess {
				t.Fatalf("got (%v, %v), want (false, nil)", canProcess, err)
			}
			assertNoMediaCacheAccess(t, f.mediaCache)
			assertCount(t, "EditInlineMedia calls", len(f.bot.named("EditInlineMedia")), 0)
			assertCount(t, "EditInlineText calls", len(f.bot.named("EditInlineText")), 0)
			if tc.wantLog && f.log.severe() < 1 {
				t.Fatalf("admin check failure was not logged at warn or error: %+v", f.log.snapshot())
			}
		})
	}
}

func TestInlineChosen_Miss(t *testing.T) {
	f := newInlineFixtureWithLog(t)

	canProcess, err := f.svc.HandleInlineResultChosen(placeholderID(inlineTestLink), inlineTestMsgID, inlineTestUser, inlineTestLink)

	if err != nil || !canProcess {
		t.Fatalf("got (%v, %v), want (true, nil)", canProcess, err)
	}
	assertOneFind(t, f.mediaCache, core.NormalizeLink(inlineTestLink))
	assertNoMediaCacheMutation(t, f.mediaCache)
	assertCount(t, "EditInlineMedia calls", len(f.bot.named("EditInlineMedia")), 0)
}

func TestInlineChosen_LookupError(t *testing.T) {
	f := newInlineFixtureWithLog(t)
	f.mediaCache.findErr = errBoom

	canProcess, err := f.svc.HandleInlineResultChosen(placeholderID(inlineTestLink), inlineTestMsgID, inlineTestUser, inlineTestLink)

	if err != nil || !canProcess {
		t.Fatalf("got (%v, %v), want (true, nil)", canProcess, err)
	}
	assertNoMediaCacheMutation(t, f.mediaCache)
	if f.log.severe() < 1 {
		t.Fatalf("lookup failure was not logged at warn or error: %+v", f.log.snapshot())
	}
}

func TestInlineChosen_HitEditSuccess(t *testing.T) {
	f := newInlineFixtureWithLog(t)
	f.mediaCache.seed(core.NormalizeLink(inlineTestLink), "seeded-file-id", entity.CachedMediaKindPhoto, 0)

	canProcess, err := f.svc.HandleInlineResultChosen(placeholderID(inlineTestLink), inlineTestMsgID, inlineTestUser, inlineTestLink)

	if err != nil || canProcess {
		t.Fatalf("got (%v, %v), want (false, nil)", canProcess, err)
	}
	edits := f.bot.named("EditInlineMedia")
	assertCount(t, "EditInlineMedia calls", len(edits), 1)
	if edits[0].text != inlineTestMsgID {
		t.Fatalf("edited message = %q, want %q", edits[0].text, inlineTestMsgID)
	}
	if want := (entity.InlineMedia{FileID: "seeded-file-id", Kind: entity.CachedMediaKindPhoto}); edits[0].media != want {
		t.Fatalf("edit media = %+v, want %+v", edits[0].media, want)
	}
	assertNoMediaCacheMutation(t, f.mediaCache)
	assertCount(t, "EditInlineText calls", len(f.bot.named("EditInlineText")), 0)
}

func TestInlineChosen_HitEditFailure(t *testing.T) {
	f := newInlineFixtureWithLog(t)
	norm := core.NormalizeLink(inlineTestLink)
	f.mediaCache.seed(norm, "seeded-file-id", entity.CachedMediaKindVideo, 0)
	f.bot.editInlineErr = errBoom

	canProcess, err := f.svc.HandleInlineResultChosen(placeholderID(inlineTestLink), inlineTestMsgID, inlineTestUser, inlineTestLink)

	if err != nil || !canProcess {
		t.Fatalf("got (%v, %v), want (true, nil)", canProcess, err)
	}
	assertCount(t, "EditInlineMedia calls", len(f.bot.named("EditInlineMedia")), 1)
	deletes := f.mediaCache.deletes()
	assertCount(t, "DeleteByLink calls", len(deletes), 1)
	if deletes[0] != norm {
		t.Fatalf("deleted link = %q, want %q", deletes[0], norm)
	}
	assertCount(t, "Save calls", len(f.mediaCache.saves()), 0)
	if _, ok := f.mediaCache.row(norm); ok {
		t.Fatal("stale row was not removed")
	}
}

func TestInlineChosen_HitEditFailureDeleteError(t *testing.T) {
	f := newInlineFixtureWithLog(t)
	f.mediaCache.seed(core.NormalizeLink(inlineTestLink), "seeded-file-id", entity.CachedMediaKindVideo, 0)
	f.bot.editInlineErr = errBoom
	f.mediaCache.deleteErr = errBoom

	canProcess, err := f.svc.HandleInlineResultChosen(placeholderID(inlineTestLink), inlineTestMsgID, inlineTestUser, inlineTestLink)

	if err != nil || !canProcess {
		t.Fatalf("got (%v, %v), want (true, nil)", canProcess, err)
	}
	assertCount(t, "DeleteByLink calls", len(f.mediaCache.deletes()), 1)
}

// --- Ready and failure ---

func TestInlineMediaReady_SaveAndEdit(t *testing.T) {
	f := newInlineFixtureWithLog(t)
	editsAtSave := -1
	f.mediaCache.onSave = func() { editsAtSave = len(f.bot.named("EditInlineMedia")) }

	err := f.svc.HandleInlineMediaReady(inlineTestMsgID, inlineTestLink, "new-file-id", entity.CachedMediaKindPhoto)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	saves := f.mediaCache.saves()
	assertCount(t, "Save calls", len(saves), 1)
	want := entity.CachedMedia{Link: core.NormalizeLink(inlineTestLink), FileID: "new-file-id", Kind: entity.CachedMediaKindPhoto}
	if saves[0] != want {
		t.Fatalf("saved = %+v, want %+v", saves[0], want)
	}
	if editsAtSave != 0 {
		t.Fatalf("EditInlineMedia calls before Save = %d, want 0 (save must come first)", editsAtSave)
	}
	edits := f.bot.named("EditInlineMedia")
	assertCount(t, "EditInlineMedia calls", len(edits), 1)
	if edits[0].text != inlineTestMsgID {
		t.Fatalf("edited message = %q, want %q", edits[0].text, inlineTestMsgID)
	}
	if wantMedia := (entity.InlineMedia{FileID: "new-file-id", Kind: entity.CachedMediaKindPhoto}); edits[0].media != wantMedia {
		t.Fatalf("edit media = %+v, want %+v", edits[0].media, wantMedia)
	}
	assertCount(t, "EditInlineText calls", len(f.bot.named("EditInlineText")), 0)
}

func TestInlineMediaReady_EditFailure(t *testing.T) {
	f := newInlineFixtureWithLog(t)
	f.bot.editInlineErr = errBoom

	err := f.svc.HandleInlineMediaReady(inlineTestMsgID, inlineTestLink, "new-file-id", entity.CachedMediaKindVideo)

	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want %v", err, errBoom)
	}
	texts := f.bot.named("EditInlineText")
	assertCount(t, "EditInlineText calls", len(texts), 1)
	if texts[0].text != core.InlineErrEditFailed {
		t.Fatalf("error text = %q, want %q", texts[0].text, core.InlineErrEditFailed)
	}
	if texts[0].inlineMessageID != inlineTestMsgID {
		t.Fatalf("error text message = %q, want %q", texts[0].inlineMessageID, inlineTestMsgID)
	}
}

func TestInlineMediaReady_SaveError(t *testing.T) {
	f := newInlineFixtureWithLog(t)
	f.mediaCache.saveErr = errBoom

	err := f.svc.HandleInlineMediaReady(inlineTestMsgID, inlineTestLink, "new-file-id", entity.CachedMediaKindVideo)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertCount(t, "EditInlineMedia calls", len(f.bot.named("EditInlineMedia")), 1)
	assertCount(t, "stored rows", f.mediaCache.rowCount(), 0)
}

func TestInlineMediaReady_StaleThenNew(t *testing.T) {
	f := newInlineFixtureWithLog(t)
	norm := core.NormalizeLink(inlineTestLink)
	f.mediaCache.seed(norm, "stale-file-id", entity.CachedMediaKindVideo, 0)
	f.bot.editInlineErr = errBoom

	canProcess, err := f.svc.HandleInlineResultChosen(placeholderID(inlineTestLink), inlineTestMsgID, inlineTestUser, inlineTestLink)
	if err != nil || !canProcess {
		t.Fatalf("got (%v, %v), want (true, nil)", canProcess, err)
	}
	assertCount(t, "stored rows after stale delete", f.mediaCache.rowCount(), 0)

	f.bot.editInlineErr = nil
	if err := f.svc.HandleInlineMediaReady(inlineTestMsgID, inlineTestLink, "new-file-id", entity.CachedMediaKindVideo); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertCount(t, "stored rows", f.mediaCache.rowCount(), 1)
	row, ok := f.mediaCache.row(norm)
	if !ok || row.FileID != "new-file-id" {
		t.Fatalf("row = %+v (present %v), want file id new-file-id", row, ok)
	}
}

func TestInlineMediaFailure_Text(t *testing.T) {
	f := newInlineFixture(t)
	msg := "download failed"

	if err := f.svc.HandleInlineMediaFailure(inlineTestMsgID, msg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	texts := f.bot.named("EditInlineText")
	assertCount(t, "EditInlineText calls", len(texts), 1)
	if texts[0].text != "❌ "+msg {
		t.Fatalf("text = %q, want %q", texts[0].text, "❌ "+msg)
	}
	if texts[0].inlineMessageID != inlineTestMsgID {
		t.Fatalf("message = %q, want %q", texts[0].inlineMessageID, inlineTestMsgID)
	}
	assertNoMediaCacheAccess(t, f.mediaCache)
}

func TestInlineMediaFailure_Error(t *testing.T) {
	f := newInlineFixture(t)
	f.bot.editInlineTextErr = errBoom

	err := f.svc.HandleInlineMediaFailure(inlineTestMsgID, "download failed")

	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want %v", err, errBoom)
	}
}

// --- Expiry ---

var inlineExpiryCases = []struct {
	age time.Duration
	hit bool
}{
	{age: 29 * day, hit: true},
	{age: 30 * day, hit: true},
	{age: 31 * day, hit: false},
}

var inlineKinds = []entity.CachedMediaKind{entity.CachedMediaKindVideo, entity.CachedMediaKindPhoto}

func TestInlineExpiry_Query(t *testing.T) {
	for _, kind := range inlineKinds {
		for _, tc := range inlineExpiryCases {
			t.Run(fmt.Sprintf("%s/%dd", kind, int(tc.age/day)), func(t *testing.T) {
				f := newInlineFixtureWithLog(t)
				f.mediaCache.seed(core.NormalizeLink(inlineTestLink), "seeded-file-id", kind, tc.age)

				if err := f.svc.HandleInlineQuery(inlineTestQueryID, inlineTestUser, inlineTestLink); err != nil {
					t.Fatalf("unexpected error: %v", err)
				}

				results := answeredResults(t, f.bot, inlineTestQueryID)
				assertCount(t, "results", len(results), 1)
				if tc.hit {
					assertCachedResult(t, results[0], inlineTestLink, "seeded-file-id", cachedKindFor(kind))
				} else {
					assertPlaceholderResult(t, results[0], inlineTestLink)
				}
			})
		}
	}
}

func TestInlineExpiry_Chosen(t *testing.T) {
	for _, kind := range inlineKinds {
		for _, tc := range inlineExpiryCases {
			t.Run(fmt.Sprintf("%s/%dd", kind, int(tc.age/day)), func(t *testing.T) {
				f := newInlineFixtureWithLog(t)
				f.mediaCache.seed(core.NormalizeLink(inlineTestLink), "seeded-file-id", kind, tc.age)

				canProcess, err := f.svc.HandleInlineResultChosen(placeholderID(inlineTestLink), inlineTestMsgID, inlineTestUser, inlineTestLink)

				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if canProcess == tc.hit {
					t.Fatalf("canProcess = %v, want %v", canProcess, !tc.hit)
				}
				wantEdits := 0
				if tc.hit {
					wantEdits = 1
				}
				assertCount(t, "EditInlineMedia calls", len(f.bot.named("EditInlineMedia")), wantEdits)
			})
		}
	}
}

func TestInlineExpiry_Refresh(t *testing.T) {
	f := newInlineFixtureWithLog(t)
	norm := core.NormalizeLink(inlineTestLink)
	f.mediaCache.seed(norm, "expired-file-id", entity.CachedMediaKindVideo, 31*day)

	if err := f.svc.HandleInlineQuery("query-before", inlineTestUser, inlineTestLink); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res := f.bot.named("AnswerInlineQuery")[0].results; len(res) != 1 || res[0].Kind != entity.InlineResultKindPlaceholder {
		t.Fatalf("expired row must give a placeholder, got %+v", res)
	}

	if err := f.svc.HandleInlineMediaReady(inlineTestMsgID, inlineTestLink, "fresh-file-id", entity.CachedMediaKindVideo); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertCount(t, "Save calls", len(f.mediaCache.saves()), 1)
	assertCount(t, "stored rows", f.mediaCache.rowCount(), 1)
	row, ok := f.mediaCache.row(norm)
	if !ok || row.FileID != "fresh-file-id" {
		t.Fatalf("row = %+v (present %v), want file id fresh-file-id", row, ok)
	}

	if err := f.svc.HandleInlineQuery("query-after", inlineTestUser, inlineTestLink); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	answers := f.bot.named("AnswerInlineQuery")
	assertCount(t, "AnswerInlineQuery calls", len(answers), 2)
	if len(answers[1].results) != 1 {
		t.Fatalf("results after refresh = %+v, want one cached result", answers[1].results)
	}
	assertCachedResult(t, answers[1].results[0], inlineTestLink, "fresh-file-id", entity.InlineResultKindCachedVideo)
}

// --- Logging ---

func TestInlineLogs_NoSensitiveData(t *testing.T) {
	const (
		token  = "ZqXtok9Unique"
		fileID = "FILEID-sentinel-77"
		user   = "sentinel_user_xyz"
		qid    = "QID-sentinel-55"
		msgID  = "MSGID-sentinel-33"
	)
	link := "https://www.instagram.com/reel/" + token + "/?utm_source=ig_web_copy_link"
	norm := core.NormalizeLink(link)
	if norm == link {
		t.Fatalf("test premise broken: normalized link equals the raw link %q", link)
	}

	var entries []logEntry
	collect := func(f *inlineFixture) { entries = append(entries, f.log.snapshot()...) }
	run := func(f *inlineFixture) {
		if err := f.svc.HandleInlineQuery(qid, user, link); err != nil {
			t.Fatalf("query: %v", err)
		}
		if _, err := f.svc.HandleInlineResultChosen(placeholderID(link), msgID, user, link); err != nil {
			t.Fatalf("chosen: %v", err)
		}
	}

	// Non-admin.
	f := newInlineFixtureWithLog(t)
	f.bot.isAdmin = false
	f.mediaCache.seed(norm, fileID, entity.CachedMediaKindVideo, 0)
	run(f)
	assertCount(t, "non-admin Save calls", len(f.mediaCache.saves()), 0)
	assertCount(t, "non-admin EditInlineMedia calls", len(f.bot.named("EditInlineMedia")), 0)
	assertCount(t, "non-admin FindByLink calls", len(f.mediaCache.finds()), 0)
	collect(f)

	// Disabled configuration.
	f = newDisabledInlineFixture(t)
	f.mediaCache.seed(norm, fileID, entity.CachedMediaKindVideo, 0)
	run(f)
	assertCount(t, "disabled Save calls", len(f.mediaCache.saves()), 0)
	assertCount(t, "disabled EditInlineMedia calls", len(f.bot.named("EditInlineMedia")), 0)
	assertCount(t, "disabled FindByLink calls", len(f.mediaCache.finds()), 0)
	collect(f)

	// Admin check error.
	f = newInlineFixtureWithLog(t)
	f.bot.isAdminErr = errBoom
	run(f)
	collect(f)

	// Non-miss lookup error.
	f = newInlineFixtureWithLog(t)
	f.mediaCache.findErr = errBoom
	run(f)
	collect(f)

	// Stale hit whose edit and delete both fail.
	f = newInlineFixtureWithLog(t)
	f.mediaCache.seed(norm, fileID, entity.CachedMediaKindVideo, 0)
	f.bot.editInlineErr = errBoom
	f.mediaCache.deleteErr = errBoom
	run(f)
	collect(f)

	// Ready with a save error.
	f = newInlineFixtureWithLog(t)
	f.mediaCache.saveErr = errBoom
	if err := f.svc.HandleInlineMediaReady(msgID, link, fileID, entity.CachedMediaKindVideo); err != nil {
		t.Fatalf("ready with save error: %v", err)
	}
	collect(f)

	// Ready with an edit error (and a failing error-text edit).
	f = newInlineFixtureWithLog(t)
	f.bot.editInlineErr = errBoom
	f.bot.editInlineTextErr = errBoom
	if err := f.svc.HandleInlineMediaReady(msgID, link, fileID, entity.CachedMediaKindVideo); !errors.Is(err, errBoom) {
		t.Fatalf("ready with edit error: err = %v, want %v", err, errBoom)
	}
	collect(f)

	severe := 0
	for _, e := range entries {
		if e.level == "debug" {
			continue
		}
		if e.level == "warn" || e.level == "error" {
			severe++
		}
		for _, secret := range []string{link, norm, token, fileID, user, qid, msgID} {
			if strings.Contains(e.text, secret) {
				t.Errorf("%s log entry leaks %q: %q", e.level, secret, e.text)
			}
		}
	}
	if severe == 0 {
		t.Fatal("no warn or error entry was captured; the capture or the logging is broken")
	}
}
