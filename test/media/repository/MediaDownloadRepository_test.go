package repository_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lrstanley/go-ytdlp"
	"tg-downloader/env"
	"tg-downloader/src/core/logger"
	"tg-downloader/src/features/media/data/repository"
	"tg-downloader/src/features/media/domain/entity"
)

// newTestLogger returns a no-op logger (debug disabled) suitable for tests.
func newTestLogger() *logger.Logger {
	return logger.NewLogger([]logger.ILoggerStrategy{logger.NewDebugLoggerStrategy(false)})
}

// newTestEnv builds a minimal env.TGDownloader for testing with the given maxFileSizeMB.
func newTestEnv(maxFileSizeMB int) env.TGDownloader {
	return env.TGDownloader{
		VideoDownloaderConfiguration: env.VideoDownloaderConfiguration{
			MaxFileSizeMB: maxFileSizeMB,
		},
	}
}

// createFileOfSize writes a file of exactly sizeBytes into outputDir.
func createFileOfSize(t *testing.T, outputDir, name string, sizeBytes int64) string {
	t.Helper()
	path := filepath.Join(outputDir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("createFileOfSize: %v", err)
	}
	defer f.Close()
	if sizeBytes > 0 {
		if err := f.Truncate(sizeBytes); err != nil {
			t.Fatalf("createFileOfSize truncate: %v", err)
		}
	}
	return path
}

// mockRunner tracks calls and executes per-call behavior functions.
type mockRunner struct {
	calls     int
	behaviors []func(outputDir string) error
	outputDir string // set before use
}

func (m *mockRunner) run(cmd *ytdlp.Command, url string) error {
	idx := m.calls
	m.calls++
	if idx < len(m.behaviors) {
		return m.behaviors[idx](m.outputDir)
	}
	return fmt.Errorf("unexpected runner call %d", idx)
}

// genericPlatform returns a PlatformInfo with the given strategies and no extractor args.
func genericPlatform(strategies []env.FormatStrategy) entity.PlatformInfo {
	return entity.PlatformInfo{
		Name:       "Test",
		Strategies: strategies,
	}
}

// --- TestFallbackOnOversize ---
func TestFallbackOnOversize(t *testing.T) {
	outputDir := t.TempDir()
	const mb = int64(1024 * 1024)

	strats := []env.FormatStrategy{
		{Name: "strategy-1", Format: "best"},
		{Name: "strategy-2", Format: "worst"},
	}
	cfg := newTestEnv(10)

	mock := &mockRunner{outputDir: outputDir}
	mock.behaviors = []func(string) error{
		func(dir string) error {
			createFileOfSize(t, dir, "video1.mp4", 20*mb)
			return nil
		},
		func(dir string) error {
			createFileOfSize(t, dir, "video2.mp4", 5*mb)
			return nil
		},
	}

	repo := repository.NewMediaDownloadRepositoryWithRunner(cfg, newTestLogger(), mock.run)
	result, err := repo.DownloadMedia("https://example.com/video", outputDir, genericPlatform(strats))

	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected result.Success=true, got false (error: %v)", result.Error)
	}
	if result.FileSize > 10*mb {
		t.Errorf("result.FileSize=%d > 10MB limit", result.FileSize)
	}
	if mock.calls != 2 {
		t.Errorf("expected 2 runner calls, got %d", mock.calls)
	}
}

// --- TestFallbackOnYtdlpError ---
func TestFallbackOnYtdlpError(t *testing.T) {
	outputDir := t.TempDir()
	const mb = int64(1024 * 1024)

	strats := []env.FormatStrategy{
		{Name: "strategy-1", Format: "best"},
		{Name: "strategy-2", Format: "worst"},
	}
	cfg := newTestEnv(10)

	mock := &mockRunner{outputDir: outputDir}
	mock.behaviors = []func(string) error{
		func(dir string) error {
			return fmt.Errorf("yt-dlp ERROR: some download error")
		},
		func(dir string) error {
			createFileOfSize(t, dir, "video.mp4", 5*mb)
			return nil
		},
	}

	repo := repository.NewMediaDownloadRepositoryWithRunner(cfg, newTestLogger(), mock.run)
	result, err := repo.DownloadMedia("https://example.com/video", outputDir, genericPlatform(strats))

	if err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	if !result.Success {
		t.Fatalf("expected result.Success=true, got false (error: %v)", result.Error)
	}
	if mock.calls != 2 {
		t.Errorf("expected 2 runner calls, got %d", mock.calls)
	}
}

// --- TestCleanupBeforeRetry ---
func TestCleanupBeforeRetry(t *testing.T) {
	outputDir := t.TempDir()
	const mb = int64(1024 * 1024)

	strats := []env.FormatStrategy{
		{Name: "strategy-1", Format: "best"},
		{Name: "strategy-2", Format: "worst"},
	}
	cfg := newTestEnv(10)

	var oversizedPath string

	mock := &mockRunner{outputDir: outputDir}
	mock.behaviors = []func(string) error{
		func(dir string) error {
			oversizedPath = createFileOfSize(t, dir, "oversized.mp4", 20*mb)
			return nil
		},
		func(dir string) error {
			// At this point the oversized file must have been cleaned up
			if _, statErr := os.Stat(oversizedPath); statErr == nil {
				return fmt.Errorf("oversized file still exists before strategy-2 ran: %s", oversizedPath)
			}
			createFileOfSize(t, dir, "small.mp4", 5*mb)
			return nil
		},
	}

	repo := repository.NewMediaDownloadRepositoryWithRunner(cfg, newTestLogger(), mock.run)
	result, err := repo.DownloadMedia("https://example.com/video", outputDir, genericPlatform(strats))

	if err != nil {
		t.Fatalf("TestCleanupBeforeRetry: expected success, got error: %v", err)
	}
	if !result.Success {
		t.Fatalf("TestCleanupBeforeRetry: expected result.Success=true, got false: %v", result.Error)
	}
}

// --- TestBuildStrategiesWithExtractorArgs ---
func TestBuildStrategiesWithExtractorArgs(t *testing.T) {
	outputDir := t.TempDir()

	platform := entity.PlatformInfo{
		Name: "YouTube Shorts",
		Strategies: []env.FormatStrategy{
			{Name: "yt-strategy-1", Format: "best"},
			{Name: "yt-strategy-2", Format: "worst"},
		},
		ExtractorArgs: []string{"youtube:player_client=android_sdkless"},
	}
	cfg := newTestEnv(10)

	calls := 0
	runner := func(cmd *ytdlp.Command, url string) error {
		calls++
		return fmt.Errorf("simulated failure")
	}

	repo := repository.NewMediaDownloadRepositoryWithRunner(cfg, newTestLogger(), runner)
	result, _ := repo.DownloadMedia("https://youtube.com/watch?v=test", outputDir, platform)

	if result.Success {
		t.Fatal("expected all strategies to fail")
	}
	if calls != len(platform.Strategies) {
		t.Errorf("expected %d runner calls, got %d", len(platform.Strategies), calls)
	}
}

// --- TestBuildStrategiesWithoutExtractorArgs ---
func TestBuildStrategiesWithoutExtractorArgs(t *testing.T) {
	outputDir := t.TempDir()

	platform := entity.PlatformInfo{
		Name: "TikTok",
		Strategies: []env.FormatStrategy{
			{Name: "generic-1", Format: "best"},
			{Name: "generic-2", Format: "worst"},
			{Name: "generic-3", Format: "worst"},
		},
	}
	cfg := newTestEnv(10)

	calls := 0
	runner := func(cmd *ytdlp.Command, url string) error {
		calls++
		return fmt.Errorf("simulated failure")
	}

	repo := repository.NewMediaDownloadRepositoryWithRunner(cfg, newTestLogger(), runner)
	result, _ := repo.DownloadMedia("https://tiktok.com/video", outputDir, platform)

	if result.Success {
		t.Fatal("expected all strategies to fail")
	}
	if calls != len(platform.Strategies) {
		t.Errorf("expected %d runner calls, got %d", len(platform.Strategies), calls)
	}
}

// --- TestClassifyOutputDirImagesOnly ---
func TestClassifyOutputDirImagesOnly(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"slide1.jpg", "slide2.png", "slide3.webp"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("test"), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}

	items, err := repository.ClassifyOutputDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}
	for _, item := range items {
		if item.Type != entity.MediaTypePhoto {
			t.Errorf("expected MediaTypePhoto, got %v for %s", item.Type, item.FilePath)
		}
	}
}

// --- TestClassifyOutputDirVideosOnly ---
func TestClassifyOutputDirVideosOnly(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"clip.mp4", "clip2.mkv"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("test"), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}

	items, err := repository.ClassifyOutputDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	for _, item := range items {
		if item.Type != entity.MediaTypeVideo {
			t.Errorf("expected MediaTypeVideo, got %v for %s", item.Type, item.FilePath)
		}
	}
}

// --- TestClassifyOutputDirMixed ---
func TestClassifyOutputDirMixed(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"photo.jpg", "clip.mp4", "photo2.webp"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("test"), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}

	items, err := repository.ClassifyOutputDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}

	var photos, videos int
	for _, item := range items {
		if item.Type == entity.MediaTypePhoto {
			photos++
		} else if item.Type == entity.MediaTypeVideo {
			videos++
		}
	}
	if photos != 2 {
		t.Errorf("expected 2 photos, got %d", photos)
	}
	if videos != 1 {
		t.Errorf("expected 1 video, got %d", videos)
	}
}

// --- TestClassifyOutputDirEmpty ---
func TestClassifyOutputDirEmpty(t *testing.T) {
	dir := t.TempDir()

	items, err := repository.ClassifyOutputDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 0 {
		t.Errorf("expected 0 items, got %d", len(items))
	}
}

// --- TestClassifyOutputDirIgnoresUnknown ---
func TestClassifyOutputDirIgnoresUnknown(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"readme.txt", "data.json", "image.gif"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("test"), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}

	items, err := repository.ClassifyOutputDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 0 {
		t.Errorf("expected 0 items for unknown extensions, got %d", len(items))
	}
}

// --- TestClassifyOutputDirIgnoresSubdirs ---
func TestClassifyOutputDirIgnoresSubdirs(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "photos.jpg"), 0755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}

	items, err := repository.ClassifyOutputDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 0 {
		t.Errorf("expected 0 items (subdirs skipped), got %d", len(items))
	}
}

// --- TestClassifyOutputDirCaseInsensitive ---
func TestClassifyOutputDirCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"IMAGE.JPG", "Photo.PNG"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("test"), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}

	items, err := repository.ClassifyOutputDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items (case-insensitive), got %d", len(items))
	}
	for _, item := range items {
		if item.Type != entity.MediaTypePhoto {
			t.Errorf("expected MediaTypePhoto, got %v", item.Type)
		}
	}
}

// --- TestClassifyOutputDirModtimeOrder ---
func TestClassifyOutputDirModtimeOrder(t *testing.T) {
	dir := t.TempDir()

	// Create files
	path1 := filepath.Join(dir, "slide1.jpg")
	path2 := filepath.Join(dir, "slide2.jpg")
	path3 := filepath.Join(dir, "slide3.jpg")
	for _, p := range []string{path1, path2, path3} {
		if err := os.WriteFile(p, []byte("test"), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}

	// Set modtimes: oldest first
	now := time.Now()
	os.Chtimes(path1, now.Add(-3*time.Second), now.Add(-3*time.Second))
	os.Chtimes(path2, now.Add(-2*time.Second), now.Add(-2*time.Second))
	os.Chtimes(path3, now.Add(-1*time.Second), now.Add(-1*time.Second))

	items, err := repository.ClassifyOutputDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}

	// Verify ordering: items should be sorted by modtime ascending
	if items[0].Order != 0 || items[1].Order != 1 || items[2].Order != 2 {
		t.Errorf("expected Order fields 0,1,2 got %d,%d,%d", items[0].Order, items[1].Order, items[2].Order)
	}
	// Verify slide1.jpg is first (oldest modtime)
	if filepath.Base(items[0].FilePath) != "slide1.jpg" {
		t.Errorf("expected slide1.jpg first (oldest), got %s", filepath.Base(items[0].FilePath))
	}
	if filepath.Base(items[2].FilePath) != "slide3.jpg" {
		t.Errorf("expected slide3.jpg last (newest), got %s", filepath.Base(items[2].FilePath))
	}
}

// recordedArgs runs DownloadMedia with a runner that records the built yt-dlp arguments.
func recordedArgs(t *testing.T, outputFormat string) []string {
	t.Helper()
	outputDir := t.TempDir()
	cfg := newTestEnv(50)
	cfg.VideoDownloaderConfiguration.OutputFormat = outputFormat

	const url = "https://example.com/video"
	var args []string
	runner := func(cmd *ytdlp.Command, u string) error {
		args = cmd.BuildCommand(context.Background(), u).Args
		createFileOfSize(t, outputDir, "video.mp4", 1024)
		return nil
	}

	repo := repository.NewMediaDownloadRepositoryWithRunner(cfg, newTestLogger(), runner)
	strats := []env.FormatStrategy{{Name: "strategy-1", Format: "best"}}
	result, err := repo.DownloadMedia(url, outputDir, genericPlatform(strats))
	if err != nil || !result.Success {
		t.Fatalf("expected success, got result=%+v err=%v", result, err)
	}
	if len(args) == 0 {
		t.Fatal("runner did not record any arguments")
	}
	return args
}

// --- TestDownloadMediaPassesMergeOutputFormatAndNoPlaylist ---
func TestDownloadMediaPassesMergeOutputFormatAndNoPlaylist(t *testing.T) {
	args := recordedArgs(t, "mp4")

	foundMerge := false
	foundNoPlaylist := false
	for i, a := range args {
		switch {
		case a == "--merge-output-format":
			if i+1 < len(args) && args[i+1] == "mp4" {
				foundMerge = true
			}
		case a == "--merge-output-format=mp4":
			foundMerge = true
		case a == "--no-playlist":
			foundNoPlaylist = true
		}
	}
	if !foundMerge {
		t.Errorf("expected --merge-output-format mp4 in args, got %v", args)
	}
	if !foundNoPlaylist {
		t.Errorf("expected --no-playlist in args, got %v", args)
	}
}

// --- TestDownloadMediaOmitsMergeOutputFormatWhenEmpty ---
func TestDownloadMediaOmitsMergeOutputFormatWhenEmpty(t *testing.T) {
	args := recordedArgs(t, "")

	foundNoPlaylist := false
	for _, a := range args {
		if strings.HasPrefix(a, "--merge-output-format") {
			t.Errorf("did not expect --merge-output-format with empty OutputFormat, got %v", args)
		}
		if a == "--no-playlist" {
			foundNoPlaylist = true
		}
	}
	if !foundNoPlaylist {
		t.Errorf("expected --no-playlist in args, got %v", args)
	}
}

// --- TestClassifyOutputDirNameTieBreak ---
func TestClassifyOutputDirNameTieBreak(t *testing.T) {
	dir := t.TempDir()
	names := []string{"b.jpg", "a.jpg", "c.jpg"}
	mtime := time.Now().Add(-time.Minute)
	for _, name := range names {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("test"), 0644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			t.Fatalf("Chtimes: %v", err)
		}
	}

	items, err := repository.ClassifyOutputDir(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}
	want := []string{"a.jpg", "b.jpg", "c.jpg"}
	for i, item := range items {
		if got := filepath.Base(item.FilePath); got != want[i] {
			t.Errorf("position %d: expected %s, got %s", i, want[i], got)
		}
		if item.Order != i {
			t.Errorf("position %d: expected Order %d, got %d", i, i, item.Order)
		}
	}
}

// --- gallery-dl fallback ---

const galleryTestURL = "https://example.com/album"

// mockGalleryRunner records gallery-dl calls and runs an optional behavior against the -D directory.
type mockGalleryRunner struct {
	calls      int
	executable string
	args       []string
	behavior   func(dir string) error
}

func (m *mockGalleryRunner) run(executable string, args []string) error {
	m.calls++
	m.executable = executable
	m.args = args
	dir := ""
	for i, a := range args {
		if a == "-D" && i+1 < len(args) {
			dir = args[i+1]
		}
	}
	if m.behavior != nil {
		return m.behavior(dir)
	}
	return nil
}

// galleryEnv returns a test env with the gallery-dl executable set.
func galleryEnv(maxFileSizeMB int, executable *string) env.TGDownloader {
	cfg := newTestEnv(maxFileSizeMB)
	cfg.CommonDownloaderConfiguration.GalleryDlExecutablePath = executable
	return cfg
}

// galleryPlatform returns a platform with two strategies and the fallback flag.
func galleryPlatform(fallback bool) entity.PlatformInfo {
	p := genericPlatform([]env.FormatStrategy{
		{Name: "strategy-1", Format: "best"},
		{Name: "strategy-2", Format: "worst"},
	})
	p.GalleryFallback = fallback
	return p
}

func failingYtdlp(err error) repository.YtdlpRunnerFunc {
	return func(cmd *ytdlp.Command, url string) error { return err }
}

func createJpgs(t *testing.T, dir string, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		createFileOfSize(t, dir, fmt.Sprintf("img%d.jpg", i+1), 1024)
	}
}

func argValue(args []string, flag string) (string, bool) {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1], true
		}
	}
	return "", false
}

func hasArg(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// --- TestGalleryFallbackSuccess ---
func TestGalleryFallbackSuccess(t *testing.T) {
	outputDir := t.TempDir()
	exe := "/usr/bin/gallery-dl"
	gallery := &mockGalleryRunner{behavior: func(dir string) error {
		createJpgs(t, dir, 3)
		return nil
	}}

	repo := repository.NewMediaDownloadRepositoryWithRunners(galleryEnv(50, &exe), newTestLogger(),
		failingYtdlp(fmt.Errorf("yt-dlp ERROR: Unsupported URL")), gallery.run)
	result, err := repo.DownloadMedia(galleryTestURL, outputDir, galleryPlatform(true))

	if err != nil || !result.Success {
		t.Fatalf("expected success, got result=%+v err=%v", result, err)
	}
	if gallery.calls != 1 {
		t.Fatalf("expected 1 gallery-dl call, got %d", gallery.calls)
	}
	if gallery.executable != exe {
		t.Errorf("expected executable %s, got %s", exe, gallery.executable)
	}
	if v, ok := argValue(gallery.args, "-D"); !ok || v != outputDir {
		t.Errorf("expected -D %s, got %v", outputDir, gallery.args)
	}
	if !hasArg(gallery.args, "--no-mtime") {
		t.Errorf("expected --no-mtime in %v", gallery.args)
	}
	if v, ok := argValue(gallery.args, "--filesize-max"); !ok || v != "50M" {
		t.Errorf("expected --filesize-max 50M, got %v", gallery.args)
	}
	if gallery.args[len(gallery.args)-1] != galleryTestURL {
		t.Errorf("expected URL as last argument, got %v", gallery.args)
	}
	if result.FileName == "" || result.FileSize != 1024 {
		t.Errorf("unexpected result file fields: %+v", result)
	}
}

// --- TestGalleryFallbackNotTriggered ---
func TestGalleryFallbackNotTriggered(t *testing.T) {
	exe := "/usr/bin/gallery-dl"
	empty := ""
	ytdlpErr := fmt.Errorf("yt-dlp ERROR: failed")

	cases := []struct {
		name     string
		cfg      env.TGDownloader
		platform entity.PlatformInfo
		legacy   bool
	}{
		{"flag off", galleryEnv(50, &exe), galleryPlatform(false), false},
		{"nil executable", galleryEnv(50, nil), galleryPlatform(true), false},
		{"empty executable", galleryEnv(50, &empty), galleryPlatform(true), false},
		{"legacy constructor", galleryEnv(50, &exe), galleryPlatform(true), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outputDir := t.TempDir()
			gallery := &mockGalleryRunner{behavior: func(dir string) error {
				createJpgs(t, dir, 1)
				return nil
			}}
			var repo interface {
				DownloadMedia(url string, outputDir string, platform entity.PlatformInfo) (*entity.DownloadResult, error)
			}
			if tc.legacy {
				repo = repository.NewMediaDownloadRepositoryWithRunner(tc.cfg, newTestLogger(), failingYtdlp(ytdlpErr))
			} else {
				repo = repository.NewMediaDownloadRepositoryWithRunners(tc.cfg, newTestLogger(), failingYtdlp(ytdlpErr), gallery.run)
			}
			result, err := repo.DownloadMedia(galleryTestURL, outputDir, tc.platform)
			if err == nil || result.Success {
				t.Fatalf("expected failure, got result=%+v err=%v", result, err)
			}
			if gallery.calls != 0 {
				t.Errorf("expected 0 gallery-dl calls, got %d", gallery.calls)
			}
			if !errors.Is(err, ytdlpErr) {
				t.Errorf("expected the yt-dlp error to be returned unchanged, got %v", err)
			}
		})
	}
}

// --- TestGalleryFallbackSkippedAfterOversize ---
func TestGalleryFallbackSkippedAfterOversize(t *testing.T) {
	outputDir := t.TempDir()
	const mb = int64(1024 * 1024)
	exe := "/usr/bin/gallery-dl"
	gallery := &mockGalleryRunner{behavior: func(dir string) error {
		createJpgs(t, dir, 1)
		return nil
	}}

	calls := 0
	ytdlpRunner := func(cmd *ytdlp.Command, url string) error {
		calls++
		createFileOfSize(t, outputDir, fmt.Sprintf("big%d.mp4", calls), 20*mb)
		return nil
	}

	repo := repository.NewMediaDownloadRepositoryWithRunners(galleryEnv(10, &exe), newTestLogger(), ytdlpRunner, gallery.run)
	result, err := repo.DownloadMedia(galleryTestURL, outputDir, galleryPlatform(true))

	if err == nil || result.Success {
		t.Fatalf("expected failure after oversize results, got result=%+v err=%v", result, err)
	}
	if gallery.calls != 0 {
		t.Errorf("gallery-dl must not run after an oversize result, got %d calls", gallery.calls)
	}
	if !strings.Contains(err.Error(), "exceeds") {
		t.Errorf("expected oversize error text, got %v", err)
	}
}

// --- TestGalleryFallbackRemovesOversizeFiles ---
func TestGalleryFallbackRemovesOversizeFiles(t *testing.T) {
	const mb = int64(1024 * 1024)
	exe := "/usr/bin/gallery-dl"
	ytdlpErr := fmt.Errorf("yt-dlp ERROR: failed")

	t.Run("one above and one below the limit", func(t *testing.T) {
		outputDir := t.TempDir()
		gallery := &mockGalleryRunner{behavior: func(dir string) error {
			createFileOfSize(t, dir, "big.jpg", 3*mb)
			createFileOfSize(t, dir, "small.jpg", mb/2)
			return nil
		}}
		repo := repository.NewMediaDownloadRepositoryWithRunners(galleryEnv(1, &exe), newTestLogger(), failingYtdlp(ytdlpErr), gallery.run)
		result, err := repo.DownloadMedia(galleryTestURL, outputDir, galleryPlatform(true))

		if err != nil || !result.Success {
			t.Fatalf("expected success, got result=%+v err=%v", result, err)
		}
		names := dirNames(t, outputDir)
		if len(names) != 1 || names[0] != "small.jpg" {
			t.Errorf("expected only small.jpg to remain, got %v", names)
		}
		if result.FileName != "small.jpg" || result.FileSize != mb/2 {
			t.Errorf("unexpected result: %+v", result)
		}
	})

	t.Run("only oversize files", func(t *testing.T) {
		outputDir := t.TempDir()
		gallery := &mockGalleryRunner{behavior: func(dir string) error {
			createFileOfSize(t, dir, "big1.jpg", 3*mb)
			createFileOfSize(t, dir, "big2.jpg", 4*mb)
			return nil
		}}
		repo := repository.NewMediaDownloadRepositoryWithRunners(galleryEnv(1, &exe), newTestLogger(), failingYtdlp(ytdlpErr), gallery.run)
		result, err := repo.DownloadMedia(galleryTestURL, outputDir, galleryPlatform(true))

		if err == nil || result.Success {
			t.Fatalf("expected failure, got result=%+v err=%v", result, err)
		}
		if !strings.Contains(err.Error(), "gallery-dl fallback: no media files within the size limit") {
			t.Errorf("unexpected error text: %v", err)
		}
		if names := dirNames(t, outputDir); len(names) != 0 {
			t.Errorf("expected empty directory, got %v", names)
		}
	})
}

// --- TestGalleryFallbackClearsLeftoverMedia ---
func TestGalleryFallbackClearsLeftoverMedia(t *testing.T) {
	outputDir := t.TempDir()
	exe := "/usr/bin/gallery-dl"
	leftoverPresentAtGallery := true

	ytdlpRunner := func(cmd *ytdlp.Command, url string) error {
		createFileOfSize(t, outputDir, "partial.jpg", 512)
		return fmt.Errorf("yt-dlp ERROR: interrupted")
	}
	gallery := &mockGalleryRunner{behavior: func(dir string) error {
		_, statErr := os.Stat(filepath.Join(dir, "partial.jpg"))
		leftoverPresentAtGallery = statErr == nil
		createJpgs(t, dir, 2)
		return nil
	}}

	repo := repository.NewMediaDownloadRepositoryWithRunners(galleryEnv(50, &exe), newTestLogger(), ytdlpRunner, gallery.run)
	result, err := repo.DownloadMedia(galleryTestURL, outputDir, galleryPlatform(true))

	if err != nil || !result.Success {
		t.Fatalf("expected success, got result=%+v err=%v", result, err)
	}
	if leftoverPresentAtGallery {
		t.Error("partial yt-dlp output must be removed before gallery-dl runs")
	}
	if names := dirNames(t, outputDir); len(names) != 2 {
		t.Errorf("expected exactly the 2 gallery-dl files, got %v", names)
	}
}

// --- TestGalleryFallbackRunnerError ---
func TestGalleryFallbackRunnerError(t *testing.T) {
	exe := "/usr/bin/gallery-dl"
	ytdlpErr := fmt.Errorf("yt-dlp ERROR: failed")

	t.Run("error and no files", func(t *testing.T) {
		outputDir := t.TempDir()
		gallery := &mockGalleryRunner{behavior: func(dir string) error {
			return fmt.Errorf("[gallery-dl][error] Unsupported URL")
		}}
		repo := repository.NewMediaDownloadRepositoryWithRunners(galleryEnv(50, &exe), newTestLogger(), failingYtdlp(ytdlpErr), gallery.run)
		result, err := repo.DownloadMedia(galleryTestURL, outputDir, galleryPlatform(true))

		if err == nil || result.Success {
			t.Fatalf("expected failure, got result=%+v err=%v", result, err)
		}
		if !errors.Is(err, ytdlpErr) {
			t.Errorf("expected the yt-dlp error to stay wrapped, got %v", err)
		}
		if !strings.Contains(err.Error(), "gallery-dl fallback") || !strings.Contains(err.Error(), "Unsupported URL") {
			t.Errorf("expected gallery-dl fallback text, got %v", err)
		}
		if result.Error == nil {
			t.Error("expected result.Error to be set")
		}
	})

	t.Run("error but one file", func(t *testing.T) {
		outputDir := t.TempDir()
		gallery := &mockGalleryRunner{behavior: func(dir string) error {
			createJpgs(t, dir, 1)
			return fmt.Errorf("exit status 4")
		}}
		repo := repository.NewMediaDownloadRepositoryWithRunners(galleryEnv(50, &exe), newTestLogger(), failingYtdlp(ytdlpErr), gallery.run)
		result, err := repo.DownloadMedia(galleryTestURL, outputDir, galleryPlatform(true))

		if err != nil || !result.Success {
			t.Fatalf("expected success despite the runner error, got result=%+v err=%v", result, err)
		}
	})
}

// --- TestValidateURLPropagatesGalleryFallback ---
func TestValidateURLPropagatesGalleryFallback(t *testing.T) {
	cfg := newTestEnv(50)
	cfg.CommandConfiguration.SupportedLinks = []env.SupportedLinkPattern{
		{
			Name:            "Gallery Site",
			Pattern:         `^https://gallery\.example\.com/.+`,
			Example:         "https://gallery.example.com/a",
			GalleryFallback: true,
		},
		{
			Name:    "Plain Site",
			Pattern: `^https://plain\.example\.com/.+`,
			Example: "https://plain.example.com/a",
		},
	}
	repo := repository.NewMediaDownloadRepositoryWithRunner(cfg, newTestLogger(), failingYtdlp(fmt.Errorf("unused")))

	ok, info, err := repo.ValidateURL("https://gallery.example.com/album/1")
	if err != nil || !ok {
		t.Fatalf("expected URL to be valid, got ok=%v err=%v", ok, err)
	}
	if !info.GalleryFallback {
		t.Error("expected GalleryFallback=true for the gallery pattern")
	}

	ok, info, err = repo.ValidateURL("https://plain.example.com/album/1")
	if err != nil || !ok {
		t.Fatalf("expected URL to be valid, got ok=%v err=%v", ok, err)
	}
	if info.GalleryFallback {
		t.Error("expected GalleryFallback=false for the plain pattern")
	}
}

// --- TestGalleryDlArgsOptional ---
func TestGalleryDlArgsOptional(t *testing.T) {
	exe := "/usr/bin/gallery-dl"
	ytdlpErr := fmt.Errorf("yt-dlp ERROR: failed")
	run := func(t *testing.T, cfg env.TGDownloader) []string {
		t.Helper()
		gallery := &mockGalleryRunner{behavior: func(dir string) error {
			createJpgs(t, dir, 1)
			return nil
		}}
		repo := repository.NewMediaDownloadRepositoryWithRunners(cfg, newTestLogger(), failingYtdlp(ytdlpErr), gallery.run)
		result, err := repo.DownloadMedia(galleryTestURL, t.TempDir(), galleryPlatform(true))
		if err != nil || !result.Success {
			t.Fatalf("expected success, got result=%+v err=%v", result, err)
		}
		return gallery.args
	}

	t.Run("defaults omit optional flags", func(t *testing.T) {
		args := run(t, galleryEnv(0, &exe))
		for _, flag := range []string{"--filesize-max", "-4", "--sleep", "--cookies-from-browser"} {
			if hasArg(args, flag) {
				t.Errorf("did not expect %s in %v", flag, args)
			}
		}
		for _, flag := range []string{"--no-input", "--no-mtime", "-D", "--http-timeout", "-R", "--range"} {
			if !hasArg(args, flag) {
				t.Errorf("expected %s in %v", flag, args)
			}
		}
		if v, _ := argValue(args, "--range"); v != "1-20" {
			t.Errorf("expected --range 1-20, got %v", args)
		}
	})

	t.Run("configured flags are included", func(t *testing.T) {
		browser := "firefox"
		cfg := galleryEnv(25, &exe)
		cfg.CommonDownloaderConfiguration.ForceIPv4 = true
		cfg.CommonDownloaderConfiguration.SleepInterval = 1
		cfg.CommonDownloaderConfiguration.MaxSleepInterval = 3
		cfg.CommonDownloaderConfiguration.CookiesFromBrowser = &browser
		args := run(t, cfg)

		if !hasArg(args, "-4") {
			t.Errorf("expected -4 in %v", args)
		}
		if v, ok := argValue(args, "--sleep"); !ok || v != "1-3" {
			t.Errorf("expected --sleep 1-3, got %v", args)
		}
		if v, ok := argValue(args, "--cookies-from-browser"); !ok || v != "firefox" {
			t.Errorf("expected --cookies-from-browser firefox, got %v", args)
		}
		if v, ok := argValue(args, "--filesize-max"); !ok || v != "25M" {
			t.Errorf("expected --filesize-max 25M, got %v", args)
		}
		if args[len(args)-1] != galleryTestURL {
			t.Errorf("expected URL last, got %v", args)
		}
	})

	t.Run("sleep omitted when max is below min", func(t *testing.T) {
		cfg := galleryEnv(25, &exe)
		cfg.CommonDownloaderConfiguration.SleepInterval = 5
		cfg.CommonDownloaderConfiguration.MaxSleepInterval = 2
		if args := run(t, cfg); hasArg(args, "--sleep") {
			t.Errorf("did not expect --sleep in %v", args)
		}
	})
}

// audioOnlyYtdlp mimics yt-dlp exiting 0 with only an audio file (TikTok slideshow case).
func audioOnlyYtdlp(t *testing.T, outputDir string) repository.YtdlpRunnerFunc {
	return func(cmd *ytdlp.Command, url string) error {
		createFileOfSize(t, outputDir, "audio.m4a", 2048)
		return nil
	}
}

// --- TestGalleryFallbackAfterAudioOnlySuccess ---
func TestGalleryFallbackAfterAudioOnlySuccess(t *testing.T) {
	outputDir := t.TempDir()
	exe := "/usr/bin/gallery-dl"
	gallery := &mockGalleryRunner{behavior: func(dir string) error {
		createJpgs(t, dir, 2)
		return nil
	}}

	repo := repository.NewMediaDownloadRepositoryWithRunners(galleryEnv(50, &exe), newTestLogger(), audioOnlyYtdlp(t, outputDir), gallery.run)
	result, err := repo.DownloadMedia(galleryTestURL, outputDir, galleryPlatform(true))

	if err != nil || !result.Success {
		t.Fatalf("expected success, got result=%+v err=%v", result, err)
	}
	if gallery.calls != 1 {
		t.Errorf("expected exactly 1 gallery-dl call, got %d", gallery.calls)
	}
	names := dirNames(t, outputDir)
	if len(names) != 2 {
		t.Errorf("expected only the 2 jpg files, got %v", names)
	}
	for _, n := range names {
		if strings.HasSuffix(n, ".m4a") {
			t.Errorf("stray audio file %s was not removed", n)
		}
	}
	if !strings.HasSuffix(result.FileName, ".jpg") {
		t.Errorf("expected a jpg result, got %+v", result)
	}
}

// --- TestAudioOnlySuccessWithoutFallbackFails ---
func TestAudioOnlySuccessWithoutFallbackFails(t *testing.T) {
	exe := "/usr/bin/gallery-dl"

	t.Run("flag off", func(t *testing.T) {
		outputDir := t.TempDir()
		gallery := &mockGalleryRunner{}
		repo := repository.NewMediaDownloadRepositoryWithRunners(galleryEnv(50, &exe), newTestLogger(), audioOnlyYtdlp(t, outputDir), gallery.run)
		result, err := repo.DownloadMedia(galleryTestURL, outputDir, galleryPlatform(false))

		if err == nil || result.Success {
			t.Fatalf("expected failure, got result=%+v err=%v", result, err)
		}
		if gallery.calls != 0 {
			t.Errorf("gallery-dl must not run, got %d calls", gallery.calls)
		}
		if result.FilePath != "" || result.FileName != "" {
			t.Errorf("no file may be reported, got %+v", result)
		}
	})

	t.Run("legacy constructor", func(t *testing.T) {
		outputDir := t.TempDir()
		repo := repository.NewMediaDownloadRepositoryWithRunner(galleryEnv(50, &exe), newTestLogger(), audioOnlyYtdlp(t, outputDir))
		result, err := repo.DownloadMedia(galleryTestURL, outputDir, galleryPlatform(true))

		if err == nil || result.Success {
			t.Fatalf("expected failure, got result=%+v err=%v", result, err)
		}
		if result.FilePath != "" || result.FileName != "" {
			t.Errorf("no file may be reported, got %+v", result)
		}
	})
}
