// Package downloader wraps yt-dlp for every site yt-dlp supports:
// YouTube, Facebook, TikTok, Instagram, Twitter/X, Reddit, Twitch,
// Snapchat, Pinterest, Vimeo, SoundCloud, and ~1000 more.
package downloader

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Sentinel errors callers can map to HTTP status codes.
var (
	ErrTooLarge    = errors.New("the media is larger than the allowed size")
	ErrTooLong     = errors.New("the media is longer than the allowed duration")
	ErrUnsupported = errors.New("this link is not supported or is unavailable")
	ErrBlocked     = errors.New("the site is blocking this server's IP")
)

// Info is the metadata returned by /info.
type Info struct {
	Title       string `json:"title"`
	Author      string `json:"author"`
	Uploader    string `json:"uploader,omitempty"`
	Views       int64  `json:"views"`
	DurationSec int    `json:"duration_seconds"`
	UploadDate  string `json:"upload_date,omitempty"` // YYYYMMDD
	Thumbnail   string `json:"thumbnail,omitempty"`
	URL         string `json:"url"`
	Extractor   string `json:"extractor"` // "youtube", "tiktok", ...
	IsShort     bool   `json:"is_short"`
	Heights     []int  `json:"heights"` // available video heights, desc
}

// Request describes what to download.
type Request struct {
	URL       string
	AudioOnly bool
	MaxHeight int // 0 = best available
}

// Result describes a successfully downloaded file.
type Result struct {
	Path      string
	Title     string
	Size      int64
	Ext       string
	Extractor string
}

// Downloader is safe for concurrent use.
type Downloader struct {
	ytdlp              string
	ffmpeg             string
	dir                string
	cookies            string
	cookiesFromBrowser string
	proxy              string
	extraArgs          []string
	pluginDirs         string
	potURL             string
	jsRuntimes         string
	playerClients      string
	maxBytes           int64
	maxDurS            int
	timeout            time.Duration
}

func New(ytdlp, ffmpeg, dir string, maxMB int64, maxDurS, timeoutS int) *Downloader {
	return &Downloader{
		ytdlp:         ytdlp,
		ffmpeg:        ffmpeg,
		dir:           dir,
		maxBytes:      maxMB * 1024 * 1024,
		maxDurS:       maxDurS,
		timeout:       time.Duration(timeoutS) * time.Second,
		playerClients: "default,-tv_downgraded,web_embedded",
	}
}

func (d *Downloader) SetCookies(path string)         { d.cookies = path }
func (d *Downloader) SetCookiesFromBrowser(b string) { d.cookiesFromBrowser = b }
func (d *Downloader) SetProxy(p string)              { d.proxy = p }
func (d *Downloader) SetPluginDirs(dirs string)      { d.pluginDirs = dirs }
func (d *Downloader) SetPotURL(u string)             { d.potURL = u }
func (d *Downloader) SetJSRuntimes(r string)         { d.jsRuntimes = r }
func (d *Downloader) SetPlayerClients(c string)      { d.playerClients = c }
func (d *Downloader) SetExtraArgs(args string)       { d.extraArgs = strings.Fields(args) }

// WithDir returns a shallow copy that downloads into dir instead of the
// shared directory. Used by the HTTP layer to isolate concurrent requests.
func (d *Downloader) WithDir(dir string) *Downloader {
	c := *d
	c.dir = dir
	return &c
}

// Available reports whether the configured yt-dlp binary runs.
func (d *Downloader) Available() error {
	if err := exec.Command(d.ytdlp, "--version").Run(); err != nil {
		return fmt.Errorf("yt-dlp not runnable at %q: %w", d.ytdlp, err)
	}
	return nil
}

// commonArgs returns arguments shared by Probe and Get.
func (d *Downloader) commonArgs() []string {
	var args []string
	switch {
	case d.cookiesFromBrowser != "":
		args = append(args, "--cookies-from-browser", d.cookiesFromBrowser)
	case d.cookies != "":
		args = append(args, "--cookies", d.cookies)
	}
	if d.proxy != "" {
		args = append(args, "--proxy", d.proxy)
	}
	if d.jsRuntimes != "" {
		args = append(args, "--js-runtimes", d.jsRuntimes)
	}
	if d.pluginDirs != "" {
		args = append(args, "--plugin-dirs", d.pluginDirs)
	}
	if c := strings.TrimSpace(d.playerClients); c != "" && !strings.EqualFold(c, "none") {
		// Only meaningful for YouTube; harmless elsewhere.
		args = append(args, "--extractor-args", "youtube:player_client="+c)
	}
	if d.potURL != "" {
		args = append(args, "--extractor-args", "youtubepot-bgutilhttp:base_url="+d.potURL)
	}
	args = append(args, d.extraArgs...)
	return args
}

func (d *Downloader) cmd(ctx context.Context, extra ...string) *exec.Cmd {
	args := append([]string{"--no-warnings", "--no-playlist"}, extra...)
	args = append(args, d.commonArgs()...)
	c := exec.CommandContext(ctx, d.ytdlp, args...)
	// yt-dlp inherits proxy env; strip it so direct connections stay direct
	// unless an explicit --proxy was configured.
	if d.proxy == "" {
		c.Env = filterProxy(os.Environ())
	}
	return c
}

func filterProxy(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k := strings.SplitN(kv, "=", 2)[0]
		switch strings.ToLower(k) {
		case "http_proxy", "https_proxy", "all_proxy", "no_proxy":
			continue
		}
		out = append(out, kv)
	}
	return out
}

type ffprobeJSON struct {
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

// Probe fetches metadata without downloading the media.
func (d *Downloader) Probe(ctx context.Context, rawURL string) (*Info, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	tmpl := `%(title)s` + "\x1f" + `%(channel)s` + "\x1f" + `%(uploader)s` + "\x1f" +
		`%(view_count)d` + "\x1f" + `%(duration)s` + "\x1f" + `%(upload_date)s` + "\x1f" +
		`%(thumbnail)s` + "\x1f" + `%(extractor)s` + "\x1f" + `%(is_short)s`
	out, err := d.cmd(ctx, "--skip-download", "--print", tmpl, rawURL).Output()
	if err != nil {
		return nil, classify(err)
	}
	parts := strings.Split(strings.TrimSpace(string(out)), "\x1f")
	for len(parts) < 9 {
		parts = append(parts, "")
	}
	dur, _ := strconv.Atoi(parts[4])
	views, _ := strconv.ParseInt(parts[3], 10, 64)

	info := &Info{
		Title: parts[0], Author: parts[1], Uploader: parts[2],
		Views: views, DurationSec: dur, UploadDate: parts[5],
		Thumbnail: parts[6], Extractor: parts[7], URL: rawURL,
		IsShort: parts[8] == "True",
	}
	if info.Author == "" {
		info.Author = info.Uploader
	}
	if info.Extractor == "" {
		info.Extractor = "unknown"
	}
	if strings.Contains(strings.ToLower(info.Extractor), "shorts") ||
		strings.Contains(rawURL, "/shorts/") {
		info.IsShort = true
	}

	// Duration guard (cheap: we already have it from the print above).
	if d.maxDurS > 0 && info.DurationSec > d.maxDurS {
		return info, ErrTooLong
	}
	info.Heights = d.heights(ctx, rawURL)
	return info, nil
}

// heights asks yt-dlp for the available video heights (descending).
func (d *Downloader) heights(ctx context.Context, rawURL string) []int {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	out, err := d.cmd(ctx, "--skip-download", "-F", rawURL).Output()
	if err != nil {
		return nil
	}
	seen := map[int]bool{}
	var hs []int
	for _, line := range strings.Split(string(out), "\n") {
		// e.g. "248  webm  1920x1080 ..."
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		res := f[2]
		if i := strings.IndexByte(res, 'x'); i > 0 {
			if h, err := strconv.Atoi(res[i+1:]); err == nil && h > 0 && !seen[h] {
				seen[h] = true
				hs = append(hs, h)
			}
		}
	}
	// descending
	for i := 0; i < len(hs); i++ {
		for j := i + 1; j < len(hs); j++ {
			if hs[j] > hs[i] {
				hs[i], hs[j] = hs[j], hs[i]
			}
		}
	}
	return hs
}

// Get downloads the media into the temp dir. The caller owns cleanup.
func (d *Downloader) Get(ctx context.Context, req Request) (*Result, error) {
	if err := os.MkdirAll(d.dir, 0o755); err != nil {
		return nil, err
	}
	out := filepath.Join(d.dir, "%(id)s.%(ext)s")

	extra := []string{"-o", out}
	if req.AudioOnly {
		extra = append(extra, "-f", "bestaudio/best", "-x")
		if d.ffmpeg != "" {
			extra = append(extra, "--audio-format", "mp3", "--audio-quality", "0")
		}
	} else {
		f := d.format(req)
		if f != "" {
			extra = append(extra, "-f", f)
		}
		if d.ffmpeg != "" {
			extra = append(extra, "--merge-output-format", "mp4")
		}
	}
	extra = append(extra, "--max-filesize", fmt.Sprintf("%d", d.maxBytes))
	extra = append(extra, req.URL)

	ctx, cancel := context.WithTimeout(ctx, d.timeout)
	defer cancel()

	var stderr bytes.Buffer
	cmd := d.cmd(ctx, extra...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, d.classifyWithStderr(err, stderr.String())
	}

	// Newest file in the temp dir is ours.
	p, sz, err := newest(d.dir)
	if err != nil {
		return nil, err
	}
	ext := strings.TrimPrefix(filepath.Ext(p), ".")
	title := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))

	var extractor string
	if info, perr := d.Probe(ctx, req.URL); perr == nil {
		extractor = info.Extractor
		if title == "" || title == info.Extractor {
			title = info.Title
		}
	}
	return &Result{Path: p, Title: title, Size: sz, Ext: ext, Extractor: extractor}, nil
}

// format picks a yt-dlp -f expression honouring the height cap.
func (d *Downloader) format(req Request) string {
	if req.MaxHeight > 0 {
		cap := fmt.Sprintf("[height<=%d]", req.MaxHeight)
		return "bv*" + cap + "+ba/b" + cap + "/b"
	}
	return "bv*+ba/b"
}

func (d *Downloader) classifyWithStderr(err error, stderr string) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("the download timed out: %w", err)
	}
	low := strings.ToLower(stderr)
	switch {
	case strings.Contains(low, "file is larger than max-filesize"),
		strings.Contains(low, "exceeds maximum"):
		return ErrTooLarge
	case strings.Contains(low, "sign in to confirm"),
		strings.Contains(low, "not a bot"),
		strings.Contains(low, "page needs to be reloaded"):
		return ErrBlocked
	case strings.Contains(low, "unsupported url"),
		strings.Contains(low, "no video formats found"),
		strings.Contains(low, "is not a valid url"):
		return ErrUnsupported
	}
	return classify(err)
}

func classify(err error) error {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return fmt.Errorf("%w: %s", ErrUnsupported, firstLine(ee.Stderr))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("timed out: %w", err)
	}
	return err
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// newest returns the most recently modified file in dir.
func newest(dir string) (string, int64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", 0, err
	}
	var best string
	var bestTime time.Time
	var bestSize int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(e.Name(), ".part") || strings.HasSuffix(e.Name(), ".ytdl") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.Size() == 0 {
			continue
		}
		if best == "" || info.ModTime().After(bestTime) {
			best, bestTime, bestSize = filepath.Join(dir, e.Name()), info.ModTime(), info.Size()
		}
	}
	if best == "" {
		return "", 0, errors.New("download produced no file")
	}
	return best, bestSize, nil
}

// Keep the json import used (ffprobeJSON reserved for future duration checks).
var _ = json.Marshal
var _ = ffprobeJSON{}
