// socialdl-api — a small HTTP API in front of yt-dlp.
//
// One endpoint pair covers every site yt-dlp supports: YouTube, Facebook,
// TikTok, Instagram, Twitter/X, Reddit, Twitch, Snapchat, Pinterest, Vimeo,
// SoundCloud and ~1000 more.
//
//	GET /health            liveness (no auth)
//	GET /info?url=…        metadata JSON
//	GET /download?url=…    media file (add &height=720 to cap quality)
//	GET /audio?url=…       audio only
//
// Media is downloaded to a per-request temp dir and deleted right after the
// response is written — nothing is kept on disk.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"socialdl-api/internal/api"
	"socialdl-api/internal/config"
	"socialdl-api/internal/downloader"
)

func main() {
	cfg := config.Load()

	dl := downloader.New(cfg.YtDlpPath, cfg.FFmpegPath, cfg.TempDir,
		cfg.MaxMB, cfg.MaxDurS, cfg.TimeoutS)
	if cfg.YtDlpCookies != "" {
		if _, err := os.Stat(cfg.YtDlpCookies); err == nil {
			dl.SetCookies(cfg.YtDlpCookies)
			log.Printf("🔐 using signed-in cookies: %s", cfg.YtDlpCookies)
		} else {
			log.Printf("⚠️  cookie file %q not found — logged-in videos may fail", cfg.YtDlpCookies)
		}
	}
	dl.SetProxy(cfg.YtDlpProxy)
	dl.SetPluginDirs(cfg.YtDlpPluginDirs)
	dl.SetPotURL(cfg.YtDlpPotURL)
	dl.SetJSRuntimes(cfg.YtDlpJSRuntimes)
	dl.SetPlayerClients(cfg.YtDlpPlayerClient)
	if cfg.YtDlpExtraArgs != "" {
		dl.SetExtraArgs(cfg.YtDlpExtraArgs)
	}
	if err := dl.Available(); err != nil {
		log.Printf("⚠️  %v", err)
	} else {
		log.Printf("✅ yt-dlp ready (%s)", cfg.YtDlpPath)
	}
	if cfg.YtDlpPotURL != "" {
		log.Printf("🎫 PO token server: %s", cfg.YtDlpPotURL)
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.New(dl, cfg.APIKey, cfg.TempDir, 2).Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		// Long timeout: big downloads on slow links are normal.
		WriteTimeout: time.Duration(cfg.TimeoutS+60) * time.Second,
	}

	go func() {
		log.Printf("🚀 socialdl-api listening on %s", cfg.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	log.Println("shutting down…")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}
