package converter_test

import (
	"reflect"
	"strings"
	"testing"

	"tg-downloader/env"
	"tg-downloader/src/core"
	"tg-downloader/src/features/bot/data/converter"
	"tg-downloader/src/features/bot/domain/entity"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

const (
	testBotName  = "TestBot"
	testUserID   = int64(42)
	testUserName = "alice"
	testChatID   = int64(-1001234)
	testLink     = "https://example.com/v/abc123"
)

// newTestEnv mirrors the shared command strings of config/Example.pkl.
func newTestEnv(botName string, links []env.SupportedLinkPattern) env.TGDownloader {
	return env.TGDownloader{
		TelegramConfiguration: env.TelegramConfiguration{BotName: botName},
		CommandConfiguration: env.CommandConfiguration{
			Commands: map[string]env.Command{
				core.ActivateCommandKey:   {Command: "/a"},
				core.DeactivateCommandKey: {Command: "/d"},
				core.GetBotCommandsKey:    {Command: "/i"},
				core.LoadResourceKey:      {Command: "/l"},
				core.StartBotKey:          {Command: "/start"},
				core.GetServerLoadKey:     {Command: "/l"},
				core.GetAllGroupsKey:      {Command: "/a"},
				core.DeleteGroupKey:       {Command: "/d"},
			},
			SupportedLinks: links,
		},
	}
}

func defaultLinks() []env.SupportedLinkPattern {
	return []env.SupportedLinkPattern{
		{Name: "Example", Pattern: `^https://example\.com/v/[a-z0-9]+(?:\?.*)?$`},
	}
}

func newCodec(botName string, links []env.SupportedLinkPattern) core.Codec[tgbotapi.Update, entity.BotEvent] {
	return converter.NewUpdateToBotEventConverter(newTestEnv(botName, links)).Convert()
}

func newUpdate(chatType, text string, reply *tgbotapi.Message) tgbotapi.Update {
	return tgbotapi.Update{
		Message: &tgbotapi.Message{
			From:           &tgbotapi.User{ID: testUserID, UserName: testUserName},
			Chat:           &tgbotapi.Chat{ID: testChatID, Type: chatType},
			Text:           text,
			ReplyToMessage: reply,
		},
	}
}

func replyWithText(text string) *tgbotapi.Message {
	return &tgbotapi.Message{Text: text}
}

func TestUpdateToBotEvent_NilMessageReturnsNil(t *testing.T) {
	got := newCodec(testBotName, defaultLinks()).Convert(tgbotapi.Update{})
	if got != nil {
		t.Fatalf("expected nil event, got %#v", got)
	}
}

func TestUpdateToBotEvent_GroupVersusDirectRouting(t *testing.T) {
	codec := newCodec(testBotName, defaultLinks())
	tests := []struct {
		name     string
		chatType string
		want     entity.BotEvent
	}{
		{"group", "group", entity.ActivateGroup{GroupID: testChatID, UserID: testUserID, UserName: testUserName}},
		{"supergroup", "supergroup", entity.ActivateGroup{GroupID: testChatID, UserID: testUserID, UserName: testUserName}},
		{"private", "private", entity.GetAllGroups{UserID: testUserID, UserName: testUserName}},
		{"channel", "channel", entity.GetAllGroups{UserID: testUserID, UserName: testUserName}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := codec.Convert(newUpdate(tt.chatType, "/a", nil))
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestUpdateToBotEvent_GroupCommands(t *testing.T) {
	codec := newCodec(testBotName, defaultLinks())
	tests := []struct {
		name  string
		text  string
		reply *tgbotapi.Message
		want  entity.BotEvent
	}{
		{
			name: "empty text is ignored",
			text: "",
			want: entity.IgnoreCommand{UserID: testUserID, UserName: testUserName, GroupID: testChatID, Command: ""},
		},
		{
			name: "whitespace only text is ignored",
			text: "   \n\t ",
			want: entity.IgnoreCommand{UserID: testUserID, UserName: testUserName, GroupID: testChatID, Command: ""},
		},
		{
			name: "activate",
			text: "/a",
			want: entity.ActivateGroup{GroupID: testChatID, UserID: testUserID, UserName: testUserName},
		},
		{
			name: "activate with surrounding whitespace and trailing words",
			text: "  /a now please ",
			want: entity.ActivateGroup{GroupID: testChatID, UserID: testUserID, UserName: testUserName},
		},
		{
			name: "deactivate",
			text: "/d",
			want: entity.DeactivateGroup{GroupID: testChatID, UserID: testUserID, UserName: testUserName},
		},
		{
			name: "bot commands",
			text: "/i",
			want: entity.GroupGetBotCommands{GroupID: testChatID, UserID: testUserID, UserName: testUserName},
		},
		{
			name: "load resource with link argument",
			text: "/l " + testLink,
			want: entity.GetResource{GroupID: testChatID, Link: testLink},
		},
		{
			name: "load resource bare has empty link",
			text: "/l",
			want: entity.GetResource{GroupID: testChatID, Link: ""},
		},
		{
			name:  "load resource as reply to a message with a link",
			text:  "/l",
			reply: replyWithText("look at this " + testLink + " it is great"),
			want:  entity.GetResource{GroupID: testChatID, Link: testLink},
		},
		{
			name:  "load resource as reply without a link has empty link",
			text:  "/l",
			reply: replyWithText("nothing to see here"),
			want:  entity.GetResource{GroupID: testChatID, Link: ""},
		},
		{
			name:  "reply takes precedence over link argument",
			text:  "/l https://example.com/v/fromarg",
			reply: replyWithText("https://example.com/v/fromreply"),
			want:  entity.GetResource{GroupID: testChatID, Link: "https://example.com/v/fromreply"},
		},
		{
			name: "plain text that is a supported link",
			text: testLink,
			want: entity.GetResource{GroupID: testChatID, Link: testLink},
		},
		{
			name: "unknown command is ignored",
			text: "/unknown arg",
			want: entity.IgnoreCommand{UserID: testUserID, UserName: testUserName, GroupID: testChatID, Command: "/unknown"},
		},
		{
			name: "plain text without a link is ignored",
			text: "hello everyone",
			want: entity.IgnoreCommand{UserID: testUserID, UserName: testUserName, GroupID: testChatID, Command: "hello"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := codec.Convert(newUpdate("supergroup", tt.text, tt.reply))
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestUpdateToBotEvent_StripsBotNameSuffix(t *testing.T) {
	codec := newCodec(testBotName, defaultLinks())
	tests := []struct {
		name string
		text string
		want entity.BotEvent
	}{
		{
			name: "activate addressed to own bot",
			text: "/a@" + testBotName,
			want: entity.ActivateGroup{GroupID: testChatID, UserID: testUserID, UserName: testUserName},
		},
		{
			name: "deactivate addressed to own bot",
			text: "/d@" + testBotName,
			want: entity.DeactivateGroup{GroupID: testChatID, UserID: testUserID, UserName: testUserName},
		},
		{
			name: "bot commands addressed to own bot",
			text: "/i@" + testBotName,
			want: entity.GroupGetBotCommands{GroupID: testChatID, UserID: testUserID, UserName: testUserName},
		},
		{
			name: "load resource addressed to own bot with link",
			text: "/l@" + testBotName + " " + testLink,
			want: entity.GetResource{GroupID: testChatID, Link: testLink},
		},
		{
			name: "command addressed to another bot is not handled",
			text: "/a@OtherBot",
			want: entity.IgnoreCommand{UserID: testUserID, UserName: testUserName, GroupID: testChatID, Command: "/a@OtherBot"},
		},
		{
			name: "bot name without at sign is not a suffix",
			text: "/a" + testBotName,
			want: entity.IgnoreCommand{UserID: testUserID, UserName: testUserName, GroupID: testChatID, Command: "/a" + testBotName},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := codec.Convert(newUpdate("group", tt.text, nil))
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestUpdateToBotEvent_LinkExtractionFromReply(t *testing.T) {
	tests := []struct {
		name  string
		links []env.SupportedLinkPattern
		reply string
		want  string
	}{
		{
			name:  "anchors are stripped so the link is found inside text",
			links: defaultLinks(),
			reply: "before " + testLink + " after",
			want:  testLink,
		},
		{
			name:  "dot star stops at whitespace",
			links: defaultLinks(),
			reply: "see https://example.com/v/abc?x=1&y=2 and more words",
			want:  "https://example.com/v/abc?x=1&y=2",
		},
		{
			name:  "dot star stops at newline",
			links: defaultLinks(),
			reply: "https://example.com/v/abc?x=1\nsecond line",
			want:  "https://example.com/v/abc?x=1",
		},
		{
			name: "invalid pattern is skipped and the next one is used",
			links: []env.SupportedLinkPattern{
				{Name: "Broken", Pattern: "([unclosed"},
				{Name: "Example", Pattern: `^https://example\.com/v/[a-z0-9]+$`},
			},
			reply: "go " + testLink,
			want:  testLink,
		},
		{
			name:  "only invalid patterns produce no match",
			links: []env.SupportedLinkPattern{{Name: "Broken", Pattern: "([unclosed"}},
			reply: testLink,
			want:  "",
		},
		{
			name:  "no supported links configured",
			links: nil,
			reply: testLink,
			want:  "",
		},
		{
			name:  "text matching no pattern",
			links: defaultLinks(),
			reply: "https://other.org/x",
			want:  "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			codec := newCodec(testBotName, tt.links)
			got := codec.Convert(newUpdate("group", "/l", replyWithText(tt.reply)))
			want := entity.GetResource{GroupID: testChatID, Link: tt.want}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
		})
	}
}

func TestUpdateToBotEvent_PlainTextLinkDetection(t *testing.T) {
	links := []env.SupportedLinkPattern{
		{Name: "Broken", Pattern: "([unclosed"},
		{Name: "Unanchored", Pattern: `https://other\.org/[a-z]+`},
		{Name: "Example", Pattern: `^https://example\.com/v/[a-z0-9]+$`},
	}
	codec := newCodec(testBotName, links)
	tests := []struct {
		name string
		text string
		want entity.BotEvent
	}{
		{
			name: "unanchored pattern matches inside plain text",
			text: "check https://other.org/clip now",
			want: entity.GetResource{GroupID: testChatID, Link: "https://other.org/clip"},
		},
		{
			name: "anchored pattern matches a bare link after an invalid pattern was skipped",
			text: testLink,
			want: entity.GetResource{GroupID: testChatID, Link: testLink},
		},
		{
			name: "anchored pattern does not match a link embedded in text",
			text: "look " + testLink,
			want: entity.IgnoreCommand{UserID: testUserID, UserName: testUserName, GroupID: testChatID, Command: "look"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := codec.Convert(newUpdate("group", tt.text, nil))
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestUpdateToBotEvent_DirectCommands(t *testing.T) {
	codec := newCodec(testBotName, defaultLinks())
	tests := []struct {
		name string
		text string
		want entity.BotEvent
	}{
		{"start", "/start", entity.StartBot{UserID: testUserID, UserName: testUserName}},
		{"start with surrounding whitespace", "  /start \n", entity.StartBot{UserID: testUserID, UserName: testUserName}},
		{"all groups", "/a", entity.GetAllGroups{UserID: testUserID, UserName: testUserName}},
		{"server load", "/l", entity.GetServerLoad{UserID: testUserID, UserName: testUserName}},
		{"bot commands", "/i", entity.DirectGetBotCommands{UserID: testUserID, UserName: testUserName}},
		{"delete group numeric", "/d 12345", entity.DeleteGroup{UserID: testUserID, UserName: testUserName, GroupID: 12345}},
		{"delete group negative id", "/d -1001234", entity.DeleteGroup{UserID: testUserID, UserName: testUserName, GroupID: -1001234}},
		{"delete group extra spaces", "/d    77", entity.DeleteGroup{UserID: testUserID, UserName: testUserName, GroupID: 77}},
		{"delete group not a number", "/d abc", entity.ErrorDirect{UserID: testUserID, UserName: testUserName, Message: "Invalid group ID: abc"}},
		{"delete group mixed", "/d 12abc", entity.ErrorDirect{UserID: testUserID, UserName: testUserName, Message: "Invalid group ID: 12abc"}},
		{"delete group overflow", "/d 99999999999999999999", entity.ErrorDirect{UserID: testUserID, UserName: testUserName, Message: "Invalid group ID: 99999999999999999999"}},
		{"delete without argument is ignored", "/d", entity.IgnoreCommand{UserID: testUserID, UserName: testUserName, GroupID: 0, Command: "/d"}},
		{"unknown text", "hello", entity.IgnoreCommand{UserID: testUserID, UserName: testUserName, GroupID: 0, Command: "hello"}},
		{"empty text", "", entity.IgnoreCommand{UserID: testUserID, UserName: testUserName, GroupID: 0, Command: ""}},
		{"command with trailing argument is not an exact match", "/a extra", entity.IgnoreCommand{UserID: testUserID, UserName: testUserName, GroupID: 0, Command: "/a extra"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := codec.Convert(newUpdate("private", tt.text, nil))
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestUpdateToBotEvent_DirectInvalidGroupIDPayload(t *testing.T) {
	got := newCodec(testBotName, defaultLinks()).Convert(newUpdate("private", "/d abc", nil))
	switch event := got.(type) {
	case entity.ErrorDirect:
		if !strings.HasPrefix(event.Message, "Invalid group ID: ") {
			t.Fatalf("unexpected message %q", event.Message)
		}
		if event.UserID != testUserID || event.UserName != testUserName {
			t.Fatalf("unexpected user in %#v", event)
		}
	default:
		t.Fatalf("expected ErrorDirect, got %T", got)
	}
}

func TestUpdateToBotEvent_ParseReturnsEmptyUpdate(t *testing.T) {
	events := []entity.BotEvent{
		nil,
		entity.StartBot{UserID: testUserID, UserName: testUserName},
		entity.ErrorGroup{GroupID: testChatID, Message: "boom"},
	}
	codec := converter.NewUpdateToBotEventConverter(newTestEnv(testBotName, nil)).Parse()
	for _, event := range events {
		got := codec.Convert(event)
		if !reflect.DeepEqual(got, tgbotapi.Update{}) {
			t.Fatalf("expected empty update for %#v, got %#v", event, got)
		}
	}
}

// instagramLinkPattern is the Instagram pattern of config/Example.pkl.
const instagramLinkPattern = `^https://(?:www\.)?instagram\.com/(?:reel|p)/[A-Za-z0-9_-]+/?(?:\?.*)?$`

const instagramReelLink = "https://www.instagram.com/reel/AbC_123/"

func instagramLinks() []env.SupportedLinkPattern {
	return []env.SupportedLinkPattern{
		{Name: "Instagram", Pattern: instagramLinkPattern},
	}
}

func newInlineQueryUpdate(id string, from *tgbotapi.User, query string) tgbotapi.Update {
	return tgbotapi.Update{
		InlineQuery: &tgbotapi.InlineQuery{ID: id, From: from, Query: query},
	}
}

func newChosenInlineResultUpdate(resultID, inlineMessageID string, from *tgbotapi.User, query string) tgbotapi.Update {
	return tgbotapi.Update{
		ChosenInlineResult: &tgbotapi.ChosenInlineResult{
			ResultID:        resultID,
			InlineMessageID: inlineMessageID,
			From:            from,
			Query:           query,
		},
	}
}

func TestUpdateToBotEvent_InlineQuery(t *testing.T) {
	from := &tgbotapi.User{ID: 7, UserName: "Adm"}
	tests := []struct {
		name  string
		links []env.SupportedLinkPattern
		query string
		want  entity.BotEvent
	}{
		{
			name:  "unsupported link",
			links: instagramLinks(),
			query: "https://x",
			want:  entity.InlineQueryReceived{QueryID: "q1", UserID: 7, UserName: "Adm", Text: "https://x", Link: ""},
		},
		{
			name:  "supported link",
			links: instagramLinks(),
			query: instagramReelLink,
			want:  entity.InlineQueryReceived{QueryID: "q1", UserID: 7, UserName: "Adm", Text: instagramReelLink, Link: instagramReelLink},
		},
		{
			name:  "surrounding whitespace is trimmed",
			links: instagramLinks(),
			query: "  \t" + instagramReelLink + " \n",
			want:  entity.InlineQueryReceived{QueryID: "q1", UserID: 7, UserName: "Adm", Text: instagramReelLink, Link: instagramReelLink},
		},
		{
			name:  "prose around a link",
			links: instagramLinks(),
			query: "  look " + instagramReelLink + " now ",
			want:  entity.InlineQueryReceived{QueryID: "q1", UserID: 7, UserName: "Adm", Text: "look " + instagramReelLink + " now", Link: ""},
		},
		{
			name:  "empty query",
			links: instagramLinks(),
			query: "",
			want:  entity.InlineQueryReceived{QueryID: "q1", UserID: 7, UserName: "Adm", Text: "", Link: ""},
		},
		{
			name: "invalid pattern is skipped",
			links: []env.SupportedLinkPattern{
				{Name: "Broken", Pattern: "([unclosed"},
				{Name: "Instagram", Pattern: instagramLinkPattern},
			},
			query: instagramReelLink,
			want:  entity.InlineQueryReceived{QueryID: "q1", UserID: 7, UserName: "Adm", Text: instagramReelLink, Link: instagramReelLink},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := newCodec(testBotName, tt.links).Convert(newInlineQueryUpdate("q1", from, tt.query))
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestUpdateToBotEvent_InlineResultChosen(t *testing.T) {
	from := &tgbotapi.User{ID: 7, UserName: "Adm"}
	tests := []struct {
		name            string
		inlineMessageID string
		query           string
		want            entity.BotEvent
	}{
		{
			name:            "supported link",
			inlineMessageID: "m1",
			query:           instagramReelLink,
			want: entity.InlineResultChosen{
				ResultID: "r1", InlineMessageID: "m1", UserID: 7, UserName: "Adm",
				Query: instagramReelLink, Link: instagramReelLink,
			},
		},
		{
			name:            "empty inline message id",
			inlineMessageID: "",
			query:           instagramReelLink,
			want: entity.InlineResultChosen{
				ResultID: "r1", InlineMessageID: "", UserID: 7, UserName: "Adm",
				Query: instagramReelLink, Link: instagramReelLink,
			},
		},
		{
			name:            "unsupported link",
			inlineMessageID: "m1",
			query:           "https://x",
			want: entity.InlineResultChosen{
				ResultID: "r1", InlineMessageID: "m1", UserID: 7, UserName: "Adm",
				Query: "https://x", Link: "",
			},
		},
		{
			name:            "raw query is kept while the link is derived from the trimmed query",
			inlineMessageID: "m1",
			query:           "  " + instagramReelLink + " ",
			want: entity.InlineResultChosen{
				ResultID: "r1", InlineMessageID: "m1", UserID: 7, UserName: "Adm",
				Query: "  " + instagramReelLink + " ", Link: instagramReelLink,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := newCodec(testBotName, instagramLinks()).Convert(newChosenInlineResultUpdate("r1", tt.inlineMessageID, from, tt.query))
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestUpdateToBotEvent_InlineBranchesPrecedeMessage(t *testing.T) {
	update := newUpdate("private", "/start", nil)
	update.InlineQuery = &tgbotapi.InlineQuery{
		ID:    "q1",
		From:  &tgbotapi.User{ID: testUserID, UserName: testUserName},
		Query: "https://x",
	}
	got := newCodec(testBotName, instagramLinks()).Convert(update)
	want := entity.InlineQueryReceived{QueryID: "q1", UserID: testUserID, UserName: testUserName, Text: "https://x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestUpdateToBotEvent_InlineUpdateWithOtherKindReturnsNil(t *testing.T) {
	user := &tgbotapi.User{ID: testUserID, UserName: testUserName}
	tests := []struct {
		name   string
		update tgbotapi.Update
	}{
		{"edited message", tgbotapi.Update{EditedMessage: &tgbotapi.Message{From: user, Text: "x"}}},
		{"callback query", tgbotapi.Update{CallbackQuery: &tgbotapi.CallbackQuery{From: user}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := newCodec(testBotName, instagramLinks()).Convert(tt.update)
			if got != nil {
				t.Fatalf("expected nil event, got %#v", got)
			}
		})
	}
}
