package converter_test

import (
	"reflect"
	"testing"

	"tg-downloader/ent"
	"tg-downloader/env"
	"tg-downloader/src/features/bot/data/converter"
	"tg-downloader/src/features/bot/domain/entity"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func TestChatToChatInfoConverter_Convert(t *testing.T) {
	codec := converter.NewChatToChatInfoConverter().Convert()
	tests := []struct {
		name string
		in   tgbotapi.Chat
		want entity.ChatInfo
	}{
		{"all fields", tgbotapi.Chat{ID: -1001, Title: "My Group", Type: "supergroup", UserName: "ignored"}, entity.ChatInfo{ID: -1001, Title: "My Group", Type: "supergroup"}},
		{"private chat without title", tgbotapi.Chat{ID: 7, Type: "private"}, entity.ChatInfo{ID: 7, Title: "", Type: "private"}},
		{"zero value", tgbotapi.Chat{}, entity.ChatInfo{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := codec.Convert(tt.in); got != tt.want {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestCommandToBotCommandConverter_BothDirections(t *testing.T) {
	conv := converter.NewCommandToBotCommandConverter()
	tests := []struct {
		name    string
		command entity.Command
		bot     tgbotapi.BotCommand
	}{
		{"filled", entity.Command{Command: "/start", Description: "Start the bot"}, tgbotapi.BotCommand{Command: "/start", Description: "Start the bot"}},
		{"empty description", entity.Command{Command: "/a"}, tgbotapi.BotCommand{Command: "/a"}},
		{"zero value", entity.Command{}, tgbotapi.BotCommand{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := conv.Convert().Convert(tt.command); got != tt.bot {
				t.Fatalf("Convert: got %#v, want %#v", got, tt.bot)
			}
			if got := conv.Parse().Convert(tt.bot); got != tt.command {
				t.Fatalf("Parse: got %#v, want %#v", got, tt.command)
			}
		})
	}
}

func TestDbGroupToGroupConverter_Convert(t *testing.T) {
	codec := converter.NewDbGroupToGroupConverter().Convert()
	tests := []struct {
		name string
		in   ent.DbGroup
		want entity.Group
	}{
		{"filled", ent.DbGroup{ID: 5, Identificator: "-1001", AdminUserName: "alice"}, entity.Group{GroupID: "-1001", AdminUserName: "alice"}},
		{"database id is not mapped", ent.DbGroup{ID: 99, Identificator: "g"}, entity.Group{GroupID: "g"}},
		{"zero value", ent.DbGroup{}, entity.Group{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := codec.Convert(tt.in); got != tt.want {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestDbGroupToGroupConverter_Parse(t *testing.T) {
	codec := converter.NewDbGroupToGroupConverter().Parse()
	tests := []struct {
		name string
		in   entity.Group
		want ent.DbGroup
	}{
		{"filled", entity.Group{GroupID: "-1001", AdminUserName: "alice"}, ent.DbGroup{ID: 0, Identificator: "-1001", AdminUserName: "alice"}},
		{"zero value", entity.Group{}, ent.DbGroup{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := codec.Convert(tt.in)
			if got.ID != tt.want.ID || got.Identificator != tt.want.Identificator || got.AdminUserName != tt.want.AdminUserName {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestEnvCommandToCommandConverter_BothDirections(t *testing.T) {
	conv := converter.NewEnvCommandToCommandConverter()
	tests := []struct {
		name string
		env  env.Command
		cmd  entity.Command
	}{
		{"filled", env.Command{Command: "/l", Description: "Load a resource"}, entity.Command{Command: "/l", Description: "Load a resource"}},
		{"command only", env.Command{Command: "/i"}, entity.Command{Command: "/i"}},
		{"zero value", env.Command{}, entity.Command{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := conv.Convert().Convert(tt.env); got != tt.cmd {
				t.Fatalf("Convert: got %#v, want %#v", got, tt.cmd)
			}
			if got := conv.Parse().Convert(tt.cmd); got != tt.env {
				t.Fatalf("Parse: got %#v, want %#v", got, tt.env)
			}
		})
	}
}

func TestEnvCommandToCommandConverter_AccessLevelIsDropped(t *testing.T) {
	conv := converter.NewEnvCommandToCommandConverter()
	source := env.Command{Command: "/x", Description: "d"}
	back := conv.Parse().Convert(conv.Convert().Convert(source))
	if back != source {
		t.Fatalf("round trip changed value: got %#v, want %#v", back, source)
	}
}

func TestTaskToDbTaskConverter_BothDirections(t *testing.T) {
	conv := converter.NewTaskToDbTaskConverter()
	tests := []struct {
		name   string
		dbTask ent.Task
		task   entity.Task
	}{
		{
			name:   "filled pending",
			dbTask: ent.Task{ID: 3, Link: "https://example.com/v/a", GroupIDs: []int64{1, -2}, StatusMessageIDs: map[int64]int{1: 10, -2: 20}, Status: "pending"},
			task:   entity.Task{ID: 3, Link: "https://example.com/v/a", GroupIDs: []int64{1, -2}, StatusMessageIDs: map[int64]int{1: 10, -2: 20}, Status: entity.TaskStatusPending},
		},
		{
			name:   "in progress",
			dbTask: ent.Task{ID: 4, Link: "l", Status: "in_progress"},
			task:   entity.Task{ID: 4, Link: "l", Status: entity.TaskStatusInProgress},
		},
		{
			name:   "empty non nil collections",
			dbTask: ent.Task{ID: 5, GroupIDs: []int64{}, StatusMessageIDs: map[int64]int{}, Status: "completed"},
			task:   entity.Task{ID: 5, GroupIDs: []int64{}, StatusMessageIDs: map[int64]int{}, Status: entity.TaskStatusCompleted},
		},
		{
			name:   "nil collections stay nil",
			dbTask: ent.Task{ID: 6, Status: "failed"},
			task:   entity.Task{ID: 6, Status: entity.TaskStatusFailed},
		},
		{
			name:   "zero value",
			dbTask: ent.Task{},
			task:   entity.Task{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotTask := conv.Convert().Convert(tt.dbTask)
			if !reflect.DeepEqual(gotTask, tt.task) {
				t.Fatalf("Convert: got %#v, want %#v", gotTask, tt.task)
			}
			gotDb := conv.Parse().Convert(tt.task)
			if gotDb.ID != tt.dbTask.ID || gotDb.Link != tt.dbTask.Link || gotDb.Status != tt.dbTask.Status ||
				!reflect.DeepEqual(gotDb.GroupIDs, tt.dbTask.GroupIDs) ||
				!reflect.DeepEqual(gotDb.StatusMessageIDs, tt.dbTask.StatusMessageIDs) {
				t.Fatalf("Parse: got %#v, want %#v", gotDb, tt.dbTask)
			}
		})
	}
}

func TestTaskToDbTaskConverter_UnknownStatusPassesThrough(t *testing.T) {
	conv := converter.NewTaskToDbTaskConverter()
	got := conv.Convert().Convert(ent.Task{Status: "weird"})
	if got.Status != entity.TaskStatus("weird") {
		t.Fatalf("got status %q", got.Status)
	}
}
