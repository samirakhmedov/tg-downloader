package service_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tg-downloader/env"
	"tg-downloader/src/core"
	"tg-downloader/src/core/logger"
	botEntity "tg-downloader/src/features/bot/domain/entity"
	botRepo "tg-downloader/src/features/bot/domain/repository"
	"tg-downloader/src/features/media/data/service"
	"tg-downloader/src/features/media/domain/entity"
	iMediaRepo "tg-downloader/src/features/media/domain/repository"
	iMediaService "tg-downloader/src/features/media/domain/service"
)

// --- Logger helper ---

func newTestLogger() *logger.Logger {
	return logger.NewLogger([]logger.ILoggerStrategy{logger.NewDebugLoggerStrategy(false)})
}

// --- Mock implementations ---

// mockTaskRepository is a minimal ITaskRepository that returns tasks in order.
type mockTaskRepository struct {
	tasks         []*botEntity.Task
	nextIndex     int
	markedIDs     []int
	markShouldErr bool
}

func (m *mockTaskRepository) CreateTask(link string, groupID int64, messageID int) (*botEntity.Task, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *mockTaskRepository) GetNextTask() (*botEntity.Task, error) {
	if m.nextIndex >= len(m.tasks) {
		return nil, fmt.Errorf("no more tasks")
	}
	task := m.tasks[m.nextIndex]
	m.nextIndex++
	return task, nil
}

func (m *mockTaskRepository) MarkTaskInProgress(id int) error {
	if m.markShouldErr {
		return fmt.Errorf("mark error")
	}
	m.markedIDs = append(m.markedIDs, id)
	return nil
}

func (m *mockTaskRepository) DeleteTask(id int) error {
	return nil
}

func (m *mockTaskRepository) FindTaskByLink(link string) (*botEntity.Task, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *mockTaskRepository) AddGroupToTask(taskID int, groupID int64, messageID int) error {
	return fmt.Errorf("not implemented")
}

// Ensure mockTaskRepository implements ITaskRepository.
var _ botRepo.ITaskRepository = (*mockTaskRepository)(nil)

// mockDownloadRepository is a configurable IMediaDownloadRepository stub.
type mockDownloadRepository struct {
	validateResult        bool
	validatePlatform      entity.PlatformInfo
	validateErr           error
	downloadResult        *entity.DownloadResult
	downloadErr           error
	createFileInOutputDir bool
	filesToCreate         []string // list of filenames to create (e.g., "image.jpg", "clip.mp4")

	mu            sync.Mutex
	downloadCalls int
	lastOutputDir string
	release       chan struct{} // when non-nil, DownloadMedia blocks until it is closed
	fileSize      int64         // when > 0, the first created file is truncated to this size
}

// calls returns how many times DownloadMedia was invoked.
func (m *mockDownloadRepository) calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.downloadCalls
}

// outputDir returns the output directory passed to the latest DownloadMedia call.
func (m *mockDownloadRepository) outputDir() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastOutputDir
}

func (m *mockDownloadRepository) ValidateURL(url string) (bool, entity.PlatformInfo, error) {
	return m.validateResult, m.validatePlatform, m.validateErr
}

func (m *mockDownloadRepository) DownloadMedia(url string, outputDir string, platform entity.PlatformInfo) (*entity.DownloadResult, error) {
	m.mu.Lock()
	m.downloadCalls++
	m.lastOutputDir = outputDir
	release := m.release
	m.mu.Unlock()
	if release != nil {
		<-release
	}
	if m.downloadErr != nil {
		return m.downloadResult, m.downloadErr
	}
	if len(m.filesToCreate) > 0 {
		for i, name := range m.filesToCreate {
			filePath := filepath.Join(outputDir, name)
			os.WriteFile(filePath, []byte("fake content"), 0644)
			// Stagger modification times so ClassifyOutputDir ordering is deterministic
			modTime := time.Now().Add(time.Duration(i) * time.Second)
			os.Chtimes(filePath, modTime, modTime)
		}
		if m.fileSize > 0 {
			os.Truncate(filepath.Join(outputDir, m.filesToCreate[0]), m.fileSize)
		}
		result := *m.downloadResult
		result.FilePath = filepath.Join(outputDir, m.filesToCreate[0])
		return &result, nil
	}
	if m.createFileInOutputDir {
		filePath := filepath.Join(outputDir, "test-video.mp4")
		os.WriteFile(filePath, []byte("fake video content"), 0644)
		result := *m.downloadResult
		result.FilePath = filePath
		return &result, nil
	}
	return m.downloadResult, nil
}

// Ensure mockDownloadRepository implements IMediaDownloadRepository.
var _ iMediaRepo.IMediaDownloadRepository = (*mockDownloadRepository)(nil)

// mockMediaUploadRepository is a configurable IMediaUploadRepository stub.
type mockMediaUploadRepository struct {
	uploadVideoCalls int
	uploadPhotoCalls int
	uploadAlbumCalls int
	lastAlbumItems   []entity.MediaItem
	videoErr         error
	photoErr         error
	albumErr         error

	mu               sync.Mutex
	videoFileID      string
	photoFileID      string
	fileIDVideoCalls int
	fileIDPhotoCalls int
	lastChatID       int64
}

func (m *mockMediaUploadRepository) UploadVideo(ctx context.Context, filePath string, groupID int64) error {
	m.uploadVideoCalls++
	return m.videoErr
}

func (m *mockMediaUploadRepository) UploadPhoto(ctx context.Context, filePath string, groupID int64) error {
	m.uploadPhotoCalls++
	return m.photoErr
}

func (m *mockMediaUploadRepository) UploadAlbum(ctx context.Context, items []entity.MediaItem, groupID int64) error {
	m.uploadAlbumCalls++
	m.lastAlbumItems = items
	return m.albumErr
}

func (m *mockMediaUploadRepository) UploadVideoWithFileID(ctx context.Context, filePath string, chatID int64) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fileIDVideoCalls++
	m.lastChatID = chatID
	return m.videoFileID, m.videoErr
}

func (m *mockMediaUploadRepository) UploadPhotoWithFileID(ctx context.Context, filePath string, chatID int64) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fileIDPhotoCalls++
	m.lastChatID = chatID
	return m.photoFileID, m.photoErr
}

// fileIDCalls returns the with-file-id upload counters and the latest chat id.
func (m *mockMediaUploadRepository) fileIDCalls() (video, photo int, chatID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.fileIDVideoCalls, m.fileIDPhotoCalls, m.lastChatID
}

// Ensure mockMediaUploadRepository implements IMediaUploadRepository.
var _ iMediaRepo.IMediaUploadRepository = (*mockMediaUploadRepository)(nil)

// newTestEnvWithWorkerCount builds a minimal env.TGDownloader with the given worker count.
func newTestEnvWithWorkerCount(workerCount int) env.TGDownloader {
	return env.TGDownloader{
		WorkerConfiguration: env.WorkerConfiguration{
			WorkerCount:         workerCount,
			TaskPollingInterval: 60, // long interval so ticker never fires during test
		},
		VideoDownloaderConfiguration: env.VideoDownloaderConfiguration{
			DownloadTimeoutSeconds: 300,
			UploadTimeoutSeconds:   300,
		},
	}
}

// --- ClassifyDownloadError tests ---

func TestClassifyDownloadErrorNil(t *testing.T) {
	got := service.ClassifyDownloadError(nil)
	want := "Download failed. Please try again later."
	if got != want {
		t.Errorf("ClassifyDownloadError(nil) = %q, want %q", got, want)
	}
}

func TestClassifyDownloadErrorPrivateVideo(t *testing.T) {
	err := errors.New("ERROR: Private video. Sign in if you have access to it.")
	got := service.ClassifyDownloadError(err)
	want := "This video is private and cannot be downloaded."
	if got != want {
		t.Errorf("ClassifyDownloadError(%q) = %q, want %q", err, got, want)
	}
}

func TestClassifyDownloadErrorUnsupportedURL(t *testing.T) {
	err := errors.New("ERROR: Unsupported URL: https://example.com/video")
	got := service.ClassifyDownloadError(err)
	want := "This URL is not supported."
	if got != want {
		t.Errorf("ClassifyDownloadError(%q) = %q, want %q", err, got, want)
	}
}

func TestClassifyDownloadErrorNetworkError(t *testing.T) {
	err := errors.New("socket.gaierror: [Errno -2] Temporary failure in name resolution")
	got := service.ClassifyDownloadError(err)
	want := "Download failed due to a network error. Please try again."
	if got != want {
		t.Errorf("ClassifyDownloadError(%q) = %q, want %q", err, got, want)
	}
}

func TestClassifyDownloadErrorGeneric(t *testing.T) {
	err := errors.New("some unknown unexpected error from yt-dlp")
	got := service.ClassifyDownloadError(err)
	want := "Download failed. Please try again later."
	if got != want {
		t.Errorf("ClassifyDownloadError(%q) = %q, want %q", err, got, want)
	}
}

func TestClassifyDownloadErrorTimeout(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{"string match", errors.New("download failed: context deadline exceeded")},
		{"wrapped context error", fmt.Errorf("wrapped: %w", context.DeadlineExceeded)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := service.ClassifyDownloadError(tt.err)
			want := "Download timed out. Please try again later."
			if got != want {
				t.Errorf("ClassifyDownloadError(%q) = %q, want %q", tt.err, got, want)
			}
		})
	}
}

// --- TestScheduleStopsWhenQueueFull ---
func TestScheduleStopsWhenQueueFull(t *testing.T) {
	tasks := []*botEntity.Task{
		{ID: 1, Link: "https://example.com/1", GroupIDs: []int64{100}, StatusMessageIDs: map[int64]int{100: 1}},
		{ID: 2, Link: "https://example.com/2", GroupIDs: []int64{100}, StatusMessageIDs: map[int64]int{100: 2}},
		{ID: 3, Link: "https://example.com/3", GroupIDs: []int64{100}, StatusMessageIDs: map[int64]int{100: 3}},
	}

	taskRepo := &mockTaskRepository{tasks: tasks}

	// WorkerCount=1 means taskQueue capacity=1
	cfg := newTestEnvWithWorkerCount(1)

	svc := service.NewMediaService(
		cfg,
		taskRepo,
		&mockDownloadRepository{},
		&mockMediaUploadRepository{},
		newTestLogger(),
	)

	svc.ScheduleAvailableTasks()

	// Tasks 1 and 2 should be marked in_progress; task 3 must NOT be marked.
	if len(taskRepo.markedIDs) != 2 {
		t.Errorf("expected 2 tasks marked in_progress (tasks 1+2), got %d (marked IDs: %v)", len(taskRepo.markedIDs), taskRepo.markedIDs)
	}
	for _, id := range taskRepo.markedIDs {
		if id == 3 {
			t.Errorf("task 3 must NOT be marked in_progress — loop should have stopped before reaching it")
		}
	}
}

// --- Temp dir cleanup tests ---

func TestProcessTaskTempDirCleanup(t *testing.T) {
	downloadMock := &mockDownloadRepository{
		validateResult:        true,
		validatePlatform:      entity.PlatformInfo{Name: "Test"},
		downloadResult:        &entity.DownloadResult{Success: true, FileName: "test.mp4", FileSize: 1024},
		createFileInOutputDir: true,
	}
	mediaUploadMock := &mockMediaUploadRepository{}

	tasks := []*botEntity.Task{
		{ID: 1, Link: "https://example.com/video", GroupIDs: []int64{100}, StatusMessageIDs: map[int64]int{100: 1}},
	}
	taskRepo := &mockTaskRepository{tasks: tasks}
	cfg := newTestEnvWithWorkerCount(1)

	svc := service.NewMediaService(cfg, taskRepo, downloadMock, mediaUploadMock, newTestLogger())
	svc.StartWorkers()
	svc.ScheduleAvailableTasks()

	// Give worker time to process
	time.Sleep(500 * time.Millisecond)
	svc.StopWorkers()

	// Verify: no temp directories matching tg-dl-* pattern remain in OS temp dir
	matches, _ := filepath.Glob(filepath.Join(os.TempDir(), "tg-dl-*"))
	if len(matches) > 0 {
		t.Errorf("expected no tg-dl-* temp directories after successful processTask, found: %v", matches)
	}
}

func TestProcessTaskTempDirCleanedOnDownloadFailure(t *testing.T) {
	downloadMock := &mockDownloadRepository{
		validateResult:   true,
		validatePlatform: entity.PlatformInfo{Name: "Test"},
		downloadResult:   &entity.DownloadResult{Success: false, Error: errors.New("download failed")},
		downloadErr:      errors.New("download failed"),
	}
	mediaUploadMock := &mockMediaUploadRepository{}

	tasks := []*botEntity.Task{
		{ID: 1, Link: "https://example.com/video", GroupIDs: []int64{100}, StatusMessageIDs: map[int64]int{100: 1}},
	}
	taskRepo := &mockTaskRepository{tasks: tasks}
	cfg := newTestEnvWithWorkerCount(1)

	svc := service.NewMediaService(cfg, taskRepo, downloadMock, mediaUploadMock, newTestLogger())
	svc.StartWorkers()
	svc.ScheduleAvailableTasks()

	time.Sleep(500 * time.Millisecond)
	svc.StopWorkers()

	matches, _ := filepath.Glob(filepath.Join(os.TempDir(), "tg-dl-*"))
	if len(matches) > 0 {
		t.Errorf("expected no tg-dl-* temp directories after download failure, found: %v", matches)
	}
}

func TestUploadFailureLeavesNoTempFiles(t *testing.T) {
	downloadMock := &mockDownloadRepository{
		validateResult:        true,
		validatePlatform:      entity.PlatformInfo{Name: "Test"},
		downloadResult:        &entity.DownloadResult{Success: true, FileName: "test.mp4", FileSize: 1024},
		createFileInOutputDir: true,
	}
	mediaUploadMock := &mockMediaUploadRepository{videoErr: errors.New("upload failed: connection timeout")}

	tasks := []*botEntity.Task{
		{ID: 1, Link: "https://example.com/video", GroupIDs: []int64{100}, StatusMessageIDs: map[int64]int{100: 1}},
	}
	taskRepo := &mockTaskRepository{tasks: tasks}
	cfg := newTestEnvWithWorkerCount(1)

	svc := service.NewMediaService(cfg, taskRepo, downloadMock, mediaUploadMock, newTestLogger())
	svc.StartWorkers()
	svc.ScheduleAvailableTasks()

	time.Sleep(500 * time.Millisecond)
	svc.StopWorkers()

	matches, _ := filepath.Glob(filepath.Join(os.TempDir(), "tg-dl-*"))
	if len(matches) > 0 {
		t.Errorf("expected no tg-dl-* temp directories after upload failure, found: %v", matches)
	}
}

// --- Routing tests ---

func TestProcessTaskSingleImageRoute(t *testing.T) {
	downloadMock := &mockDownloadRepository{
		validateResult:   true,
		validatePlatform: entity.PlatformInfo{Name: "Instagram Posts"},
		downloadResult:   &entity.DownloadResult{Success: true, FileName: "photo.jpg", FileSize: 1024},
		filesToCreate:    []string{"photo.jpg"},
	}
	mediaUploadMock := &mockMediaUploadRepository{}

	tasks := []*botEntity.Task{
		{ID: 1, Link: "https://instagram.com/p/abc123", GroupIDs: []int64{100}, StatusMessageIDs: map[int64]int{100: 1}},
	}
	taskRepo := &mockTaskRepository{tasks: tasks}
	cfg := newTestEnvWithWorkerCount(1)

	svc := service.NewMediaService(cfg, taskRepo, downloadMock, mediaUploadMock, newTestLogger())
	svc.StartWorkers()
	svc.ScheduleAvailableTasks()

	time.Sleep(500 * time.Millisecond)
	svc.StopWorkers()

	if mediaUploadMock.uploadPhotoCalls != 1 {
		t.Errorf("expected 1 UploadPhoto call, got %d", mediaUploadMock.uploadPhotoCalls)
	}
	if mediaUploadMock.uploadAlbumCalls != 0 {
		t.Errorf("expected 0 UploadAlbum calls, got %d", mediaUploadMock.uploadAlbumCalls)
	}
	if mediaUploadMock.uploadVideoCalls != 0 {
		t.Errorf("expected 0 UploadVideo calls, got %d", mediaUploadMock.uploadVideoCalls)
	}
}

func TestProcessTaskMultiImageRoute(t *testing.T) {
	downloadMock := &mockDownloadRepository{
		validateResult:   true,
		validatePlatform: entity.PlatformInfo{Name: "Instagram Posts"},
		downloadResult:   &entity.DownloadResult{Success: true, FileName: "slide1.jpg", FileSize: 1024},
		filesToCreate:    []string{"slide1.jpg", "slide2.png", "slide3.webp"},
	}
	mediaUploadMock := &mockMediaUploadRepository{}

	tasks := []*botEntity.Task{
		{ID: 1, Link: "https://instagram.com/p/abc123", GroupIDs: []int64{100}, StatusMessageIDs: map[int64]int{100: 1}},
	}
	taskRepo := &mockTaskRepository{tasks: tasks}
	cfg := newTestEnvWithWorkerCount(1)

	svc := service.NewMediaService(cfg, taskRepo, downloadMock, mediaUploadMock, newTestLogger())
	svc.StartWorkers()
	svc.ScheduleAvailableTasks()

	time.Sleep(500 * time.Millisecond)
	svc.StopWorkers()

	if mediaUploadMock.uploadAlbumCalls != 1 {
		t.Errorf("expected 1 UploadAlbum call, got %d", mediaUploadMock.uploadAlbumCalls)
	}
	if len(mediaUploadMock.lastAlbumItems) != 3 {
		t.Errorf("expected 3 album items, got %d", len(mediaUploadMock.lastAlbumItems))
	}
	if mediaUploadMock.uploadPhotoCalls != 0 {
		t.Errorf("expected 0 UploadPhoto calls, got %d", mediaUploadMock.uploadPhotoCalls)
	}
	if mediaUploadMock.uploadVideoCalls != 0 {
		t.Errorf("expected 0 UploadVideo calls, got %d", mediaUploadMock.uploadVideoCalls)
	}
}

func TestProcessTaskMixedMediaRoute(t *testing.T) {
	downloadMock := &mockDownloadRepository{
		validateResult:   true,
		validatePlatform: entity.PlatformInfo{Name: "Instagram Posts"},
		downloadResult:   &entity.DownloadResult{Success: true, FileName: "photo1.jpg", FileSize: 1024},
		filesToCreate:    []string{"photo1.jpg", "clip.mp4", "photo2.webp"},
	}
	mediaUploadMock := &mockMediaUploadRepository{}

	tasks := []*botEntity.Task{
		{ID: 1, Link: "https://instagram.com/p/abc123", GroupIDs: []int64{100}, StatusMessageIDs: map[int64]int{100: 1}},
	}
	taskRepo := &mockTaskRepository{tasks: tasks}
	cfg := newTestEnvWithWorkerCount(1)

	svc := service.NewMediaService(cfg, taskRepo, downloadMock, mediaUploadMock, newTestLogger())
	svc.StartWorkers()
	svc.ScheduleAvailableTasks()

	time.Sleep(500 * time.Millisecond)
	svc.StopWorkers()

	if mediaUploadMock.uploadAlbumCalls != 1 {
		t.Errorf("expected 1 UploadAlbum call, got %d", mediaUploadMock.uploadAlbumCalls)
	}
	if len(mediaUploadMock.lastAlbumItems) != 3 {
		t.Errorf("expected 3 album items, got %d", len(mediaUploadMock.lastAlbumItems))
	}
	if mediaUploadMock.uploadPhotoCalls != 0 {
		t.Errorf("expected 0 UploadPhoto calls, got %d", mediaUploadMock.uploadPhotoCalls)
	}
	if mediaUploadMock.uploadVideoCalls != 0 {
		t.Errorf("expected 0 UploadVideo calls, got %d", mediaUploadMock.uploadVideoCalls)
	}
}

func TestProcessTaskVideoOnlyRoute(t *testing.T) {
	downloadMock := &mockDownloadRepository{
		validateResult:   true,
		validatePlatform: entity.PlatformInfo{Name: "YouTube"},
		downloadResult:   &entity.DownloadResult{Success: true, FileName: "video.mp4", FileSize: 1024},
		filesToCreate:    []string{"video.mp4"},
	}
	mediaUploadMock := &mockMediaUploadRepository{}

	tasks := []*botEntity.Task{
		{ID: 1, Link: "https://youtube.com/watch?v=abc", GroupIDs: []int64{100}, StatusMessageIDs: map[int64]int{100: 1}},
	}
	taskRepo := &mockTaskRepository{tasks: tasks}
	cfg := newTestEnvWithWorkerCount(1)

	svc := service.NewMediaService(cfg, taskRepo, downloadMock, mediaUploadMock, newTestLogger())
	svc.StartWorkers()
	svc.ScheduleAvailableTasks()

	time.Sleep(500 * time.Millisecond)
	svc.StopWorkers()

	if mediaUploadMock.uploadVideoCalls != 1 {
		t.Errorf("expected 1 UploadVideo call, got %d", mediaUploadMock.uploadVideoCalls)
	}
	if mediaUploadMock.uploadPhotoCalls != 0 {
		t.Errorf("expected 0 UploadPhoto calls, got %d", mediaUploadMock.uploadPhotoCalls)
	}
	if mediaUploadMock.uploadAlbumCalls != 0 {
		t.Errorf("expected 0 UploadAlbum calls, got %d", mediaUploadMock.uploadAlbumCalls)
	}
}

func TestProcessTaskMultiVideoRoute(t *testing.T) {
	downloadMock := &mockDownloadRepository{
		validateResult:   true,
		validatePlatform: entity.PlatformInfo{Name: "Twitter/X"},
		downloadResult:   &entity.DownloadResult{Success: true, FileName: "post #3.mp4", FileSize: 1024},
		filesToCreate:    []string{"post #1.mp4", "post #2.mp4", "post #3.mp4"},
	}
	mediaUploadMock := &mockMediaUploadRepository{}

	tasks := []*botEntity.Task{
		{ID: 1, Link: "https://x.com/user/status/123", GroupIDs: []int64{100}, StatusMessageIDs: map[int64]int{100: 1}},
	}
	taskRepo := &mockTaskRepository{tasks: tasks}
	cfg := newTestEnvWithWorkerCount(1)

	svc := service.NewMediaService(cfg, taskRepo, downloadMock, mediaUploadMock, newTestLogger())
	svc.StartWorkers()
	svc.ScheduleAvailableTasks()

	time.Sleep(500 * time.Millisecond)
	svc.StopWorkers()

	if mediaUploadMock.uploadAlbumCalls != 1 {
		t.Errorf("expected 1 UploadAlbum call, got %d", mediaUploadMock.uploadAlbumCalls)
	}
	if len(mediaUploadMock.lastAlbumItems) != 3 {
		t.Errorf("expected 3 album items, got %d", len(mediaUploadMock.lastAlbumItems))
	}
	if mediaUploadMock.uploadVideoCalls != 0 {
		t.Errorf("expected 0 UploadVideo calls, got %d", mediaUploadMock.uploadVideoCalls)
	}
	if mediaUploadMock.uploadPhotoCalls != 0 {
		t.Errorf("expected 0 UploadPhoto calls, got %d", mediaUploadMock.uploadPhotoCalls)
	}
}

func TestProcessTaskNoFilesFailure(t *testing.T) {
	downloadMock := &mockDownloadRepository{
		validateResult:   true,
		validatePlatform: entity.PlatformInfo{Name: "Test"},
		downloadResult:   &entity.DownloadResult{Success: true},
		// No filesToCreate, no createFileInOutputDir — download produces nothing
	}
	mediaUploadMock := &mockMediaUploadRepository{}

	tasks := []*botEntity.Task{
		{ID: 1, Link: "https://example.com/video", GroupIDs: []int64{100}, StatusMessageIDs: map[int64]int{100: 1}},
	}
	taskRepo := &mockTaskRepository{tasks: tasks}
	cfg := newTestEnvWithWorkerCount(1)

	svc := service.NewMediaService(cfg, taskRepo, downloadMock, mediaUploadMock, newTestLogger())
	svc.StartWorkers()
	svc.ScheduleAvailableTasks()

	time.Sleep(500 * time.Millisecond)
	svc.StopWorkers()

	events := svc.GetMediaEvents()
	select {
	case evt := <-events:
		failure, ok := evt.(entity.MediaProcessFailure)
		if !ok {
			t.Fatalf("expected MediaProcessFailure event, got %T", evt)
		}
		if failure.ErrorMessage == "" {
			t.Error("expected non-empty error message")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected a MediaProcessFailure event but none received")
	}
}

// --- Inline media tests ---

const inlineTestChatID = 4242

// newInlineEnv builds a test env with a cache chat id (nil keeps it unset) and a size cap in MiB.
func newInlineEnv(chatID *int, maxMB int) env.TGDownloader {
	cfg := newTestEnvWithWorkerCount(1)
	cfg.TelegramConfiguration.CacheChatId = chatID
	cfg.VideoDownloaderConfiguration.MaxFileSizeMB = maxMB
	return cfg
}

// nextInlineEvent receives the next media event or fails the test after a timeout.
func nextInlineEvent(t *testing.T, svc *service.MediaService) entity.MediaEvent {
	t.Helper()
	select {
	case evt := <-svc.GetMediaEvents():
		return evt
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a media event")
		return nil
	}
}

func inlineChatID() *int {
	id := inlineTestChatID
	return &id
}

func newInlineService(cfg env.TGDownloader, dl *mockDownloadRepository, up *mockMediaUploadRepository) *service.MediaService {
	return service.NewMediaService(cfg, &mockTaskRepository{}, dl, up, newTestLogger())
}

func inlineVideoMock() *mockDownloadRepository {
	return &mockDownloadRepository{
		validateResult: true,
		downloadResult: &entity.DownloadResult{Success: true},
		filesToCreate:  []string{"clip.mp4"},
	}
}

func expectInlineFailure(t *testing.T, evt entity.MediaEvent, inlineID string) entity.MediaInlineFailure {
	t.Helper()
	failure, ok := evt.(entity.MediaInlineFailure)
	if !ok {
		t.Fatalf("expected MediaInlineFailure, got %T (%+v)", evt, evt)
	}
	if failure.InlineMessageID != inlineID {
		t.Errorf("InlineMessageID = %q, want %q", failure.InlineMessageID, inlineID)
	}
	if failure.ErrorMessage == "" {
		t.Error("expected a non-empty ErrorMessage")
	}
	return failure
}

func TestMediaService_InlineSingleVideoReady(t *testing.T) {
	dl := inlineVideoMock()
	up := &mockMediaUploadRepository{videoFileID: "video-file-id"}
	svc := newInlineService(newInlineEnv(inlineChatID(), 0), dl, up)
	svc.StartWorkers()
	defer svc.StopWorkers()

	if err := svc.ProcessInlineMedia("https://example.com/v/1", "msg-1"); err != nil {
		t.Fatalf("ProcessInlineMedia returned error: %v", err)
	}

	ready, ok := nextInlineEvent(t, svc).(entity.MediaInlineReady)
	if !ok {
		t.Fatal("expected MediaInlineReady")
	}
	if ready.Kind != entity.MediaTypeVideo {
		t.Errorf("Kind = %q, want %q", ready.Kind, entity.MediaTypeVideo)
	}
	if ready.FileID != "video-file-id" {
		t.Errorf("FileID = %q, want %q", ready.FileID, "video-file-id")
	}
	if ready.InlineMessageID != "msg-1" {
		t.Errorf("InlineMessageID = %q, want %q", ready.InlineMessageID, "msg-1")
	}

	videoCalls, photoCalls, chatID := up.fileIDCalls()
	if videoCalls != 1 || photoCalls != 0 {
		t.Errorf("file id uploads video=%d photo=%d, want 1 and 0", videoCalls, photoCalls)
	}
	if chatID != inlineTestChatID {
		t.Errorf("upload chat id = %d, want %d", chatID, inlineTestChatID)
	}
	if _, err := os.Stat(dl.outputDir()); !os.IsNotExist(err) {
		t.Errorf("expected temp dir %q to be removed, stat err = %v", dl.outputDir(), err)
	}
}

func TestMediaService_InlineSinglePhotoReady(t *testing.T) {
	dl := &mockDownloadRepository{
		validateResult: true,
		downloadResult: &entity.DownloadResult{Success: true},
		filesToCreate:  []string{"pic.jpg"},
	}
	up := &mockMediaUploadRepository{photoFileID: "photo-file-id"}
	svc := newInlineService(newInlineEnv(inlineChatID(), 0), dl, up)
	svc.StartWorkers()
	defer svc.StopWorkers()

	if err := svc.ProcessInlineMedia("https://example.com/p/1", "msg-p"); err != nil {
		t.Fatalf("ProcessInlineMedia returned error: %v", err)
	}

	ready, ok := nextInlineEvent(t, svc).(entity.MediaInlineReady)
	if !ok {
		t.Fatal("expected MediaInlineReady")
	}
	if ready.Kind != entity.MediaTypePhoto {
		t.Errorf("Kind = %q, want %q", ready.Kind, entity.MediaTypePhoto)
	}
	if ready.FileID != "photo-file-id" {
		t.Errorf("FileID = %q, want %q", ready.FileID, "photo-file-id")
	}
	if ready.InlineMessageID != "msg-p" {
		t.Errorf("InlineMessageID = %q, want %q", ready.InlineMessageID, "msg-p")
	}
	videoCalls, photoCalls, chatID := up.fileIDCalls()
	if videoCalls != 0 || photoCalls != 1 {
		t.Errorf("file id uploads video=%d photo=%d, want 0 and 1", videoCalls, photoCalls)
	}
	if chatID != inlineTestChatID {
		t.Errorf("upload chat id = %d, want %d", chatID, inlineTestChatID)
	}
	if _, err := os.Stat(dl.outputDir()); !os.IsNotExist(err) {
		t.Errorf("expected temp dir %q to be removed, stat err = %v", dl.outputDir(), err)
	}
}

func TestMediaService_InlineAlbumFailure(t *testing.T) {
	dl := &mockDownloadRepository{
		validateResult: true,
		downloadResult: &entity.DownloadResult{Success: true},
		filesToCreate:  []string{"a.jpg", "b.jpg"},
	}
	up := &mockMediaUploadRepository{photoFileID: "unused", videoFileID: "unused"}
	svc := newInlineService(newInlineEnv(inlineChatID(), 0), dl, up)
	svc.StartWorkers()
	defer svc.StopWorkers()

	if err := svc.ProcessInlineMedia("https://example.com/album/1", "msg-a"); err != nil {
		t.Fatalf("ProcessInlineMedia returned error: %v", err)
	}

	failure := expectInlineFailure(t, nextInlineEvent(t, svc), "msg-a")
	if failure.ErrorMessage != core.InlineErrNotSingleMedia {
		t.Errorf("ErrorMessage = %q, want %q", failure.ErrorMessage, core.InlineErrNotSingleMedia)
	}
	videoCalls, photoCalls, _ := up.fileIDCalls()
	if videoCalls != 0 || photoCalls != 0 {
		t.Errorf("expected no uploads, got video=%d photo=%d", videoCalls, photoCalls)
	}
}

func TestMediaService_InlineOversizeNotUploaded(t *testing.T) {
	dl := inlineVideoMock()
	dl.fileSize = 2 * 1024 * 1024
	up := &mockMediaUploadRepository{videoFileID: "unused"}
	svc := newInlineService(newInlineEnv(inlineChatID(), 1), dl, up)
	svc.StartWorkers()
	defer svc.StopWorkers()

	if err := svc.ProcessInlineMedia("https://example.com/big/1", "msg-big"); err != nil {
		t.Fatalf("ProcessInlineMedia returned error: %v", err)
	}

	expectInlineFailure(t, nextInlineEvent(t, svc), "msg-big")
	videoCalls, photoCalls, _ := up.fileIDCalls()
	if videoCalls != 0 || photoCalls != 0 {
		t.Errorf("expected no uploads for an oversize file, got video=%d photo=%d", videoCalls, photoCalls)
	}
}

func TestMediaService_InlineDownloadErrorFailure(t *testing.T) {
	downloadErr := errors.New("ERROR: Private video. Sign in if you have access to it.")
	tests := []struct {
		name   string
		result *entity.DownloadResult
	}{
		{"with result", &entity.DownloadResult{Success: false, Error: downloadErr}},
		{"nil result", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dl := &mockDownloadRepository{
				validateResult: true,
				downloadResult: tt.result,
				downloadErr:    downloadErr,
			}
			up := &mockMediaUploadRepository{videoFileID: "unused"}
			svc := newInlineService(newInlineEnv(inlineChatID(), 0), dl, up)
			svc.StartWorkers()
			defer svc.StopWorkers()

			if err := svc.ProcessInlineMedia("https://example.com/err/1", "msg-e"); err != nil {
				t.Fatalf("ProcessInlineMedia returned error: %v", err)
			}

			failure := expectInlineFailure(t, nextInlineEvent(t, svc), "msg-e")
			if want := service.ClassifyDownloadError(downloadErr); failure.ErrorMessage != want {
				t.Errorf("ErrorMessage = %q, want %q", failure.ErrorMessage, want)
			}
			videoCalls, photoCalls, _ := up.fileIDCalls()
			if videoCalls != 0 || photoCalls != 0 {
				t.Errorf("expected no uploads, got video=%d photo=%d", videoCalls, photoCalls)
			}
		})
	}
}

func TestMediaService_InlineTimeoutFailure(t *testing.T) {
	downloadErr := fmt.Errorf("download failed: %w", context.DeadlineExceeded)
	if !strings.Contains(downloadErr.Error(), "context deadline exceeded") {
		t.Fatalf("test error %q must contain the deadline text", downloadErr)
	}
	dl := &mockDownloadRepository{
		validateResult: true,
		downloadResult: &entity.DownloadResult{Success: false, Error: downloadErr},
		downloadErr:    downloadErr,
	}
	svc := newInlineService(newInlineEnv(inlineChatID(), 0), dl, &mockMediaUploadRepository{})
	svc.StartWorkers()
	defer svc.StopWorkers()

	if err := svc.ProcessInlineMedia("https://example.com/slow/1", "msg-t"); err != nil {
		t.Fatalf("ProcessInlineMedia returned error: %v", err)
	}

	failure := expectInlineFailure(t, nextInlineEvent(t, svc), "msg-t")
	want := service.ClassifyDownloadError(downloadErr)
	if want != "Download timed out. Please try again later." {
		t.Fatalf("unexpected classification %q", want)
	}
	if failure.ErrorMessage != want {
		t.Errorf("ErrorMessage = %q, want %q", failure.ErrorMessage, want)
	}
}

func TestMediaService_InlineUploadErrorFailure(t *testing.T) {
	dl := inlineVideoMock()
	up := &mockMediaUploadRepository{videoErr: errors.New("secret upstream failure detail")}
	svc := newInlineService(newInlineEnv(inlineChatID(), 0), dl, up)
	svc.StartWorkers()
	defer svc.StopWorkers()

	if err := svc.ProcessInlineMedia("https://example.com/up/1", "msg-u"); err != nil {
		t.Fatalf("ProcessInlineMedia returned error: %v", err)
	}

	failure := expectInlineFailure(t, nextInlineEvent(t, svc), "msg-u")
	if strings.Contains(failure.ErrorMessage, "secret upstream failure detail") {
		t.Errorf("ErrorMessage %q leaks the raw upload error", failure.ErrorMessage)
	}
	videoCalls, _, _ := up.fileIDCalls()
	if videoCalls != 1 {
		t.Errorf("fileIDVideoCalls = %d, want 1", videoCalls)
	}
}

func TestMediaService_InlineValidateFailure(t *testing.T) {
	dl := &mockDownloadRepository{
		validateResult: false,
		validateErr:    errors.New("unsupported host"),
		downloadResult: &entity.DownloadResult{Success: true},
	}
	up := &mockMediaUploadRepository{}
	svc := newInlineService(newInlineEnv(inlineChatID(), 0), dl, up)
	svc.StartWorkers()
	defer svc.StopWorkers()

	if err := svc.ProcessInlineMedia("https://example.com/bad/1", "msg-v"); err != nil {
		t.Fatalf("ProcessInlineMedia returned error: %v", err)
	}

	failure := expectInlineFailure(t, nextInlineEvent(t, svc), "msg-v")
	if !strings.Contains(failure.ErrorMessage, "Invalid URL") {
		t.Errorf("ErrorMessage = %q, want it to mention an invalid URL", failure.ErrorMessage)
	}
	if dl.calls() != 0 {
		t.Errorf("DownloadMedia calls = %d, want 0 after a failed validation", dl.calls())
	}
	videoCalls, photoCalls, _ := up.fileIDCalls()
	if videoCalls != 0 || photoCalls != 0 {
		t.Errorf("expected no uploads, got video=%d photo=%d", videoCalls, photoCalls)
	}
}

func TestMediaService_InlineNoCacheChatFailure(t *testing.T) {
	dl := inlineVideoMock()
	up := &mockMediaUploadRepository{videoFileID: "unused"}
	svc := newInlineService(newInlineEnv(nil, 0), dl, up)
	svc.StartWorkers()
	defer svc.StopWorkers()

	if err := svc.ProcessInlineMedia("https://example.com/nochat/1", "msg-n"); err != nil {
		t.Fatalf("ProcessInlineMedia returned error: %v", err)
	}

	expectInlineFailure(t, nextInlineEvent(t, svc), "msg-n")
	videoCalls, photoCalls, _ := up.fileIDCalls()
	if videoCalls != 0 || photoCalls != 0 {
		t.Errorf("expected no uploads without a cache chat, got video=%d photo=%d", videoCalls, photoCalls)
	}
}

func TestMediaService_InlineMergedWaitersOneDownload(t *testing.T) {
	first := "https://example.com/v/1"
	second := "https://example.com/v/1?utm_source=x"
	if core.NormalizeLink(first) != core.NormalizeLink(second) {
		t.Fatalf("test links must normalize equally: %q vs %q", core.NormalizeLink(first), core.NormalizeLink(second))
	}

	dl := inlineVideoMock()
	dl.release = make(chan struct{})
	up := &mockMediaUploadRepository{videoFileID: "shared-file-id"}
	svc := newInlineService(newInlineEnv(inlineChatID(), 0), dl, up)
	svc.StartWorkers()
	defer svc.StopWorkers()
	var releaseOnce sync.Once
	releaseDownload := func() { releaseOnce.Do(func() { close(dl.release) }) }
	defer releaseDownload() // unblocks the runner if the test aborts before the normal release

	if err := svc.ProcessInlineMedia(first, "m1"); err != nil {
		t.Fatalf("first ProcessInlineMedia returned error: %v", err)
	}
	if err := svc.ProcessInlineMedia(second, "m2"); err != nil {
		t.Fatalf("second ProcessInlineMedia returned error: %v", err)
	}
	releaseDownload()

	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		ready, ok := nextInlineEvent(t, svc).(entity.MediaInlineReady)
		if !ok {
			t.Fatal("expected MediaInlineReady")
		}
		if ready.FileID != "shared-file-id" {
			t.Errorf("FileID = %q, want %q", ready.FileID, "shared-file-id")
		}
		seen[ready.InlineMessageID] = true
	}
	if !seen["m1"] || !seen["m2"] || len(seen) != 2 {
		t.Errorf("expected one event each for m1 and m2, got %v", seen)
	}
	if dl.calls() != 1 {
		t.Errorf("downloadCalls = %d, want 1", dl.calls())
	}
	videoCalls, _, _ := up.fileIDCalls()
	if videoCalls != 1 {
		t.Errorf("fileIDVideoCalls = %d, want 1", videoCalls)
	}
}

func TestMediaService_InlineMergedWaitersFailure(t *testing.T) {
	first := "https://example.com/v/2"
	second := "https://example.com/v/2?utm_source=x"
	if core.NormalizeLink(first) != core.NormalizeLink(second) {
		t.Fatalf("test links must normalize equally: %q vs %q", core.NormalizeLink(first), core.NormalizeLink(second))
	}

	downloadErr := errors.New("boom")
	dl := &mockDownloadRepository{
		validateResult: true,
		downloadResult: &entity.DownloadResult{Success: false, Error: downloadErr},
		downloadErr:    downloadErr,
		release:        make(chan struct{}),
	}
	up := &mockMediaUploadRepository{videoFileID: "unused"}
	svc := newInlineService(newInlineEnv(inlineChatID(), 0), dl, up)
	svc.StartWorkers()
	defer svc.StopWorkers()
	var releaseOnce sync.Once
	releaseDownload := func() { releaseOnce.Do(func() { close(dl.release) }) }
	defer releaseDownload() // unblocks the runner if the test aborts before the normal release

	if err := svc.ProcessInlineMedia(first, "m1"); err != nil {
		t.Fatalf("first ProcessInlineMedia returned error: %v", err)
	}
	if err := svc.ProcessInlineMedia(second, "m2"); err != nil {
		t.Fatalf("second ProcessInlineMedia returned error: %v", err)
	}
	releaseDownload()

	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		evt := nextInlineEvent(t, svc)
		failure, ok := evt.(entity.MediaInlineFailure)
		if !ok {
			t.Fatalf("expected MediaInlineFailure, got %T", evt)
		}
		if failure.ErrorMessage == "" {
			t.Error("expected a non-empty ErrorMessage")
		}
		seen[failure.InlineMessageID] = true
	}
	if !seen["m1"] || !seen["m2"] || len(seen) != 2 {
		t.Errorf("expected one failure each for m1 and m2, got %v", seen)
	}
	if dl.calls() != 1 {
		t.Errorf("downloadCalls = %d, want 1 (the failing download is shared)", dl.calls())
	}
	videoCalls, photoCalls, _ := up.fileIDCalls()
	if videoCalls != 0 || photoCalls != 0 {
		t.Errorf("expected no uploads, got video=%d photo=%d", videoCalls, photoCalls)
	}
}

func TestMediaService_InlineQueueFull(t *testing.T) {
	// Workers are not started, so queued jobs stay in the queue.
	svc := newInlineService(newInlineEnv(inlineChatID(), 0), inlineVideoMock(), &mockMediaUploadRepository{})

	for i := 0; i < core.InlineQueueSize; i++ {
		link := fmt.Sprintf("https://example.com/v/%d", i)
		if err := svc.ProcessInlineMedia(link, fmt.Sprintf("m%d", i)); err != nil {
			t.Fatalf("ProcessInlineMedia(%q) returned error: %v", link, err)
		}
	}

	err := svc.ProcessInlineMedia("https://example.com/v/overflow", "m-overflow")
	if !errors.Is(err, iMediaService.ErrInlineQueueFull) {
		t.Fatalf("err = %v, want ErrInlineQueueFull", err)
	}

	if err := svc.ProcessInlineMedia("https://example.com/v/0", "m-repeat"); err != nil {
		t.Errorf("repeat of a queued link returned error: %v, want nil (merge)", err)
	}
}
