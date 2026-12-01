package repository_test

import (
	"errors"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"tg-downloader/env"
	"tg-downloader/env/accesslevel"
	"tg-downloader/src/core"
	"tg-downloader/src/features/bot/data/repository"
	"tg-downloader/src/features/bot/domain/entity"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

const (
	testUpdateLimit   = 4
	testUpdateTimeout = 30
	testUpdateOffset  = 7
	testBotName       = "test_bot"
	eventTimeout      = 2 * time.Second
	quietPeriod       = 100 * time.Millisecond
)

// fakeTelegramAPI is a test double for repository.TelegramAPI.
type fakeTelegramAPI struct {
	mu sync.Mutex

	requests      []tgbotapi.Chattable
	sent          []tgbotapi.Chattable
	updateConfigs []tgbotapi.UpdateConfig

	requestErr  error
	sendErr     error
	getChatErr  error
	sentMessage tgbotapi.Message
	chat        tgbotapi.Chat
	chatQueries []tgbotapi.ChatInfoConfig

	updates   chan tgbotapi.Update
	closeOnce sync.Once
}

var _ repository.TelegramAPI = (*fakeTelegramAPI)(nil)

func (f *fakeTelegramAPI) Request(c tgbotapi.Chattable) (*tgbotapi.APIResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, c)
	if f.requestErr != nil {
		return nil, f.requestErr
	}
	return &tgbotapi.APIResponse{Ok: true}, nil
}

func (f *fakeTelegramAPI) Send(c tgbotapi.Chattable) (tgbotapi.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, c)
	if f.sendErr != nil {
		return tgbotapi.Message{}, f.sendErr
	}
	return f.sentMessage, nil
}

func (f *fakeTelegramAPI) GetChat(config tgbotapi.ChatInfoConfig) (tgbotapi.Chat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chatQueries = append(f.chatQueries, config)
	if f.getChatErr != nil {
		return tgbotapi.Chat{}, f.getChatErr
	}
	return f.chat, nil
}

func (f *fakeTelegramAPI) GetUpdatesChan(config tgbotapi.UpdateConfig) tgbotapi.UpdatesChannel {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updateConfigs = append(f.updateConfigs, config)
	return f.updates
}

func (f *fakeTelegramAPI) closeUpdates() {
	f.closeOnce.Do(func() { close(f.updates) })
}

func (f *fakeTelegramAPI) recordedRequests() []tgbotapi.Chattable {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tgbotapi.Chattable(nil), f.requests...)
}

func (f *fakeTelegramAPI) recordedSent() []tgbotapi.Chattable {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tgbotapi.Chattable(nil), f.sent...)
}

func (f *fakeTelegramAPI) recordedUpdateConfigs() []tgbotapi.UpdateConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tgbotapi.UpdateConfig(nil), f.updateConfigs...)
}

func newTestRepo(t *testing.T, admins []string) (*repository.BotRepository, *fakeTelegramAPI) {
	t.Helper()

	administrators := make([]env.Admininstrator, len(admins))
	for i, name := range admins {
		administrators[i] = env.Admininstrator{UserName: name}
	}

	environment := env.TGDownloader{
		TelegramConfiguration: env.TelegramConfiguration{
			UpdateLimit:   testUpdateLimit,
			UpdateTimeout: testUpdateTimeout,
			UpdateOffset:  testUpdateOffset,
			BotName:       testBotName,
		},
		AuthConfiguration: env.AuthConfiguration{
			Admininstrators: administrators,
		},
		CommandConfiguration: env.CommandConfiguration{
			Commands: map[string]env.Command{
				core.ActivateCommandKey:   {Command: "/activate", Description: "activate", AccessLevel: accesslevel.Admin},
				core.DeactivateCommandKey: {Command: "/deactivate", Description: "deactivate", AccessLevel: accesslevel.Admin},
				core.GetBotCommandsKey:    {Command: "/help", Description: "help", AccessLevel: accesslevel.User},
				core.GetServerLoadKey:     {Command: "/load", Description: "load", AccessLevel: accesslevel.Admin},
				core.LoadResourceKey:      {Command: "/get", Description: "get", AccessLevel: accesslevel.User},
				core.GetAllGroupsKey:      {Command: "/groups", Description: "groups", AccessLevel: accesslevel.Admin},
				core.DeleteGroupKey:       {Command: "/delete", Description: "delete", AccessLevel: accesslevel.Admin},
				core.StartBotKey:          {Command: "/start", Description: "start", AccessLevel: accesslevel.User},
			},
		},
	}

	fake := &fakeTelegramAPI{updates: make(chan tgbotapi.Update, 16)}
	t.Cleanup(fake.closeUpdates)

	return repository.NewBotRepositoryWithAPI(environment, fake), fake
}

func directUpdate(userID int64, userName, text string) tgbotapi.Update {
	return tgbotapi.Update{
		Message: &tgbotapi.Message{
			Text: text,
			From: &tgbotapi.User{ID: userID, UserName: userName},
			Chat: &tgbotapi.Chat{ID: userID, Type: "private"},
		},
	}
}

func receiveEvent(t *testing.T, events entity.BotEvents) entity.BotEvent {
	t.Helper()
	select {
	case ev, ok := <-events:
		if !ok {
			t.Fatal("events channel closed unexpectedly")
		}
		return ev
	case <-time.After(eventTimeout):
		t.Fatal("timed out waiting for a bot event")
		return nil
	}
}

func expectNoEvent(t *testing.T, events entity.BotEvents) {
	t.Helper()
	select {
	case ev := <-events:
		t.Fatalf("unexpected event: %#v", ev)
	case <-time.After(quietPeriod):
	}
}

func TestReceiveEvents_DeliversConvertedEvents(t *testing.T) {
	repo, fake := newTestRepo(t, nil)

	events := repo.ReceiveEvents()
	fake.updates <- directUpdate(42, "alice", "/start")
	fake.updates <- directUpdate(43, "bob", "/groups")

	first := receiveEvent(t, events)
	if want := (entity.StartBot{UserID: 42, UserName: "alice"}); first != want {
		t.Errorf("first event = %#v, want %#v", first, want)
	}
	second := receiveEvent(t, events)
	if want := (entity.GetAllGroups{UserID: 43, UserName: "bob"}); second != want {
		t.Errorf("second event = %#v, want %#v", second, want)
	}
}

func TestReceiveEvents_DropsUpdatesWithoutMessage(t *testing.T) {
	repo, fake := newTestRepo(t, nil)

	events := repo.ReceiveEvents()
	fake.updates <- tgbotapi.Update{UpdateID: 1}
	fake.updates <- directUpdate(42, "alice", "/start")
	fake.updates <- tgbotapi.Update{UpdateID: 2}
	fake.updates <- directUpdate(43, "bob", "/load")

	first := receiveEvent(t, events)
	if want := (entity.StartBot{UserID: 42, UserName: "alice"}); first != want {
		t.Errorf("first event = %#v, want %#v", first, want)
	}
	second := receiveEvent(t, events)
	if want := (entity.GetServerLoad{UserID: 43, UserName: "bob"}); second != want {
		t.Errorf("second event = %#v, want %#v", second, want)
	}
	expectNoEvent(t, events)
}

func TestReceiveEvents_PassesUpdateConfig(t *testing.T) {
	repo, fake := newTestRepo(t, nil)

	events := repo.ReceiveEvents()
	fake.updates <- directUpdate(42, "alice", "/start")
	receiveEvent(t, events)

	configs := fake.recordedUpdateConfigs()
	if len(configs) != 1 {
		t.Fatalf("GetUpdatesChan calls = %d, want 1", len(configs))
	}
	cfg := configs[0]
	if cfg.Offset != testUpdateOffset {
		t.Errorf("Offset = %d, want %d", cfg.Offset, testUpdateOffset)
	}
	if cfg.Timeout != testUpdateTimeout {
		t.Errorf("Timeout = %d, want %d", cfg.Timeout, testUpdateTimeout)
	}
	if cfg.Limit != testUpdateLimit {
		t.Errorf("Limit = %d, want %d", cfg.Limit, testUpdateLimit)
	}
	if !reflect.DeepEqual(cfg.AllowedUpdates, core.BotAllowedUpdates) {
		t.Errorf("AllowedUpdates = %v, want %v", cfg.AllowedUpdates, core.BotAllowedUpdates)
	}
}

func TestReceiveEvents_GoroutineEndsWhenUpdatesClosed(t *testing.T) {
	repo, fake := newTestRepo(t, nil)

	events := repo.ReceiveEvents()
	fake.updates <- directUpdate(42, "alice", "/start")
	receiveEvent(t, events)

	fake.closeUpdates()

	deadline := time.Now().Add(eventTimeout)
	for {
		buf := make([]byte, 1<<20)
		stacks := string(buf[:runtime.Stack(buf, true)])
		if !strings.Contains(stacks, "BotRepository).ReceiveEvents.func1") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ReceiveEvents goroutine still running after the updates channel was closed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestIsAdmin(t *testing.T) {
	tests := []struct {
		name   string
		admins []string
		user   string
		want   bool
	}{
		{"exact match", []string{"alice"}, "alice", true},
		{"match among several", []string{"bob", "alice", "carol"}, "alice", true},
		{"surrounding whitespace on user", []string{"alice"}, "  alice\t", true},
		{"surrounding whitespace on admin", []string{"  alice "}, "alice", true},
		{"whitespace on both sides", []string{" alice "}, "\talice  ", true},
		{"unknown user", []string{"alice", "bob"}, "mallory", false},
		{"empty admin list", nil, "alice", false},
		{"partial name is not a match", []string{"alice"}, "alic", false},
		{"empty user against non-empty admins", []string{"alice"}, "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, _ := newTestRepo(t, tt.admins)
			got, err := repo.IsAdmin(tt.user)
			if err != nil {
				t.Fatalf("IsAdmin returned error: %v", err)
			}
			if got != tt.want {
				t.Errorf("IsAdmin(%q) with admins %q = %v, want %v", tt.user, tt.admins, got, tt.want)
			}
		})
	}
}

func TestIsAdmin_IsCaseInsensitive(t *testing.T) {
	tests := []struct {
		name  string
		admin string
		user  string
	}{
		{"upper-case user, lower-case admin", "alice", "ALICE"},
		{"mixed-case user, lower-case admin", "alice", "AlIcE"},
		{"lower-case user, upper-case admin", "ALICE", "alice"},
		{"lower-case user, mixed-case admin", "AlIcE", "alice"},
		{"different case on both sides", "aLiCe", "AlIcE"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, _ := newTestRepo(t, []string{tt.admin})
			got, err := repo.IsAdmin(tt.user)
			if err != nil {
				t.Fatalf("IsAdmin returned error: %v", err)
			}
			if !got {
				t.Errorf("IsAdmin(%q) with admin %q = false, want true", tt.user, tt.admin)
			}
		})
	}
}

func TestSetCommandsForDirectMessages(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	commands := []entity.Command{
		{Command: "/a", Description: "first"},
		{Command: "/b", Description: "second"},
	}

	if err := repo.SetCommandsForDirectMessages(555, commands); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	reqs := fake.recordedRequests()
	if len(reqs) != 1 {
		t.Fatalf("Request calls = %d, want 1", len(reqs))
	}
	cfg, ok := reqs[0].(tgbotapi.SetMyCommandsConfig)
	if !ok {
		t.Fatalf("request type = %T, want tgbotapi.SetMyCommandsConfig", reqs[0])
	}
	if cfg.Scope == nil {
		t.Fatal("Scope is nil")
	}
	wantScope := tgbotapi.BotCommandScope{Type: "chat", ChatID: 555}
	if *cfg.Scope != wantScope {
		t.Errorf("Scope = %+v, want %+v", *cfg.Scope, wantScope)
	}
	wantCommands := []tgbotapi.BotCommand{
		{Command: "/a", Description: "first"},
		{Command: "/b", Description: "second"},
	}
	if !reflect.DeepEqual(cfg.Commands, wantCommands) {
		t.Errorf("Commands = %+v, want %+v", cfg.Commands, wantCommands)
	}
	if len(fake.recordedSent()) != 0 {
		t.Error("Send must not be used for setting commands")
	}
}

func TestSetCommandsForDirectMessages_Error(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	wantErr := errors.New("request failed")
	fake.requestErr = wantErr

	err := repo.SetCommandsForDirectMessages(555, []entity.Command{{Command: "/a", Description: "x"}})
	if !errors.Is(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
	}
}

func TestSetCommandsForChatMember(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	commands := []entity.Command{{Command: "/a", Description: "first"}}

	if err := repo.SetCommandsForChatMember(-1001, 77, commands); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	reqs := fake.recordedRequests()
	if len(reqs) != 1 {
		t.Fatalf("Request calls = %d, want 1", len(reqs))
	}
	cfg, ok := reqs[0].(tgbotapi.SetMyCommandsConfig)
	if !ok {
		t.Fatalf("request type = %T, want tgbotapi.SetMyCommandsConfig", reqs[0])
	}
	if cfg.Scope == nil {
		t.Fatal("Scope is nil")
	}
	wantScope := tgbotapi.BotCommandScope{Type: "chat_member", ChatID: -1001, UserID: 77}
	if *cfg.Scope != wantScope {
		t.Errorf("Scope = %+v, want %+v", *cfg.Scope, wantScope)
	}
	wantCommands := []tgbotapi.BotCommand{{Command: "/a", Description: "first"}}
	if !reflect.DeepEqual(cfg.Commands, wantCommands) {
		t.Errorf("Commands = %+v, want %+v", cfg.Commands, wantCommands)
	}
}

func TestSetCommandsForChatMember_Error(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	wantErr := errors.New("request failed")
	fake.requestErr = wantErr

	err := repo.SetCommandsForChatMember(-1001, 77, nil)
	if !errors.Is(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
	}
}

func TestSendMessages(t *testing.T) {
	tests := []struct {
		name string
		call func(repo *repository.BotRepository) error
		chat int64
		text string
	}{
		{"direct", func(r *repository.BotRepository) error { return r.SendDirectMessage(101, "hi direct") }, 101, "hi direct"},
		{"group", func(r *repository.BotRepository) error { return r.SendGroupMessage(-202, "hi group") }, -202, "hi group"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, fake := newTestRepo(t, nil)
			if err := tt.call(repo); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			sent := fake.recordedSent()
			if len(sent) != 1 {
				t.Fatalf("Send calls = %d, want 1", len(sent))
			}
			msg, ok := sent[0].(tgbotapi.MessageConfig)
			if !ok {
				t.Fatalf("sent type = %T, want tgbotapi.MessageConfig", sent[0])
			}
			if msg.ChatID != tt.chat || msg.Text != tt.text {
				t.Errorf("message = chat %d text %q, want chat %d text %q", msg.ChatID, msg.Text, tt.chat, tt.text)
			}
		})
	}
}

func TestSendMessages_Error(t *testing.T) {
	tests := []struct {
		name string
		call func(repo *repository.BotRepository) error
	}{
		{"direct", func(r *repository.BotRepository) error { return r.SendDirectMessage(1, "x") }},
		{"group", func(r *repository.BotRepository) error { return r.SendGroupMessage(1, "x") }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, fake := newTestRepo(t, nil)
			wantErr := errors.New("send failed")
			fake.sendErr = wantErr
			if err := tt.call(repo); !errors.Is(err, wantErr) {
				t.Errorf("error = %v, want %v", err, wantErr)
			}
		})
	}
}

func TestSendGroupMessageWithID(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	fake.sentMessage = tgbotapi.Message{MessageID: 9001}

	id, err := repo.SendGroupMessageWithID(-303, "tracked")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != 9001 {
		t.Errorf("message id = %d, want 9001", id)
	}

	sent := fake.recordedSent()
	if len(sent) != 1 {
		t.Fatalf("Send calls = %d, want 1", len(sent))
	}
	msg, ok := sent[0].(tgbotapi.MessageConfig)
	if !ok {
		t.Fatalf("sent type = %T, want tgbotapi.MessageConfig", sent[0])
	}
	if msg.ChatID != -303 || msg.Text != "tracked" {
		t.Errorf("message = chat %d text %q, want chat -303 text %q", msg.ChatID, msg.Text, "tracked")
	}
}

func TestSendGroupMessageWithID_Error(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	wantErr := errors.New("send failed")
	fake.sendErr = wantErr
	fake.sentMessage = tgbotapi.Message{MessageID: 9001}

	id, err := repo.SendGroupMessageWithID(-303, "tracked")
	if !errors.Is(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
	}
	if id != 0 {
		t.Errorf("message id = %d, want 0 on error", id)
	}
}

func TestUpdateMessages(t *testing.T) {
	tests := []struct {
		name string
		call func(repo *repository.BotRepository) error
		chat int64
		id   int
		text string
	}{
		{"direct", func(r *repository.BotRepository) error { return r.UpdateDirectMessage(11, 22, "edited direct") }, 11, 22, "edited direct"},
		{"group", func(r *repository.BotRepository) error { return r.UpdateGroupMessage(-33, 44, "edited group") }, -33, 44, "edited group"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, fake := newTestRepo(t, nil)
			if err := tt.call(repo); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			sent := fake.recordedSent()
			if len(sent) != 1 {
				t.Fatalf("Send calls = %d, want 1", len(sent))
			}
			edit, ok := sent[0].(tgbotapi.EditMessageTextConfig)
			if !ok {
				t.Fatalf("sent type = %T, want tgbotapi.EditMessageTextConfig", sent[0])
			}
			if edit.ChatID != tt.chat || edit.MessageID != tt.id || edit.Text != tt.text {
				t.Errorf("edit = chat %d id %d text %q, want chat %d id %d text %q",
					edit.ChatID, edit.MessageID, edit.Text, tt.chat, tt.id, tt.text)
			}
		})
	}
}

func TestUpdateMessages_Error(t *testing.T) {
	tests := []struct {
		name string
		call func(repo *repository.BotRepository) error
	}{
		{"direct", func(r *repository.BotRepository) error { return r.UpdateDirectMessage(1, 2, "x") }},
		{"group", func(r *repository.BotRepository) error { return r.UpdateGroupMessage(1, 2, "x") }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, fake := newTestRepo(t, nil)
			wantErr := errors.New("edit failed")
			fake.sendErr = wantErr
			if err := tt.call(repo); !errors.Is(err, wantErr) {
				t.Errorf("error = %v, want %v", err, wantErr)
			}
		})
	}
}

func TestDeleteGroupMessage(t *testing.T) {
	repo, fake := newTestRepo(t, nil)

	if err := repo.DeleteGroupMessage(-404, 55); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	reqs := fake.recordedRequests()
	if len(reqs) != 1 {
		t.Fatalf("Request calls = %d, want 1", len(reqs))
	}
	del, ok := reqs[0].(tgbotapi.DeleteMessageConfig)
	if !ok {
		t.Fatalf("request type = %T, want tgbotapi.DeleteMessageConfig", reqs[0])
	}
	if del.ChatID != -404 || del.MessageID != 55 {
		t.Errorf("delete = chat %d id %d, want chat -404 id 55", del.ChatID, del.MessageID)
	}
}

func TestDeleteGroupMessage_Error(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	wantErr := errors.New("delete failed")
	fake.requestErr = wantErr

	if err := repo.DeleteGroupMessage(-404, 55); !errors.Is(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
	}
}

func TestGetChatInfo(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	fake.chat = tgbotapi.Chat{ID: -505, Title: "Test group", Type: "supergroup"}

	info, err := repo.GetChatInfo(-505)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if info == nil {
		t.Fatal("chat info is nil")
	}
	want := entity.ChatInfo{ID: -505, Title: "Test group", Type: "supergroup"}
	if *info != want {
		t.Errorf("chat info = %+v, want %+v", *info, want)
	}
	if len(fake.chatQueries) != 1 || fake.chatQueries[0].ChatID != -505 {
		t.Errorf("GetChat queries = %+v, want one query for chat -505", fake.chatQueries)
	}
}

func TestGetChatInfo_Error(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	wantErr := errors.New("chat not found")
	fake.getChatErr = wantErr

	info, err := repo.GetChatInfo(-505)
	if !errors.Is(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
	}
	if info != nil {
		t.Errorf("chat info = %+v, want nil", info)
	}
}

const (
	inlineTestLink     = "https://example.com/watch?v=abc"
	inlineTestFileID   = "BAADBAADfile-id"
	inlineTestQueryID  = "query-1"
	inlineTestInlineID = "inline-msg-1"
)

func requireInlineConfig(t *testing.T, fake *fakeTelegramAPI) tgbotapi.InlineConfig {
	t.Helper()

	reqs := fake.recordedRequests()
	if len(reqs) != 1 {
		t.Fatalf("Request calls = %d, want 1", len(reqs))
	}
	cfg, ok := reqs[0].(tgbotapi.InlineConfig)
	if !ok {
		t.Fatalf("request type = %T, want tgbotapi.InlineConfig", reqs[0])
	}
	if !cfg.IsPersonal {
		t.Error("IsPersonal = false, want true")
	}
	if cfg.CacheTime != core.InlineCacheTimeSeconds {
		t.Errorf("CacheTime = %d, want %d", cfg.CacheTime, core.InlineCacheTimeSeconds)
	}
	if cfg.CacheTime != 1 {
		t.Errorf("CacheTime = %d, want 1", cfg.CacheTime)
	}
	if len(fake.recordedSent()) != 0 {
		t.Error("Send must not be used for answering inline queries")
	}
	return cfg
}

func TestReceiveEvents_InlineAllowedUpdates(t *testing.T) {
	repo, fake := newTestRepo(t, nil)

	events := repo.ReceiveEvents()
	fake.updates <- directUpdate(42, "alice", "/start")
	receiveEvent(t, events)

	configs := fake.recordedUpdateConfigs()
	if len(configs) != 1 {
		t.Fatalf("GetUpdatesChan calls = %d, want 1", len(configs))
	}
	want := []string{"message", "inline_query", "chosen_inline_result"}
	if !reflect.DeepEqual(configs[0].AllowedUpdates, want) {
		t.Errorf("AllowedUpdates = %v, want %v", configs[0].AllowedUpdates, want)
	}
}

func TestAnswerInlineQuery_InlinePlaceholder(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	id := core.InlineResultID(core.InlineResultPlaceholderPrefix, inlineTestLink)

	err := repo.AnswerInlineQuery(inlineTestQueryID, []entity.InlineResult{{
		ID:    id,
		Kind:  entity.InlineResultKindPlaceholder,
		Title: "Download video",
		Text:  core.InlinePlaceholderText,
		Link:  inlineTestLink,
	}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	cfg := requireInlineConfig(t, fake)
	if cfg.InlineQueryID != inlineTestQueryID {
		t.Errorf("InlineQueryID = %q, want %q", cfg.InlineQueryID, inlineTestQueryID)
	}
	if len(cfg.Results) != 1 {
		t.Fatalf("Results = %d, want 1", len(cfg.Results))
	}
	article, ok := cfg.Results[0].(tgbotapi.InlineQueryResultArticle)
	if !ok {
		t.Fatalf("result type = %T, want tgbotapi.InlineQueryResultArticle", cfg.Results[0])
	}
	if !strings.HasPrefix(article.ID, "dl:") {
		t.Errorf("ID = %q, want prefix %q", article.ID, "dl:")
	}
	if len(article.ID) != 35 {
		t.Errorf("ID length = %d, want 35", len(article.ID))
	}
	if suffix := strings.TrimPrefix(article.ID, "dl:"); strings.Trim(suffix, "0123456789abcdef") != "" {
		t.Errorf("ID suffix %q is not lower-case hex", suffix)
	}
	if article.ID != id {
		t.Errorf("ID = %q, want %q", article.ID, id)
	}
	if article.Title != "Download video" {
		t.Errorf("Title = %q, want %q", article.Title, "Download video")
	}
	if article.ReplyMarkup == nil {
		t.Fatal("ReplyMarkup is nil")
	}
	rows := article.ReplyMarkup.InlineKeyboard
	if len(rows) != 1 || len(rows[0]) != 1 {
		t.Fatalf("keyboard = %+v, want one row with one button", rows)
	}
	button := rows[0][0]
	if button.Text != "Source" {
		t.Errorf("button text = %q, want %q", button.Text, "Source")
	}
	if button.URL == nil || *button.URL != inlineTestLink {
		t.Errorf("button URL = %v, want %q", button.URL, inlineTestLink)
	}
}

func TestAnswerInlineQuery_InlineEmpty(t *testing.T) {
	tests := []struct {
		name    string
		results []entity.InlineResult
	}{
		{"nil slice", nil},
		{"empty slice", []entity.InlineResult{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, fake := newTestRepo(t, nil)
			if err := repo.AnswerInlineQuery(inlineTestQueryID, tt.results); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			cfg := requireInlineConfig(t, fake)
			if notNil := cfg.Results != nil; !notNil || len(cfg.Results) != 0 {
				t.Errorf("Results = %#v, want a non-nil empty slice", cfg.Results)
			}
			if cfg.InlineQueryID != inlineTestQueryID {
				t.Errorf("InlineQueryID = %q, want %q", cfg.InlineQueryID, inlineTestQueryID)
			}
		})
	}
}

func TestAnswerInlineQuery_InlineCachedVideo(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	id := core.InlineResultID(core.InlineResultCachedPrefix, inlineTestLink)

	err := repo.AnswerInlineQuery(inlineTestQueryID, []entity.InlineResult{{
		ID:     id,
		Kind:   entity.InlineResultKindCachedVideo,
		Title:  "Cached video",
		FileID: inlineTestFileID,
	}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	cfg := requireInlineConfig(t, fake)
	if len(cfg.Results) != 1 {
		t.Fatalf("Results = %d, want 1", len(cfg.Results))
	}
	video, ok := cfg.Results[0].(tgbotapi.InlineQueryResultCachedVideo)
	if !ok {
		t.Fatalf("result type = %T, want tgbotapi.InlineQueryResultCachedVideo", cfg.Results[0])
	}
	if video.VideoID != inlineTestFileID {
		t.Errorf("VideoID = %q, want %q", video.VideoID, inlineTestFileID)
	}
	if video.ID != id {
		t.Errorf("ID = %q, want %q", video.ID, id)
	}
	if video.Title != "Cached video" {
		t.Errorf("Title = %q, want %q", video.Title, "Cached video")
	}
	if video.ReplyMarkup != nil {
		t.Errorf("ReplyMarkup = %+v, want nil", video.ReplyMarkup)
	}
}

func TestAnswerInlineQuery_InlineCachedPhoto(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	id := core.InlineResultID(core.InlineResultCachedPrefix, inlineTestLink)

	err := repo.AnswerInlineQuery(inlineTestQueryID, []entity.InlineResult{{
		ID:     id,
		Kind:   entity.InlineResultKindCachedPhoto,
		FileID: inlineTestFileID,
	}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	cfg := requireInlineConfig(t, fake)
	if len(cfg.Results) != 1 {
		t.Fatalf("Results = %d, want 1", len(cfg.Results))
	}
	photo, ok := cfg.Results[0].(tgbotapi.InlineQueryResultCachedPhoto)
	if !ok {
		t.Fatalf("result type = %T, want tgbotapi.InlineQueryResultCachedPhoto", cfg.Results[0])
	}
	if photo.PhotoID != inlineTestFileID {
		t.Errorf("PhotoID = %q, want %q", photo.PhotoID, inlineTestFileID)
	}
	if photo.ID != id {
		t.Errorf("ID = %q, want %q", photo.ID, id)
	}
	if photo.ReplyMarkup != nil {
		t.Errorf("ReplyMarkup = %+v, want nil", photo.ReplyMarkup)
	}
}

func TestAnswerInlineQuery_InlineError(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	wantErr := errors.New("request failed")
	fake.requestErr = wantErr

	err := repo.AnswerInlineQuery(inlineTestQueryID, []entity.InlineResult{{
		ID:     "cm:x",
		Kind:   entity.InlineResultKindCachedPhoto,
		FileID: inlineTestFileID,
	}})
	if !errors.Is(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
	}
}

func TestAnswerInlineQuery_InlineUnknownKind(t *testing.T) {
	tests := []struct {
		name string
		kind entity.InlineResultKind
	}{
		{"zero value", ""},
		{"invalid kind", entity.InlineResultKind("bogus")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, fake := newTestRepo(t, nil)
			err := repo.AnswerInlineQuery(inlineTestQueryID, []entity.InlineResult{{ID: "x", Kind: tt.kind}})
			if err == nil {
				t.Error("expected an error for an unknown result kind")
			}
			if reqs := fake.recordedRequests(); len(reqs) != 0 {
				t.Errorf("Request calls = %d, want 0", len(reqs))
			}
		})
	}
}

func requireInlineEdit[T any](t *testing.T, fake *fakeTelegramAPI) T {
	t.Helper()

	reqs := fake.recordedRequests()
	if len(reqs) != 1 {
		t.Fatalf("Request calls = %d, want 1", len(reqs))
	}
	edit, ok := reqs[0].(T)
	if !ok {
		t.Fatalf("request type = %T, want %T", reqs[0], edit)
	}
	if len(fake.recordedSent()) != 0 {
		t.Error("Send must not be used for editing inline messages")
	}
	return edit
}

func requireInlineBaseEdit(t *testing.T, base tgbotapi.BaseEdit) {
	t.Helper()

	if base.InlineMessageID != inlineTestInlineID {
		t.Errorf("InlineMessageID = %q, want %q", base.InlineMessageID, inlineTestInlineID)
	}
	if base.ChatID != 0 {
		t.Errorf("ChatID = %d, want 0", base.ChatID)
	}
	if base.MessageID != 0 {
		t.Errorf("MessageID = %d, want 0", base.MessageID)
	}
	if base.ReplyMarkup != nil {
		t.Errorf("ReplyMarkup = %+v, want nil", base.ReplyMarkup)
	}
}

func TestEditInlineMedia_InlineVideo(t *testing.T) {
	repo, fake := newTestRepo(t, nil)

	err := repo.EditInlineMedia(inlineTestInlineID, entity.InlineMedia{FileID: inlineTestFileID, Kind: entity.CachedMediaKindVideo})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	edit := requireInlineEdit[tgbotapi.EditMessageMediaConfig](t, fake)
	requireInlineBaseEdit(t, edit.BaseEdit)
	video, ok := edit.Media.(tgbotapi.InputMediaVideo)
	if !ok {
		t.Fatalf("media type = %T, want tgbotapi.InputMediaVideo", edit.Media)
	}
	if video.Media != tgbotapi.FileID(inlineTestFileID) {
		t.Errorf("Media = %v, want %v", video.Media, tgbotapi.FileID(inlineTestFileID))
	}
	if !video.SupportsStreaming {
		t.Error("SupportsStreaming = false, want true")
	}
	if video.Caption != "" {
		t.Errorf("Caption = %q, want empty", video.Caption)
	}
	if video.ParseMode != "" {
		t.Errorf("ParseMode = %q, want empty", video.ParseMode)
	}
}

func TestEditInlineMedia_InlinePhoto(t *testing.T) {
	repo, fake := newTestRepo(t, nil)

	err := repo.EditInlineMedia(inlineTestInlineID, entity.InlineMedia{FileID: inlineTestFileID, Kind: entity.CachedMediaKindPhoto})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	edit := requireInlineEdit[tgbotapi.EditMessageMediaConfig](t, fake)
	requireInlineBaseEdit(t, edit.BaseEdit)
	photo, ok := edit.Media.(tgbotapi.InputMediaPhoto)
	if !ok {
		t.Fatalf("media type = %T, want tgbotapi.InputMediaPhoto", edit.Media)
	}
	if photo.Media != tgbotapi.FileID(inlineTestFileID) {
		t.Errorf("Media = %v, want %v", photo.Media, tgbotapi.FileID(inlineTestFileID))
	}
	if photo.Caption != "" {
		t.Errorf("Caption = %q, want empty", photo.Caption)
	}
	if photo.ParseMode != "" {
		t.Errorf("ParseMode = %q, want empty", photo.ParseMode)
	}
}

func TestEditInlineMedia_InlineError(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	wantErr := errors.New("request failed")
	fake.requestErr = wantErr

	err := repo.EditInlineMedia(inlineTestInlineID, entity.InlineMedia{FileID: inlineTestFileID, Kind: entity.CachedMediaKindVideo})
	if !errors.Is(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
	}
}

func TestEditInlineMedia_InlineUnknownKind(t *testing.T) {
	tests := []struct {
		name string
		kind entity.CachedMediaKind
	}{
		{"zero value", ""},
		{"invalid kind", entity.CachedMediaKind("bogus")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, fake := newTestRepo(t, nil)
			err := repo.EditInlineMedia(inlineTestInlineID, entity.InlineMedia{FileID: inlineTestFileID, Kind: tt.kind})
			if err == nil {
				t.Error("expected an error for an unknown media kind")
			}
			if reqs := fake.recordedRequests(); len(reqs) != 0 {
				t.Errorf("Request calls = %d, want 0", len(reqs))
			}
		})
	}
}

func TestEditInlineText_Inline(t *testing.T) {
	repo, fake := newTestRepo(t, nil)

	if err := repo.EditInlineText(inlineTestInlineID, "new text"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	edit := requireInlineEdit[tgbotapi.EditMessageTextConfig](t, fake)
	requireInlineBaseEdit(t, edit.BaseEdit)
	if edit.Text != "new text" {
		t.Errorf("Text = %q, want %q", edit.Text, "new text")
	}
}

func TestEditInlineText_InlineError(t *testing.T) {
	repo, fake := newTestRepo(t, nil)
	wantErr := errors.New("request failed")
	fake.requestErr = wantErr

	if err := repo.EditInlineText(inlineTestInlineID, "new text"); !errors.Is(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
	}
}
