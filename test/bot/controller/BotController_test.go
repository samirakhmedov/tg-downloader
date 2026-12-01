package controller_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"tg-downloader/src/core/logger"
	"tg-downloader/src/features/bot/domain/entity"
	controller "tg-downloader/src/features/bot/interface"
	mediaEntity "tg-downloader/src/features/media/domain/entity"
	mediaService "tg-downloader/src/features/media/domain/service"
)

// safetyTimeout is never reached on success; it only turns a missing call into a failure.
const safetyTimeout = 2 * time.Second

const (
	userID   int64 = 11
	userName       = "alice"
	groupID  int64 = 22
	link           = "https://example.com/v/1"
)

// recorder stores every call under a mutex and announces it on a buffered channel.
type recorder struct {
	mu    sync.Mutex
	list  []string
	calls chan string
}

func newRecorder() *recorder {
	return &recorder{calls: make(chan string, 256)}
}

func (r *recorder) record(name string, args ...any) {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = fmt.Sprint(a)
	}
	call := fmt.Sprintf("%s(%s)", name, strings.Join(parts, ","))
	r.mu.Lock()
	r.list = append(r.list, call)
	r.mu.Unlock()
	select {
	case r.calls <- call:
	default:
	}
}

func (r *recorder) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.list...)
}

// hasPrefix reports whether any recorded call starts with prefix.
func (r *recorder) hasPrefix(prefix string) bool {
	for _, c := range r.all() {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func (r *recorder) count(call string) int {
	n := 0
	for _, c := range r.all() {
		if c == call {
			n++
		}
	}
	return n
}

// waitFor drains the call channel until the exact call arrives or the safety timeout fires.
func waitFor(t *testing.T, ch <-chan string, want string) {
	t.Helper()
	timeout := time.After(safetyTimeout)
	for {
		select {
		case got := <-ch:
			if got == want {
				return
			}
		case <-timeout:
			t.Fatalf("timed out waiting for call %q", want)
		}
	}
}

type fakeBotService struct {
	*recorder
	events chan entity.BotEvent

	mu           sync.Mutex
	errs         map[string]error
	loadResource func(groupID int64, link string) (int, bool, error)
	chosen       func(resultID, inlineMessageID, userName, link string) (bool, error)
}

func (f *fakeBotService) setErr(method string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs[method] = err
}

func (f *fakeBotService) errFor(method string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.errs[method]
}

func (f *fakeBotService) setLoadResource(fn func(groupID int64, link string) (int, bool, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loadResource = fn
}

func (f *fakeBotService) setChosen(fn func(resultID, inlineMessageID, userName, link string) (bool, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chosen = fn
}

func (f *fakeBotService) UpdateCommandsForUser(uid int64, name string) error {
	f.record("UpdateCommandsForUser", uid, name)
	return nil
}

func (f *fakeBotService) UpdateCommandsForGroupUser(chatID int64, uid int64, name string) error {
	f.record("UpdateCommandsForGroupUser", chatID, uid, name)
	return nil
}

func (f *fakeBotService) GetBotEvents() entity.BotEvents { return f.events }

func (f *fakeBotService) ActivateGroup(gid int64, uid int64, name string) error {
	f.record("ActivateGroup", gid, uid, name)
	return nil
}

func (f *fakeBotService) DeactivateGroup(gid int64, uid int64, name string) error {
	f.record("DeactivateGroup", gid, uid, name)
	return nil
}

func (f *fakeBotService) DeleteGroup(gid int64, uid int64, name string) error {
	f.record("DeleteGroup", gid, uid, name)
	return nil
}

func (f *fakeBotService) GetAllGroups(uid int64, name string) error {
	f.record("GetAllGroups", uid, name)
	return nil
}

func (f *fakeBotService) GetServerLoad(uid int64, name string) error {
	f.record("GetServerLoad", uid, name)
	return nil
}

func (f *fakeBotService) GetDirectCommands(uid int64, name string) error {
	f.record("GetDirectCommands", uid, name)
	return nil
}

func (f *fakeBotService) GetGroupCommands(gid int64, uid int64, name string) error {
	f.record("GetGroupCommands", gid, uid, name)
	return nil
}

func (f *fakeBotService) HandleDirectError(uid int64, name string, message string) error {
	f.record("HandleDirectError", uid, name, message)
	return nil
}

func (f *fakeBotService) HandleGroupError(gid int64, message string) error {
	f.record("HandleGroupError", gid, message)
	return nil
}

func (f *fakeBotService) LoadResource(gid int64, l string) (int, bool, error) {
	f.record("LoadResource", gid, l)
	f.mu.Lock()
	fn := f.loadResource
	f.mu.Unlock()
	if fn == nil {
		return 0, false, nil
	}
	return fn(gid, l)
}

func (f *fakeBotService) HandleMediaUploadStarted(gid int64, messageID int) error {
	f.record("HandleMediaUploadStarted", gid, messageID)
	return f.errFor("HandleMediaUploadStarted")
}

func (f *fakeBotService) HandleMediaProcessSuccess(gid int64, messageID int) error {
	f.record("HandleMediaProcessSuccess", gid, messageID)
	return f.errFor("HandleMediaProcessSuccess")
}

func (f *fakeBotService) HandleMediaProcessFailure(gid int64, messageID int, errorMessage string) error {
	f.record("HandleMediaProcessFailure", gid, messageID, errorMessage)
	return f.errFor("HandleMediaProcessFailure")
}

func (f *fakeBotService) HandleInlineQuery(queryID string, userName string, link string) error {
	f.record("HandleInlineQuery", queryID, userName, link)
	return f.errFor("HandleInlineQuery")
}

func (f *fakeBotService) HandleInlineResultChosen(resultID string, inlineMessageID string, userName string, link string) (bool, error) {
	f.record("HandleInlineResultChosen", resultID, inlineMessageID, userName, link)
	f.mu.Lock()
	fn := f.chosen
	f.mu.Unlock()
	if fn == nil {
		return false, f.errFor("HandleInlineResultChosen")
	}
	return fn(resultID, inlineMessageID, userName, link)
}

func (f *fakeBotService) HandleInlineMediaReady(inlineMessageID string, link string, fileID string, kind entity.CachedMediaKind) error {
	f.record("HandleInlineMediaReady", inlineMessageID, link, fileID, kind)
	return f.errFor("HandleInlineMediaReady")
}

func (f *fakeBotService) HandleInlineMediaFailure(inlineMessageID string, errorMessage string) error {
	f.record("HandleInlineMediaFailure", inlineMessageID, errorMessage)
	return f.errFor("HandleInlineMediaFailure")
}

type fakeMediaService struct {
	*recorder
	events chan mediaEntity.MediaEvent

	mu           sync.Mutex
	exists       map[string]bool
	processErr   error
	processBlock chan struct{}
}

func (f *fakeMediaService) setProcessErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.processErr = err
}

func (f *fakeMediaService) setProcessBlock(ch chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.processBlock = ch
}

func (f *fakeMediaService) setExists(l string, v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exists[l] = v
}

func (f *fakeMediaService) StartWorkers() { f.record("StartWorkers") }

func (f *fakeMediaService) StopWorkers() { f.record("StopWorkers") }

func (f *fakeMediaService) ProcessMedia(l string, gid int64, messageID int) error {
	f.record("ProcessMedia", l, gid, messageID)
	return nil
}

func (f *fakeMediaService) ProcessInlineMedia(l string, inlineMessageID string) error {
	f.record("ProcessInlineMedia", l, inlineMessageID)
	f.mu.Lock()
	block := f.processBlock
	err := f.processErr
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	return err
}

func (f *fakeMediaService) IsTaskExistsForGroup(l string, gid int64) bool {
	f.record("IsTaskExistsForGroup", l, gid)
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.exists[l]
}

func (f *fakeMediaService) GetMediaEvents() mediaEntity.MediaEvents { return f.events }

type logEntry struct {
	level string
	text  string
}

// capturingStrategy is a mutex-guarded logger strategy that also announces entries on a channel.
type capturingStrategy struct {
	mu      sync.Mutex
	entries []logEntry
	logs    chan logEntry
}

func (c *capturingStrategy) add(level, text string) {
	e := logEntry{level: level, text: text}
	c.mu.Lock()
	c.entries = append(c.entries, e)
	c.mu.Unlock()
	select {
	case c.logs <- e:
	default:
	}
}

func (c *capturingStrategy) Debug(msg string) { c.add("Debug", msg) }
func (c *capturingStrategy) Info(msg string)  { c.add("Info", msg) }
func (c *capturingStrategy) Warn(msg string)  { c.add("Warn", msg) }
func (c *capturingStrategy) Error(msg string) { c.add("Error", msg) }

// waitForLog drains the log channel until an entry of the level containing substr arrives.
func waitForLog(t *testing.T, c *capturingStrategy, level, substr string) {
	t.Helper()
	timeout := time.After(safetyTimeout)
	for {
		select {
		case e := <-c.logs:
			if e.level == level && strings.Contains(e.text, substr) {
				return
			}
		case <-timeout:
			t.Fatalf("timed out waiting for %s log containing %q", level, substr)
		}
	}
}

type harness struct {
	bot         *fakeBotService
	media       *fakeMediaService
	log         *capturingStrategy
	ctrl        *controller.BotController
	botEvents   chan entity.BotEvent
	mediaEvents chan mediaEntity.MediaEvent
}

func newController(t *testing.T) *harness {
	t.Helper()
	botEvents := make(chan entity.BotEvent, 64)
	mediaEvents := make(chan mediaEntity.MediaEvent, 64)
	h := &harness{
		bot:         &fakeBotService{recorder: newRecorder(), events: botEvents, errs: map[string]error{}},
		media:       &fakeMediaService{recorder: newRecorder(), events: mediaEvents, exists: map[string]bool{}},
		log:         &capturingStrategy{logs: make(chan logEntry, 256)},
		botEvents:   botEvents,
		mediaEvents: mediaEvents,
	}
	h.ctrl = controller.NewBotController(h.bot, h.media, logger.NewLogger([]logger.ILoggerStrategy{h.log}))
	t.Cleanup(func() {
		h.ctrl.Dispose()
		close(botEvents)
		close(mediaEvents)
	})
	return h
}

// started builds a controller and runs Initialize.
func started(t *testing.T) *harness {
	t.Helper()
	h := newController(t)
	h.ctrl.Initialize()
	return h
}

func TestController_Initialize_StartsWorkers(t *testing.T) {
	h := started(t)
	waitFor(t, h.media.calls, "StartWorkers()")
}

func TestController_Dispose_StopsWorkers(t *testing.T) {
	h := newController(t)
	if got := h.media.count("StopWorkers()"); got != 0 {
		t.Fatalf("StopWorkers called %d times before Dispose", got)
	}
	h.ctrl.Dispose()
	if got := h.media.count("StopWorkers()"); got != 1 {
		t.Fatalf("expected StopWorkers once after Dispose, got %d", got)
	}
}

func TestController_RoutesBotEvents(t *testing.T) {
	user := fmt.Sprintf("(%d,%s)", userID, userName)
	group := fmt.Sprintf("(%d,%d,%s)", groupID, userID, userName)

	tests := []struct {
		name string
		evt  entity.BotEvent
		// business is the call awaited on the bot service; empty means the event has no business call
		business string
		// update is the expected update-commands call; empty means none must be recorded
		update string
	}{
		{"DirectGetBotCommands", entity.DirectGetBotCommands{UserID: userID, UserName: userName},
			"GetDirectCommands" + user, "UpdateCommandsForUser" + user},
		{"GetServerLoad", entity.GetServerLoad{UserID: userID, UserName: userName},
			"GetServerLoad" + user, "UpdateCommandsForUser" + user},
		{"GetAllGroups", entity.GetAllGroups{UserID: userID, UserName: userName},
			"GetAllGroups" + user, "UpdateCommandsForUser" + user},
		{"DeleteGroup", entity.DeleteGroup{GroupID: groupID, UserID: userID, UserName: userName},
			"DeleteGroup" + group, "UpdateCommandsForUser" + user},
		{"ErrorDirect", entity.ErrorDirect{UserID: userID, UserName: userName, Message: "boom"},
			fmt.Sprintf("HandleDirectError(%d,%s,boom)", userID, userName), ""},
		{"GroupGetBotCommands", entity.GroupGetBotCommands{GroupID: groupID, UserID: userID, UserName: userName},
			"GetGroupCommands" + group, "UpdateCommandsForGroupUser" + group},
		{"ActivateGroup", entity.ActivateGroup{GroupID: groupID, UserID: userID, UserName: userName},
			"ActivateGroup" + group, "UpdateCommandsForGroupUser" + group},
		{"DeactivateGroup", entity.DeactivateGroup{GroupID: groupID, UserID: userID, UserName: userName},
			"DeactivateGroup" + group, "UpdateCommandsForGroupUser" + group},
		{"ErrorGroup", entity.ErrorGroup{GroupID: groupID, Message: "boom"},
			fmt.Sprintf("HandleGroupError(%d,boom)", groupID), ""},
		{"StartBot", entity.StartBot{UserID: userID, UserName: userName},
			"GetDirectCommands" + user, ""},
		{"GetResource", entity.GetResource{GroupID: groupID, Link: link},
			fmt.Sprintf("LoadResource(%d,%s)", groupID, link), ""},
		{"IgnoreCommandDirect", entity.IgnoreCommand{UserID: userID, UserName: userName, GroupID: 0, Command: "/x"},
			"", "UpdateCommandsForUser" + user},
		{"IgnoreCommandGroup", entity.IgnoreCommand{UserID: userID, UserName: userName, GroupID: groupID, Command: "/x"},
			"", "UpdateCommandsForGroupUser" + group},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := started(t)
			h.botEvents <- tc.evt

			if tc.business != "" {
				// Update-commands runs before the business call in the same goroutine, so once
				// the business call is observed the update call is recorded or never will be.
				waitFor(t, h.bot.calls, tc.business)
			} else {
				// IgnoreCommand has no business call; the update call is the positive signal.
				waitFor(t, h.bot.calls, tc.update)
			}

			updates := 0
			for _, c := range h.bot.all() {
				if strings.HasPrefix(c, "UpdateCommands") {
					updates++
					if c != tc.update {
						t.Errorf("unexpected update call %q, want %q", c, tc.update)
					}
				}
			}
			switch {
			case tc.update == "" && updates != 0:
				t.Errorf("expected no update-commands call, got %d", updates)
			case tc.update != "" && updates != 1:
				t.Errorf("expected exactly one update-commands call %q, got %d", tc.update, updates)
			}
		})
	}
}

func TestController_NilBotEvent_DoesNotBreakRouting(t *testing.T) {
	h := started(t)
	h.botEvents <- nil
	// Positive control: the controller keeps routing after the unknown (nil) event.
	h.botEvents <- entity.StartBot{UserID: userID, UserName: userName}
	waitFor(t, h.bot.calls, fmt.Sprintf("GetDirectCommands(%d,%s)", userID, userName))
}

func TestController_GetResource_SkipsExistingTask(t *testing.T) {
	t.Run("task does not exist so the resource is loaded and processed", func(t *testing.T) {
		h := started(t)
		h.bot.setLoadResource(func(int64, string) (int, bool, error) { return 77, true, nil })

		h.botEvents <- entity.GetResource{GroupID: groupID, Link: link}

		waitFor(t, h.media.calls, fmt.Sprintf("IsTaskExistsForGroup(%s,%d)", link, groupID))
		waitFor(t, h.bot.calls, fmt.Sprintf("LoadResource(%d,%s)", groupID, link))
		waitFor(t, h.media.calls, fmt.Sprintf("ProcessMedia(%s,%d,77)", link, groupID))
	})

	t.Run("task exists so the duplicate is skipped (supplementary)", func(t *testing.T) {
		h := started(t)
		const dup = "https://example.com/v/dup"
		const other = "https://example.com/v/other"
		h.media.setExists(dup, true)
		h.bot.setLoadResource(func(int64, string) (int, bool, error) { return 5, true, nil })

		h.botEvents <- entity.GetResource{GroupID: groupID, Link: dup}
		waitFor(t, h.media.calls, fmt.Sprintf("IsTaskExistsForGroup(%s,%d)", dup, groupID))
		if h.bot.hasPrefix(fmt.Sprintf("LoadResource(%d,%s)", groupID, dup)) {
			t.Errorf("LoadResource called for an already existing task")
		}

		// Positive control: a non-duplicate link still flows through.
		h.botEvents <- entity.GetResource{GroupID: groupID, Link: other}
		waitFor(t, h.media.calls, fmt.Sprintf("ProcessMedia(%s,%d,5)", other, groupID))
		if h.media.hasPrefix(fmt.Sprintf("ProcessMedia(%s,", dup)) {
			t.Errorf("ProcessMedia called for an already existing task")
		}
	})
}

func TestController_GetResource_LoadResourceError(t *testing.T) {
	const bad = "https://example.com/v/bad"
	const good = "https://example.com/v/good"
	h := started(t)
	h.bot.setLoadResource(func(_ int64, l string) (int, bool, error) {
		if l == bad {
			return 9, true, errors.New("load failed")
		}
		return 5, true, nil
	})

	h.botEvents <- entity.GetResource{GroupID: groupID, Link: bad}
	waitFor(t, h.bot.calls, fmt.Sprintf("LoadResource(%d,%s)", groupID, bad))

	// Success sibling: ProcessMedia must still be reached for a loadable link.
	h.botEvents <- entity.GetResource{GroupID: groupID, Link: good}
	waitFor(t, h.media.calls, fmt.Sprintf("ProcessMedia(%s,%d,5)", good, groupID))
	if h.media.hasPrefix(fmt.Sprintf("ProcessMedia(%s,", bad)) {
		t.Errorf("ProcessMedia called after LoadResource error")
	}
}

func TestController_GetResource_CannotProcess(t *testing.T) {
	const blocked = "https://example.com/v/blocked"
	const good = "https://example.com/v/good"
	h := started(t)
	h.bot.setLoadResource(func(_ int64, l string) (int, bool, error) {
		if l == blocked {
			return 9, false, nil
		}
		return 5, true, nil
	})

	h.botEvents <- entity.GetResource{GroupID: groupID, Link: blocked}
	waitFor(t, h.bot.calls, fmt.Sprintf("LoadResource(%d,%s)", groupID, blocked))

	// Success sibling: ProcessMedia must still be reached when canProcess is true.
	h.botEvents <- entity.GetResource{GroupID: groupID, Link: good}
	waitFor(t, h.media.calls, fmt.Sprintf("ProcessMedia(%s,%d,5)", good, groupID))
	if h.media.hasPrefix(fmt.Sprintf("ProcessMedia(%s,", blocked)) {
		t.Errorf("ProcessMedia called although canProcess was false")
	}
}

func TestController_NilMediaEvent_LogsWarning(t *testing.T) {
	h := started(t)
	h.mediaEvents <- nil
	waitForLog(t, h.log, "Warn", "Unknown media event type")
}

func TestController_MediaEvents(t *testing.T) {
	const messageID = 5
	tests := []struct {
		name    string
		method  string
		evt     mediaEntity.MediaEvent
		call    string
		receive string
	}{
		{"UploadStarted", "HandleMediaUploadStarted",
			mediaEntity.MediaUploadStarted{GroupID: groupID, MessageID: messageID},
			fmt.Sprintf("HandleMediaUploadStarted(%d,%d)", groupID, messageID),
			"Received upload started event"},
		{"ProcessSuccess", "HandleMediaProcessSuccess",
			mediaEntity.MediaProcessSuccess{GroupID: groupID, MessageID: messageID},
			fmt.Sprintf("HandleMediaProcessSuccess(%d,%d)", groupID, messageID),
			"Received media success event"},
		{"ProcessFailure", "HandleMediaProcessFailure",
			mediaEntity.MediaProcessFailure{GroupID: groupID, MessageID: messageID, ErrorMessage: "oops"},
			fmt.Sprintf("HandleMediaProcessFailure(%d,%d,oops)", groupID, messageID),
			"Received media failure event"},
	}

	for _, tc := range tests {
		t.Run(tc.name+"/success", func(t *testing.T) {
			h := started(t)
			h.mediaEvents <- tc.evt
			waitFor(t, h.bot.calls, tc.call)
			waitForLog(t, h.log, "Debug", tc.receive)
			waitForLog(t, h.log, "Debug", tc.method+" completed successfully")
		})

		t.Run(tc.name+"/error", func(t *testing.T) {
			h := started(t)
			h.bot.setErr(tc.method, errors.New("service exploded"))
			h.mediaEvents <- tc.evt
			waitFor(t, h.bot.calls, tc.call)
			waitForLog(t, h.log, "Error", tc.method+" failed: service exploded")
		})
	}
}

func TestController_InlineQuery_CallsServiceOnly(t *testing.T) {
	h := started(t)
	h.botEvents <- entity.InlineQueryReceived{QueryID: "q1", UserID: userID, UserName: userName, Text: "t", Link: link}
	waitFor(t, h.bot.calls, fmt.Sprintf("HandleInlineQuery(q1,%s,%s)", userName, link))

	// Positive control: the loop keeps routing, so the absence checks below are meaningful.
	h.botEvents <- entity.StartBot{UserID: userID, UserName: userName}
	waitFor(t, h.bot.calls, fmt.Sprintf("GetDirectCommands(%d,%s)", userID, userName))

	if h.media.hasPrefix("ProcessInlineMedia") {
		t.Errorf("ProcessInlineMedia called for an inline query")
	}
	if h.bot.hasPrefix("UpdateCommands") {
		t.Errorf("update-commands called for an inline query")
	}
}

func TestController_InlineResultChosen_Routing(t *testing.T) {
	const okLink = "https://example.com/v/ok"
	process := fmt.Sprintf("ProcessInlineMedia(%s,m1)", link)
	control := fmt.Sprintf("ProcessInlineMedia(%s,ctl)", okLink)

	tests := []struct {
		name            string
		canProcess      bool
		err             error
		inlineMessageID string
		wantProcess     bool
		wantErrLog      string
	}{
		{"can process", true, nil, "m1", true, ""},
		{"cannot process", false, nil, "m1", false, ""},
		{"cannot process cached result", false, nil, "", false, ""},
		{"service error", false, errors.New("choose failed"), "m1", false, "HandleInlineResultChosen failed: choose failed"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := started(t)
			h.bot.setChosen(func(_, _, _, l string) (bool, error) {
				if l == okLink {
					return true, nil
				}
				return tc.canProcess, tc.err
			})

			h.botEvents <- entity.InlineResultChosen{ResultID: "r1", InlineMessageID: tc.inlineMessageID, UserID: userID, UserName: userName, Query: link, Link: link}
			waitFor(t, h.bot.calls, fmt.Sprintf("HandleInlineResultChosen(r1,%s,%s,%s)", tc.inlineMessageID, userName, link))

			if tc.wantProcess {
				waitFor(t, h.media.calls, process)
			}
			if tc.wantErrLog != "" {
				waitForLog(t, h.log, "Error", tc.wantErrLog)
			}

			// Positive control: a later chosen result is processed, so earlier events are done.
			h.botEvents <- entity.InlineResultChosen{ResultID: "r2", InlineMessageID: "ctl", UserID: userID, UserName: userName, Query: okLink, Link: okLink}
			waitFor(t, h.media.calls, control)

			if got := h.media.count(process); tc.wantProcess && got != 1 {
				t.Errorf("expected %s exactly once, got %d", process, got)
			} else if !tc.wantProcess && got != 0 {
				t.Errorf("unexpected %s, got %d calls", process, got)
			}
			if !tc.wantProcess && h.media.hasPrefix(fmt.Sprintf("ProcessInlineMedia(%s,%s)", link, tc.inlineMessageID)) {
				t.Errorf("ProcessInlineMedia called although the chosen result must not be processed")
			}
			if tc.wantErrLog == "" {
				h.log.mu.Lock()
				defer h.log.mu.Unlock()
				for _, e := range h.log.entries {
					if e.level == "Error" {
						t.Errorf("unexpected Error log %q", e.text)
					}
				}
			}
		})
	}
}

func TestController_InlineResultChosen_ProcessError_CallsFailure(t *testing.T) {
	failure := fmt.Sprintf("HandleInlineMediaFailure(m1,%s)", mediaService.ErrInlineQueueFull.Error())

	t.Run("queue full", func(t *testing.T) {
		h := started(t)
		h.bot.setChosen(func(_, _, _, _ string) (bool, error) { return true, nil })
		h.media.setProcessErr(mediaService.ErrInlineQueueFull)

		h.botEvents <- entity.InlineResultChosen{ResultID: "r1", InlineMessageID: "m1", UserID: userID, UserName: userName, Query: link, Link: link}
		waitFor(t, h.bot.calls, failure)
		waitForLog(t, h.log, "Error", "ProcessInlineMedia failed:")
	})

	t.Run("generic error", func(t *testing.T) {
		h := started(t)
		h.bot.setChosen(func(_, _, _, _ string) (bool, error) { return true, nil })
		h.media.setProcessErr(errors.New("boom"))

		h.botEvents <- entity.InlineResultChosen{ResultID: "r1", InlineMessageID: "m1", UserID: userID, UserName: userName, Query: link, Link: link}
		waitFor(t, h.bot.calls, "HandleInlineMediaFailure(m1,boom)")
		waitForLog(t, h.log, "Error", "ProcessInlineMedia failed: boom")
	})

	t.Run("failure handler also errors", func(t *testing.T) {
		h := started(t)
		h.bot.setChosen(func(_, _, _, _ string) (bool, error) { return true, nil })
		h.media.setProcessErr(errors.New("boom"))
		h.bot.setErr("HandleInlineMediaFailure", errors.New("edit failed"))

		h.botEvents <- entity.InlineResultChosen{ResultID: "r1", InlineMessageID: "m1", UserID: userID, UserName: userName, Query: link, Link: link}
		waitFor(t, h.bot.calls, "HandleInlineMediaFailure(m1,boom)")
		waitForLog(t, h.log, "Error", "HandleInlineMediaFailure failed: edit failed")
	})

	t.Run("success does not call failure (supplementary)", func(t *testing.T) {
		h := started(t)
		h.bot.setChosen(func(_, _, _, _ string) (bool, error) { return true, nil })

		h.botEvents <- entity.InlineResultChosen{ResultID: "r1", InlineMessageID: "m1", UserID: userID, UserName: userName, Query: link, Link: link}
		waitFor(t, h.media.calls, fmt.Sprintf("ProcessInlineMedia(%s,m1)", link))
		// Positive control: a later event is routed, so the earlier one has finished.
		h.botEvents <- entity.StartBot{UserID: userID, UserName: userName}
		waitFor(t, h.bot.calls, fmt.Sprintf("GetDirectCommands(%d,%s)", userID, userName))
		if h.bot.hasPrefix("HandleInlineMediaFailure") {
			t.Errorf("HandleInlineMediaFailure called although ProcessInlineMedia succeeded")
		}
	})
}

func TestController_InlineMedia_Events(t *testing.T) {
	tests := []struct {
		name   string
		method string
		evt    mediaEntity.MediaEvent
		call   string
	}{
		{"ReadyVideo", "HandleInlineMediaReady",
			mediaEntity.MediaInlineReady{InlineMessageID: "m1", Link: link, FileID: "F1", Kind: mediaEntity.MediaTypeVideo},
			fmt.Sprintf("HandleInlineMediaReady(m1,%s,F1,video)", link)},
		{"ReadyPhoto", "HandleInlineMediaReady",
			mediaEntity.MediaInlineReady{InlineMessageID: "m1", Link: link, FileID: "F1", Kind: mediaEntity.MediaTypePhoto},
			fmt.Sprintf("HandleInlineMediaReady(m1,%s,F1,photo)", link)},
		{"Failure", "HandleInlineMediaFailure",
			mediaEntity.MediaInlineFailure{InlineMessageID: "m1", ErrorMessage: "oops"},
			"HandleInlineMediaFailure(m1,oops)"},
	}

	for _, tc := range tests {
		t.Run(tc.name+"/success", func(t *testing.T) {
			h := started(t)
			h.mediaEvents <- tc.evt
			waitFor(t, h.bot.calls, tc.call)
			waitForLog(t, h.log, "Debug", tc.method+" completed successfully")

			// Positive control: the unknown-event path still warns, so a missing warning is meaningful.
			h.mediaEvents <- nil
			waitForLog(t, h.log, "Warn", "Unknown media event type")
			h.log.mu.Lock()
			defer h.log.mu.Unlock()
			warns := 0
			for _, e := range h.log.entries {
				if e.level == "Warn" && strings.Contains(e.text, "Unknown media event type") {
					warns++
				}
			}
			if warns != 1 {
				t.Errorf("expected exactly one unknown-event warning (from the control), got %d", warns)
			}
		})

		t.Run(tc.name+"/error", func(t *testing.T) {
			h := started(t)
			h.bot.setErr(tc.method, errors.New("service exploded"))
			h.mediaEvents <- tc.evt
			waitFor(t, h.bot.calls, tc.call)
			waitForLog(t, h.log, "Error", tc.method+" failed: service exploded")
		})
	}
}

func TestController_InlineErrors_NotSentToChat(t *testing.T) {
	h := started(t)
	h.bot.setErr("HandleInlineQuery", errors.New("query failed"))
	h.botEvents <- entity.InlineQueryReceived{QueryID: "q1", UserID: userID, UserName: userName, Text: "t", Link: link}
	waitForLog(t, h.log, "Error", "HandleInlineQuery failed: query failed")

	for _, prefix := range []string{"HandleDirectError", "HandleGroupError", "UpdateCommands"} {
		if h.bot.hasPrefix(prefix) {
			t.Errorf("unexpected %s call for an inline error", prefix)
		}
	}
}

func TestController_InlineResultChosen_BlockedProcessDoesNotBlockQueries(t *testing.T) {
	h := started(t)
	release := make(chan struct{})
	h.media.setProcessBlock(release)
	h.bot.setChosen(func(_, _, _, _ string) (bool, error) { return true, nil })
	// Registered after started, so it runs before the controller Dispose and the channel close.
	t.Cleanup(func() { close(release) })

	h.botEvents <- entity.InlineResultChosen{ResultID: "r1", InlineMessageID: "m1", UserID: userID, UserName: userName, Query: link, Link: link}
	waitFor(t, h.media.calls, fmt.Sprintf("ProcessInlineMedia(%s,m1)", link))

	h.botEvents <- entity.InlineQueryReceived{QueryID: "q1", UserID: userID, UserName: userName, Text: "t", Link: link}
	waitFor(t, h.bot.calls, fmt.Sprintf("HandleInlineQuery(q1,%s,%s)", userName, link))
}
