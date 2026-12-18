package jiohotstar

import "testing"

func TestParseWatchPageClearPlayback(t *testing.T) {
	body := []byte(`{"success":{"page":{"spaces":{"player":{"widget_wrappers":[{"template":"PlayerWidget","widget":{"data":{"player_config":{"media_asset_v2":{"primary":{"content_url":"https://cdn.example/live.mpd","license_url":"https://license.example/wv","playback_tags":"encryption:widevine"},"fallback":{"content_url":"https://cdn.example/live.m3u8?token=abc"}}}}}}]}}}}}`)
	protected := parseWatchPageResultWithDRM(body, true)
	if !protected.isDRM || protected.licenseURL == "" {
		t.Fatalf("expected protected primary, got %+v", protected)
	}
	clear := parseWatchPageResultWithDRM(body, false)
	if clear.isDRM || clear.licenseURL != "" || clear.playbackURL != "https://cdn.example/live.m3u8?token=abc" {
		t.Fatalf("expected clear fallback, got %+v", clear)
	}
}

func TestParseWatchPageClearPlaybackRejectsProtectedHLS(t *testing.T) {
	body := []byte(`{"success":{"page":{"spaces":{"player":{"widget_wrappers":[{"template":"PlayerWidget","widget":{"data":{"player_config":{"media_asset_v2":{"primary":{"content_url":"https://cdn.example/live.m3u8","playback_tags":"encryption:widevine"}}}}}}]}}}}}`)
	if got := parseWatchPageResultWithDRM(body, false); got.playbackURL != "" {
		t.Fatalf("unexpected protected stream: %+v", got)
	}
}
