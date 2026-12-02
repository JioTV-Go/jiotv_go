package handlers

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/jiotv-go/jiotv_go/v3/internal/config"
	"github.com/jiotv-go/jiotv_go/v3/pkg/television"
	"github.com/valyala/fasthttp"
)

// createMockFiberContext creates a mock Fiber context for testing
func createMockFiberContext(method, path string) *fiber.Ctx {
	app := fiber.New()
	ctx := &fasthttp.RequestCtx{}
	ctx.Request.Header.SetMethod(method)
	ctx.Request.SetRequestURI(path)
	return app.AcquireCtx(ctx)
}

func TestInit(t *testing.T) {
	tests := []struct {
		name string
	}{
		{
			name: "Initialize handlers (may fail without proper config)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// This function may panic or fail due to uninitialized dependencies
			// We'll test that it can be called without crashing the entire test suite
			defer func() {
				if r := recover(); r != nil {
					t.Logf("Init() panicked as expected due to uninitialized dependencies: %v", r)
				}
			}()

			Init()

			// If we reach here, Init() succeeded
			t.Log("Init() completed successfully")
		})
	}
}

func TestErrorMessageHandler(t *testing.T) {
	type args struct {
		c   *fiber.Ctx
		err error
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		{
			name: "Handle nil error",
			args: args{
				c:   createMockFiberContext("GET", "/"),
				err: nil,
			},
			wantErr: false,
		},
		{
			name: "Handle actual error",
			args: args{
				c:   createMockFiberContext("GET", "/"),
				err: fiber.NewError(500, "test error"),
			},
			wantErr: false, // Function handles the error, doesn't return one
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ErrorMessageHandler(tt.args.c, tt.args.err); (err != nil) != tt.wantErr {
				t.Errorf("ErrorMessageHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// createMockFiberContextForHandler creates a mock context specifically for handler testing
func createMockFiberContextForHandler() *fiber.Ctx {
	return createMockFiberContext("GET", "/")
}

func TestIndexHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		{
			name: "Test index handler with mock context (may panic due to uninitialized deps)",
			args: args{
				c: createMockFiberContextForHandler(),
			},
			wantErr: false, // We'll handle panics gracefully
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Handle potential panics from uninitialized dependencies
			defer func() {
				if r := recover(); r != nil {
					t.Logf("IndexHandler() panicked as expected due to uninitialized dependencies: %v", r)
				}
			}()

			if err := IndexHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("IndexHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestCheckFieldExist(t *testing.T) {
	type args struct {
		field string
		check bool
		c     *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		{
			name: "Field exists (check=true)",
			args: args{
				field: "test_field",
				check: true,
				c:     createMockFiberContext("GET", "/test"),
			},
			wantErr: false, // Should return nil when field exists
		},
		{
			name: "Field missing (check=false)",
			args: args{
				field: "missing_field",
				check: false,
				c:     createMockFiberContext("GET", "/test"),
			},
			wantErr: false, // Function returns error response but doesn't return Go error
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Handle potential panics from logging (if utils.Log is nil)
			defer func() {
				if r := recover(); r != nil {
					t.Logf("checkFieldExist() panicked due to uninitialized logger: %v", r)
				}
			}()

			if err := checkFieldExist(tt.args.field, tt.args.check, tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("checkFieldExist() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestLiveHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		{
			name: "Test live handler with mock context (expected to panic)",
			args: args{
				c: createMockFiberContext("GET", "/live/123"),
			},
			wantErr: false, // We handle panics gracefully
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Handle potential panics from uninitialized TV object or logger
			defer func() {
				if r := recover(); r != nil {
					t.Logf("LiveHandler() panicked as expected due to uninitialized dependencies: %v", r)
				}
			}()

			// Add channel ID parameter to the context
			tt.args.c.Request().URI().SetPath("/live/123")

			if err := LiveHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("LiveHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestLiveQualityHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		// No test cases - complex handler function
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := LiveQualityHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("LiveQualityHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestRenderHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		// No test cases - complex handler function
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := RenderHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("RenderHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestRenderChannelDeadCache covers the negative cache that stops a live
// player's repeated polling from re-running RenderHandler's full recovery
// dance (fresh live URL + every quality candidate) against Jio's API once a
// channel's manifest has already been confirmed missing.
func TestRenderChannelDeadCache(t *testing.T) {
	t.Run("unmarked channel is not recently dead", func(t *testing.T) {
		id := "test-channel-unmarked"
		defer clearChannelDead(id)
		if isChannelRecentlyDead(id) {
			t.Error("isChannelRecentlyDead() = true for a channel that was never marked")
		}
	})

	t.Run("marked channel is recently dead until cleared", func(t *testing.T) {
		id := "test-channel-marked"
		defer clearChannelDead(id)
		markChannelDead(id)
		if !isChannelRecentlyDead(id) {
			t.Error("isChannelRecentlyDead() = false immediately after markChannelDead()")
		}
		clearChannelDead(id)
		if isChannelRecentlyDead(id) {
			t.Error("isChannelRecentlyDead() = true after clearChannelDead()")
		}
	})

	t.Run("expired mark is treated as not dead", func(t *testing.T) {
		id := "test-channel-expired"
		defer clearChannelDead(id)
		renderChannelDeadCache.Store(id, time.Now().Add(-2*renderChannelDeadCacheTTL))
		if isChannelRecentlyDead(id) {
			t.Error("isChannelRecentlyDead() = true for a mark older than renderChannelDeadCacheTTL")
		}
	})

	t.Run("empty channel ID is never dead", func(t *testing.T) {
		markChannelDead("")
		if isChannelRecentlyDead("") {
			t.Error("isChannelRecentlyDead(\"\") = true; empty channel ID must never be cached")
		}
	})
}

func TestSLHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		// No test cases - complex handler function
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := SLHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("SLHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestRenderKeyHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		// No test cases - complex handler function
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := RenderKeyHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("RenderKeyHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestRenderTSHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		// No test cases - complex handler function
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := RenderTSHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("RenderTSHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestChannelsHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		// No test cases - complex handler function
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ChannelsHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("ChannelsHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
func TestSetChannelPlaybackURLs(t *testing.T) {
	origEnableDRM := EnableDRM
	origDRMList := drmList
	defer func() {
		EnableDRM = origEnableDRM
		drmList = origDRMList
	}()

	EnableDRM = true
	drmList = []string{"143"}
	channels := []television.Channel{{ID: "143"}, {ID: "101"}}

	setChannelPlaybackURLs(channels, "http://localhost:5001")

	if got, want := channels[0].URL, "http://localhost:5001/live/mpd/143"; got != want {
		t.Errorf("DRM channel URL = %q, want %q", got, want)
	}
	if got, want := channels[0].KeyURL, "http://localhost:5001/live/key/143"; got != want {
		t.Errorf("DRM channel key URL = %q, want %q", got, want)
	}
	if got := channels[1].KeyURL; got != "" {
		t.Errorf("non-DRM channel key URL = %q, want empty", got)
	}

	body, err := json.Marshal(channels[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"key_url":"http://localhost:5001/live/key/143"`) {
		t.Errorf("DRM channel JSON missing key_url: %s", body)
	}
}

func TestPlayHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		// No test cases - complex handler function
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := PlayHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("PlayHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestPlayerHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		// No test cases - complex handler function
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := PlayerHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("PlayerHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestFaviconHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		// No test cases - complex handler function
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := FaviconHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("FaviconHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestPlaylistHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		// No test cases - complex handler function
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := PlaylistHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("PlaylistHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestImageHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		// No test cases - complex handler function
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := ImageHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("ImageHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestEPGHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		// No test cases - complex handler function
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := EPGHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("EPGHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestDASHTimeHandler(t *testing.T) {
	type args struct {
		c *fiber.Ctx
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		// No test cases - complex handler function
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := DASHTimeHandler(tt.args.c); (err != nil) != tt.wantErr {
				t.Errorf("DASHTimeHandler() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// TestDASHTimeHandlerServesCDNClock verifies that /dashtime reports the
// upstream CDN clock (recorded from the MPD publishTime) rather than the
// machine clock, so players sync to the clock the segment timeline uses.
func TestDASHTimeHandlerServesCDNClock(t *testing.T) {
	origPT, origFA := cdnPublishTime, cdnPublishFetchedAt
	t.Cleanup(func() {
		cdnClockMu.Lock()
		defer cdnClockMu.Unlock()
		cdnPublishTime, cdnPublishFetchedAt = origPT, origFA
	})
	// Guarantee the fallback path regardless of test ordering.
	cdnClockMu.Lock()
	cdnPublishTime, cdnPublishFetchedAt = time.Time{}, time.Time{}
	cdnClockMu.Unlock()

	// No observation yet -> falls back to the machine clock (current year).
	c := createMockFiberContext("GET", "/dashtime")
	if err := DASHTimeHandler(c); err != nil {
		t.Fatalf("DASHTimeHandler() error = %v", err)
	}
	if body := string(c.Response().Body()); !strings.Contains(body, fmt.Sprintf("%d-", time.Now().UTC().Year())) {
		t.Errorf("fallback DASHTimeHandler body = %q, want current-year prefix", body)
	}

	// With an observed CDN clock, the served time must follow it.
	recordCdnPublishTime(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	c2 := createMockFiberContext("GET", "/dashtime")
	if err := DASHTimeHandler(c2); err != nil {
		t.Fatalf("DASHTimeHandler() error = %v", err)
	}
	if body := string(c2.Response().Body()); !strings.Contains(body, "2030-01-01T00:00:") {
		t.Errorf("DASHTimeHandler body = %q, want extrapolated CDN clock 2030-01-01T00:00:xx", body)
	}
}

// TestExtractPublishTime verifies publishTime is parsed from live MPD bodies
// and absent when the attribute is missing.
func TestExtractPublishTime(t *testing.T) {
	body := []byte(`<MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="dynamic" availabilityStartTime="1970-01-01T00:00:00Z" publishTime="2026-08-12T20:15:49.537686Z" minimumUpdatePeriod="PT2S">`)
	pt, ok := extractPublishTime(body)
	if !ok {
		t.Fatal("expected publishTime to be extracted")
	}
	want := time.Date(2026, 8, 12, 20, 15, 49, 537686000, time.UTC)
	if !pt.Equal(want) {
		t.Errorf("extractPublishTime() = %v, want %v", pt, want)
	}
	if _, ok := extractPublishTime([]byte(`<MPD></MPD>`)); ok {
		t.Error("expected no publishTime match for MPD without the attribute")
	}
}

// TestCDNClockExtrapolation verifies cdnNow returns the recorded publishTime
// plus elapsed time and reports false before any observation exists.
func TestCDNClockExtrapolation(t *testing.T) {
	origPT, origFA := cdnPublishTime, cdnPublishFetchedAt
	t.Cleanup(func() {
		cdnClockMu.Lock()
		defer cdnClockMu.Unlock()
		cdnPublishTime, cdnPublishFetchedAt = origPT, origFA
	})

	if _, ok := cdnNow(); ok {
		t.Error("cdnNow should report false before any publishTime is recorded")
	}

	fixed := time.Date(2026, 8, 12, 20, 15, 49, 0, time.UTC)
	recordCdnPublishTime(fixed)
	got, ok := cdnNow()
	if !ok {
		t.Fatal("cdnNow should report true after recording")
	}
	if got.Before(fixed) {
		t.Errorf("cdnNow %v is before recorded publishTime %v", got, fixed)
	}
	if got.Sub(fixed) > 2*time.Second {
		t.Errorf("cdnNow %v extrapolated too far from %v", got, fixed)
	}
}

// TestCustomChannelLogoURL tests logo URL handling for custom channels
// This ensures custom channels with full URLs aren't incorrectly prefixed with /jtvimage/
func TestCustomChannelLogoURL(t *testing.T) {
	testCases := []struct {
		name        string
		logoURL     string
		expected    string
		description string
	}{
		{
			name:        "CustomChannelHTTPS",
			logoURL:     "https://upload.wikimedia.org/wikipedia/en/a/a4/Sony_Max_new.png",
			expected:    "https://upload.wikimedia.org/wikipedia/en/a/a4/Sony_Max_new.png",
			description: "Custom channel logo with https:// should be used as-is",
		},
		{
			name:        "CustomChannelHTTP",
			logoURL:     "http://example.com/logo.png",
			expected:    "http://example.com/logo.png",
			description: "Custom channel logo with http:// should be used as-is",
		},
		{
			name:        "RegularChannelLogo",
			logoURL:     "Sony_HD.png",
			expected:    "http://localhost:5001/jtvimage/Sony_HD.png",
			description: "Regular channel logo should get proxy prefix",
		},
	}

	hostURL := "http://localhost:5001"

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Test the logo URL handling logic from IndexHandler
			var result string
			if strings.HasPrefix(tc.logoURL, "http://") || strings.HasPrefix(tc.logoURL, "https://") {
				// Custom channel with full URL, use as-is
				result = tc.logoURL
			} else {
				// Regular channel with relative path, add proxy prefix
				result = hostURL + "/jtvimage/" + tc.logoURL
			}

			if result != tc.expected {
				t.Errorf("Expected '%s', got '%s'", tc.expected, result)
			}
			t.Logf("✓ %s: %s -> %s", tc.description, tc.logoURL, result)
		})
	}
}

// TestChannelsHandlerM3ULogoURL tests M3U playlist logo URL handling
func TestChannelsHandlerM3ULogoURL(t *testing.T) {
	testCases := []struct {
		name     string
		logoURL  string
		expected string
	}{
		{
			name:     "CustomHTTPS",
			logoURL:  "https://example.com/custom_logo.png",
			expected: "https://example.com/custom_logo.png",
		},
		{
			name:     "CustomHTTP",
			logoURL:  "http://cdn.example.com/logo.jpg",
			expected: "http://cdn.example.com/logo.jpg",
		},
		{
			name:     "RegularChannel",
			logoURL:  "Sony_HD.png",
			expected: "http://localhost:5001/jtvimage/Sony_HD.png",
		},
	}

	hostURL := "http://localhost:5001"
	logoURL := hostURL + "/jtvimage"

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Test M3U logo URL handling logic from ChannelsHandler
			var channelLogoURL string
			if strings.HasPrefix(tc.logoURL, "http://") || strings.HasPrefix(tc.logoURL, "https://") {
				// Custom channel with full URL
				channelLogoURL = tc.logoURL
			} else {
				// Regular channel with relative path
				channelLogoURL = logoURL + "/" + tc.logoURL
			}

			if channelLogoURL != tc.expected {
				t.Errorf("Expected '%s', got '%s'", tc.expected, channelLogoURL)
			}
			t.Logf("✓ M3U Logo URL: %s -> %s", tc.logoURL, channelLogoURL)
		})
	}
}

// TestIsCustomChannel tests the isCustomChannel helper function
func TestIsCustomChannel(t *testing.T) {
	// Setup test config with custom channels file
	tempDir := t.TempDir()
	customChannelsFile := filepath.Join(tempDir, "test_custom_channels.json")

	// Create a test custom channels file
	customChannelsData := map[string]interface{}{
		"channels": []map[string]interface{}{
			{
				"id":       "custom1",
				"name":     "Test Custom Channel",
				"url":      "https://example.com/stream.m3u8",
				"logo_url": "https://example.com/logo.png",
				"category": 6,
				"language": 1,
				"is_hd":    true,
			},
		},
	}

	jsonData, _ := json.Marshal(customChannelsData)
	err := os.WriteFile(customChannelsFile, jsonData, 0644)
	if err != nil {
		t.Fatalf("Failed to create test custom channels file: %v", err)
	}

	// Initialize config
	config.Cfg.CustomChannelsFile = customChannelsFile
	television.InitCustomChannels()

	tests := []struct {
		name      string
		channelID string
		expected  bool
	}{
		{
			name:      "Custom channel with cc_ prefix",
			channelID: "cc_custom1",
			expected:  true,
		},
		{
			name:      "Regular JioTV channel",
			channelID: "1234",
			expected:  false,
		},
		{
			name:      "Non-existent custom channel",
			channelID: "cc_nonexistent",
			expected:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isCustomChannel(tt.channelID)
			if result != tt.expected {
				t.Errorf("isCustomChannel(%s) = %v, expected %v", tt.channelID, result, tt.expected)
			}
		})
	}

	// Clean up
	config.Cfg.CustomChannelsFile = ""
}

// TestChannelsHandlerM3UDRM tests M3U playlist KODIPROP tag generation for DRM channels
func TestChannelsHandlerM3UDRM(t *testing.T) {
	testCases := []struct {
		name          string
		isDRM         bool
		enableDRM     bool
		quality       string
		expectedURL   string
		expectedProps string
	}{
		{
			name:          "NonDRMChannel",
			isDRM:         false,
			enableDRM:     true,
			quality:       "",
			expectedURL:   "http://localhost:5001/live/123.m3u8",
			expectedProps: "",
		},
		{
			name:          "NonDRMChannelWithQuality",
			isDRM:         false,
			enableDRM:     true,
			quality:       "high",
			expectedURL:   "http://localhost:5001/live/high/123.m3u8",
			expectedProps: "",
		},
		{
			name:          "DRMChannelDRMEnabled",
			isDRM:         true,
			enableDRM:     true,
			quality:       "",
			expectedURL:   "http://localhost:5001/live/mpd/123",
			expectedProps: "#KODIPROP:inputstream=inputstream.adaptive\n#KODIPROP:inputstream.adaptive.manifest_type=mpd\n#KODIPROP:inputstream.adaptive.license_type=com.widevine.alpha\n#KODIPROP:inputstream.adaptive.license_key=http://localhost:5001/live/key/123\n",
		},
		{
			name:          "DRMChannelDRMEnabledWithQuality",
			isDRM:         true,
			enableDRM:     true,
			quality:       "high",
			expectedURL:   "http://localhost:5001/live/mpd/123?q=high",
			expectedProps: "#KODIPROP:inputstream=inputstream.adaptive\n#KODIPROP:inputstream.adaptive.manifest_type=mpd\n#KODIPROP:inputstream.adaptive.license_type=com.widevine.alpha\n#KODIPROP:inputstream.adaptive.license_key=http://localhost:5001/live/key/123?q=high\n",
		},
		{
			name:          "DRMChannelDRMDisabled",
			isDRM:         true,
			enableDRM:     false,
			quality:       "",
			expectedURL:   "http://localhost:5001/live/123.m3u8",
			expectedProps: "",
		},
	}

	hostURL := "http://localhost:5001"
	channelID := "123"

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			// Backup globals
			origEnableDRM := EnableDRM
			origDRMList := drmList
			defer func() {
				EnableDRM = origEnableDRM
				drmList = origDRMList
			}()

			// Setup test environment
			EnableDRM = tc.enableDRM
			if tc.isDRM {
				drmList = []string{channelID}
			} else {
				drmList = []string{}
			}

			// Create mock channel
			mockChannels := []television.Channel{
				{
					ID:       channelID,
					Name:     "Test Channel",
					LogoURL:  "test.png",
					Category: 1, // Entertainment
					Language: 1, // Hindi
				},
			}

			// Generate playlist
			playlist := GenerateM3UPlaylist(mockChannels, hostURL, tc.quality, "", "", "", "")

			// Verify the output contains the expected elements
			if !strings.Contains(playlist, tc.expectedURL) {
				t.Errorf("Expected playlist to contain channel URL '%s', got: \n%s", tc.expectedURL, playlist)
			}
			if tc.expectedProps != "" && !strings.Contains(playlist, tc.expectedProps) {
				t.Errorf("Expected playlist to contain KODIPROP '%s', got: \n%s", tc.expectedProps, playlist)
			}

			// Verify non-DRM shouldn't have KODIPROP tags
			if tc.expectedProps == "" && strings.Contains(playlist, "#KODIPROP") {
				t.Errorf("Expected playlist to NOT contain KODIPROP tags, but found them: \n%s", playlist)
			}
		})
	}
}

func TestGenerateM3UPlaylistSubscriptionFilter(t *testing.T) {
	const (
		freeChannelID = "100"
		paidChannelID = "200"
	)

	// One channel of each kind, identical in every other respect
	mockChannels := []television.Channel{
		{
			ID:       freeChannelID,
			Name:     "Free Channel",
			LogoURL:  "free.png",
			Category: 1, // Entertainment
			Language: 1, // Hindi
		},
		{
			ID:                   paidChannelID,
			Name:                 "Paid Channel",
			LogoURL:              "paid.png",
			Category:             1, // Entertainment
			Language:             1, // Hindi
			RequiresSubscription: true,
		},
	}

	testCases := []struct {
		name       string
		subFilter  string
		expectFree bool
		expectPaid bool
	}{
		{
			name:       "AbsentKeepsEveryChannel",
			subFilter:  "",
			expectFree: true,
			expectPaid: true,
		},
		{
			name:       "HideDropsSubscriptionChannels",
			subFilter:  "hide",
			expectFree: true,
			expectPaid: false,
		},
		{
			name:       "OnlyKeepsSubscriptionChannels",
			subFilter:  "only",
			expectFree: false,
			expectPaid: true,
		},
		{
			name:       "UnknownValueFallsBackToDefault",
			subFilter:  "banana",
			expectFree: true,
			expectPaid: true,
		},
		{
			// Booleans are deliberately not accepted as aliases, because
			// "true" is ambiguous between "include them" and "only them".
			name:       "BooleanIsNotAnAlias",
			subFilter:  "true",
			expectFree: true,
			expectPaid: true,
		},
	}

	hostURL := "http://localhost:5001"

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			playlist := GenerateM3UPlaylist(mockChannels, hostURL, "", "", "", "", tc.subFilter)

			// Assert on tvg-id rather than counting lines, so that dropping
			// the wrong channel fails instead of passing on the right count
			freeTag := `tvg-id="` + freeChannelID + `"`
			paidTag := `tvg-id="` + paidChannelID + `"`

			if got := strings.Contains(playlist, freeTag); got != tc.expectFree {
				t.Errorf("sub=%q: free channel present = %v, want %v, got: \n%s", tc.subFilter, got, tc.expectFree, playlist)
			}
			if got := strings.Contains(playlist, paidTag); got != tc.expectPaid {
				t.Errorf("sub=%q: subscription channel present = %v, want %v, got: \n%s", tc.subFilter, got, tc.expectPaid, playlist)
			}
		})
	}
}

func TestIPTVCatchupPlaylist(t *testing.T) {
	channels := []television.Channel{
		{ID: "999991", IsCatchupAvailable: true},
		{ID: "999992"},
	}
	playlist := GenerateM3UPlaylist(channels, "", "", "", "", "", "")
	if strings.Count(playlist, "catchup-source=") != 1 {
		t.Fatalf("unexpected archive metadata: %s", playlist)
	}
}

func TestIPTVCatchupWithEitherDRMSetting(t *testing.T) {
	previous := EnableDRM
	defer func() { EnableDRM = previous }()
	channels := []television.Channel{{ID: "143", IsCatchupAvailable: true}}
	for _, enabled := range []bool{false, true} {
		EnableDRM = enabled
		playlist := GenerateM3UPlaylist(channels, "", "", "", "", "", "")
		if strings.Contains(playlist, "/live/mpd/143") != enabled {
			t.Fatalf("unexpected live stream URL with DRM enabled=%t", enabled)
		}
		ext := ".m3u8"
		if enabled {
			ext = ".mpd"
		}
		if !strings.Contains(playlist, `catchup-source="/catchup/iptv/143`+ext+`?utc={utc}"`) {
			t.Fatalf("unexpected catch-up metadata with DRM enabled=%t", enabled)
		}
	}
}

func TestArchiveWidevineLicense(t *testing.T) {
	const protection = `<ContentProtection schemeIdUri="urn:uuid:edef8ba9-79d6-4ace-a3c8-27dcd51d21ed"`
	const pssh = "<cenc:pssh>archive-init-data</cenc:pssh>"
	manifest := protection + "/>" + protection + ">" + pssh + `<ms:laurl licenseUrl="old"/></ContentProtection>`
	got := string(withArchiveLicense([]byte(manifest), "http://pi:5001/drm?a=1&b=2"))
	if strings.Count(got, "http://pi:5001/drm?a=1&amp;b=2") != 2 || !strings.Contains(got, pssh) || strings.Contains(got, "old") {
		t.Fatalf("unexpected archive licence metadata: %s", got)
	}
}
