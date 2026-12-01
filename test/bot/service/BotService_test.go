package service_test

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"tg-downloader/env"
	"tg-downloader/env/accesslevel"
	"tg-downloader/src/core"
	"tg-downloader/src/core/logger"
	"tg-downloader/src/features/bot/domain/entity"
	"tg-downloader/src/features/bot/domain/service"
	systemEntity "tg-downloader/src/features/system/domain/entity"
)

var errBoom = errors.New("boom")

// --- Fakes ---

type call struct {
	name            string
	chatID          int64
	userID          int64
	messageID       int
	text            string
	inlineMessageID string
	commands        []entity.Command
	results         []entity.InlineResult
	media           entity.InlineMedia
}

// fakeBotRepo records every call under a mutex and returns configured results.
type fakeBotRepo struct {
	mu    sync.Mutex
	calls []call

	isAdmin    bool
	isAdminErr error

	setDirectErr error
	setChatErr   error
	sendErr      error
	sendIDResult int
	sendIDErr    error
	updateErr    error
	deleteErr    error

	answerInlineErr   error
	editInlineErr     error
	editInlineTextErr error

	events <-chan entity.BotEvent

	chatInfo map[int64]*entity.ChatInfo
	chatErr  map[int64]error
	// gates delay GetChatInfo for an id until the channel is closed.
	gates map[int64]chan struct{}
	// done is closed when GetChatInfo for an id has finished.
	done map[int64]chan struct{}
}

func (f *fakeBotRepo) record(c call) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, c)
}

func (f *fakeBotRepo) named(name string) []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []call
	for _, c := range f.calls {
		if c.name == name {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeBotRepo) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeBotRepo) ReceiveEvents() entity.BotEvents {
	f.record(call{name: "ReceiveEvents"})
	return f.events
}

func (f *fakeBotRepo) IsAdmin(userName string) (bool, error) {
	f.record(call{name: "IsAdmin", text: userName})
	return f.isAdmin, f.isAdminErr
}

func (f *fakeBotRepo) SetCommandsForDirectMessages(userID int64, commands []entity.Command) error {
	f.record(call{name: "SetCommandsForDirectMessages", userID: userID, commands: commands})
	return f.setDirectErr
}

func (f *fakeBotRepo) SetCommandsForChatMember(chatID int64, userID int64, commands []entity.Command) error {
	f.record(call{name: "SetCommandsForChatMember", chatID: chatID, userID: userID, commands: commands})
	return f.setChatErr
}

func (f *fakeBotRepo) SendDirectMessage(userID int64, message string) error {
	f.record(call{name: "SendDirectMessage", userID: userID, text: message})
	return f.sendErr
}

func (f *fakeBotRepo) SendGroupMessage(chatID int64, message string) error {
	f.record(call{name: "SendGroupMessage", chatID: chatID, text: message})
	return f.sendErr
}

func (f *fakeBotRepo) SendGroupMessageWithID(chatID int64, message string) (int, error) {
	f.record(call{name: "SendGroupMessageWithID", chatID: chatID, text: message})
	return f.sendIDResult, f.sendIDErr
}

func (f *fakeBotRepo) UpdateDirectMessage(userID int64, messageID int, newText string) error {
	f.record(call{name: "UpdateDirectMessage", userID: userID, messageID: messageID, text: newText})
	return f.updateErr
}

func (f *fakeBotRepo) UpdateGroupMessage(chatID int64, messageID int, newText string) error {
	f.record(call{name: "UpdateGroupMessage", chatID: chatID, messageID: messageID, text: newText})
	return f.updateErr
}

func (f *fakeBotRepo) DeleteGroupMessage(chatID int64, messageID int) error {
	f.record(call{name: "DeleteGroupMessage", chatID: chatID, messageID: messageID})
	return f.deleteErr
}

func (f *fakeBotRepo) AnswerInlineQuery(queryID string, results []entity.InlineResult) error {
	f.record(call{name: "AnswerInlineQuery", text: queryID, results: results})
	return f.answerInlineErr
}

func (f *fakeBotRepo) EditInlineMedia(inlineMessageID string, media entity.InlineMedia) error {
	f.record(call{name: "EditInlineMedia", text: inlineMessageID, media: media})
	return f.editInlineErr
}

func (f *fakeBotRepo) EditInlineText(inlineMessageID string, text string) error {
	f.record(call{name: "EditInlineText", inlineMessageID: inlineMessageID, text: text})
	return f.editInlineTextErr
}

func (f *fakeBotRepo) GetChatInfo(chatID int64) (*entity.ChatInfo, error) {
	f.record(call{name: "GetChatInfo", chatID: chatID})

	f.mu.Lock()
	gate := f.gates[chatID]
	done := f.done[chatID]
	info := f.chatInfo[chatID]
	err := f.chatErr[chatID]
	f.mu.Unlock()

	if gate != nil {
		<-gate
	}
	if done != nil {
		defer close(done)
	}
	return info, err
}

// fakeCacheRepo is an in-memory group store with call counters.
type fakeCacheRepo struct {
	mu     sync.Mutex
	groups map[string]*entity.Group

	writeCalls  int
	deleteCalls int
	getAllCalls int

	writeErr  error
	deleteErr error
	getAllErr error
	list      []*entity.Group
}

func newFakeCache() *fakeCacheRepo {
	return &fakeCacheRepo{groups: map[string]*entity.Group{}}
}

func (f *fakeCacheRepo) GetGroup(id string) (*entity.Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	g, ok := f.groups[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return g, nil
}

func (f *fakeCacheRepo) WriteGroup(group *entity.Group) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writeCalls++
	if f.writeErr != nil {
		return f.writeErr
	}
	f.groups[group.GroupID] = group
	return nil
}

func (f *fakeCacheRepo) GetAllGroupsByUserName(username string) ([]*entity.Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getAllCalls++
	return f.list, f.getAllErr
}

func (f *fakeCacheRepo) DeleteGroup(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteCalls++
	if f.deleteErr != nil {
		return f.deleteErr
	}
	delete(f.groups, id)
	return nil
}

func (f *fakeCacheRepo) counts() (writes, deletes, reads int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.writeCalls, f.deleteCalls, f.getAllCalls
}

type fakeSystemRepo struct {
	info *systemEntity.SystemInfo
	err  error
}

func (f *fakeSystemRepo) GetSystemInfo() (*systemEntity.SystemInfo, error) {
	return f.info, f.err
}

type fakePOTokenRepo struct {
	url       string
	reachable bool
}

func (f *fakePOTokenRepo) IsReachable() bool   { return f.reachable }
func (f *fakePOTokenRepo) ProviderURL() string { return f.url }

// --- Helpers ---

type fixture struct {
	svc        *service.BotService
	bot        *fakeBotRepo
	cache      *fakeCacheRepo
	mediaCache *fakeMediaCacheRepo
	sys        *fakeSystemRepo
	pot        *fakePOTokenRepo
}

const instagramPattern = `^https://(?:www\.)?instagram\.com/(?:reel|p)/[A-Za-z0-9_-]+/?(?:\?.*)?$`

// testConfig mirrors config/Example.pkl: command strings repeat across access
// levels while the descriptions differ.
func testConfig(links ...env.SupportedLinkPattern) env.TGDownloader {
	cfg := env.TGDownloader{}
	cfg.CommandConfiguration.Commands = map[string]env.Command{
		core.ActivateCommandKey:   {Command: "/a", Description: "Activate this group for downloading", AccessLevel: accesslevel.User},
		core.DeactivateCommandKey: {Command: "/d", Description: "Deactivate this group", AccessLevel: accesslevel.User},
		core.GetBotCommandsKey:    {Command: "/i", Description: "Get available bot commands", AccessLevel: accesslevel.User},
		core.LoadResourceKey:      {Command: "/l", Description: "Load resource for downloading", AccessLevel: accesslevel.User},
		core.StartBotKey:          {Command: "/start", Description: "Start the bot", AccessLevel: accesslevel.User},
		core.GetServerLoadKey:     {Command: "/l", Description: "Get server load information", AccessLevel: accesslevel.Admin},
		core.GetAllGroupsKey:      {Command: "/a", Description: "Get all groups", AccessLevel: accesslevel.Admin},
		core.DeleteGroupKey:       {Command: "/d", Description: "Delete a group", AccessLevel: accesslevel.Admin},
	}
	cfg.CommandConfiguration.SupportedLinks = links
	return cfg
}

func instagramLink() env.SupportedLinkPattern {
	return env.SupportedLinkPattern{Name: "Instagram", Pattern: instagramPattern, Example: "EXAMPLE"}
}

func newFixture(t *testing.T, cfg env.TGDownloader) *fixture {
	t.Helper()
	f := &fixture{
		bot:        &fakeBotRepo{},
		cache:      newFakeCache(),
		mediaCache: newFakeMediaCacheRepo(inlineNow),
		sys:        &fakeSystemRepo{},
		pot:        &fakePOTokenRepo{},
	}
	f.svc = service.NewBotService(f.bot, f.cache, f.mediaCache, f.sys, f.pot, cfg, logger.NewLogger(nil))
	return f
}

func newDefault(t *testing.T) *fixture {
	t.Helper()
	return newFixture(t, testConfig(instagramLink()))
}

func sp(s string) *string     { return &s }
func u64p(v uint64) *uint64   { return &v }
func f64p(v float64) *float64 { return &v }
func i32p(v int32) *int32     { return &v }

func commandKeys(cmds []entity.Command) []string {
	out := make([]string, 0, len(cmds))
	for _, c := range cmds {
		out = append(out, c.Command+"|"+c.Description)
	}
	sort.Strings(out)
	return out
}

func sortedStrings(in ...string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func assertEqualStrings(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

// assertOneMessage asserts exactly one call of the given kind carrying text to the given id.
func assertOneMessage(t *testing.T, bot *fakeBotRepo, name string, id int64, text string) {
	t.Helper()
	msgs := bot.named(name)
	if len(msgs) != 1 {
		t.Fatalf("%s calls = %d, want 1 (all calls: %+v)", name, len(msgs), bot.calls)
	}
	m := msgs[0]
	gotID := m.chatID
	if name == "SendDirectMessage" {
		gotID = m.userID
	}
	if gotID != id {
		t.Fatalf("%s id = %d, want %d", name, gotID, id)
	}
	if m.text != text {
		t.Fatalf("%s text = %q, want %q", name, m.text, text)
	}
}

func assertNoCacheMutation(t *testing.T, cache *fakeCacheRepo) {
	t.Helper()
	writes, deletes, _ := cache.counts()
	if writes != 0 || deletes != 0 {
		t.Fatalf("cache mutated: writes=%d deletes=%d", writes, deletes)
	}
}

// --- UpdateCommands ---

func TestUpdateCommandsForUser_AdminLookupErrorIsReturned(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdminErr = errBoom

	err := f.svc.UpdateCommandsForUser(7, "alice")

	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want %v", err, errBoom)
	}
	if got := len(f.bot.named("SetCommandsForDirectMessages")); got != 0 {
		t.Fatalf("commands were set despite the lookup error: %d", got)
	}
}

func TestUpdateCommandsForUser_NonAdminDoesNotGetAdminCommands(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = false

	if err := f.svc.UpdateCommandsForUser(7, "bob"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	set := f.bot.named("SetCommandsForDirectMessages")
	if len(set) != 1 || set[0].userID != 7 {
		t.Fatalf("unexpected set calls: %+v", set)
	}
	got := commandKeys(set[0].commands)
	assertEqualStrings(t, got, sortedStrings("/i|Get available bot commands"))
	for _, adminDesc := range []string{"Get server load information", "Get all groups", "Delete a group"} {
		for _, k := range got {
			if strings.Contains(k, adminDesc) {
				t.Fatalf("non-admin received admin command %q", k)
			}
		}
	}
}

func TestUpdateCommandsForUser_AdminGetsDirectSet(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true

	if err := f.svc.UpdateCommandsForUser(7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	set := f.bot.named("SetCommandsForDirectMessages")
	if len(set) != 1 || set[0].userID != 7 {
		t.Fatalf("unexpected set calls: %+v", set)
	}
	assertEqualStrings(t, commandKeys(set[0].commands), sortedStrings(
		"/i|Get available bot commands",
		"/l|Get server load information",
		"/a|Get all groups",
		"/d|Delete a group",
	))
	if got := len(f.bot.named("SetCommandsForChatMember")); got != 0 {
		t.Fatalf("direct update must not set chat member commands: %d", got)
	}
}

func TestUpdateCommandsForUser_SetErrorIsReturned(t *testing.T) {
	f := newDefault(t)
	f.bot.setDirectErr = errBoom

	if err := f.svc.UpdateCommandsForUser(7, "alice"); !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want %v", err, errBoom)
	}
}

func TestUpdateCommandsForGroupUser_AdminLookupErrorIsReturned(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdminErr = errBoom

	err := f.svc.UpdateCommandsForGroupUser(-100, 7, "alice")

	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want %v", err, errBoom)
	}
	if got := len(f.bot.named("SetCommandsForChatMember")); got != 0 {
		t.Fatalf("commands were set despite the lookup error: %d", got)
	}
}

func TestUpdateCommandsForGroupUser_FiltersByRole(t *testing.T) {
	wantGroup := sortedStrings(
		"/a|Activate this group for downloading",
		"/d|Deactivate this group",
		"/i|Get available bot commands",
		"/l|Load resource for downloading",
	)
	for _, isAdmin := range []bool{false, true} {
		t.Run(fmt.Sprintf("admin=%v", isAdmin), func(t *testing.T) {
			f := newDefault(t)
			f.bot.isAdmin = isAdmin

			if err := f.svc.UpdateCommandsForGroupUser(-100, 7, "u"); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			set := f.bot.named("SetCommandsForChatMember")
			if len(set) != 1 || set[0].chatID != -100 || set[0].userID != 7 {
				t.Fatalf("unexpected set calls: %+v", set)
			}
			assertEqualStrings(t, commandKeys(set[0].commands), wantGroup)
			if got := len(f.bot.named("SetCommandsForDirectMessages")); got != 0 {
				t.Fatalf("group update must not set direct commands: %d", got)
			}
		})
	}
}

func TestGetBotEvents_ReturnsRepositoryChannel(t *testing.T) {
	f := newDefault(t)
	ch := make(chan entity.BotEvent)
	f.bot.events = ch

	got := f.svc.GetBotEvents()

	if got == nil {
		t.Fatal("events channel is nil")
	}
	if len(f.bot.named("ReceiveEvents")) != 1 {
		t.Fatal("ReceiveEvents was not called once")
	}
}

// --- ActivateGroup ---

func TestActivateGroup_AdminLookupError(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdminErr = errBoom

	if err := f.svc.ActivateGroup(-100, 7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendGroupMessage", -100, "❌ Error checking admin status")
	assertNoCacheMutation(t, f.cache)
}

func TestActivateGroup_NonAdminIsRejected(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = false

	if err := f.svc.ActivateGroup(-100, 7, "bob"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendGroupMessage", -100, "❌ Only admins can activate groups")
	assertNoCacheMutation(t, f.cache)
	if _, err := f.cache.GetGroup("-100"); err == nil {
		t.Fatal("group was stored for a non-admin")
	}
}

func TestActivateGroup_AlreadyActivated(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true
	f.cache.groups["-100"] = &entity.Group{GroupID: "-100", AdminUserName: "alice"}

	if err := f.svc.ActivateGroup(-100, 7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendGroupMessage", -100, "⚠️ Group already activated")
	assertNoCacheMutation(t, f.cache)
}

func TestActivateGroup_WriteError(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true
	f.cache.writeErr = errBoom

	if err := f.svc.ActivateGroup(-100, 7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendGroupMessage", -100, "❌ Error activating group")
}

func TestActivateGroup_Success(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true

	if err := f.svc.ActivateGroup(-100, 7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendGroupMessage", -100, "✅ Group activated for downloading")
	g, err := f.cache.GetGroup("-100")
	if err != nil {
		t.Fatalf("group not stored: %v", err)
	}
	if g.GroupID != "-100" || g.AdminUserName != "alice" {
		t.Fatalf("stored group = %+v", g)
	}
}

func TestActivateGroup_SendErrorIsReturned(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true
	f.bot.sendErr = errBoom

	if err := f.svc.ActivateGroup(-100, 7, "alice"); !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want %v", err, errBoom)
	}
}

// --- DeactivateGroup ---

func TestDeactivateGroup_AdminLookupError(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdminErr = errBoom
	f.cache.groups["-100"] = &entity.Group{GroupID: "-100"}

	if err := f.svc.DeactivateGroup(-100, 7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendGroupMessage", -100, "❌ Error checking admin status")
	assertNoCacheMutation(t, f.cache)
}

func TestDeactivateGroup_NonAdminIsRejected(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = false
	f.cache.groups["-100"] = &entity.Group{GroupID: "-100", AdminUserName: "alice"}

	if err := f.svc.DeactivateGroup(-100, 7, "bob"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendGroupMessage", -100, "❌ Only admins can deactivate groups")
	assertNoCacheMutation(t, f.cache)
	if _, err := f.cache.GetGroup("-100"); err != nil {
		t.Fatal("group was removed by a non-admin")
	}
}

func TestDeactivateGroup_NotActivated(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true

	if err := f.svc.DeactivateGroup(-100, 7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendGroupMessage", -100, "⚠️ Group is not activated")
	assertNoCacheMutation(t, f.cache)
}

func TestDeactivateGroup_DeleteError(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true
	f.cache.groups["-100"] = &entity.Group{GroupID: "-100"}
	f.cache.deleteErr = errBoom

	if err := f.svc.DeactivateGroup(-100, 7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendGroupMessage", -100, "❌ Error deactivating group")
}

func TestDeactivateGroup_Success(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true
	f.cache.groups["-100"] = &entity.Group{GroupID: "-100"}

	if err := f.svc.DeactivateGroup(-100, 7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendGroupMessage", -100, "✅ Group deactivated")
	if _, err := f.cache.GetGroup("-100"); err == nil {
		t.Fatal("group still stored after deactivation")
	}
}

// --- DeleteGroup ---

func TestDeleteGroup_AdminLookupError(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdminErr = errBoom

	if err := f.svc.DeleteGroup(-100, 7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendDirectMessage", 7, "❌ Error checking admin status")
	assertNoCacheMutation(t, f.cache)
}

func TestDeleteGroup_NonAdminIsRejected(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = false
	f.cache.groups["-100"] = &entity.Group{GroupID: "-100", AdminUserName: "alice"}

	if err := f.svc.DeleteGroup(-100, 7, "bob"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendDirectMessage", 7, "❌ Only admins can delete groups")
	assertNoCacheMutation(t, f.cache)
	if _, err := f.cache.GetGroup("-100"); err != nil {
		t.Fatal("group was removed by a non-admin")
	}
}

func TestDeleteGroup_NotFound(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true

	if err := f.svc.DeleteGroup(-100, 7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendDirectMessage", 7, "⚠️ Group -100 is not found")
	assertNoCacheMutation(t, f.cache)
}

func TestDeleteGroup_DeleteError(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true
	f.cache.groups["-100"] = &entity.Group{GroupID: "-100"}
	f.cache.deleteErr = errBoom

	if err := f.svc.DeleteGroup(-100, 7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendDirectMessage", 7, "❌ Error deleting group -100")
}

func TestDeleteGroup_Success(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true
	f.cache.groups["-100"] = &entity.Group{GroupID: "-100"}

	if err := f.svc.DeleteGroup(-100, 7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendDirectMessage", 7, "✅ Group -100 deleted successfully")
	if _, err := f.cache.GetGroup("-100"); err == nil {
		t.Fatal("group still stored after deletion")
	}
	if got := len(f.bot.named("SendGroupMessage")); got != 0 {
		t.Fatalf("DeleteGroup must reply directly, got %d group messages", got)
	}
}

// --- GetAllGroups ---

func TestGetAllGroups_AdminLookupError(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdminErr = errBoom

	if err := f.svc.GetAllGroups(7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendDirectMessage", 7, "❌ Error checking admin status")
	if _, _, reads := f.cache.counts(); reads != 0 {
		t.Fatalf("cache read %d times", reads)
	}
}

func TestGetAllGroups_NonAdminIsRejected(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = false
	f.cache.list = []*entity.Group{{GroupID: "1", AdminUserName: "alice"}}

	if err := f.svc.GetAllGroups(7, "bob"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendDirectMessage", 7, "❌ Only admins can view all groups")
	if _, _, reads := f.cache.counts(); reads != 0 {
		t.Fatalf("GetAllGroupsByUserName called %d times for a non-admin", reads)
	}
	if got := len(f.bot.named("GetChatInfo")); got != 0 {
		t.Fatalf("chat info fetched for a non-admin: %d", got)
	}
}

func TestGetAllGroups_CacheError(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true
	f.cache.getAllErr = errBoom

	if err := f.svc.GetAllGroups(7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendDirectMessage", 7, "❌ Error retrieving groups")
}

func TestGetAllGroups_EmptyList(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true

	if err := f.svc.GetAllGroups(7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendDirectMessage", 7, "📝 No groups found")
}

func TestGetAllGroups_MixedResults(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true
	f.cache.list = []*entity.Group{
		{GroupID: "101", AdminUserName: "alice"},
		{GroupID: "abc", AdminUserName: "alice"},
		{GroupID: "103", AdminUserName: "bob"},
		{GroupID: "104", AdminUserName: "carol"},
	}
	f.bot.chatInfo = map[int64]*entity.ChatInfo{
		101: {ID: 101, Title: "My Chat", Type: "supergroup"},
	}
	f.bot.chatErr = map[int64]error{103: errBoom}

	if err := f.svc.GetAllGroups(7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := "📋 ACTIVE GROUPS (4):\n\n" +
		"1. MY CHAT\n   ID: 101\n   Type: supergroup\n   Admin: alice\n\n" +
		"2. Group ID: abc (Admin: alice) - ⚠️ Info unavailable\n" +
		"3. Group ID: 103 (Admin: bob) - ⚠️ Info unavailable\n" +
		"4. Group ID: 104 (Admin: carol) - ⚠️ Info unavailable\n"
	assertOneMessage(t, f.bot, "SendDirectMessage", 7, want)
	if _, _, reads := f.cache.counts(); reads != 1 {
		t.Fatalf("cache reads = %d, want 1", reads)
	}
	// The non-numeric id never reaches the chat info lookup.
	if got := len(f.bot.named("GetChatInfo")); got != 3 {
		t.Fatalf("GetChatInfo calls = %d, want 3", got)
	}
}

func TestGetAllGroups_PreservesGroupOrder(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true
	f.cache.list = []*entity.Group{
		{GroupID: "1", AdminUserName: "alice"},
		{GroupID: "2", AdminUserName: "alice"},
		{GroupID: "3", AdminUserName: "alice"},
	}
	f.bot.chatInfo = map[int64]*entity.ChatInfo{
		1: {ID: 1, Title: "first", Type: "group"},
		2: {ID: 2, Title: "second", Type: "group"},
		3: {ID: 3, Title: "third", Type: "group"},
	}
	// The first lookup is held back until the later two have finished, so the
	// results arrive out of order.
	gate := make(chan struct{})
	f.bot.gates = map[int64]chan struct{}{1: gate}
	f.bot.done = map[int64]chan struct{}{
		2: make(chan struct{}),
		3: make(chan struct{}),
	}
	go func() {
		<-f.bot.done[2]
		<-f.bot.done[3]
		close(gate)
	}()

	if err := f.svc.GetAllGroups(7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := "📋 ACTIVE GROUPS (3):\n\n" +
		"1. FIRST\n   ID: 1\n   Type: group\n   Admin: alice\n\n" +
		"2. SECOND\n   ID: 2\n   Type: group\n   Admin: alice\n\n" +
		"3. THIRD\n   ID: 3\n   Type: group\n   Admin: alice\n\n"
	assertOneMessage(t, f.bot, "SendDirectMessage", 7, want)
}

// --- GetServerLoad ---

var fixedTime = time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)

func TestGetServerLoad_AdminLookupError(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdminErr = errBoom

	if err := f.svc.GetServerLoad(7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendDirectMessage", 7, "❌ Error checking admin status")
}

func TestGetServerLoad_NonAdminIsRejected(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = false
	f.sys.info = &systemEntity.SystemInfo{Timestamp: fixedTime}

	if err := f.svc.GetServerLoad(7, "bob"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendDirectMessage", 7, "❌ Only admins can view server load")
}

func TestGetServerLoad_SystemRepoError(t *testing.T) {
	f := newDefault(t)
	f.bot.isAdmin = true
	f.sys.err = errBoom

	if err := f.svc.GetServerLoad(7, "alice"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendDirectMessage", 7, "❌ Error retrieving system information")
}

func TestGetServerLoad_FormatsSystemInfo(t *testing.T) {
	cases := []struct {
		name     string
		info     *systemEntity.SystemInfo
		contains []string
		absent   []string
	}{
		{
			name:     "empty info has only header, token section and timestamp",
			info:     &systemEntity.SystemInfo{Timestamp: fixedTime},
			contains: []string{"🖥️ SERVER LOAD INFORMATION\n\n", "🔑 PO TOKEN SERVER:\n", "🕐 Collected at: 2024-05-06 07:08:09"},
			absent:   []string{"HOST INFORMATION", "CPU INFORMATION", "MEMORY INFORMATION", "COLLECTION WARNINGS"},
		},
		{
			name: "host with every field",
			info: &systemEntity.SystemInfo{Timestamp: fixedTime, Host: &systemEntity.HostInfo{
				Hostname:        sp("srv"),
				OS:              sp("linux"),
				PlatformVersion: sp("22.04"),
				Platform:        sp("ubuntu"),
				KernelArch:      sp("arm64"),
				UptimeFormatted: sp("3d 4h"),
			}},
			contains: []string{"HOST INFORMATION:\n", "Hostname: srv\n", "OS: linux 22.04\n", "Platform: ubuntu (arm64)\n", "Uptime: 3d 4h\n"},
		},
		{
			name: "host with OS and platform only",
			info: &systemEntity.SystemInfo{Timestamp: fixedTime, Host: &systemEntity.HostInfo{
				OS:       sp("linux"),
				Platform: sp("ubuntu"),
			}},
			contains: []string{"OS: linux\n", "Platform: ubuntu\n"},
			absent:   []string{"Hostname:", "Uptime:", "(arm64)"},
		},
		{
			name: "host with version and arch but no OS or platform",
			info: &systemEntity.SystemInfo{Timestamp: fixedTime, Host: &systemEntity.HostInfo{
				PlatformVersion: sp("22.04"),
				KernelArch:      sp("arm64"),
			}},
			contains: []string{"HOST INFORMATION:\n"},
			absent:   []string{"OS:", "Platform:", "22.04", "arm64"},
		},
		{
			name: "cpu with every field",
			info: &systemEntity.SystemInfo{Timestamp: fixedTime, CPU: &systemEntity.CPUInfo{
				ModelName:     sp("Fast CPU"),
				PhysicalCores: i32p(4),
				LogicalCores:  i32p(8),
				UsagePercent:  f64p(12.34),
				Speed:         f64p(2400.4),
			}},
			contains: []string{"CPU INFORMATION:\n", "Model: Fast CPU\n", "Cores: 4 physical, 8 logical\n", "Usage: 12.3%\n", "Speed: 2400 MHz\n"},
		},
		{
			name: "cpu with physical cores only",
			info: &systemEntity.SystemInfo{Timestamp: fixedTime, CPU: &systemEntity.CPUInfo{
				PhysicalCores: i32p(4),
			}},
			contains: []string{"Physical Cores: 4\n"},
			absent:   []string{"Logical Cores", "Cores: 4 physical"},
		},
		{
			name: "cpu with logical cores only",
			info: &systemEntity.SystemInfo{Timestamp: fixedTime, CPU: &systemEntity.CPUInfo{
				LogicalCores: i32p(8),
			}},
			contains: []string{"Logical Cores: 8\n"},
			absent:   []string{"Physical Cores"},
		},
		{
			name: "cpu with zero speed and no other fields",
			info: &systemEntity.SystemInfo{Timestamp: fixedTime, CPU: &systemEntity.CPUInfo{
				Speed: f64p(0),
			}},
			contains: []string{"CPU INFORMATION:\n"},
			absent:   []string{"Speed:", "Model:", "Usage:", "Cores"},
		},
		{
			name: "memory with every field",
			info: &systemEntity.SystemInfo{Timestamp: fixedTime, Memory: &systemEntity.MemoryInfo{
				TotalFormatted:     sp("16 GB"),
				UsedFormatted:      sp("8 GB"),
				UsedPercent:        f64p(50),
				AvailableFormatted: sp("8 GB free"),
				SwapTotal:          u64p(1024),
				SwapUsedFormatted:  sp("1 GB"),
				SwapTotalFormatted: sp("2 GB"),
				SwapPercent:        f64p(50),
			}},
			contains: []string{"MEMORY INFORMATION:\n", "Total: 16 GB\n", "Used: 8 GB (50.0%)\n", "Available: 8 GB free\n", "Swap: 1 GB / 2 GB (50.0%)\n"},
		},
		{
			name: "memory used without percent and no swap",
			info: &systemEntity.SystemInfo{Timestamp: fixedTime, Memory: &systemEntity.MemoryInfo{
				UsedFormatted: sp("8 GB"),
			}},
			contains: []string{"Used: 8 GB\n"},
			absent:   []string{"%)", "Total:", "Available:", "Swap:"},
		},
		{
			name: "memory with zero swap total",
			info: &systemEntity.SystemInfo{Timestamp: fixedTime, Memory: &systemEntity.MemoryInfo{
				SwapTotal:          u64p(0),
				SwapUsedFormatted:  sp("0 B"),
				SwapTotalFormatted: sp("0 B"),
				SwapPercent:        f64p(0),
			}},
			contains: []string{"MEMORY INFORMATION:\n"},
			absent:   []string{"Swap:"},
		},
		{
			name: "memory with swap total but missing percent",
			info: &systemEntity.SystemInfo{Timestamp: fixedTime, Memory: &systemEntity.MemoryInfo{
				SwapTotal:          u64p(1024),
				SwapUsedFormatted:  sp("1 GB"),
				SwapTotalFormatted: sp("2 GB"),
			}},
			contains: []string{"MEMORY INFORMATION:\n"},
			absent:   []string{"Swap:"},
		},
		{
			name:     "collection errors are listed",
			info:     &systemEntity.SystemInfo{Timestamp: fixedTime, Errors: []string{"cpu failed", "disk failed"}},
			contains: []string{"⚠️ COLLECTION WARNINGS:\ncpu failed\ndisk failed\n\n"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newDefault(t)
			f.bot.isAdmin = true
			f.sys.info = tc.info

			if err := f.svc.GetServerLoad(7, "alice"); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			msgs := f.bot.named("SendDirectMessage")
			if len(msgs) != 1 || msgs[0].userID != 7 {
				t.Fatalf("unexpected messages: %+v", msgs)
			}
			text := msgs[0].text
			for _, want := range tc.contains {
				if !strings.Contains(text, want) {
					t.Errorf("missing %q in:\n%s", want, text)
				}
			}
			for _, bad := range tc.absent {
				if strings.Contains(text, bad) {
					t.Errorf("unexpected %q in:\n%s", bad, text)
				}
			}
		})
	}
}

func TestGetServerLoad_POTokenStates(t *testing.T) {
	cases := []struct {
		name      string
		url       string
		reachable bool
		want      string
		absent    string
	}{
		{"disabled", "", true, "Status: disabled (no URL configured)\n", "Status: online"},
		{"online", "http://pot:4416", true, "Status: online (http://pot:4416)\n", "Status: unreachable"},
		{"unreachable", "http://pot:4416", false, "Status: unreachable (http://pot:4416)\n", "Status: online"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newDefault(t)
			f.bot.isAdmin = true
			f.sys.info = &systemEntity.SystemInfo{Timestamp: fixedTime}
			f.pot.url = tc.url
			f.pot.reachable = tc.reachable

			if err := f.svc.GetServerLoad(7, "alice"); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			msgs := f.bot.named("SendDirectMessage")
			if len(msgs) != 1 {
				t.Fatalf("unexpected messages: %+v", msgs)
			}
			if !strings.Contains(msgs[0].text, "🔑 PO TOKEN SERVER:\n"+tc.want) {
				t.Errorf("missing %q in:\n%s", tc.want, msgs[0].text)
			}
			if strings.Contains(msgs[0].text, tc.absent) {
				t.Errorf("unexpected %q in:\n%s", tc.absent, msgs[0].text)
			}
		})
	}
}

// --- Command lists ---

func TestGetDirectCommands(t *testing.T) {
	t.Run("lookup error", func(t *testing.T) {
		f := newDefault(t)
		f.bot.isAdminErr = errBoom

		if err := f.svc.GetDirectCommands(7, "alice"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		assertOneMessage(t, f.bot, "SendDirectMessage", 7, "❌ Error checking admin status")
	})

	t.Run("user", func(t *testing.T) {
		f := newDefault(t)

		if err := f.svc.GetDirectCommands(7, "bob"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		msgs := f.bot.named("SendDirectMessage")
		if len(msgs) != 1 || msgs[0].userID != 7 {
			t.Fatalf("unexpected messages: %+v", msgs)
		}
		text := msgs[0].text
		for _, want := range []string{"AVAILABLE DIRECT MESSAGE COMMANDS:", "/i - Get available bot commands\n", "👤 You have user privileges\n", "ℹ️ Use any command to see it in action!"} {
			if !strings.Contains(text, want) {
				t.Errorf("missing %q in:\n%s", want, text)
			}
		}
		for _, bad := range []string{"Get all groups", "Get server load information", "Delete a group", "administrator privileges"} {
			if strings.Contains(text, bad) {
				t.Errorf("unexpected %q in:\n%s", bad, text)
			}
		}
	})

	t.Run("admin", func(t *testing.T) {
		f := newDefault(t)
		f.bot.isAdmin = true

		if err := f.svc.GetDirectCommands(7, "alice"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		msgs := f.bot.named("SendDirectMessage")
		if len(msgs) != 1 {
			t.Fatalf("unexpected messages: %+v", msgs)
		}
		text := msgs[0].text
		for _, want := range []string{"/i - Get available bot commands\n", "/l - Get server load information\n", "/a - Get all groups\n", "/d - Delete a group\n", "👑 You have administrator privileges\n"} {
			if !strings.Contains(text, want) {
				t.Errorf("missing %q in:\n%s", want, text)
			}
		}
		if strings.Contains(text, "user privileges") {
			t.Errorf("unexpected user footer in:\n%s", text)
		}
	})

	t.Run("no commands configured", func(t *testing.T) {
		f := newFixture(t, env.TGDownloader{})

		if err := f.svc.GetDirectCommands(7, "bob"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		want := "🤖 AVAILABLE DIRECT MESSAGE COMMANDS:\n\nNo commands available for your access level.\n"
		assertOneMessage(t, f.bot, "SendDirectMessage", 7, want)
	})
}

func TestGetGroupCommands(t *testing.T) {
	t.Run("lookup error", func(t *testing.T) {
		f := newDefault(t)
		f.bot.isAdminErr = errBoom

		if err := f.svc.GetGroupCommands(-100, 7, "alice"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		assertOneMessage(t, f.bot, "SendGroupMessage", -100, "❌ Error checking admin status")
	})

	for _, isAdmin := range []bool{false, true} {
		t.Run(fmt.Sprintf("admin=%v", isAdmin), func(t *testing.T) {
			f := newDefault(t)
			f.bot.isAdmin = isAdmin

			if err := f.svc.GetGroupCommands(-100, 7, "u"); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			msgs := f.bot.named("SendGroupMessage")
			if len(msgs) != 1 || msgs[0].chatID != -100 {
				t.Fatalf("unexpected messages: %+v", msgs)
			}
			text := msgs[0].text
			wants := []string{
				"AVAILABLE GROUP COMMANDS:",
				"/a - Activate this group for downloading\n",
				"/d - Deactivate this group\n",
				"/i - Get available bot commands\n",
				"/l - Load resource for downloading\n",
			}
			if isAdmin {
				wants = append(wants, "👑 You have administrator privileges\n")
			} else {
				wants = append(wants, "👤 You have user privileges\n")
			}
			for _, want := range wants {
				if !strings.Contains(text, want) {
					t.Errorf("missing %q in:\n%s", want, text)
				}
			}
			for _, bad := range []string{"Get all groups", "Get server load information", "Delete a group", "Start the bot"} {
				if strings.Contains(text, bad) {
					t.Errorf("unexpected %q in:\n%s", bad, text)
				}
			}
		})
	}
}

// --- LoadResource ---

func TestLoadResource_GroupNotActivated(t *testing.T) {
	f := newDefault(t)

	id, ok, err := f.svc.LoadResource(-100, "https://www.instagram.com/reel/ABC123/")

	if err != nil || ok || id != 0 {
		t.Fatalf("got (%d, %v, %v), want (0, false, nil)", id, ok, err)
	}
	assertOneMessage(t, f.bot, "SendGroupMessage", -100, "❌ Group is not activated. Use /a to activate the group first.")
	if got := len(f.bot.named("SendGroupMessageWithID")); got != 0 {
		t.Fatalf("status message sent for an inactive group: %d", got)
	}
}

func TestLoadResource_InvalidURL(t *testing.T) {
	f := newDefault(t)
	f.cache.groups["-100"] = &entity.Group{GroupID: "-100"}

	id, ok, err := f.svc.LoadResource(-100, "not a url")

	if err != nil || ok || id != 0 {
		t.Fatalf("got (%d, %v, %v), want (0, false, nil)", id, ok, err)
	}
	assertOneMessage(t, f.bot, "SendGroupMessage", -100, "❌ Invalid URL format")
	if got := len(f.bot.named("SendGroupMessageWithID")); got != 0 {
		t.Fatalf("status message sent for an invalid URL: %d", got)
	}
}

func TestLoadResource_UnsupportedLinkIsSilent(t *testing.T) {
	f := newDefault(t)
	f.cache.groups["-100"] = &entity.Group{GroupID: "-100"}

	id, ok, err := f.svc.LoadResource(-100, "https://example.com/video/1")

	if err != nil || ok || id != 0 {
		t.Fatalf("got (%d, %v, %v), want (0, false, nil)", id, ok, err)
	}
	if n := f.bot.callCount(); n != 0 {
		t.Fatalf("bot repository received %d calls, want none: %+v", n, f.bot.calls)
	}
}

func TestLoadResource_InvalidPatternIsSkipped(t *testing.T) {
	broken := env.SupportedLinkPattern{Name: "Broken", Pattern: "(", Example: "EXAMPLE"}

	t.Run("only an invalid pattern never matches", func(t *testing.T) {
		f := newFixture(t, testConfig(broken))
		f.cache.groups["-100"] = &entity.Group{GroupID: "-100"}

		id, ok, err := f.svc.LoadResource(-100, "https://www.instagram.com/reel/ABC123/")

		if err != nil || ok || id != 0 {
			t.Fatalf("got (%d, %v, %v), want (0, false, nil)", id, ok, err)
		}
		if n := f.bot.callCount(); n != 0 {
			t.Fatalf("bot repository received %d calls, want none", n)
		}
	})

	t.Run("a valid pattern after an invalid one still matches", func(t *testing.T) {
		f := newFixture(t, testConfig(broken, instagramLink()))
		f.cache.groups["-100"] = &entity.Group{GroupID: "-100"}
		f.bot.sendIDResult = 55

		id, ok, err := f.svc.LoadResource(-100, "https://www.instagram.com/reel/ABC123/")

		if err != nil || !ok || id != 55 {
			t.Fatalf("got (%d, %v, %v), want (55, true, nil)", id, ok, err)
		}
	})
}

func TestLoadResource_StatusMessageError(t *testing.T) {
	f := newDefault(t)
	f.cache.groups["-100"] = &entity.Group{GroupID: "-100"}
	f.bot.sendIDErr = errBoom

	id, ok, err := f.svc.LoadResource(-100, "https://www.instagram.com/reel/ABC123/")

	if !errors.Is(err, errBoom) || ok || id != 0 {
		t.Fatalf("got (%d, %v, %v), want (0, false, %v)", id, ok, err, errBoom)
	}
}

func TestLoadResource_Success(t *testing.T) {
	f := newDefault(t)
	f.cache.groups["-100"] = &entity.Group{GroupID: "-100"}
	f.bot.sendIDResult = 42

	id, ok, err := f.svc.LoadResource(-100, "https://www.instagram.com/reel/ABC123/")

	if err != nil || !ok || id != 42 {
		t.Fatalf("got (%d, %v, %v), want (42, true, nil)", id, ok, err)
	}
	assertOneMessage(t, f.bot, "SendGroupMessageWithID", -100, "⏳ Скачивание видео...")
}

// --- Media events and error pass-through ---

func TestHandleMediaUploadStarted(t *testing.T) {
	f := newDefault(t)

	if err := f.svc.HandleMediaUploadStarted(-100, 5); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	msgs := f.bot.named("UpdateGroupMessage")
	if len(msgs) != 1 || msgs[0].chatID != -100 || msgs[0].messageID != 5 || msgs[0].text != "📤 Отправка в Telegram..." {
		t.Fatalf("unexpected update: %+v", msgs)
	}
}

func TestHandleMediaUploadStarted_ErrorIsReturned(t *testing.T) {
	f := newDefault(t)
	f.bot.updateErr = errBoom

	if err := f.svc.HandleMediaUploadStarted(-100, 5); !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want %v", err, errBoom)
	}
}

func TestHandleMediaProcessSuccess(t *testing.T) {
	f := newDefault(t)

	if err := f.svc.HandleMediaProcessSuccess(-100, 5); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	msgs := f.bot.named("DeleteGroupMessage")
	if len(msgs) != 1 || msgs[0].chatID != -100 || msgs[0].messageID != 5 {
		t.Fatalf("unexpected delete: %+v", msgs)
	}
}

func TestHandleMediaProcessSuccess_ErrorIsReturned(t *testing.T) {
	f := newDefault(t)
	f.bot.deleteErr = errBoom

	if err := f.svc.HandleMediaProcessSuccess(-100, 5); !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want %v", err, errBoom)
	}
}

func TestHandleMediaProcessFailure(t *testing.T) {
	f := newDefault(t)

	if err := f.svc.HandleMediaProcessFailure(-100, 5, "disk full"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	msgs := f.bot.named("UpdateGroupMessage")
	if len(msgs) != 1 || msgs[0].chatID != -100 || msgs[0].messageID != 5 || msgs[0].text != "❌ Ошибка: disk full" {
		t.Fatalf("unexpected update: %+v", msgs)
	}
}

func TestHandleDirectError(t *testing.T) {
	f := newDefault(t)

	if err := f.svc.HandleDirectError(7, "alice", "something broke"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	assertOneMessage(t, f.bot, "SendDirectMessage", 7, "something broke")
}

func TestHandleGroupError(t *testing.T) {
	f := newDefault(t)
	f.bot.sendErr = errBoom

	err := f.svc.HandleGroupError(-100, "something broke")

	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want %v", err, errBoom)
	}
	assertOneMessage(t, f.bot, "SendGroupMessage", -100, "something broke")
}
