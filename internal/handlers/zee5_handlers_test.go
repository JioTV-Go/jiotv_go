package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/template/html/v2"
	"github.com/jiotv-go/jiotv_go/v3/internal/constants/headers"
	"github.com/jiotv-go/jiotv_go/v3/pkg/secureurl"
	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
	"github.com/jiotv-go/jiotv_go/v3/pkg/television"
	"github.com/jiotv-go/jiotv_go/v3/pkg/zee5"
	"github.com/jiotv-go/jiotv_go/v3/web"
	"github.com/valyala/fasthttp"
)

func setupHandlerTestApp(t *testing.T) *fiber.App {
	t.Helper()
	secureurl.Init()
	engine := html.NewFileSystem(http.FS(web.GetViewFiles()), ".html")
	app := fiber.New(fiber.Config{
		Views: engine,
	})
	return app
}

func TestZee5AuthHandlersAndLogoutIndependence(t *testing.T) {
	cleanup, err := store.SetupTestPathPrefix()
	if err != nil {
		t.Fatalf("SetupTestPathPrefix failed: %v", err)
	}
	t.Cleanup(cleanup)
	if err := store.Init(); err != nil {
		t.Fatalf("store.Init failed: %v", err)
	}

	origSend := zee5SendOTPFunc
	origVerify := zee5VerifyOTPFunc
	origLogout := zee5LogoutFunc
	origDisableLogout := isLogoutDisabled
	t.Cleanup(func() {
		zee5SendOTPFunc = origSend
		zee5VerifyOTPFunc = origVerify
		zee5LogoutFunc = origLogout
		isLogoutDisabled = origDisableLogout
	})

	isLogoutDisabled = false

	// Seed a JioTV session key to verify Zee5 login/logout never touches JioTV state.
	if err := store.Set("accessToken", "jio-token-keep"); err != nil {
		t.Fatalf("seed JioTV token failed: %v", err)
	}

	var sentIdentifier string
	zee5SendOTPFunc = func(identifier string) error {
		sentIdentifier = identifier
		if identifier == "bad" {
			return zee5.ErrInvalidIdentifier
		}
		return nil
	}

	zee5VerifyOTPFunc = func(identifier, otp string) (*zee5.Credentials, error) {
		if otp != "8392" {
			return nil, &zee5.APIError{StatusCode: fiber.StatusUnauthorized, Message: "Invalid OTP"}
		}
		return &zee5.Credentials{
			AccessToken:     "zee5-access",
			RefreshToken:    "zee5-refresh",
			LoginIdentifier: identifier,
		}, nil
	}

	app := setupHandlerTestApp(t)
	app.Post("/login/zee5/sendOTP", Zee5SendOTPHandler)
	app.Post("/login/zee5/verifyOTP", Zee5VerifyOTPHandler)
	app.Get("/logout/zee5", Zee5LogoutHandler)

	// SendOTP with email
	req := httptest.NewRequest(http.MethodPost, "/login/zee5/sendOTP", bytes.NewBufferString(`{"email":"viewer@example.com"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("sendOTP email failed: status=%d err=%v", resp.StatusCode, err)
	}
	if sentIdentifier != "viewer@example.com" {
		t.Fatalf("sentIdentifier = %q, want viewer@example.com", sentIdentifier)
	}

	// SendOTP invalid identifier returns 400
	reqBad := httptest.NewRequest(http.MethodPost, "/login/zee5/sendOTP", bytes.NewBufferString(`{"identifier":"bad"}`))
	reqBad.Header.Set("Content-Type", "application/json")
	respBad, err := app.Test(reqBad)
	if err != nil || respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid identifier, got %d (err=%v)", respBad.StatusCode, err)
	}

	// VerifyOTP success with mobile number
	reqVer := httptest.NewRequest(http.MethodPost, "/login/zee5/verifyOTP", bytes.NewBufferString(`{"number":"9876501234","otp":"8392"}`))
	reqVer.Header.Set("Content-Type", "application/json")
	respVer, err := app.Test(reqVer)
	if err != nil || respVer.StatusCode != http.StatusOK {
		t.Fatalf("verifyOTP failed: status=%d err=%v", respVer.StatusCode, err)
	}

	// VerifyOTP wrong OTP returns 401 with message
	reqWrong := httptest.NewRequest(http.MethodPost, "/login/zee5/verifyOTP", bytes.NewBufferString(`{"number":"9876501234","otp":"0000"}`))
	reqWrong.Header.Set("Content-Type", "application/json")
	respWrong, err := app.Test(reqWrong)
	if err != nil || respWrong.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong OTP, got %d (err=%v)", respWrong.StatusCode, err)
	}

	// Logout clears Zee5 only
	_ = zee5.WriteCredentials(&zee5.Credentials{AccessToken: "z-a", RefreshToken: "z-r", LoginIdentifier: "919876501234"})
	reqOut := httptest.NewRequest(http.MethodGet, "/logout/zee5", nil)
	respOut, err := app.Test(reqOut)
	if err != nil || respOut.StatusCode != http.StatusFound {
		t.Fatalf("logout/zee5 status=%d err=%v", respOut.StatusCode, err)
	}
	if zee5.IsLoggedIn() {
		t.Fatal("expected Zee5 logged out after /logout/zee5")
	}
	jioTok, err := store.Get("accessToken")
	if err != nil || jioTok != "jio-token-keep" {
		t.Fatalf("expected JioTV accessToken untouched, got %q (err=%v)", jioTok, err)
	}
}

func TestZee5LiveAndRenderHandlersAndM3U8Rewrite(t *testing.T) {
	origLive := zee5LivePlaybackFunc
	origClient := zee5ProxyHTTPClient
	t.Cleanup(func() {
		zee5LivePlaybackFunc = origLive
		zee5ProxyHTTPClient = origClient
	})

	var gotAssetOrigin, gotAssetReferer, gotAssetUA, gotAssetCookie string
	cdnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/out/master.m3u8":
			if r.Header.Get(headers.UserAgent) != headers.Zee5AndroidUserAgent || r.Header.Get(headers.Origin) != "" || r.Header.Get(headers.Referer) != "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",NAME=\"hin\",URI=\"audio/a0.m3u8?hdntl=exp=99~acl=/*\"\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nmanifest/240p.m3u8?hdntl=exp=99~acl=/*\n")
		case "/out/manifest/240p.m3u8":
			_, _ = io.WriteString(w, "#EXTM3U\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXT-X-KEY:METHOD=AES-128,URI=\"keys/k.key\"\nsegment/1.mp4?hdntl=seg\n")
		case "/out/manifest/segment/1.mp4":
			gotAssetOrigin = r.Header.Get(headers.Origin)
			gotAssetReferer = r.Header.Get(headers.Referer)
			gotAssetUA = r.Header.Get(headers.UserAgent)
			gotAssetCookie = r.Header.Get("Cookie")
			_, _ = io.WriteString(w, "FAKE_CMAF_SEGMENT")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cdnSrv.Close()

	zee5ProxyHTTPClient = &fasthttp.Client{}
	zee5LivePlaybackFunc = func(id string) (string, error) {
		if id == "zee5_premium" {
			return "", zee5.ErrSubscriptionRequired
		}
		return cdnSrv.URL + "/out/master.m3u8?hdnts=abc", nil
	}

	app := setupHandlerTestApp(t)
	app.Get("/live/:id", LiveHandler)
	app.Get("/live/:quality/:id", LiveQualityHandler)
	app.Get("/zee5/render.m3u8", Zee5RenderHandler)
	app.Get("/zee5/render.seg", Zee5RenderSegmentHandler)
	app.Get("/zee5/render.key", Zee5RenderKeyHandler)

	// Subscription required maps to 403
	respSub, err := app.Test(httptest.NewRequest(http.MethodGet, "/live/zee5_premium.m3u8", nil))
	if err != nil || respSub.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for subscription required, got %d (err=%v)", respSub.StatusCode, err)
	}

	// Free channel redirects to /zee5/render.m3u8?auth=...
	respLive, err := app.Test(httptest.NewRequest(http.MethodGet, "/live/high/zee5_free.m3u8", nil))
	if err != nil || respLive.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 redirect, got %d (err=%v)", respLive.StatusCode, err)
	}
	loc := respLive.Header.Get("Location")
	if !strings.HasPrefix(loc, "/zee5/render.m3u8?auth=") {
		t.Fatalf("unexpected redirect Location %q", loc)
	}

	// Fetch master manifest through proxy
	respMaster, err := app.Test(httptest.NewRequest(http.MethodGet, loc, nil))
	if err != nil || respMaster.StatusCode != http.StatusOK {
		t.Fatalf("master manifest proxy failed: status=%d err=%v", respMaster.StatusCode, err)
	}
	masterBytes, _ := io.ReadAll(respMaster.Body)
	masterText := string(masterBytes)
	if !strings.Contains(masterText, `URI="/zee5/render.m3u8?auth=`) {
		t.Fatalf("expected audio #EXT-X-MEDIA URI rewritten, got:\n%s", masterText)
	}

	// Follow rewritten child playlist URL
	var childProxyPath string
	for _, line := range strings.Split(masterText, "\n") {
		if strings.HasPrefix(line, "/zee5/render.m3u8?") {
			childProxyPath = strings.TrimSpace(line)
			break
		}
	}
	if childProxyPath == "" {
		t.Fatalf("missing rewritten child playlist URL in:\n%s", masterText)
	}

	respChild, err := app.Test(httptest.NewRequest(http.MethodGet, childProxyPath, nil))
	if err != nil || respChild.StatusCode != http.StatusOK {
		t.Fatalf("child manifest proxy failed: status=%d err=%v", respChild.StatusCode, err)
	}
	childBytes, _ := io.ReadAll(respChild.Body)
	childText := string(childBytes)
	if !strings.Contains(childText, `#EXT-X-MAP:URI="/zee5/render.seg?auth=`) {
		t.Fatalf("expected #EXT-X-MAP rewritten to /zee5/render.seg, got:\n%s", childText)
	}
	if !strings.Contains(childText, `#EXT-X-KEY:METHOD=AES-128,URI="/zee5/render.key?auth=`) {
		t.Fatalf("expected #EXT-X-KEY rewritten to /zee5/render.key, got:\n%s", childText)
	}

	// Check init.mp4 inherited ?hdntl=exp=99~acl=/* from child playlist URL
	uLine := ""
	for _, line := range strings.Split(childText, "\n") {
		if strings.HasPrefix(line, "#EXT-X-MAP:URI=\"") {
			start := strings.Index(line, "\"") + 1
			end := strings.LastIndex(line, "\"")
			mapURL, _ := url.Parse(line[start:end])
			decodedMap, _ := secureurl.DecryptURL(mapURL.Query().Get("auth"))
			if !strings.Contains(decodedMap, "hdntl=exp=99") {
				t.Fatalf("expected init.mp4 to inherit hdntl query, got %q", decodedMap)
			}
		}
		if strings.HasPrefix(line, "/zee5/render.seg?") {
			uLine = strings.TrimSpace(line)
		}
	}
	if uLine == "" {
		t.Fatalf("missing rewritten segment URL in:\n%s", childText)
	}

	// Fetch segment and assert Android UA is sent while Origin/Referer/Cookie headers are stripped
	segReq := httptest.NewRequest(http.MethodGet, uLine, nil)
	segReq.Header.Set("Origin", "http://127.0.0.1:5001")
	segReq.Header.Set("Referer", "http://127.0.0.1:5001/player/zee5_free")
	segReq.Header.Set("Cookie", "session=secret")
	respSeg, err := app.Test(segReq)
	if err != nil || respSeg.StatusCode != http.StatusOK {
		t.Fatalf("segment proxy failed: status=%d err=%v", respSeg.StatusCode, err)
	}
	segBody, _ := io.ReadAll(respSeg.Body)
	if string(segBody) != "FAKE_CMAF_SEGMENT" {
		t.Fatalf("unexpected segment body %q", string(segBody))
	}
	if gotAssetOrigin != "" || gotAssetReferer != "" || gotAssetUA != headers.Zee5AndroidUserAgent || gotAssetCookie != "" {
		t.Fatalf("unexpected upstream segment headers: origin=%q referer=%q ua=%q cookie=%q",
			gotAssetOrigin, gotAssetReferer, gotAssetUA, gotAssetCookie)
	}
}

func TestZee5PlayM3UAndEPGHandlers(t *testing.T) {
	origDRM := EnableDRM
	origEPG := zee5FetchEPGFunc
	t.Cleanup(func() {
		EnableDRM = origDRM
		zee5FetchEPGFunc = origEPG
	})

	EnableDRM = true
	zee5FetchEPGFunc = func(channelID string, offset int) ([]byte, int, error) {
		payload, _ := json.Marshal(zee5.EPGResponse{
			ServerDate: "2026-12-16T10:00:00Z",
			EPG: []zee5.EPGProgramme{
				{Showname: "Zee5 Live News", StartEpoch: 1000, EndEpoch: 2000},
			},
		})
		return payload, http.StatusOK, nil
	}

	app := setupHandlerTestApp(t)
	app.Get("/play/:id", PlayHandler)
	app.Get("/epg/:channelID/:offset", WebEPGHandler)

	// Even with EnableDRM=true, zee5 channel uses HLS player /player/, never /mpd/
	respPlay, err := app.Test(httptest.NewRequest(http.MethodGet, "/play/zee5_0-9-aajtak?q=high", nil))
	if err != nil || respPlay.StatusCode != http.StatusOK {
		t.Fatalf("PlayHandler failed: status=%d err=%v", respPlay.StatusCode, err)
	}
	playHTML, _ := io.ReadAll(respPlay.Body)
	if !strings.Contains(string(playHTML), `"/player/zee5_0-9-aajtak?q=high"`) {
		t.Fatalf("expected Zee5 channel to render HLS player URL, got:\n%s", string(playHTML))
	}

	// M3U playlist emits HLS /live/zee5_... URL without KODIPROP even when EnableDRM=true
	m3u := GenerateM3UPlaylist([]television.Channel{
		{
			ID:       "zee5_0-9-aajtak",
			Name:     "Aaj Tak",
			LogoURL:  "https://akamaividz2.zee5.com/a.webp",
			Category: 12,
			Language: 1,
		},
	}, "http://localhost:5001", "", "", "", "", "")
	if !strings.Contains(m3u, "http://localhost:5001/live/zee5_0-9-aajtak.m3u8") {
		t.Fatalf("unexpected M3U entry:\n%s", m3u)
	}
	if strings.Contains(m3u, "#KODIPROP:") {
		t.Fatalf("did not expect DRM KODIPROP for Zee5 channel:\n%s", m3u)
	}

	// WebEPGHandler routes zee5_ prefix to zee5 EPG fetcher
	respEPG, err := app.Test(httptest.NewRequest(http.MethodGet, "/epg/zee5_0-9-aajtak/0", nil))
	if err != nil || respEPG.StatusCode != http.StatusOK {
		t.Fatalf("WebEPGHandler for zee5 failed: status=%d err=%v", respEPG.StatusCode, err)
	}
	epgBytes, _ := io.ReadAll(respEPG.Body)
	if !strings.Contains(string(epgBytes), "Zee5 Live News") {
		t.Fatalf("unexpected EPG JSON: %s", string(epgBytes))
	}
}

func TestIndexNavbarBothProvidersAndCacheControl(t *testing.T) {
	app := setupHandlerTestApp(t)

	app.Get("/rendered-both", func(c *fiber.Ctx) error {
		c.Set(fiber.HeaderCacheControl, "no-store")
		return c.Render("views/index", fiber.Map{
			"Title":               "JioTV Go",
			"IsNotLoggedIn":       false,
			"IsJioLoggedIn":       true,
			"JioTVUserIdentifier": "+91 98765 01234",
			"IsZee5LoggedIn":      true,
			"Zee5UserIdentifier":  "+91 98765 01234",
			"Categories":          television.CategoryMap,
			"Languages":           television.LanguageMap,
			"Qualities":           map[string]string{"auto": "Quality (Auto)"},
		})
	})

	app.Get("/rendered-zee5-signedout", func(c *fiber.Ctx) error {
		return c.Render("views/index", fiber.Map{
			"Title":          "JioTV Go",
			"IsNotLoggedIn":  false,
			"IsJioLoggedIn":  true,
			"IsZee5LoggedIn": false,
			"Categories":     television.CategoryMap,
			"Languages":      television.LanguageMap,
			"Qualities":      map[string]string{"auto": "Quality (Auto)"},
		})
	})

	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/rendered-both", nil))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("render index failed: status=%d err=%v", resp.StatusCode, err)
	}
	if cc := resp.Header.Get(fiber.HeaderCacheControl); cc != "no-store" {
		t.Fatalf("expected Cache-Control=no-store, got %q", cc)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	html := string(bodyBytes)

	if !strings.Contains(html, `aria-label="Logout from JioTV"`) || !strings.Contains(html, `aria-label="Logout from Zee5"`) {
		t.Fatalf("expected both JioTV and Zee5 logout controls in accounts menu")
	}
	if !strings.Contains(html, "91 98765 01234") {
		t.Fatalf("expected formatted JioTV/Zee5 mobile number in accounts menu")
	}
	if strings.Contains(html, `aria-label="Sign in to JioTV"`) || strings.Contains(html, `aria-label="Sign in to Zee5"`) {
		t.Fatalf("did not expect Sign in buttons inside accounts menu when both providers are signed in")
	}
	if !strings.Contains(html, "Already signed in to JioTV") || !strings.Contains(html, "Already signed in to Zee5") {
		t.Fatalf("expected signed-in status inside login modal tabs for already logged-in providers")
	}

	if strings.Count(html, "/static/internal/utils.js") != 1 {
		t.Fatalf("expected utils.js to load once on rendered index, found %d", strings.Count(html, "/static/internal/utils.js"))
	}

	respOut, err := app.Test(httptest.NewRequest(http.MethodGet, "/rendered-zee5-signedout", nil))
	if err != nil || respOut.StatusCode != http.StatusOK {
		t.Fatalf("render signed-out zee5 index failed: status=%d err=%v", respOut.StatusCode, err)
	}
	outBytes, _ := io.ReadAll(respOut.Body)
	outHTML := string(outBytes)
	if !strings.Contains(outHTML, "Mobile Number or Email") || strings.Contains(outHTML, "zee5-mode-mobile") {
		t.Fatalf("expected unified Zee5 mobile/email input without separate mode toggle buttons when signed out")
	}
}

func TestPlayerHLSTemplateUsesShaka(t *testing.T) {
	app := setupHandlerTestApp(t)
	app.Get("/player-hls-test", func(c *fiber.Ctx) error {
		return c.Render("views/player_hls", fiber.Map{
			"play_url":          "/live/high/zee5_0-9-zeenews.m3u8",
			"is_catchup":        true,
			"autoplay_fallback": true,
		})
	})

	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/player-hls-test", nil))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("render player_hls failed: status=%d err=%v", resp.StatusCode, err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	body := string(bodyBytes)

	if !strings.Contains(body, "/static/external/shaka-player.ui.js") || strings.Contains(body, "flowplayer") || strings.Contains(body, "hls.min.js") {
		t.Fatalf("expected player_hls to use Shaka UI without Flowplayer/hls.js:\n%s", body)
	}
	if !strings.Contains(body, "const isCatchup = true;") || !strings.Contains(body, "const autoplayFallback = true;") {
		t.Fatalf("expected isCatchup and autoplayFallback template flags in player_hls:\n%s", body)
	}
}
