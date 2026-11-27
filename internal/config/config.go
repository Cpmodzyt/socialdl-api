package config

import (
	"fmt"
	"os"
	"strings"
)

// Config holds everything the API needs, read once at boot.
type Config struct {
	Addr string // listen address, e.g. ":8080"

	// API_KEY protects every endpoint except /health. Empty = open (local only!).
	APIKey string

	// yt-dlp
	YtDlpPath         string
	FFmpegPath        string
	YtDlpCookies      string // Netscape cookies file (the signed-in Google session)
	YtDlpPotURL       string // bgutil PO token server, e.g. http://127.0.0.1:4416
	YtDlpPluginDirs   string
	YtDlpJSRuntimes   string
	YtDlpPlayerClient string // YouTube client list (workaround for yt-dlp#17389)
	YtDlpProxy        string
	YtDlpExtraArgs    string

	// Limits
	MaxMB    int64 // max download size
	MaxDurS  int   // max duration in seconds
	TimeoutS int   // per-request timeout
	TempDir  string
}

func getenv(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// Load reads configuration from the environment (and .env if present).
func Load() *Config {
	loadDotEnv(".env")
	return &Config{
		Addr:              getenv("PORT", ":8080"),
		APIKey:            os.Getenv("API_KEY"),
		YtDlpPath:         getenv("YTDLP_PATH", "yt-dlp"),
		FFmpegPath:        os.Getenv("FFMPEG_PATH"),
		YtDlpCookies:      getenv("YTDLP_COOKIES", "cookies.txt"),
		YtDlpPotURL:       os.Getenv("YTDLP_POT_URL"),
		YtDlpPluginDirs:   os.Getenv("YTDLP_PLUGIN_DIRS"),
		YtDlpJSRuntimes:   getenv("YTDLP_JS_RUNTIMES", "node"),
		YtDlpPlayerClient: getenv("YTDLP_PLAYER_CLIENT", "default,-tv_downgraded,web_embedded"),
		YtDlpProxy:        os.Getenv("YTDLP_PROXY"),
		YtDlpExtraArgs:    os.Getenv("YTDLP_EXTRA_ARGS"),
		MaxMB:             getenvInt64("MAX_MB", 256),
		MaxDurS:           getenvInt("MAX_DURATION_SECONDS", 900),
		TimeoutS:          getenvInt("TIMEOUT_SECONDS", 600),
		TempDir:           getenv("TEMP_DIR", os.TempDir()),
	}
}

// loadDotEnv parses a simple KEY=VALUE .env file into the process env.
// Existing env vars win over file values.
func loadDotEnv(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		if k == "" {
			continue
		}
		if _, exists := os.LookupEnv(k); !exists {
			_ = os.Setenv(k, v)
		}
	}
}

func getenvInt(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	var n int
	if _, err := fmt.Sscanf(v, "%d", &n); err != nil || n <= 0 {
		return def
	}
	return n
}

func getenvInt64(key string, def int64) int64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	var n int64
	if _, err := fmt.Sscanf(v, "%d", &n); err != nil || n <= 0 {
		return def
	}
	return n
}
