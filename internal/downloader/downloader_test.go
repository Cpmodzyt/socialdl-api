package downloader

import (
	"strings"
	"testing"
)

func TestCommonArgsIncludesPlayerClientWorkaround(t *testing.T) {
	d := New("yt-dlp", "", t.TempDir(), 100, 600, 60)
	d.SetCookies("cookies.txt")
	d.SetJSRuntimes("node")
	d.SetPlayerClients("default,-tv_downgraded,web_embedded")
	args := strings.Join(d.commonArgs(), " ")
	for _, want := range []string{
		"--cookies cookies.txt",
		"--js-runtimes node",
		"--extractor-args youtube:player_client=default,-tv_downgraded,web_embedded",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("args missing %q\ngot: %s", want, args)
		}
	}
}

func TestCommonArgsNoneDisablesPlayerClient(t *testing.T) {
	d := New("yt-dlp", "", t.TempDir(), 100, 600, 60)
	d.SetPlayerClients("none")
	for _, a := range d.commonArgs() {
		if strings.Contains(a, "player_client") {
			t.Errorf("player_client should be disabled with 'none', got %q", a)
		}
	}
}

func TestCommonArgsCookiesFromBrowserWins(t *testing.T) {
	d := New("yt-dlp", "", t.TempDir(), 100, 600, 60)
	d.SetCookies("file.txt")
	d.SetCookiesFromBrowser("chrome")
	args := strings.Join(d.commonArgs(), " ")
	if strings.Contains(args, "--cookies file.txt") {
		t.Error("--cookies-from-browser should take precedence over --cookies")
	}
	if !strings.Contains(args, "--cookies-from-browser chrome") {
		t.Errorf("missing browser cookies, got: %s", args)
	}
}

func TestFormatHonoursHeightCap(t *testing.T) {
	d := New("yt-dlp", "", t.TempDir(), 100, 600, 60)
	if got := d.format(Request{MaxHeight: 720}); got != "bv*[height<=720]+ba/b[height<=720]/b" {
		t.Errorf("format(720) = %q", got)
	}
	if got := d.format(Request{}); got != "bv*+ba/b" {
		t.Errorf("format(0) = %q", got)
	}
}

func TestFilterProxy(t *testing.T) {
	out := filterProxy([]string{"PATH=/bin", "http_proxy=http://x", "HTTPS_PROXY=http://y", "HOME=/root"})
	joined := strings.Join(out, " ")
	if strings.Contains(strings.ToLower(joined), "proxy") {
		t.Errorf("proxy vars should be stripped, got: %s", joined)
	}
	if !strings.Contains(joined, "PATH=/bin") || !strings.Contains(joined, "HOME=/root") {
		t.Errorf("non-proxy vars must survive, got: %s", joined)
	}
}

func TestWithDirIsolatesDownloads(t *testing.T) {
	d := New("yt-dlp", "", "/tmp/a", 100, 600, 60)
	c := d.WithDir("/tmp/b")
	if c.dir != "/tmp/b" || d.dir != "/tmp/a" {
		t.Errorf("WithDir must not mutate the original: orig=%q copy=%q", d.dir, c.dir)
	}
}
