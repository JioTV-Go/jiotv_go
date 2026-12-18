package handlers

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jiotv-go/jiotv_go/v3/internal/constants/headers"
	"github.com/jiotv-go/jiotv_go/v3/pkg/jiohotstar"
	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
	"github.com/jiotv-go/jiotv_go/v3/pkg/television"
	"github.com/jiotv-go/jiotv_go/v3/pkg/zee5"
	"github.com/valyala/fasthttp"
)

func TestJioHotstarAuthHandlersAndLogoutIndependence(t *testing.T) {
	cleanup, err := store.SetupTestPathPrefix()
	if err != nil {
		t.Fatalf("SetupTestPathPrefix failed: %v", err)
	}
	t.Cleanup(cleanup)
	if err := store.Init(); err != nil {
		t.Fatalf("store.Init failed: %v", err)
	}

	origSend := jioHotstarSendOTPFunc
	origVerify := jioHotstarVerifyOTPFunc
	origLogoutDevice := jioHotstarLogoutDeviceFunc
	origLogout := jioHotstarLogoutFunc
	origDisableLogout := isLogoutDisabled
	t.Cleanup(func() {
		jioHotstarSendOTPFunc = origSend
		jioHotstarVerifyOTPFunc = origVerify
		jioHotstarLogoutDeviceFunc = origLogoutDevice
		jioHotstarLogoutFunc = origLogout
		isLogoutDisabled = origDisableLogout
	})
	isLogoutDisabled = false

	_ = store.Set("accessToken", "jio-token-keep")
	_ = zee5.WriteCredentials(&zee5.Credentials{AccessToken: "z-a", RefreshToken: "z-r", LoginIdentifier: "919876501234"})

	jioHotstarSendOTPFunc = func(phone string) error {
		if phone == "123" {
			return jiohotstar.ErrInvalidPhone
		}
		return nil
	}
	jioHotstarVerifyOTPFunc = func(phone, otp string) (*jiohotstar.Credentials, error) {
		if otp != "7419" {
			return nil, &jiohotstar.APIError{StatusCode: fiber.StatusUnauthorized, Message: "Invalid OTP"}
		}
		creds := &jiohotstar.Credentials{
			UserToken: "hs-user-token",
			Phone:     "9876501234",
		}
		_ = jiohotstar.WriteCredentials(creds)
		return creds, nil
	}

	app := setupHandlerTestApp(t)
	app.Post("/login/jiohotstar/sendOTP", JioHotstarSendOTPHandler)
	app.Post("/login/jiohotstar/verifyOTP", JioHotstarVerifyOTPHandler)
	app.Post("/login/jiohotstar/logoutDevice", JioHotstarLogoutDeviceHandler)
	app.Get("/logout/jiohotstar", JioHotstarLogoutHandler)

	// SendOTP happy path
	req := httptest.NewRequest(http.MethodPost, "/login/jiohotstar/sendOTP", bytes.NewBufferString(`{"phone":"9876501234"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("JioHotstar sendOTP failed: status=%d err=%v", resp.StatusCode, err)
	}

	// SendOTP invalid phone -> 400
	reqBad := httptest.NewRequest(http.MethodPost, "/login/jiohotstar/sendOTP", bytes.NewBufferString(`{"phone":"123"}`))
	reqBad.Header.Set("Content-Type", "application/json")
	respBad, err := app.Test(reqBad)
	if err != nil || respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid phone, got %d (err=%v)", respBad.StatusCode, err)
	}

	// VerifyOTP wrong OTP -> 401
	reqWrong := httptest.NewRequest(http.MethodPost, "/login/jiohotstar/verifyOTP", bytes.NewBufferString(`{"phone":"9876501234","otp":"0000"}`))
	reqWrong.Header.Set("Content-Type", "application/json")
	respWrong, err := app.Test(reqWrong)
	if err != nil || respWrong.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad OTP, got %d (err=%v)", respWrong.StatusCode, err)
	}

	// VerifyOTP valid OTP -> 200
	reqOK := httptest.NewRequest(http.MethodPost, "/login/jiohotstar/verifyOTP", bytes.NewBufferString(`{"phone":"9876501234","otp":"7419"}`))
	reqOK.Header.Set("Content-Type", "application/json")
	respOK, err := app.Test(reqOK)
	if err != nil || respOK.StatusCode != http.StatusOK {
		t.Fatalf("verifyOTP failed: status=%d err=%v", respOK.StatusCode, err)
	}
	if !jiohotstar.IsLoggedIn() {
		t.Fatal("expected JioHotstar logged in after verifyOTP")
	}

	// VerifyOTP device limit -> 409 with device list, followed by logoutDevice -> 200
	jioHotstarVerifyOTPFunc = func(phone, otp string) (*jiohotstar.Credentials, error) {
		return nil, &jiohotstar.DeviceLimitError{
			Message: "JioHotstar device limit reached. Select a logged-in device to log out.",
			Devices: []jiohotstar.RestrictedDevice{
				{DeviceName: "Living Room TV", DeviceType: "TV", SessionID: "sess-1", DeviceID: "dev-1"},
				{DeviceName: "Old Phone", DeviceType: "MOBILE", SessionID: "sess-2", DeviceID: "dev-2"},
			},
		}
	}
	var gotSess, gotDev string
	jioHotstarLogoutDeviceFunc = func(sessionID, deviceID string) (*jiohotstar.Credentials, error) {
		gotSess = sessionID
		gotDev = deviceID
		creds := &jiohotstar.Credentials{UserToken: "hs-user-token-2", Phone: "9876501234"}
		_ = jiohotstar.WriteCredentials(creds)
		return creds, nil
	}

	reqLimit := httptest.NewRequest(http.MethodPost, "/login/jiohotstar/verifyOTP", bytes.NewBufferString(`{"phone":"9876501234","otp":"7419"}`))
	reqLimit.Header.Set("Content-Type", "application/json")
	respLimit, err := app.Test(reqLimit)
	if err != nil || respLimit.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 on device limit, got status=%d err=%v", respLimit.StatusCode, err)
	}
	limitBody, _ := io.ReadAll(respLimit.Body)
	if !strings.Contains(string(limitBody), `"device_limit":true`) || !strings.Contains(string(limitBody), "Living Room TV") {
		t.Fatalf("unexpected device_limit response: %s", string(limitBody))
	}

	reqDevOut := httptest.NewRequest(http.MethodPost, "/login/jiohotstar/logoutDevice", bytes.NewBufferString(`{"session_id":"sess-2","device_id":"dev-2"}`))
	reqDevOut.Header.Set("Content-Type", "application/json")
	respDevOut, err := app.Test(reqDevOut)
	if err != nil || respDevOut.StatusCode != http.StatusOK {
		t.Fatalf("logoutDevice failed: status=%d err=%v", respDevOut.StatusCode, err)
	}
	if gotSess != "sess-2" || gotDev != "dev-2" {
		t.Fatalf("expected sess-2/dev-2 logged out, got %q/%q", gotSess, gotDev)
	}

	// Logout clears only JioHotstar while preserving JioTV and Zee5
	respOut, err := app.Test(httptest.NewRequest(http.MethodGet, "/logout/jiohotstar", nil))
	if err != nil || respOut.StatusCode != http.StatusFound {
		t.Fatalf("logout redirect failed: status=%d err=%v", respOut.StatusCode, err)
	}
	if jiohotstar.IsLoggedIn() {
		t.Fatal("expected JioHotstar logged out")
	}
	if got, _ := store.Get("accessToken"); got != "jio-token-keep" {
		t.Fatalf("expected JioTV token untouched, got %q", got)
	}
	if !zee5.IsLoggedIn() {
		t.Fatal("expected Zee5 session untouched")
	}
}

func TestJioHotstarLivePlaybackAndCDNCookieProxy(t *testing.T) {
	cleanup, err := store.SetupTestPathPrefix()
	if err != nil {
		t.Fatalf("SetupTestPathPrefix failed: %v", err)
	}
	t.Cleanup(cleanup)
	if err := store.Init(); err != nil {
		t.Fatalf("store.Init failed: %v", err)
	}

	var sawSegmentCookie, sawMasterReferer, sawQueryLeakOnSub bool

	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/live/master.m3u8":
			sawMasterReferer = r.Header.Get(headers.Referer) == headers.JioHotstarCDNReferer &&
				r.Header.Get(headers.Origin) == headers.JioHotstarOrigin &&
				r.Header.Get(headers.UserAgent) == headers.JioHotstarUserAgent
			http.SetCookie(w, &http.Cookie{Name: "hdntl", Value: "exp=999~acl=/*", Path: "/"})
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=2000000\nvariant/prog.m3u8\n"))
		case "/live/variant/prog.m3u8":
			if strings.Contains(r.URL.RawQuery, "hdnea=") {
				sawQueryLeakOnSub = true
			}
			if !strings.Contains(r.Header.Get("Cookie"), "hdntl=exp=999~acl=/*") {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:4.0,\nseg01.ts\n"))
		case "/live/variant/seg01.ts":
			sawSegmentCookie = strings.Contains(r.Header.Get("Cookie"), "hdntl=exp=999~acl=/*") &&
				r.Header.Get(headers.Referer) == headers.JioHotstarCDNReferer
			if !sawSegmentCookie {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte("G\x00segment"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cdnSrv.Close()

	origResolveAsset := jioHotstarResolveAssetFunc
	origPlayback := jioHotstarLivePlaybackFunc
	origProxyClient := jioHotstarProxyHTTPClient
	origDRM := EnableDRM
	t.Cleanup(func() {
		jioHotstarResolveAssetFunc = origResolveAsset
		jioHotstarLivePlaybackFunc = origPlayback
		jioHotstarProxyHTTPClient = origProxyClient
		EnableDRM = origDRM
		jiohotstar.Default().InvalidateCaches()
	})

	jioHotstarProxyHTTPClient = &fasthttp.Client{}
	EnableDRM = true
	jioHotstarResolveAssetFunc = nil
	jioHotstarLivePlaybackFunc = func(id string) (string, error) {
		if id == "jh_999" {
			return "", jiohotstar.ErrSubscriptionRequired
		}
		return cdnSrv.URL + "/live/master.m3u8?hdnea=st=100~hmac=xyz", nil
	}

	app := setupHandlerTestApp(t)
	app.Get("/live/:id.m3u8", LiveHandler)
	app.Get("/play/:id", PlayHandler)
	app.Get("/mpd/:channelID", LiveMpdHandler)
	app.Get("/epg/:channelID/:offset", WebEPGHandler)
	app.Get("/jiohotstar/render.m3u8", JioHotstarRenderHandler)
	app.Get("/jiohotstar/render.seg", JioHotstarRenderSegmentHandler)

	// Subscription error returns 403
	respSub, err := app.Test(httptest.NewRequest(http.MethodGet, "/live/jh_999.m3u8", nil))
	if err != nil || respSub.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on subscription error, got %d (err=%v)", respSub.StatusCode, err)
	}

	// /live redirect -> /jiohotstar/render.m3u8 -> subplaylist -> segment with hdntl cookie
	respLive, err := app.Test(httptest.NewRequest(http.MethodGet, "/live/jh_1540072843.m3u8", nil))
	if err != nil || respLive.StatusCode != http.StatusFound {
		t.Fatalf("expected redirect from /live/jh_1540072843.m3u8, got %d (err=%v)", respLive.StatusCode, err)
	}
	masterLoc := respLive.Header.Get("Location")
	if !strings.HasPrefix(masterLoc, "/jiohotstar/render.m3u8?") {
		t.Fatalf("unexpected Location %q", masterLoc)
	}

	respMaster, err := app.Test(httptest.NewRequest(http.MethodGet, masterLoc, nil))
	if err != nil || respMaster.StatusCode != http.StatusOK {
		t.Fatalf("render master failed: status=%d err=%v", respMaster.StatusCode, err)
	}
	masterBody, _ := io.ReadAll(respMaster.Body)
	if !sawMasterReferer {
		t.Fatal("expected Origin, Referer, and JioHotstar UA on CDN master fetch")
	}

	var variantProxyURL string
	for _, line := range strings.Split(string(masterBody), "\n") {
		if strings.HasPrefix(line, "/jiohotstar/render.m3u8?") {
			variantProxyURL = strings.TrimSpace(line)
			break
		}
	}
	if variantProxyURL == "" {
		t.Fatalf("expected rewritten sub-playlist URL in master:\n%s", string(masterBody))
	}

	respSubPL, err := app.Test(httptest.NewRequest(http.MethodGet, variantProxyURL, nil))
	if err != nil || respSubPL.StatusCode != http.StatusOK {
		t.Fatalf("render variant failed (hdntl cookie should succeed): status=%d err=%v", respSubPL.StatusCode, err)
	}
	if sawQueryLeakOnSub {
		t.Fatal("did not expect ?hdnea= query string copied onto JioHotstar variant playlist URL")
	}
	subBody, _ := io.ReadAll(respSubPL.Body)

	var segProxyURL string
	for _, line := range strings.Split(string(subBody), "\n") {
		if strings.HasPrefix(line, "/jiohotstar/render.seg?") {
			segProxyURL = strings.TrimSpace(line)
			break
		}
	}
	if segProxyURL == "" {
		t.Fatalf("expected rewritten segment URL in variant playlist:\n%s", string(subBody))
	}

	reqSeg := httptest.NewRequest(http.MethodGet, segProxyURL, nil)
	reqSeg.AddCookie(&http.Cookie{Name: "unrelated", Value: "client-cookie"})
	respSeg, err := app.Test(reqSeg)
	if err != nil || respSeg.StatusCode != http.StatusOK {
		t.Fatalf("render segment failed: status=%d err=%v", respSeg.StatusCode, err)
	}
	if !sawSegmentCookie {
		t.Fatal("expected captured hdntl CDN cookie forwarded on segment request")
	}

	// PlayHandler routes jh_ to /mpd/ dispatcher which serves HLS player for clear streams
	respPlay, err := app.Test(httptest.NewRequest(http.MethodGet, "/play/jh_1540072843?q=high", nil))
	if err != nil || respPlay.StatusCode != http.StatusOK {
		t.Fatalf("PlayHandler failed: status=%d err=%v", respPlay.StatusCode, err)
	}
	playHTML, _ := io.ReadAll(respPlay.Body)
	if !strings.Contains(string(playHTML), `"/mpd/jh_1540072843?q=high"`) {
		t.Fatalf("expected JioHotstar channel to route through /mpd/ dispatcher, got:\n%s", string(playHTML))
	}
	respMpdFallback, err := app.Test(httptest.NewRequest(http.MethodGet, "/mpd/jh_1540072843?q=high", nil))
	if err != nil || respMpdFallback.StatusCode != http.StatusOK {
		t.Fatalf("LiveMpdHandler for clear HLS failed: status=%d err=%v", respMpdFallback.StatusCode, err)
	}
	mpdFallbackHTMLBytes, _ := io.ReadAll(respMpdFallback.Body)
	mpdFallbackHTML := strings.ReplaceAll(string(mpdFallbackHTMLBytes), `\/`, `/`)
	if !strings.Contains(mpdFallbackHTML, `/live/high/jh_1540072843.m3u8`) {
		t.Fatalf("expected clear JioHotstar channel to render HLS player, got:\n%s", mpdFallbackHTML)
	}

	// GenerateM3UPlaylist emits /live/jh_... URLs without KODIPROP for free channels,
	// and /live/mpd/jh_... with KODIPROP for paid/DRM channels when EnableDRM=true.
	m3u := GenerateM3UPlaylist([]television.Channel{
		{
			ID:                   "jh_1271387918",
			Name:                 "News18 India",
			LogoURL:              "https://img10.hotstar.com/news18.jpg",
			Category:             12,
			Language:             1,
			RequiresSubscription: false,
		},
		{
			ID:                   "jh_1260000025",
			Name:                 "Star Sports Hindi 1",
			LogoURL:              "https://img10.hotstar.com/ss1h.jpg",
			Category:             8,
			Language:             1,
			RequiresSubscription: true,
		},
	}, "http://localhost:5001", "", "", "", "", "")
	if !strings.Contains(m3u, "http://localhost:5001/live/jh_1271387918.m3u8") {
		t.Fatalf("expected clear HLS M3U URL for free News18:\n%s", m3u)
	}
	if !strings.Contains(m3u, "http://localhost:5001/live/mpd/jh_1260000025") || !strings.Contains(m3u, "#KODIPROP:inputstream.adaptive.license_key=http://localhost:5001/live/key/jh_1260000025") {
		t.Fatalf("expected DASH KODIPROP entry for Star Sports Hindi 1:\n%s", m3u)
	}

	// WebEPGHandler returns valid empty EPG JSON cleanly for jh_ prefix
	respEPG, err := app.Test(httptest.NewRequest(http.MethodGet, "/epg/jh_1540072843/0", nil))
	if err != nil || respEPG.StatusCode != http.StatusOK {
		t.Fatalf("WebEPGHandler for jh_ failed: status=%d err=%v", respEPG.StatusCode, err)
	}
	epgBytes, _ := io.ReadAll(respEPG.Body)
	if strings.TrimSpace(string(epgBytes)) != `{"epg":[]}` {
		t.Fatalf("unexpected empty EPG JSON: %s", string(epgBytes))
	}

	_ = url.QueryEscape("ok")
}

func TestJioHotstarDRMPlaybackFlow(t *testing.T) {
	cleanup, err := store.SetupTestPathPrefix()
	if err != nil {
		t.Fatalf("SetupTestPathPrefix failed: %v", err)
	}
	t.Cleanup(cleanup)
	if err := store.Init(); err != nil {
		t.Fatalf("store.Init failed: %v", err)
	}

	var sawDashCookie, sawLicenseHeaders bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dash/ss1h/index.mpd":
			http.SetCookie(w, &http.Cookie{Name: "hdntl", Value: "exp=999~acl=/*", Path: "/"})
			w.Header().Set("Content-Type", "application/dash+xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><MPD publishTime="2026-12-18T11:16:32+00:00"><Period id="1"><AdaptationSet><SegmentTemplate media="seg_$Number$.mp4?m=1" initialization="init.mp4?m=1" startNumber="1"/></AdaptationSet></Period></MPD>`))
		case "/dash/ss1h/init.mp4":
			sawDashCookie = strings.Contains(r.Header.Get("Cookie"), "hdntl=exp=999~acl=/*") &&
				r.URL.Query().Get("m") == "1" &&
				r.Header.Get(headers.Referer) == headers.JioHotstarCDNReferer
			if !sawDashCookie {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = w.Write([]byte("ftypiso5"))
		case "/v2/fetch/license":
			bodyBytes, _ := io.ReadAll(r.Body)
			sawLicenseHeaders = r.Method == http.MethodPost &&
				r.Header.Get("Content-Type") == "application/octet-stream" &&
				r.Header.Get(headers.Origin) == headers.JioHotstarOrigin &&
				r.URL.Query().Get("token") == "tok1" &&
				string(bodyBytes) == "challenge-bytes"
			if !sawLicenseHeaders {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte("widevine-license-ok"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	origResolveAsset := jioHotstarResolveAssetFunc
	origProxyClient := jioHotstarProxyHTTPClient
	origDRM := EnableDRM
	t.Cleanup(func() {
		jioHotstarResolveAssetFunc = origResolveAsset
		jioHotstarProxyHTTPClient = origProxyClient
		EnableDRM = origDRM
		jiohotstar.Default().InvalidateCaches()
	})

	EnableDRM = false // Verify JioHotstar DRM works in browser even when JioTV EnableDRM is off.
	jioHotstarProxyHTTPClient = &fasthttp.Client{}
	jioHotstarResolveAssetFunc = func(id string) (*jiohotstar.PlaybackAsset, error) {
		return &jiohotstar.PlaybackAsset{
			URL:        srv.URL + "/dash/ss1h/index.mpd?hdnea=abc",
			LicenseURL: srv.URL + "/v2/fetch/license?token=tok1",
			IsDRM:      true,
		}, nil
	}

	app := setupHandlerTestApp(t)
	app.Get("/play/:id", PlayHandler)
	app.Get("/mpd/:channelID", LiveMpdHandler)
	app.Get("/jiohotstar/render.mpd", JioHotstarMpdHandler)
	app.Use("/jiohotstar/render.dash", JioHotstarDashHandler)
	app.Post("/jiohotstar/drm", JioHotstarDRMKeyHandler)

	// 1. /play routes JioHotstar channel to /mpd/jh_1260000025
	respPlay, err := app.Test(httptest.NewRequest(http.MethodGet, "/play/jh_1260000025", nil))
	if err != nil || respPlay.StatusCode != http.StatusOK {
		t.Fatalf("/play failed: status=%d err=%v", respPlay.StatusCode, err)
	}
	playHTML, _ := io.ReadAll(respPlay.Body)
	if !strings.Contains(string(playHTML), `"/mpd/jh_1260000025?q=auto"`) {
		t.Fatalf("expected /mpd/jh_1260000025 iframe in /play HTML")
	}
	if !strings.Contains(string(playHTML), `src="about:blank"`) || strings.Contains(string(playHTML), `src="/mpd/jh_1260000025`) {
		t.Fatalf("expected deferred iframe src=about:blank without duplicate initial /mpd/ src, got:\n%s", string(playHTML))
	}

	// 2. /mpd/jh_1260000025 renders player_drm with /jiohotstar/render.mpd and /jiohotstar/drm
	respMpdPage, err := app.Test(httptest.NewRequest(http.MethodGet, "/mpd/jh_1260000025", nil))
	if err != nil || respMpdPage.StatusCode != http.StatusOK {
		t.Fatalf("/mpd player render failed: status=%d err=%v", respMpdPage.StatusCode, err)
	}
	mpdHTMLBytes, _ := io.ReadAll(respMpdPage.Body)
	mpdHTML := string(mpdHTMLBytes)
	rePlayURL := regexp.MustCompile(`await player\.load\("([^"]+)"\)`)
	reLicURL := regexp.MustCompile(`const licenseUrl = "([^"]+)"`)
	playMatch := rePlayURL.FindStringSubmatch(mpdHTML)
	licMatch := reLicURL.FindStringSubmatch(mpdHTML)
	if len(playMatch) != 2 || len(licMatch) != 2 {
		t.Fatalf("expected play_url and licenseUrl in player_drm HTML")
	}
	renderMPDURL := strings.ReplaceAll(strings.ReplaceAll(playMatch[1], `\u0026`, `&`), `\/`, `/`)
	drmLicURL := strings.ReplaceAll(strings.ReplaceAll(licMatch[1], `\u0026`, `&`), `\/`, `/`)

	// 3. /jiohotstar/render.mpd rewrites <BaseURL> and records hdntl cookie
	respMPD, err := app.Test(httptest.NewRequest(http.MethodGet, renderMPDURL, nil))
	if err != nil || respMPD.StatusCode != http.StatusOK {
		t.Fatalf("/jiohotstar/render.mpd failed: status=%d err=%v", respMPD.StatusCode, err)
	}
	mpdBodyBytes, _ := io.ReadAll(respMPD.Body)
	mpdBody := string(mpdBodyBytes)
	reBase := regexp.MustCompile(`<BaseURL>([^<]+)</BaseURL>`)
	baseMatch := reBase.FindStringSubmatch(mpdBody)
	if len(baseMatch) != 2 || !strings.HasPrefix(baseMatch[1], "/jiohotstar/render.dash/host/") {
		t.Fatalf("expected rewritten BaseURL, got:\n%s", mpdBody)
	}

	// 4. Segment fetch via /jiohotstar/render.dash/... sends captured hdntl cookie and query params
	respSeg, err := app.Test(httptest.NewRequest(http.MethodGet, baseMatch[1]+"init.mp4?m=1", nil))
	if err != nil || respSeg.StatusCode != http.StatusOK {
		t.Fatalf("/jiohotstar/render.dash segment failed: status=%d err=%v", respSeg.StatusCode, err)
	}
	segBytes, _ := io.ReadAll(respSeg.Body)
	if string(segBytes) != "ftypiso5" || !sawDashCookie {
		t.Fatalf("expected ftypiso5 and hdntl cookie on DASH segment, got %q (cookie=%v)", string(segBytes), sawDashCookie)
	}

	// 5. License proxy forwards POST body with application/octet-stream and Hotstar headers
	licReq := httptest.NewRequest(http.MethodPost, drmLicURL, bytes.NewBufferString("challenge-bytes"))
	respLic, err := app.Test(licReq)
	if err != nil || respLic.StatusCode != http.StatusOK {
		t.Fatalf("/jiohotstar/drm failed: status=%d err=%v", respLic.StatusCode, err)
	}
	licRespBytes, _ := io.ReadAll(respLic.Body)
	if string(licRespBytes) != "widevine-license-ok" || !sawLicenseHeaders {
		t.Fatalf("unexpected license proxy response %q (headersOk=%v)", string(licRespBytes), sawLicenseHeaders)
	}
}

func TestIndexNavbarThreeProvidersAndJioHotstarBadge(t *testing.T) {
	app := setupHandlerTestApp(t)

	app.Get("/rendered-three", func(c *fiber.Ctx) error {
		c.Set(fiber.HeaderCacheControl, "no-store")
		return c.Render("views/index", fiber.Map{
			"Title":                    "JioTV Go",
			"IsNotLoggedIn":            false,
			"IsJioLoggedIn":            true,
			"IsZee5LoggedIn":           true,
			"Zee5UserIdentifier":       "919876501234",
			"IsJioHotstarLoggedIn":     true,
			"JioHotstarUserIdentifier": "+919876501234",
			"Channels": []television.Channel{
				{
					ID:                   "jh_1540072843",
					Name:                 "TATA IPL TV",
					LogoURL:              "https://img10.hotstar.com/ipl.jpg",
					RequiresSubscription: true,
					SubscriptionProvider: "jiohotstar",
				},
			},
			"Categories": television.CategoryMap,
			"Languages":  television.LanguageMap,
			"Qualities":  map[string]string{"auto": "Quality (Auto)"},
		})
	})

	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/rendered-three", nil))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("render index failed: status=%d err=%v", resp.StatusCode, err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	html := string(bodyBytes)

	for _, needle := range []string{
		`aria-label="Logout from JioTV"`,
		`aria-label="Logout from Zee5"`,
		`aria-label="Logout from JioHotstar"`,
		`JioHotstar Subscription`,
		`tab-provider-jiohotstar`,
	} {
		if !strings.Contains(html, needle) {
			t.Fatalf("expected %q in rendered index HTML", needle)
		}
	}
	if strings.Contains(html, `aria-label="Sign in to JioHotstar"`) {
		t.Fatal("did not expect Sign in to JioHotstar button when signed in")
	}
}

func TestPlayerShellRoutesDisableBrowserCaching(t *testing.T) {
	origResolveAsset := jioHotstarResolveAssetFunc
	origDRM := EnableDRM
	t.Cleanup(func() {
		jioHotstarResolveAssetFunc = origResolveAsset
		EnableDRM = origDRM
	})

	app := setupHandlerTestApp(t)
	app.Get("/play/:id", PlayHandler)
	app.Get("/player/:id", PlayerHandler)
	app.Get("/mpd/:channelID", LiveMpdHandler)

	// Simulate transient playback lookup failure on /mpd fallback to player_hls.
	jioHotstarResolveAssetFunc = func(id string) (*jiohotstar.PlaybackAsset, error) {
		return nil, fiber.ErrNotFound
	}
	for _, path := range []string{
		"/play/jh_1260000025",
		"/player/jh_1260000025?q=auto",
		"/mpd/jh_1260000025?q=auto",
	} {
		resp, err := app.Test(httptest.NewRequest(http.MethodGet, path, nil))
		if err != nil {
			t.Fatalf("%s request failed: %v", path, err)
		}
		resp.Body.Close()
		if got := resp.Header.Get(fiber.HeaderCacheControl); got != "no-store" {
			t.Fatalf("%s Cache-Control = %q, want %q", path, got, "no-store")
		}
	}

	// Simulate recovery to Widevine DASH: /mpd now serves player_drm and stays uncached.
	jioHotstarResolveAssetFunc = func(id string) (*jiohotstar.PlaybackAsset, error) {
		return &jiohotstar.PlaybackAsset{
			URL:        "https://cdn.example.com/live/index.mpd",
			LicenseURL: "https://license.example.com/wv",
			IsDRM:      true,
		}, nil
	}
	respDRM, err := app.Test(httptest.NewRequest(http.MethodGet, "/mpd/jh_1260000025?q=auto", nil))
	if err != nil {
		t.Fatalf("/mpd DRM request failed: %v", err)
	}
	bodyBytes, _ := io.ReadAll(respDRM.Body)
	respDRM.Body.Close()
	if got := respDRM.Header.Get(fiber.HeaderCacheControl); got != "no-store" {
		t.Fatalf("/mpd DRM Cache-Control = %q, want %q", got, "no-store")
	}
	if !strings.Contains(string(bodyBytes), "shaka-player") {
		t.Fatalf("expected Shaka DRM player after asset recovery, got: %s", string(bodyBytes))
	}
}

func TestJioHotstarIPTVDRMSetting(t *testing.T) {
	origDRM := EnableDRM
	origClear := jioHotstarResolveClearFunc
	origProtected := jioHotstarResolveAssetFunc
	t.Cleanup(func() {
		EnableDRM = origDRM
		jioHotstarResolveClearFunc = origClear
		jioHotstarResolveAssetFunc = origProtected
	})
	clearCalls, protectedCalls := 0, 0
	jioHotstarResolveClearFunc = func(string) (*jiohotstar.PlaybackAsset, error) {
		clearCalls++
		return &jiohotstar.PlaybackAsset{URL: "https://cdn.example/live.m3u8"}, nil
	}
	jioHotstarResolveAssetFunc = func(string) (*jiohotstar.PlaybackAsset, error) {
		protectedCalls++
		return &jiohotstar.PlaybackAsset{URL: "https://cdn.example/live.mpd", LicenseURL: "https://license.example/wv", IsDRM: true}, nil
	}
	app := setupHandlerTestApp(t)
	app.Get("/live/:id", LiveHandler)
	for _, tc := range []struct {
		drm  bool
		path string
	}{{false, "/jiohotstar/render.m3u8?"}, {true, "/jiohotstar/render.mpd?"}} {
		EnableDRM = tc.drm
		resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/live/jh_123", nil))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusFound || !strings.HasPrefix(resp.Header.Get("Location"), tc.path) {
			t.Fatalf("DRM=%v: status=%d location=%q", tc.drm, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
	if clearCalls != 1 || protectedCalls != 1 {
		t.Fatalf("unexpected resolver calls: clear=%d protected=%d", clearCalls, protectedCalls)
	}
}
