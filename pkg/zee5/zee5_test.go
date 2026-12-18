package zee5

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jiotv-go/jiotv_go/v3/internal/constants/headers"
	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
	"github.com/valyala/fasthttp"
)

func setupTestEnv(t *testing.T, endpoints Endpoints) {
	t.Helper()

	cleanup, err := store.SetupTestPathPrefix()
	if err != nil {
		t.Fatalf("SetupTestPathPrefix failed: %v", err)
	}
	if err := store.Init(); err != nil {
		cleanup()
		t.Fatalf("store.Init failed: %v", err)
	}

	ResetForTesting(&fasthttp.Client{}, endpoints)
	t.Cleanup(func() {
		ResetForTesting(nil, DefaultEndpoints())
		cleanup()
	})
}

func makeTestJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	headerJSON := `{"alg":"HS256","typ":"JWT"}`
	payloadBytes, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims failed: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString([]byte(headerJSON)) + "." +
		base64.RawURLEncoding.EncodeToString(payloadBytes) + ".sig"
}

func TestComputeEsk(t *testing.T) {
	ts := time.UnixMilli(1760000000123)
	got := ComputeEsk("dev-uuid-123", ts)
	decoded, err := base64.StdEncoding.DecodeString(got)
	if err != nil {
		t.Fatalf("ComputeEsk output is not valid base64: %v", err)
	}
	want := "dev-uuid-123__gBQaZLiNdGN9UsCKZaloghz9t9StWLSD__1760000000123"
	if string(decoded) != want {
		t.Fatalf("decoded esk = %q, want %q", string(decoded), want)
	}
}

func TestNormalizeIdentifier(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		wantField string
		wantVal   string
		wantErr   bool
	}{
		{name: "10 digit mobile", input: "9876543210", wantField: "phoneno", wantVal: "919876543210"},
		{name: "with +91 and spaces", input: " +91 98765-43210 ", wantField: "phoneno", wantVal: "919876543210"},
		{name: "12 digit mobile", input: "919876543210", wantField: "phoneno", wantVal: "919876543210"},
		{name: "valid email", input: "user@example.com", wantField: "email", wantVal: "user@example.com"},
		{name: "short phone", input: "12345", wantErr: true},
		{name: "invalid email", input: "user@invalid", wantErr: true},
		{name: "empty", input: "   ", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			field, val, err := NormalizeIdentifier(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got nil", tc.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.input, err)
			}
			if field != tc.wantField || val != tc.wantVal {
				t.Fatalf("got (%q, %q), want (%q, %q)", field, val, tc.wantField, tc.wantVal)
			}
		})
	}
}

func TestAuthLifecycleMobileAndEmail(t *testing.T) {
	var sentBodies []map[string]string
	var verifiedBodies []map[string]string
	var renewQuery string

	freshJWT := makeTestJWT(t, map[string]any{
		"exp":       float64(time.Now().Add(48 * time.Hour).Unix()),
		"user_type": "Registered",
	})
	expiringJWT := makeTestJWT(t, map[string]any{
		"exp":       float64(time.Now().Add(5 * time.Minute).Unix()),
		"user_type": "Registered",
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(headers.Zee5Esk) == "" || r.Header.Get(headers.Zee5DeviceID) == "" || r.Header.Get(headers.Zee5GuestToken) == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":103,"message":"missing esk or device headers"}`))
			return
		}
		if r.Header.Get(headers.Origin) != headers.Zee5Origin || r.Header.Get(headers.Referer) != headers.Zee5Referer {
			w.WriteHeader(http.StatusForbidden)
			return
		}

		switch r.URL.Path {
		case "/v1/user/sendotp":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			sentBodies = append(sentBodies, body)
			_, _ = w.Write([]byte(`{"code":0,"message":"SMS successfully sent"}`))
		case "/v1/user/verifyotp":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			verifiedBodies = append(verifiedBodies, body)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  expiringJWT,
				"refresh_token": "refresh-token-1",
				"expires_in":    345600,
				"token_type":    "Bearer",
			})
		case "/v1/user/renew":
			renewQuery = r.URL.Query().Get("refresh_token")
			if renewQuery == "" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"message":"Please login Again"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  freshJWT,
				"refresh_token": "refresh-token-2",
				"expires_in":    345600,
				"token_type":    "Bearer",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	endpoints := DefaultEndpoints()
	endpoints.SendOTPURL = srv.URL + "/v1/user/sendotp"
	endpoints.VerifyOTPURL = srv.URL + "/v1/user/verifyotp"
	endpoints.RenewTokenURL = srv.URL + "/v1/user/renew"
	setupTestEnv(t, endpoints)

	if IsLoggedIn() {
		t.Fatal("expected not logged in initially")
	}

	if err := SendOTP("9876501234"); err != nil {
		t.Fatalf("SendOTP mobile failed: %v", err)
	}
	if err := SendOTP("viewer@example.com"); err != nil {
		t.Fatalf("SendOTP email failed: %v", err)
	}
	if len(sentBodies) != 2 || sentBodies[0]["phoneno"] != "919876501234" || sentBodies[1]["email"] != "viewer@example.com" {
		t.Fatalf("unexpected sendotp payloads: %+v", sentBodies)
	}

	creds, err := VerifyOTP("viewer@example.com", "8392")
	if err != nil {
		t.Fatalf("VerifyOTP email failed: %v", err)
	}
	if creds.LoginIdentifier != "viewer@example.com" {
		t.Fatalf("LoginIdentifier = %q, want viewer@example.com", creds.LoginIdentifier)
	}
	if len(verifiedBodies) != 1 || verifiedBodies[0]["platform"] != "PWA" || verifiedBodies[0]["version"] != "5.2.1" {
		t.Fatalf("unexpected verifyotp payload: %+v", verifiedBodies)
	}
	if !IsLoggedIn() || GetUserIdentifier() != "viewer@example.com" {
		t.Fatal("expected logged in state after VerifyOTP")
	}

	// Verify Indian mobile numbers format as "+91 XXXXX XXXXX" while emails remain unchanged.
	if err := store.Set(storeKeyLoginIdentifier, "919876501234"); err != nil {
		t.Fatalf("failed to set mobile identifier: %v", err)
	}
	if got := GetUserIdentifier(); got != "+91 98765 01234" {
		t.Fatalf("GetUserIdentifier() = %q, want %q", got, "+91 98765 01234")
	}

	if err := EnsureFreshTokens(); err != nil {
		t.Fatalf("EnsureFreshTokens failed: %v", err)
	}
	if renewQuery != "refresh-token-1" {
		t.Fatalf("renew query refresh_token = %q, want refresh-token-1", renewQuery)
	}
	updated, err := GetCredentials()
	if err != nil || updated.AccessToken != freshJWT || updated.RefreshToken != "refresh-token-2" {
		t.Fatalf("expected refreshed credentials, got %+v, err=%v", updated, err)
	}

	if err := Logout(); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if IsLoggedIn() || GetUserIdentifier() != "" {
		t.Fatal("expected logged out after Logout()")
	}
}

func TestHasActiveSubscription(t *testing.T) {
	var subBody string
	validJWT := makeTestJWT(t, map[string]any{"exp": float64(time.Now().Add(24 * time.Hour).Unix())})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(headers.Authorization) != "Bearer "+validJWT {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(subBody))
	}))
	defer srv.Close()

	endpoints := DefaultEndpoints()
	endpoints.SubscriptionURL = srv.URL + "/v1/subscription"
	setupTestEnv(t, endpoints)

	future := time.Now().Add(7 * 24 * time.Hour).Format(time.RFC3339)
	if err := WriteCredentials(&Credentials{
		AccessToken:     validJWT,
		RefreshToken:    "r1",
		LoginIdentifier: "919876501234",
	}); err != nil {
		t.Fatalf("WriteCredentials failed: %v", err)
	}

	subBody = `[]`
	if HasActiveSubscription() {
		t.Fatal("expected false for empty subscription list")
	}

	defaultClient.invalidateSubscriptionCache()
	subBody = `[{"id":"sub1","state":"activated","subscription_end":"` + future + `"}]`
	if !HasActiveSubscription() {
		t.Fatal("expected true for activated subscription")
	}

	defaultClient.invalidateSubscriptionCache()
	past := time.Now().Add(-24 * time.Hour).Format(time.RFC3339)
	subBody = `[{"id":"sub2","state":"cancelled","subscription_end":"` + past + `"}]`
	if HasActiveSubscription() {
		t.Fatal("expected false for expired/cancelled subscription")
	}
}

func TestGetChannelsAndPlaybackAndEPG(t *testing.T) {
	platformJWT := makeTestJWT(t, map[string]any{"exp": float64(time.Now().Add(6 * time.Hour).Unix())})
	userJWT := makeTestJWT(t, map[string]any{
		"exp":       float64(time.Now().Add(24 * time.Hour).Unix()),
		"user_type": "Registered",
	})

	var sawChannelAccessToken string
	var sawPlaybackBody map[string]string
	var sawPlaybackAuth string
	var sawPlaybackUserType string
	var sawPlaybackPlatform string
	var sawPlaybackVersion string
	var sawPlaybackUA string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/appconfig":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"platform_token": map[string]string{"token": platformJWT},
			})
		case "/v1/channel":
			sawChannelAccessToken = r.Header.Get(headers.Zee5AccessTokenLower)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total": 2,
				"items": []map[string]any{
					{
						"id":            "0-9-bigmagic",
						"title":         "Big Magic",
						"list_image":    "bigmagic.jpg",
						"genres":        []map[string]string{{"id": "Entertainment", "value": "Entertainment"}},
						"languages":     []string{"hr"},
						"business_type": "advertisement",
					},
					{
						"id":         "0-9-zeetvhd",
						"title":      "Zee TV HD",
						"list_image": "zeetvhd-programme-thumb.jpg",
						"image": map[string]string{
							"square":         "374x374zeetvsquare",
							"channel_square": "386x386zeetvhdlogo",
						},
						"genres":        []map[string]string{{"id": "Entertainment", "value": "Entertainment"}},
						"languages":     []string{"hi"},
						"business_type": "premium",
					},
					{
						"id":         "0-9-216",
						"title":      "Zee Biskope",
						"list_image": "biskope-list.jpg",
						"image": map[string]string{
							"channel_square": "386x386biskope",
						},
						"genres":        []map[string]string{{"id": "Movies", "value": "Movies"}},
						"languages":     []string{"hi"},
						"business_type": "advertisement",
					},
				},
			})
		case "/singlePlayback/getDetails/secure":
			sawPlaybackAuth = r.Header.Get(headers.Authorization)
			sawPlaybackUserType = r.URL.Query().Get("user_type")
			sawPlaybackPlatform = r.URL.Query().Get("platform_name")
			sawPlaybackVersion = r.URL.Query().Get("version")
			sawPlaybackUA = r.Header.Get(headers.UserAgent)
			_ = json.NewDecoder(r.Body).Decode(&sawPlaybackBody)
			ch := r.URL.Query().Get("channel_id")
			if ch == "0-9-zeetvhd" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error_code":"3804","error_msg":"Subscription or purchase couldn't be found"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keyOsDetails": map[string]string{
					"video_token": "https://z5ak-cmaflive.zee5.com/out/master.m3u8?hdnts=abc",
				},
			})
		case "/v1/epg":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"id":    "0-9-bigmagic",
						"title": "Big Magic",
						"items": []map[string]any{
							{
								"id":          "prog-1",
								"title":       "Morning Show",
								"description": "Comedy show",
								"start_time":  "2026-12-16T09:00:00Z",
								"end_time":    "2026-12-16T10:00:00Z",
								"image":       map[string]string{"list": "show", "cover": ""},
								"list_image":  "show.jpg",
								"genres":      []map[string]string{{"id": "Comedy", "value": "Comedy"}, {"id": "Family", "value": "Family"}},
							},
						},
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	endpoints := DefaultEndpoints()
	endpoints.LaunchAPIURL = srv.URL + "/appconfig"
	endpoints.ChannelsAPIURL = srv.URL + "/v1/channel"
	endpoints.SinglePlaybackURL = srv.URL + "/singlePlayback/getDetails/secure"
	endpoints.EPGURL = srv.URL + "/v1/epg"
	endpoints.ImageBaseURL = "https://akamaividz2.zee5.com/image/upload/w_360,h_203,c_scale,f_webp,q_auto:eco/resources/"
	setupTestEnv(t, endpoints)

	channels, err := GetChannels()
	if err != nil {
		t.Fatalf("GetChannels failed: %v", err)
	}
	if sawChannelAccessToken != platformJWT {
		t.Fatalf("expected x-access-token %q, got %q", platformJWT, sawChannelAccessToken)
	}
	if len(channels) != 3 {
		t.Fatalf("got %d channels, want 3", len(channels))
	}
	if channels[0].ID != "zee5_0-9-bigmagic" || channels[0].Language != 12 || channels[0].RequiresSubscription {
		t.Fatalf("unexpected first channel mapping: %+v", channels[0])
	}
	if !strings.HasSuffix(channels[0].LogoURL, "/0-9-bigmagic/list/bigmagic.jpg") {
		t.Fatalf("expected fallback list_image logo URL for first channel, got %q", channels[0].LogoURL)
	}
	if channels[1].ID != "zee5_0-9-zeetvhd" || !channels[1].IsHD || !channels[1].RequiresSubscription || channels[1].Language != 1 {
		t.Fatalf("unexpected second channel mapping: %+v", channels[1])
	}
	if wantLogo := "https://akamaividz2.zee5.com/image/upload/w_256,h_256,c_fit,f_webp,q_auto:eco/resources/0-9-zeetvhd/square/374x374zeetvsquare.png"; channels[1].LogoURL != wantLogo {
		t.Fatalf("channels[1].LogoURL = %q, want %q", channels[1].LogoURL, wantLogo)
	}
	if wantFallback := "https://akamaividz2.zee5.com/image/upload/w_256,h_256,c_fit,f_webp,q_auto:eco/resources/0-9-216/channel_square/386x386biskope.png"; len(channels) < 3 || channels[2].LogoURL != wantFallback {
		t.Fatalf("expected channel_square fallback on 0-9-216, got %+v", channels)
	}

	// Sign in and verify Authorization goes in header only, not body.
	if err := WriteCredentials(&Credentials{AccessToken: userJWT, RefreshToken: "r1", LoginIdentifier: "919876501234"}); err != nil {
		t.Fatalf("WriteCredentials failed: %v", err)
	}

	streamURL, err := LivePlaybackURL("zee5_0-9-bigmagic")
	if err != nil {
		t.Fatalf("LivePlaybackURL free channel failed: %v", err)
	}
	if streamURL != "https://z5ak-cmaflive.zee5.com/out/master.m3u8?hdnts=abc" {
		t.Fatalf("unexpected streamURL: %q", streamURL)
	}
	if sawPlaybackAuth != "Bearer "+userJWT || sawPlaybackUserType != "registered" ||
		sawPlaybackPlatform != headers.PlatformAndroidMobile || sawPlaybackVersion != "15" || sawPlaybackUA != headers.Zee5AndroidUserAgent {
		t.Fatalf("unexpected playback auth=%q userType=%q platform=%q version=%q ua=%q",
			sawPlaybackAuth, sawPlaybackUserType, sawPlaybackPlatform, sawPlaybackVersion, sawPlaybackUA)
	}
	if _, hasAuthInBody := sawPlaybackBody["Authorization"]; hasAuthInBody {
		t.Fatal("Authorization must not be placed in spapi JSON body")
	}

	_, err = LivePlaybackURL("zee5_0-9-zeetvhd")
	if !errors.Is(err, ErrSubscriptionRequired) {
		t.Fatalf("expected ErrSubscriptionRequired, got %v", err)
	}

	epgBytes, status, err := FetchChannelEPG("zee5_0-9-bigmagic", 0)
	if err != nil || status != http.StatusOK {
		t.Fatalf("FetchChannelEPG failed: status=%d err=%v", status, err)
	}
	var epgOut EPGResponse
	if err := json.Unmarshal(epgBytes, &epgOut); err != nil {
		t.Fatalf("unmarshal epg failed: %v", err)
	}
	if len(epgOut.EPG) != 1 || epgOut.EPG[0].Showname != "Morning Show" {
		t.Fatalf("unexpected EPG output: %+v", epgOut)
	}
	if !strings.HasPrefix(epgOut.EPG[0].EpisodePoster, endpoints.ImageBaseURL) {
		t.Fatalf("unexpected EPG poster URL: %q", epgOut.EPG[0].EpisodePoster)
	}
	wantStart := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC).UnixMilli()
	if epgOut.EPG[0].StartEpoch != wantStart {
		t.Fatalf("StartEpoch = %d, want %d", epgOut.EPG[0].StartEpoch, wantStart)
	}
}

func TestZee5AndroidPlayback(t *testing.T) {
	androidJWT := makeTestJWT(t, map[string]any{"platform_code": "@ndroid@pp@123", "exp": float64(time.Now().Add(6 * time.Hour).Unix())})
	userJWT := makeTestJWT(t, map[string]any{
		"exp":       float64(time.Now().Add(24 * time.Hour).Unix()),
		"user_type": "Registered",
	})

	var gotAndroidReq struct {
		platformName string
		version      string
		appVersion   string
		xAccessToken string
		authHeader   string
		userAgent    string
		originHeader string
		hasBodyAuth  bool
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/appconfig":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"platform_token": map[string]string{"token": androidJWT},
			})
		case "/singlePlayback/getDetails/secure":
			var bodyMap map[string]string
			_ = json.NewDecoder(r.Body).Decode(&bodyMap)
			q := r.URL.Query()
			gotAndroidReq.platformName = q.Get("platform_name")
			gotAndroidReq.version = q.Get("version")
			gotAndroidReq.appVersion = q.Get("app_version")
			gotAndroidReq.xAccessToken = bodyMap["x-access-token"]
			gotAndroidReq.authHeader = r.Header.Get(headers.Authorization)
			gotAndroidReq.userAgent = r.Header.Get(headers.UserAgent)
			gotAndroidReq.originHeader = r.Header.Get(headers.Origin)
			_, gotAndroidReq.hasBodyAuth = bodyMap["Authorization"]

			if q.Get("platform_name") != headers.PlatformAndroidMobile || q.Get("version") != "15" || bodyMap["x-access-token"] != androidJWT {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error_code":"3804","error_msg":"Subscription or purchase couldn't be found"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keyOsDetails": map[string]string{
					"video_token": "https://z5ak-cmaflive.zee5.com/out/master.m3u8?hdnts=ok",
				},
				"assetDetails": map[string]any{
					"is_drm": 0,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	endpoints := DefaultEndpoints()
	endpoints.LaunchAPIURL = srv.URL + "/appconfig"
	endpoints.SinglePlaybackURL = srv.URL + "/singlePlayback/getDetails/secure"
	setupTestEnv(t, endpoints)

	if err := WriteCredentials(&Credentials{AccessToken: userJWT, RefreshToken: "r1", LoginIdentifier: "919876501234"}); err != nil {
		t.Fatalf("WriteCredentials failed: %v", err)
	}

	streamURL, err := LivePlaybackURL("zee5_0-9-zeetvhd")
	if err != nil {
		t.Fatalf("LivePlaybackURL failed: %v", err)
	}
	if streamURL != "https://z5ak-cmaflive.zee5.com/out/master.m3u8?hdnts=ok" {
		t.Fatalf("unexpected stream URL: %q", streamURL)
	}
	if gotAndroidReq.platformName != headers.PlatformAndroidMobile || gotAndroidReq.version != "15" || gotAndroidReq.appVersion != "39.65.2" {
		t.Fatalf("unexpected android query params: %+v", gotAndroidReq)
	}
	if gotAndroidReq.xAccessToken != androidJWT || gotAndroidReq.authHeader != "Bearer "+userJWT || gotAndroidReq.hasBodyAuth ||
		gotAndroidReq.userAgent != headers.Zee5AndroidUserAgent || gotAndroidReq.originHeader != "" {
		t.Fatalf("unexpected android auth/headers: %+v", gotAndroidReq)
	}
}
