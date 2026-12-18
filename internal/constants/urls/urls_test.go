package urls

import (
	"fmt"
	"strings"
	"testing"
)

func TestEPGURL(t *testing.T) {
	got := fmt.Sprintf(EPGURL, 1, 143)
	want := "https://jiotv.data.cdn.jio.com/apis/v1.3/getepg/get?offset=1&channel_id=143"

	if got != want {
		t.Fatalf("EPGURL formatted as %q, want %q", got, want)
	}
}

func TestZee5LaunchAPIURL(t *testing.T) {
	if !strings.Contains(Zee5LaunchAPIURL, "/appconfig?") || !strings.Contains(Zee5LaunchAPIURL, "platform_name=android_app") {
		t.Fatalf("Zee5LaunchAPIURL = %q, expected Android appconfig URL", Zee5LaunchAPIURL)
	}
}

func TestJioHotstarURLs(t *testing.T) {
	if !strings.HasSuffix(JioHotstarBFFBaseURL, "/api/internal/bff") {
		t.Fatalf("JioHotstarBFFBaseURL = %q, expected /api/internal/bff suffix", JioHotstarBFFBaseURL)
	}
	if !strings.Contains(JioHotstarSitemapLiveTVURL, "new-sitemap-LIVE_TV-1.xml") {
		t.Fatalf("JioHotstarSitemapLiveTVURL = %q, expected LIVE_TV sitemap", JioHotstarSitemapLiveTVURL)
	}
}
