// Package api is the HTTP surface of socialdl-api:
//
//	GET /health            liveness + readiness (no auth)
//	GET /info?url=…        metadata JSON
//	GET /download?url=…    streams the media file back
//	GET /audio?url=…       streams audio only (mp3 when ffmpeg is present)
//
// Every endpoint except /health requires the API key via
// `Authorization: Bearer <key>` or `X-API-Key: <key>`.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"socialdl-api/internal/downloader"
)

type Server struct {
	dl       *downloader.Downloader
	apiKey   string
	tempRoot string
	sem      chan struct{} // concurrency limiter
}

func New(dl *downloader.Downloader, apiKey, tempRoot string, concurrency int) *Server {
	if concurrency <= 0 {
		concurrency = 2
	}
	return &Server{
		dl:       dl,
		apiKey:   strings.TrimSpace(apiKey),
		tempRoot: tempRoot,
		sem:      make(chan struct{}, concurrency),
	}
}

// Routes returns the http.Handler for the whole API.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/info", s.auth(s.handleInfo))
	mux.HandleFunc("/download", s.auth(s.handleDownload(false)))
	mux.HandleFunc("/audio", s.auth(s.handleDownload(true)))
	return withLogging(mux)
}

// ---------- middleware ----------

func withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.apiKey == "" {
			next(w, r)
			return
		}
		got := r.Header.Get("X-API-Key")
		if got == "" {
			if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer ") {
				got = strings.TrimPrefix(a, "Bearer ")
			}
		}
		if got != s.apiKey {
			writeErr(w, http.StatusUnauthorized, "invalid or missing API key")
			return
		}
		next(w, r)
	}
}

// ---------- handlers ----------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	status := "ok"
	if err := s.dl.Available(); err != nil {
		status = "yt-dlp unavailable: " + err.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "time": time.Now().UTC()})
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	u, err := validURL(r.URL.Query().Get("url"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.acquire(w) {
		return
	}
	defer s.release()

	info, err := s.dl.Probe(r.Context(), u)
	if err != nil {
		writeDownloaderErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleDownload(audioOnly bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := validURL(r.URL.Query().Get("url"))
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		maxHeight := 0
		if h := r.URL.Query().Get("height"); h != "" {
			maxHeight, _ = strconv.Atoi(h)
		}
		if !s.acquire(w) {
			return
		}
		defer s.release()

		// Per-request temp dir, removed on return (we never keep media).
		dir, cleanup, err := s.workDir()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "could not create temp dir")
			return
		}
		defer cleanup()

		res, err := s.dl.WithDir(dir).Get(r.Context(), downloader.Request{
			URL: u, AudioOnly: audioOnly, MaxHeight: maxHeight,
		})
		if err != nil {
			writeDownloaderErr(w, err)
			return
		}

		name := safeName(res.Title) + "." + res.Ext
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
		w.Header().Set("Content-Type", contentTypeFor(res.Ext))
		w.Header().Set("X-Extractor", res.Extractor)
		w.Header().Set("Content-Length", strconv.FormatInt(res.Size, 10))
		http.ServeFile(w, r, res.Path)
	}
}

// ---------- helpers ----------

func (s *Server) acquire(w http.ResponseWriter) bool {
	select {
	case s.sem <- struct{}{}:
		return true
	default:
		writeErr(w, http.StatusTooManyRequests, "server busy, try again in a moment")
		return false
	}
}
func (s *Server) release() { <-s.sem }

func (s *Server) workDir() (string, func(), error) {
	dir := filepath.Join(s.tempRoot, fmt.Sprintf("dl-%d-%d", os.Getpid(), time.Now().UnixNano()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", func() {}, err
	}
	return dir, func() { _ = os.RemoveAll(dir) }, nil
}

func validURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("missing ?url= parameter")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("url must be a valid http(s) link")
	}
	return raw, nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeDownloaderErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, downloader.ErrTooLarge):
		writeErr(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, downloader.ErrTooLong):
		writeErr(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, downloader.ErrBlocked):
		writeErr(w, http.StatusFailedDependency, err.Error())
	case errors.Is(err, downloader.ErrUnsupported):
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\n', '\r':
			return '_'
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if s == "" {
		s = "download"
	}
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

func contentTypeFor(ext string) string {
	switch strings.ToLower(ext) {
	case "mp4", "m4v":
		return "video/mp4"
	case "webm":
		return "video/webm"
	case "mkv":
		return "video/x-matroska"
	case "mp3":
		return "audio/mpeg"
	case "m4a":
		return "audio/mp4"
	case "opus":
		return "audio/opus"
	case "jpg", "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "webp":
		return "image/webp"
	case "gif":
		return "image/gif"
	case "json":
		return "application/json"
	default:
		return "application/octet-stream"
	}
}
