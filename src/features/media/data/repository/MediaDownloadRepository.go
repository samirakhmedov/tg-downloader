package repository

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"tg-downloader/env"
	"tg-downloader/src/core"
	"tg-downloader/src/core/logger"
	"tg-downloader/src/features/media/data/repository/strategy"
	"tg-downloader/src/features/media/domain/entity"
	iRepo "tg-downloader/src/features/media/domain/repository"
	"time"

	"github.com/lrstanley/go-ytdlp"
)

// YtdlpRunnerFunc is the signature for running a yt-dlp command.
// Production code uses makeYtdlpRunner; tests inject a mock.
type YtdlpRunnerFunc func(cmd *ytdlp.Command, url string) error

// makeYtdlpRunner creates a YtdlpRunnerFunc with the given timeout.
func makeYtdlpRunner(timeout time.Duration) YtdlpRunnerFunc {
	return func(cmd *ytdlp.Command, url string) error {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		_, err := cmd.Run(ctx, url)
		return err
	}
}

// GalleryDlRunnerFunc is the signature for running a gallery-dl command.
// Production code uses makeGalleryDlRunner; tests inject a mock.
type GalleryDlRunnerFunc func(executable string, args []string) error

// galleryDlOutputTailBytes is the number of trailing output bytes kept for error messages.
const galleryDlOutputTailBytes = 2048

// tailBuffer is an io.Writer that keeps only the last max bytes written to it.
type tailBuffer struct {
	buf bytes.Buffer
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf.Write(p)
	if over := t.buf.Len() - t.max; over > 0 {
		t.buf.Next(over)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	return strings.TrimSpace(t.buf.String())
}

// makeGalleryDlRunner creates a GalleryDlRunnerFunc with the given timeout.
func makeGalleryDlRunner(timeout time.Duration) GalleryDlRunnerFunc {
	return func(executable string, args []string) error {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, executable, args...)
		tail := &tailBuffer{max: galleryDlOutputTailBytes}
		cmd.Stdout = tail
		cmd.Stderr = tail
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%w: %s", err, tail.String())
		}
		return nil
	}
}

type MediaDownloadRepository struct {
	environment  env.TGDownloader
	logger       *logger.Logger
	runYtdlp     YtdlpRunnerFunc
	runGalleryDl GalleryDlRunnerFunc
}

func NewMediaDownloadRepository(environment env.TGDownloader, log *logger.Logger) iRepo.IMediaDownloadRepository {
	timeout := time.Duration(environment.VideoDownloaderConfiguration.DownloadTimeoutSeconds) * time.Second
	return &MediaDownloadRepository{
		environment:  environment,
		logger:       log,
		runYtdlp:     makeYtdlpRunner(timeout),
		runGalleryDl: makeGalleryDlRunner(timeout),
	}
}

// NewMediaDownloadRepositoryWithRunner creates a repository with a custom yt-dlp runner (for testing).
func NewMediaDownloadRepositoryWithRunner(environment env.TGDownloader, log *logger.Logger, runner YtdlpRunnerFunc) *MediaDownloadRepository {
	return &MediaDownloadRepository{
		environment: environment,
		logger:      log,
		runYtdlp:    runner,
	}
}

// NewMediaDownloadRepositoryWithRunners creates a repository with custom yt-dlp and gallery-dl runners (for testing).
func NewMediaDownloadRepositoryWithRunners(environment env.TGDownloader, log *logger.Logger, ytdlpRunner YtdlpRunnerFunc, galleryRunner GalleryDlRunnerFunc) *MediaDownloadRepository {
	return &MediaDownloadRepository{
		environment:  environment,
		logger:       log,
		runYtdlp:     ytdlpRunner,
		runGalleryDl: galleryRunner,
	}
}

func (r *MediaDownloadRepository) ValidateURL(url string) (bool, entity.PlatformInfo, error) {
	// First check if it's a valid URL format
	urlRegex := regexp.MustCompile(core.URLRegexPattern)
	if !urlRegex.MatchString(url) {
		return false, entity.PlatformInfo{}, fmt.Errorf("invalid URL format")
	}

	// Check against supported patterns
	for _, linkPattern := range r.environment.CommandConfiguration.SupportedLinks {
		matched, err := regexp.MatchString(linkPattern.Pattern, url)
		if err != nil {
			continue
		}
		if matched {
			return true, entity.PlatformInfo{
				Name:            linkPattern.Name,
				Strategies:      linkPattern.Strategies,
				ExtractorArgs:   linkPattern.ExtractorArgs,
				Username:        linkPattern.Username,
				Password:        linkPattern.Password,
				GalleryFallback: linkPattern.GalleryFallback,
			}, nil
		}
	}

	// Build error message with supported formats
	var supportedFormats string
	for i, linkPattern := range r.environment.CommandConfiguration.SupportedLinks {
		if i > 0 {
			supportedFormats += "\n"
		}
		supportedFormats += fmt.Sprintf("* %s: %s", linkPattern.Name, linkPattern.Example)
	}

	return false, entity.PlatformInfo{}, fmt.Errorf("unsupported video format. Supported formats:\n%s", supportedFormats)
}

// buildStrategies constructs the ordered strategy slice from the matched platform's config.
func (r *MediaDownloadRepository) buildStrategies(platform entity.PlatformInfo) []strategy.IDownloadStrategy {
	strategies := make([]strategy.IDownloadStrategy, 0, len(platform.Strategies))
	for _, s := range platform.Strategies {
		strategies = append(strategies, strategy.NewDownloadStrategy(s.Name, s.Format, platform.ExtractorArgs))
	}
	return strategies
}

// findDownloadedFile scans outputDir for the most recently modified file and returns its path, size, and existence.
func (r *MediaDownloadRepository) findDownloadedFile(outputDir string) (string, int64, bool) {
	entries, err := os.ReadDir(outputDir)
	if err != nil {
		return "", 0, false
	}

	var latestFile os.FileInfo
	var latestPath string
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if latestFile == nil || info.ModTime().After(latestFile.ModTime()) {
			latestFile = info
			latestPath = filepath.Join(outputDir, entry.Name())
		}
	}

	if latestPath == "" {
		return "", 0, false
	}
	return latestPath, latestFile.Size(), true
}

func (r *MediaDownloadRepository) DownloadMedia(url string, outputDir string, platform entity.PlatformInfo) (*entity.DownloadResult, error) {
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return &entity.DownloadResult{
			Success: false,
			Error:   fmt.Errorf("failed to create output directory: %w", err),
		}, err
	}

	strategies := r.buildStrategies(platform)
	maxBytes := int64(r.environment.VideoDownloaderConfiguration.MaxFileSizeMB) * 1024 * 1024

	var lastErr error
	var prevFile string
	sawOversize := false

	for _, strat := range strategies {
		// Clean up previous oversized file before starting next attempt
		if prevFile != "" {
			os.Remove(prevFile)
			prevFile = ""
		}

		r.logger.Info(fmt.Sprintf("Attempting strategy: %s", strat.Name()))

		cmd := ytdlp.New().
			SetExecutable(r.environment.CommonDownloaderConfiguration.YtdlpExecutablePath).
			Output(filepath.Join(outputDir, "%(title)s.%(ext)s")).
			NoCheckCertificates()

		// Apply strategy-specific format + extractor args first
		cmd = strat.Apply(cmd)
		// Apply global options (IPv4, sleep, headers, generic extractorArgs) second
		cmd = r.applyYtdlpOptions(cmd)
		// Apply per-platform authentication credentials
		if platform.Username != nil && *platform.Username != "" {
			cmd = cmd.Username(*platform.Username)
		}
		if platform.Password != nil && *platform.Password != "" {
			cmd = cmd.Password(*platform.Password)
		}

		if err := r.runYtdlp(cmd, url); err != nil {
			lastErr = err
			r.logger.Warn(fmt.Sprintf("Strategy %s failed: %v", strat.Name(), err))
			continue
		}

		// A run that exits 0 but leaves no recognised media (for example an audio-only
		// file) counts as "produced nothing" so the next strategy or the fallback can run.
		if items, classifyErr := ClassifyOutputDir(outputDir); classifyErr != nil || len(items) == 0 {
			lastErr = fmt.Errorf("no media file produced by strategy %s", strat.Name())
			r.logger.Warn(fmt.Sprintf("No media file produced by strategy %s, removing stray files", strat.Name()))
			r.clearDir(outputDir)
			continue
		}

		path, size, found := r.findDownloadedFile(outputDir)
		if !found {
			lastErr = fmt.Errorf("no file produced by strategy %s", strat.Name())
			r.logger.Warn(fmt.Sprintf("No file produced by strategy %s", strat.Name()))
			continue
		}

		if size <= maxBytes {
			r.logger.Info(fmt.Sprintf("Strategy %s succeeded, file size %dMB", strat.Name(), size/1024/1024))
			return &entity.DownloadResult{
				Success:  true,
				FilePath: path,
				FileName: filepath.Base(path),
				FileSize: size,
			}, nil
		}

		sawOversize = true
		prevFile = path
		lastErr = fmt.Errorf("file %dMB exceeds %dMB limit at strategy %s",
			size/1024/1024, maxBytes/1024/1024, strat.Name())
		r.logger.Info(fmt.Sprintf("File too large (%dMB), trying lower quality", size/1024/1024))
	}

	// Clean up the last oversized file if any
	if prevFile != "" {
		os.Remove(prevFile)
	}

	// The gallery-dl fallback runs only when every yt-dlp strategy failed or produced
	// nothing; an oversize result is a size problem and gallery-dl would not help.
	if platform.GalleryFallback && r.runGalleryDl != nil && !sawOversize {
		executable := r.environment.CommonDownloaderConfiguration.GalleryDlExecutablePath
		if executable != nil && *executable != "" {
			return r.runGalleryFallback(url, outputDir, maxBytes, lastErr, *executable)
		}
	}

	return &entity.DownloadResult{Success: false, Error: lastErr}, lastErr
}

// clearDir deletes every entry inside dir without removing the directory itself.
func (r *MediaDownloadRepository) clearDir(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			r.logger.Warn(fmt.Sprintf("Failed to remove %s: %v", entry.Name(), err))
		}
	}
}

// runGalleryFallback downloads the URL with gallery-dl after yt-dlp produced nothing.
// ytdlpErr is the last yt-dlp error (may be nil) and stays first in the returned error.
func (r *MediaDownloadRepository) runGalleryFallback(url, outputDir string, maxBytes int64, ytdlpErr error, executable string) (*entity.DownloadResult, error) {
	r.logger.Info("yt-dlp produced no usable media, trying gallery-dl fallback")

	// Drop partial yt-dlp output so it cannot duplicate album items
	r.clearDir(outputDir)

	runErr := r.runGalleryDl(executable, r.buildGalleryDlArgs(url, outputDir))

	r.removeOversizeMedia(outputDir, maxBytes)

	items, classifyErr := ClassifyOutputDir(outputDir)
	if classifyErr != nil {
		items = nil
	}

	if len(items) == 0 {
		detail := "no media files within the size limit"
		if runErr != nil {
			detail = runErr.Error()
		}
		var err error
		if ytdlpErr != nil {
			err = fmt.Errorf("%w; gallery-dl fallback: %s", ytdlpErr, detail)
		} else {
			err = fmt.Errorf("gallery-dl fallback: %s", detail)
		}
		return &entity.DownloadResult{Success: false, Error: err}, err
	}

	if runErr != nil {
		r.logger.Warn(fmt.Sprintf("gallery-dl exited with an error but %d file(s) were downloaded: %v", len(items), runErr))
	}

	last := items[len(items)-1]
	var size int64
	if info, err := os.Stat(last.FilePath); err == nil {
		size = info.Size()
	}
	r.logger.Info(fmt.Sprintf("gallery-dl fallback succeeded, %d file(s)", len(items)))
	return &entity.DownloadResult{
		Success:  true,
		FilePath: last.FilePath,
		FileName: filepath.Base(last.FilePath),
		FileSize: size,
	}, nil
}

// removeOversizeMedia deletes media files in dir that are larger than maxBytes.
// It does nothing when maxBytes is not positive.
func (r *MediaDownloadRepository) removeOversizeMedia(dir string, maxBytes int64) {
	if maxBytes <= 0 {
		return
	}
	items, err := ClassifyOutputDir(dir)
	if err != nil {
		return
	}
	for _, item := range items {
		info, err := os.Stat(item.FilePath)
		if err != nil || info.Size() <= maxBytes {
			continue
		}
		if err := os.Remove(item.FilePath); err != nil {
			r.logger.Warn(fmt.Sprintf("Failed to remove oversize file %s: %v", filepath.Base(item.FilePath), err))
			continue
		}
		r.logger.Info(fmt.Sprintf("Removed oversize gallery-dl file %s (%dMB)", filepath.Base(item.FilePath), info.Size()/1024/1024))
	}
}

// buildGalleryDlArgs builds the gallery-dl argument list; the URL is always the last element.
func (r *MediaDownloadRepository) buildGalleryDlArgs(url, outputDir string) []string {
	config := r.environment.CommonDownloaderConfiguration
	args := []string{"--no-input", "--no-mtime", "-D", outputDir}

	if mb := r.environment.VideoDownloaderConfiguration.MaxFileSizeMB; mb > 0 {
		args = append(args, "--filesize-max", fmt.Sprintf("%dM", mb))
	}

	args = append(args, "--http-timeout", "30", "-R", "2", "--range", "1-20")

	if config.ForceIPv4 {
		args = append(args, "-4")
	}

	if config.SleepInterval > 0 && config.MaxSleepInterval >= config.SleepInterval {
		args = append(args, "--sleep", fmt.Sprintf("%s-%s",
			strconv.FormatFloat(config.SleepInterval, 'f', -1, 64),
			strconv.FormatFloat(config.MaxSleepInterval, 'f', -1, 64)))
	}

	if config.CookiesFromBrowser != nil && *config.CookiesFromBrowser != "" {
		args = append(args, "--cookies-from-browser", *config.CookiesFromBrowser)
	}

	return append(args, url)
}

// ClassifyOutputDir scans a directory for downloaded media files, classifies them
// by extension (images vs videos), and returns them sorted by modification time ascending.
func ClassifyOutputDir(dir string) ([]entity.MediaItem, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	imageExts := map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true}
	videoExts := map[string]bool{".mp4": true, ".mkv": true, ".webm": true}

	type fileWithTime struct {
		path    string
		modTime time.Time
		mType   entity.MediaType
	}
	var files []fileWithTime

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		var mType entity.MediaType
		if imageExts[ext] {
			mType = entity.MediaTypePhoto
		} else if videoExts[ext] {
			mType = entity.MediaTypeVideo
		} else {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, fileWithTime{
			path:    filepath.Join(dir, entry.Name()),
			modTime: info.ModTime(),
			mType:   mType,
		})
	}

	// Sort by modification time ascending (preserves yt-dlp download order)
	// Equal modification times fall back to the file name so the order is deterministic
	sort.Slice(files, func(i, j int) bool {
		if !files[i].modTime.Equal(files[j].modTime) {
			return files[i].modTime.Before(files[j].modTime)
		}
		return filepath.Base(files[i].path) < filepath.Base(files[j].path)
	})

	items := make([]entity.MediaItem, len(files))
	for i, f := range files {
		items[i] = entity.MediaItem{
			FilePath: f.path,
			Type:     f.mType,
			Order:    i,
		}
	}
	return items, nil
}

// applyYtdlpOptions applies yt-dlp configuration options from the environment
func (r *MediaDownloadRepository) applyYtdlpOptions(dl *ytdlp.Command) *ytdlp.Command {
	config := r.environment.CommonDownloaderConfiguration

	// Browser cookies for authentication
	if config.CookiesFromBrowser != nil && *config.CookiesFromBrowser != "" {
		dl = dl.CookiesFromBrowser(*config.CookiesFromBrowser)
	}

	// Force IPv4 if configured
	if config.ForceIPv4 {
		dl = dl.ForceIPv4()
	}

	// Sleep interval for rate limiting
	if config.SleepInterval > 0 {
		dl = dl.SleepInterval(config.SleepInterval)
	}

	// Maximum sleep interval for random delays
	if config.MaxSleepInterval > 0 {
		dl = dl.MaxSleepInterval(config.MaxSleepInterval)
	}

	// Additional extractor arguments
	for _, extractorArg := range config.ExtractorArgs {
		if extractorArg != "" {
			dl = dl.ExtractorArgs(extractorArg)
		}
	}

	// Custom HTTP headers
	for _, header := range config.CustomHeaders {
		if header != "" {
			dl = dl.AddHeaders(header)
		}
	}

	// Container used when yt-dlp has to merge separate video and audio streams
	if format := r.environment.VideoDownloaderConfiguration.OutputFormat; format != "" {
		dl = dl.MergeOutputFormat(format)
	}

	// Download only the video when the URL refers to both a video and a playlist
	dl = dl.NoPlaylist()

	return dl
}
