package jiohotstar

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jiotv-go/jiotv_go/v3/internal/constants/headers"
	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
	"github.com/valyala/fasthttp"
)

func buildMockJWT(t *testing.T, exp time.Time, sub map[string]any) string {
	t.Helper()
	subJSON, err := json.Marshal(sub)
	if err != nil {
		t.Fatalf("failed to marshal JWT sub: %v", err)
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claims := map[string]any{
		"exp": exp.Unix(),
		"iat": exp.Add(-24 * time.Hour).Unix(),
		"sub": string(subJSON),
	}
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("failed to marshal JWT claims: %v", err)
	}
	return header + "." + base64.RawURLEncoding.EncodeToString(payloadBytes) + ".sig"
}

func setupTestHotstarStore(t *testing.T) {
	t.Helper()
	cleanup, err := store.SetupTestPathPrefix()
	if err != nil {
		t.Fatalf("SetupTestPathPrefix failed: %v", err)
	}
	t.Cleanup(cleanup)
	if err := store.Init(); err != nil {
		t.Fatalf("failed to initialize test store: %v", err)
	}
}

func TestNormalizePhone(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "10 digits", input: "9876501234", want: "9876501234"},
		{name: "+91 with spaces", input: "+91 98765-01234", want: "9876501234"},
		{name: "leading zero", input: "09876501234", want: "9876501234"},
		{name: "too short", input: "98765", wantErr: true},
		{name: "invalid prefix", input: "1234567890", wantErr: true},
		{name: "non-numeric", input: "user@example.com", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizePhone(tc.input)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidPhone) {
					t.Fatalf("expected ErrInvalidPhone, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("NormalizePhone(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestAuthOTPLifecycleAndLogout(t *testing.T) {
	setupTestHotstarStore(t)

	now := time.Unix(1797600000, 0)
	guestJWT := buildMockJWT(t, now.Add(24*time.Hour), map[string]any{
		"type": "guest",
	})
	userJWT := buildMockJWT(t, now.Add(24*time.Hour), map[string]any{
		"type":  "phone",
		"phone": "9876501234",
		"subscriptions": map[string]any{
			"in": map[string]any{
				"HotstarSuper": map[string]any{
					"status": "C",
					"expiry": now.Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339),
				},
			},
		},
	})

	var sawCookieOnFreshstart, sawGuestOnSend, sawGuestOnVerify bool

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/in":
			http.SetCookie(w, &http.Cookie{Name: "geo", Value: "IN", Path: "/"})
			http.SetCookie(w, &http.Cookie{Name: "AK_SERVER_TIME", Value: "1797600000", Path: "/"})
			_, _ = w.Write([]byte("<html></html>"))

		case r.URL.Path == "/bff/v2/freshstart":
			sawCookieOnFreshstart = strings.Contains(r.Header.Get("Cookie"), "geo=IN")
			if r.Header.Get(headers.JioHotstarPlatform) != "web" {
				t.Fatalf("missing web platform header")
			}
			w.Header().Set(headers.JioHotstarUpdatedToken, guestJWT)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":{}}`))

		case r.URL.Path == "/bff/v2/pages/login":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":{"page":{"spaces":{"content":{"widget_wrappers":[{"widget":{"data":{"widgets":[{"login_with_phone":{"data":{"send_otp_button":{"actions":{"on_click":[{"fetch_widget":{"url":"/v2/pages/1/spaces/1/widgets/8?action=sendOtp"}}]}}}}}]}}}]}}}}}`))

		case strings.HasPrefix(r.URL.Path, "/bff/v2/pages/1/spaces/1/widgets/8"):
			sawGuestOnSend = r.Header.Get(headers.JioHotstarUserToken) == guestJWT
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":{"widget_wrapper":{"template":"VerifyOtpWidget","widget":{"data":{"verify_otp_button":{"actions":{"on_click":[{"fetch_widget":{"url":"/v2/pages/1/spaces/1/widgets/9?action=verifyOtp"}}]}}}}}}}`))

		case strings.HasPrefix(r.URL.Path, "/bff/v2/pages/1/spaces/1/widgets/9"):
			sawGuestOnVerify = r.Header.Get(headers.JioHotstarUserToken) == guestJWT
			var body struct {
				Body struct {
					VerificationCode string `json:"verification_code"`
					PhoneNumber      string `json:"phone_number"`
				} `json:"body"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Body.VerificationCode != "7419" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"success":{"widget_wrapper":{"template":"VerifyOtpWidget","widget":{"data":{"error_message":"Incorrect OTP"}}}}}`))
				return
			}
			w.Header().Set(headers.JioHotstarUpdatedToken, userJWT)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":{"widget_wrapper":{"template":"LoginSuccessWidget"}}}`))

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	ResetForTesting(&fasthttp.Client{}, Endpoints{
		HomePageURL:  server.URL + "/in",
		BFFBaseURL:   server.URL + "/bff",
		ImageBaseURL: "https://img10.hotstar.com/image/upload/f_auto/",
	})
	defaultClient.nowFunc = func() time.Time { return now }
	t.Cleanup(func() {
		ResetForTesting(nil, DefaultEndpoints())
	})

	if IsLoggedIn() {
		t.Fatal("expected IsLoggedIn() false before authentication")
	}

	if err := SendOTP("+91 9876501234"); err != nil {
		t.Fatalf("SendOTP failed: %v", err)
	}
	if !sawCookieOnFreshstart || !sawGuestOnSend {
		t.Fatalf("expected cookie and guest token propagation on freshstart/sendOtp")
	}

	// Wrong OTP returns error cleanly without saving credentials.
	if _, err := VerifyOTP("9876501234", "0000"); err == nil {
		t.Fatal("expected error for invalid OTP")
	}
	if IsLoggedIn() {
		t.Fatal("expected IsLoggedIn() false after failed OTP verification")
	}

	// Resend and verify with valid OTP.
	if err := SendOTP("9876501234"); err != nil {
		t.Fatalf("SendOTP retry failed: %v", err)
	}
	creds, err := VerifyOTP("9876501234", "7419")
	if err != nil {
		t.Fatalf("VerifyOTP failed: %v", err)
	}
	if !sawGuestOnVerify {
		t.Fatal("expected guest token on verifyOtp request")
	}
	if creds.UserToken != userJWT || creds.Phone != "9876501234" {
		t.Fatalf("unexpected creds: %+v", creds)
	}
	if !IsLoggedIn() {
		t.Fatal("expected IsLoggedIn() true after valid verification")
	}
	if got := GetUserIdentifier(); got != "+91 98765 01234" {
		t.Fatalf("GetUserIdentifier() = %q, want %q", got, "+91 98765 01234")
	}
	if !HasActiveSubscription() {
		t.Fatal("expected HasActiveSubscription() true")
	}

	if err := Logout(); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if IsLoggedIn() || GetUserIdentifier() != "" {
		t.Fatal("expected credentials cleared after Logout()")
	}
}

func TestGetChannelsDiscoveryAndFiltering(t *testing.T) {
	setupTestHotstarStore(t)

	now := time.Unix(1797600000, 0)
	userJWT := buildMockJWT(t, now.Add(24*time.Hour), map[string]any{
		"type":  "phone",
		"phone": "9876501234",
	})
	if err := WriteCredentials(&Credentials{UserToken: userJWT, Phone: "9876501234"}); err != nil {
		t.Fatalf("failed to write test credentials: %v", err)
	}

	var watchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sitemaps/LIVE_TV-1.xml":
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><urlset>
				<url><loc>https://www.hotstar.com/in/tv/tata-ipl-tv/1540072843/live/watch</loc></url>
				<url><loc>https://www.hotstar.com/in/tv/savdhaan-india-crime-24-7/1540089964/live/watch</loc></url>
				<url><loc>https://www.hotstar.com/in/tv/savdhaan-india-crime-24-7/1540077800/live/watch</loc></url>
			</urlset>`))
		case "/sitemaps/SHOW_LIVE-1.xml":
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><urlset>
				<url><loc>https://www.hotstar.com/in/shows/bbs10-24x7-stream-deferred/1271698289/live/watch</loc></url>
				<url><loc>https://www.hotstar.com/in/shows/bbs10-24x7-stream-deferred/1271698292/live/watch</loc></url>
			</urlset>`))
		case "/sitemaps/NEWS_LIVE-1.xml":
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><urlset>
				<url><loc>https://www.hotstar.com/in/news/news18-india/1271387918/live/watch</loc></url>
			</urlset>`))
		case "/sitemaps/SPORT_LIVE-1.xml":
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><urlset>
				<url><loc>https://www.hotstar.com/in/sports/cricket/kings-vs-giants/1540026779/video/live/watch</loc></url>
				<url><loc>https://www.hotstar.com/in/sports/cricket/ind-vs-aus-live/1540099999/video/live/watch</loc></url>
			</urlset>`))
		case "/bff/v2/pages/tray_details":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":{"page":{"spaces":{"content":{"widget_wrappers":[{"widget":{"data":{"items":[{"horizontal_content_card":{"data":{"image":{"src":"sources/r1/cms/prod/9408/1783431839408-h"},"footer":{"title":"Star Vijay Super Singer"},"actions":{"on_click":[{"page_navigation":{"page_url":"/v2/pages/watch?content_id=1540074041&filters=content_type%3Dclip"}}]},"expanded_content_poster":{"content_info":{"languages":[{"value":"Tamil"}]}}}}}]}}}]}}}}}`))
		case "/bff/v2/pages/live_news", "/bff/v2/pages/sports", "/bff/v2/pages/home":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":{"page":{"spaces":{}}}}`))
		case "/bff/v2/pages/watch":
			watchCalls.Add(1)
			cid := r.URL.Query().Get("content_id")
			w.Header().Set("Content-Type", "application/json")
			switch cid {
			case "1540026779":
				// Expired match: empty media_asset_v2 URL -> must be pruned.
				_, _ = w.Write([]byte(`{"success":{"page":{"spaces":{"player":{"widget_wrappers":[{"template":"PlayerWidget","widget":{"data":{"player_config":{"media_asset_v2":{"primary":{}}}}}}]}}}}}`))
			case "1540099999":
				_, _ = w.Write([]byte(`{"success":{"page":{"spaces":{"player":{"widget_wrappers":[{"template":"PlayerWidget","widget":{"data":{"player_config":{"content_metadata":{"stream_type":"STREAM_LIVE","audio_languages":[{"name":"English"}]},"cast_image":{"src":"sources/r1/cms/prod/live/1540099999-h","alt":"IND vs AUS Live"},"media_asset_v2":{"primary":{"content_url":"https://live.hotstar.com/ind-vs-aus/master.m3u8"}}}}}}]}}}}}`))
			case "1540077800":
				_, _ = w.Write([]byte(`{"success":{"page":{"spaces":{"player":{"widget_wrappers":[{"template":"PlayerWidget","widget":{"data":{"player_config":{"content_metadata":{"stream_type":"STREAM_LIVE","audio_languages":[{"name":"Hindi"}]},"cast_image":{"alt":"Savdhaan India - Crime 24/7"},"media_asset_v2":{"primary":{"content_url":"https://live.hotstar.com/savdhaan2/master.m3u8"}}}}}}]}}}}}`))
			default:
				_, _ = w.Write([]byte(`{"success":{"page":{"spaces":{"player":{"widget_wrappers":[{"template":"PlayerWidget","widget":{"data":{"player_config":{"content_metadata":{"stream_type":"STREAM_LIVE"},"media_asset_v2":{"primary":{"content_url":"https://live.hotstar.com/ok/master.m3u8"}}}}}}]}}}}}`))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	ResetForTesting(&fasthttp.Client{}, Endpoints{
		HomePageURL:      server.URL + "/in",
		BFFBaseURL:       server.URL + "/bff",
		SitemapLiveTVURL: server.URL + "/sitemaps/LIVE_TV-1.xml",
		SitemapShowURL:   server.URL + "/sitemaps/SHOW_LIVE-1.xml",
		SitemapNewsURL:   server.URL + "/sitemaps/NEWS_LIVE-1.xml",
		SitemapSportURL:  server.URL + "/sitemaps/SPORT_LIVE-1.xml",
		ImageBaseURL:     "https://img10.hotstar.com/image/upload/f_auto/",
	})
	defaultClient.nowFunc = func() time.Time { return now }
	t.Cleanup(func() {
		ResetForTesting(nil, DefaultEndpoints())
	})

	channels, err := GetChannels()
	if err != nil {
		t.Fatalf("GetChannels failed: %v", err)
	}

	byID := make(map[string]LiveChannel, len(channels))
	for _, ch := range channels {
		byID[ch.ID] = ch
	}

	for _, unexpectedID := range []string{
		"jh_1540026779",
		"jh_1540099999",
		"jh_1540074041", // Star Vijay Super Singer (FAST loop)
		"jh_1271698289", // BBS10 (SHOW_LIVE loop)
		"jh_1540072843", // TATA IPL TV (FAST loop)
		"jh_1540077800", // Savdhaan India 24/7 (FAST loop)
	} {
		if _, exists := byID[unexpectedID]; exists {
			t.Fatalf("did not expect non-linear/FAST loop stream %s in catalog", unexpectedID)
		}
	}

	if ch, exists := byID["jh_1271387918"]; !exists || ch.RequiresSubscription {
		t.Fatalf("expected free NEWS_LIVE channel News18 India, got exists=%v ch=%+v", exists, ch)
	}
	if ch, exists := byID["jh_1260000025"]; !exists || ch.Name != "Star Sports Hindi 1" || ch.Category != 8 || ch.Language != 1 || ch.WatchFilter != "content_type=live_tv" || !ch.RequiresSubscription {
		t.Fatalf("expected linear Star Sports Hindi 1 channel in catalog, got exists=%v ch=%+v", exists, ch)
	}
	if ch, exists := byID["jh_1260000035"]; !exists || ch.Name != "Star Sports 1" || ch.Category != 8 || !ch.RequiresSubscription {
		t.Fatalf("expected linear Star Sports 1 channel in catalog, got exists=%v ch=%+v", exists, ch)
	}

	// Verify 15-minute cache avoids repeat watch probes.
	prevCalls := watchCalls.Load()
	_, err = GetChannels()
	if err != nil {
		t.Fatalf("cached GetChannels failed: %v", err)
	}
	if watchCalls.Load() != prevCalls {
		t.Fatalf("expected cached GetChannels to skip watch probes")
	}
}

func TestVerifyOTPDeviceLimitInteractiveLogout(t *testing.T) {
	setupTestHotstarStore(t)

	now := time.Unix(1797600000, 0)
	guestJWT := buildMockJWT(t, now.Add(2*time.Hour), map[string]any{
		"type": "guest",
	})
	userJWT := buildMockJWT(t, now.Add(24*time.Hour), map[string]any{
		"type":  "phone",
		"phone": "9876501234",
	})

	var terminatedSessionID string
	var terminatedDeviceID string
	var sawAutoTrigger bool

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/in":
			_, _ = w.Write([]byte(`<html><script>window.__APP__={}</script></html>`))
		case "/bff/v2/freshstart":
			w.Header().Set(headers.JioHotstarUpdatedToken, guestJWT)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":{"page":{}}}`))
		case "/bff/v2/pages/1/spaces/1/widgets/8":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":{"widget_wrapper":{"template":"VerifyOtpWidget","widget":{"data":{"submit_button":{"actions":{"on_click":[{"fetch_widget":{"url":"/v2/pages/1/spaces/1/widgets/9?action=verifyOtp"}}]}}}}}}}`))
		case "/bff/v2/pages/1/spaces/1/widgets/9":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":{
				"widget_wrapper": {
					"template": "DeviceRestrictionContainerWidget",
					"widget": {
						"data": {
							"child_widget": {
								"template": "DeviceManagerWidget",
								"data": {
									"device_lists": [
										{
											"title": "Logged in devices",
											"dialog": {
												"data": {
													"primary_button": {
														"actions": {
															"on_click": [
																{"fetch_widget": {"url": "/v2/pages/1/spaces/1/widgets/10?action=terminateSession"}}
															]
														}
													}
												}
											},
											"devices_info": [
												{
													"device_name": "Living Room TV",
													"device_status": "Last active 2 hours ago",
													"is_active": false,
													"session_id": "sess-tv-recent",
													"device_id": "dev-tv-recent",
													"device_type": "TV",
													"logout_button": {"text": "Log out"}
												},
												{
													"device_name": "Old Android Phone",
													"device_status": "Last active 14 days ago",
													"is_active": false,
													"session_id": "sess-phone-oldest",
													"device_id": "dev-phone-oldest",
													"device_type": "MOBILE",
													"logout_button": {"text": "Log out"}
												},
												{
													"device_name": "Current Browser",
													"device_status": "Active now",
													"is_active": true,
													"session_id": "sess-web-active",
													"device_id": "dev-web-active",
													"device_type": "WEB",
													"logout_button": {"text": "Log out"}
												}
											]
										}
									]
								}
							}
						}
					}
				}
			}}`))
		case "/bff/v2/pages/1/spaces/1/widgets/10":
			bodyBytes, _ := io.ReadAll(r.Body)
			var req struct {
				Body struct {
					Type           string `json:"@type"`
					SessionDetails []struct {
						SessionID         string `json:"session_id"`
						DeviceID          string `json:"device_id"`
						DeviceTrustStatus int    `json:"device_trust_status"`
					} `json:"session_details"`
				} `json:"body"`
			}
			if err := json.Unmarshal(bodyBytes, &req); err != nil ||
				req.Body.Type != "type.googleapis.com/feature.language.TerminateSessionRequest" ||
				len(req.Body.SessionDetails) != 1 {
				t.Fatalf("unexpected terminate request payload: %s", string(bodyBytes))
			}
			terminatedSessionID = req.Body.SessionDetails[0].SessionID
			terminatedDeviceID = req.Body.SessionDetails[0].DeviceID
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":{
				"widget_wrapper": {
					"template": "AutoTriggeredActionsWidget",
					"widget": {
						"data": {
							"auto_triggered_actions": [
								{"fetch_widget": {"url": "/v2/pages/1/spaces/1/widgets/11?action=completeLogin"}}
							]
						}
					}
				}
			}}`))
		case "/bff/v2/pages/1/spaces/1/widgets/11":
			sawAutoTrigger = true
			w.Header().Set(headers.JioHotstarUpdatedToken, userJWT)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":{"widget_wrapper":{"template":"LoginSuccessWidget"}}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	ResetForTesting(&fasthttp.Client{}, Endpoints{
		HomePageURL:  server.URL + "/in",
		BFFBaseURL:   server.URL + "/bff",
		ImageBaseURL: "https://img10.hotstar.com/image/upload/f_auto/",
	})
	defaultClient.nowFunc = func() time.Time { return now }
	t.Cleanup(func() {
		ResetForTesting(nil, DefaultEndpoints())
	})

	if err := SendOTP("9876501234"); err != nil {
		t.Fatalf("SendOTP failed: %v", err)
	}
	_, err := VerifyOTP("9876501234", "7419")
	var limitErr *DeviceLimitError
	if !errors.As(err, &limitErr) {
		t.Fatalf("expected DeviceLimitError, got %v", err)
	}
	if len(limitErr.Devices) != 3 {
		t.Fatalf("expected 3 devices in DeviceLimitError, got %+v", limitErr.Devices)
	}

	creds, err := LogoutRestrictedDevice("sess-phone-oldest", "dev-phone-oldest")
	if err != nil {
		t.Fatalf("LogoutRestrictedDevice failed: %v", err)
	}
	if terminatedSessionID != "sess-phone-oldest" || terminatedDeviceID != "dev-phone-oldest" {
		t.Fatalf("expected selected device logged out (sess-phone-oldest/dev-phone-oldest), got %q/%q", terminatedSessionID, terminatedDeviceID)
	}
	if !sawAutoTrigger {
		t.Fatal("expected AutoTriggeredActionsWidget follow-up request")
	}
	if creds.UserToken != userJWT || GetUserIdentifier() != "+91 98765 01234" {
		t.Fatalf("unexpected credentials after device-limit resolution: %+v", creds)
	}
	if got := NewClient().getHTTPClient().ReadBufferSize; got < 32768 {
		t.Fatalf("expected default ReadBufferSize >= 32768, got %d", got)
	}
}

func TestLivePlaybackURLAndCDNCookies(t *testing.T) {
	setupTestHotstarStore(t)

	now := time.Unix(1797600000, 0)
	// Token close to expiry triggers EnsureFreshSession /v2/start refresh.
	nearExpiryJWT := buildMockJWT(t, now.Add(30*time.Minute), map[string]any{
		"type":  "phone",
		"phone": "9876501234",
	})
	rotatedJWT := buildMockJWT(t, now.Add(24*time.Hour), map[string]any{
		"type":  "phone",
		"phone": "9876501234",
	})

	var sawRotatedToken atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bff/v2/start":
			w.Header().Set(headers.JioHotstarUpdatedToken, rotatedJWT)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"success":{}}`))
		case "/bff/v2/pages/watch":
			if r.Header.Get(headers.JioHotstarUserToken) == rotatedJWT {
				sawRotatedToken.Store(true)
			}
			cid := r.URL.Query().Get("content_id")
			flt := r.URL.Query().Get("filters")
			w.Header().Set("Content-Type", "application/json")
			switch cid {
			case "1540072843":
				_, _ = w.Write([]byte(`{"success":{"page":{"spaces":{"player":{"widget_wrappers":[{"template":"PlayerWidget","widget":{"data":{"player_config":{"media_asset_v2":{"primary":{"content_url":"https://live.hotstar.com/ipl/master.m3u8?hdnea=exp=123~hmac=abc"}}}}}}]}}}}}`))
			case "1260000025":
				if flt != "content_type=live_tv" {
					t.Fatalf("expected content_type=live_tv filter for Star Sports Hindi 1, got %q", flt)
				}
				_, _ = w.Write([]byte(`{"success":{"page":{"spaces":{"player":{"widget_wrappers":[{"template":"PlayerWidget","widget":{"data":{"player_config":{"media_asset_v2":{"primary":{"content_url":"https://live.hotstar.com/ss1h/index.mpd","license_url":"https://apix.hotstar.com/v2/fetch/license?token=abc","playback_tags":"encryption:widevine;package:dash"}}}}}}]}}}}}`))
			case "999001":
				_, _ = w.Write([]byte(`{"success":{"page":{"spaces":{"player":{"widget_wrappers":[{"template":"PlayerWidget","widget":{"data":{"player_config":{},"player_error_widget":{"data":{"primary":{"general_action_button":{"label":"Subscribe to Watch"}}}}}}}]}}}}}`))
			default:
				_, _ = w.Write([]byte(`{"success":{"page":{"spaces":{"player":{"widget_wrappers":[{"template":"PlayerWidget","widget":{"data":{"player_config":{}}}}]}}}}}`))
			}
		}
	}))
	defer server.Close()

	ResetForTesting(&fasthttp.Client{}, Endpoints{
		HomePageURL: server.URL + "/in",
		BFFBaseURL:  server.URL + "/bff",
	})
	defaultClient.nowFunc = func() time.Time { return now }
	t.Cleanup(func() {
		ResetForTesting(nil, DefaultEndpoints())
	})

	// Unauthenticated call returns ErrAuthRequired.
	if _, err := LivePlaybackURL("jh_1540072843"); !errors.Is(err, ErrAuthRequired) {
		t.Fatalf("expected ErrAuthRequired when logged out, got %v", err)
	}

	if err := WriteCredentials(&Credentials{UserToken: nearExpiryJWT, Phone: "9876501234"}); err != nil {
		t.Fatalf("failed to write test credentials: %v", err)
	}

	streamURL, err := LivePlaybackURL("jh_1540072843")
	if err != nil {
		t.Fatalf("LivePlaybackURL failed: %v", err)
	}
	if !sawRotatedToken.Load() {
		t.Fatal("expected /v2/start to rotate near-expiry user token before watch request")
	}
	if streamURL != "https://live.hotstar.com/ipl/master.m3u8?hdnea=exp=123~hmac=abc" {
		t.Fatalf("unexpected stream URL: %q", streamURL)
	}

	ssAsset, err := ResolvePlaybackAsset("jh_1260000025")
	if err != nil {
		t.Fatalf("ResolvePlaybackAsset linear Star Sports Hindi 1 failed: %v", err)
	}
	if !ssAsset.IsDRM || ssAsset.URL != "https://live.hotstar.com/ss1h/index.mpd" || ssAsset.LicenseURL != "https://apix.hotstar.com/v2/fetch/license?token=abc" {
		t.Fatalf("unexpected Star Sports Hindi 1 DRM asset: %+v", ssAsset)
	}

	if _, err := LivePlaybackURL("jh_999001"); !errors.Is(err, ErrSubscriptionRequired) {
		t.Fatalf("expected ErrSubscriptionRequired on paywall error widget, got %v", err)
	}

	RecordCDNCookies("jh_1540072843", "https://live.hotstar.com/ipl/master.m3u8", map[string]string{
		"hdntl": "exp=999~acl=/*",
	})
	if cookie := GetCDNCookieHeader("jh_1540072843", "https://live.hotstar.com/ipl/seg01.ts"); cookie != "hdntl=exp=999~acl=/*" {
		t.Fatalf("unexpected CDN cookie header: %q", cookie)
	}
}
