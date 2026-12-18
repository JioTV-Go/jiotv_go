package jiohotstar

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jiotv-go/jiotv_go/v3/internal/constants/headers"
	"github.com/jiotv-go/jiotv_go/v3/internal/constants/urls"
	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
	pkgUtils "github.com/jiotv-go/jiotv_go/v3/pkg/utils"
	"github.com/valyala/fasthttp"
	"golang.org/x/sync/singleflight"
)

const (
	// ChannelIDPrefix is prepended to raw JioHotstar content IDs in merged channel listings.
	ChannelIDPrefix = "jh_"

	storeKeyDeviceID  = "jiohotstar_deviceId"
	storeKeyUserToken = "jiohotstar_userToken"
	storeKeyPhone     = "jiohotstar_phone"
	storeKeyCookies   = "jiohotstar_cookies"

	channelsCacheTTL   = 15 * time.Minute
	cdnCookieCacheTTL  = 4 * time.Hour
	tokenRefreshWindow = 4 * time.Hour
)

var (
	// ErrNotLoggedIn indicates that no JioHotstar user credentials are stored.
	ErrNotLoggedIn = errors.New("not logged in to jiohotstar")
	// ErrInvalidPhone indicates the provided mobile number is not a valid 10-digit Indian mobile number.
	ErrInvalidPhone = errors.New("invalid mobile number: enter a 10-digit Indian mobile number")
	// ErrSubscriptionRequired indicates JioHotstar rejected playback due to missing subscription entitlement.
	ErrSubscriptionRequired = errors.New("jiohotstar subscription required")
	// ErrAuthRequired indicates JioHotstar requires sign-in to play the requested stream.
	ErrAuthRequired = errors.New("jiohotstar authentication required")
)

// APIError wraps upstream JioHotstar HTTP or API errors while allowing callers to inspect sentinel causes.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
	Err        error
}

// Error formats a concise error message describing the JioHotstar API failure.
func (e *APIError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		if e.Code != "" {
			return fmt.Sprintf("jiohotstar error (%s): %s", e.Code, e.Message)
		}
		return fmt.Sprintf("jiohotstar error: %s", e.Message)
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("jiohotstar request failed with status %d", e.StatusCode)
}

// Unwrap returns the underlying sentinel error for errors.Is matching.
func (e *APIError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Endpoints holds JioHotstar upstream web URLs so tests can redirect them at local mock servers.
type Endpoints struct {
	HomePageURL      string
	BFFBaseURL       string
	SitemapLiveTVURL string
	SitemapShowURL   string
	SitemapNewsURL   string
	SitemapSportURL  string
	ImageBaseURL     string
}

// DefaultEndpoints returns production JioHotstar web URLs.
func DefaultEndpoints() Endpoints {
	return Endpoints{
		HomePageURL:      urls.JioHotstarHomePageURL,
		BFFBaseURL:       urls.JioHotstarBFFBaseURL,
		SitemapLiveTVURL: urls.JioHotstarSitemapLiveTVURL,
		SitemapShowURL:   urls.JioHotstarSitemapShowURL,
		SitemapNewsURL:   urls.JioHotstarSitemapNewsURL,
		SitemapSportURL:  urls.JioHotstarSitemapSportURL,
		ImageBaseURL:     urls.JioHotstarImageBaseURL,
	}
}

type cdnCookieEntry struct {
	cookies   map[string]string
	updatedAt time.Time
}

// Client manages JioHotstar web BFF sessions, OTP login, channel discovery, playback resolution, and CDN cookies.
type Client struct {
	Endpoints Endpoints

	httpMu     sync.Mutex
	httpClient *fasthttp.Client

	deviceMu sync.Mutex

	sessionMu                sync.Mutex
	guestToken               string
	guestCookies             map[string]string
	pendingSendOTPURL        string
	pendingVerifyURL         string
	pendingPhone             string
	pendingRestrictedPhone   string
	pendingRestrictedToken   string
	pendingRestrictedDevices []RestrictedDevice

	refreshGroup singleflight.Group

	channelsMu        sync.Mutex
	cachedChannels    []LiveChannel
	channelsFetchedAt time.Time

	cdnCookiesMu sync.Mutex
	cdnCookies   map[string]cdnCookieEntry

	nowFunc func() time.Time
}

// NewClient constructs a JioHotstar client configured with production endpoints.
func NewClient() *Client {
	return &Client{
		Endpoints:    DefaultEndpoints(),
		guestCookies: make(map[string]string),
		cdnCookies:   make(map[string]cdnCookieEntry),
	}
}

var defaultClient = NewClient()

// Default returns the shared package-level JioHotstar client.
func Default() *Client {
	return defaultClient
}

// ResetForTesting replaces the default client's HTTP client, endpoints, and caches for offline tests.
func ResetForTesting(client *fasthttp.Client, endpoints Endpoints) {
	defaultClient.httpMu.Lock()
	defaultClient.httpClient = client
	defaultClient.httpMu.Unlock()

	defaultClient.Endpoints = endpoints
	defaultClient.nowFunc = nil
	defaultClient.InvalidateCaches()
}

func (c *Client) now() time.Time {
	if c.nowFunc != nil {
		return c.nowFunc()
	}
	return time.Now()
}

// InvalidateCaches clears cached session state, CDN cookies, and channel metadata.
func (c *Client) InvalidateCaches() {
	c.clearGuestSession()

	c.channelsMu.Lock()
	c.cachedChannels = nil
	c.channelsFetchedAt = time.Time{}
	c.channelsMu.Unlock()

	c.cdnCookiesMu.Lock()
	c.cdnCookies = make(map[string]cdnCookieEntry)
	c.cdnCookiesMu.Unlock()
}

func (c *Client) clearGuestSession() {
	c.sessionMu.Lock()
	c.guestToken = ""
	c.guestCookies = make(map[string]string)
	c.pendingSendOTPURL = ""
	c.pendingVerifyURL = ""
	c.pendingPhone = ""
	c.pendingRestrictedPhone = ""
	c.pendingRestrictedToken = ""
	c.pendingRestrictedDevices = nil
	c.sessionMu.Unlock()
}

func (c *Client) getHTTPClient() *fasthttp.Client {
	c.httpMu.Lock()
	defer c.httpMu.Unlock()
	if c.httpClient == nil {
		base := pkgUtils.GetRequestClient()
		// Hotstar BFF responses carry large JWT/cookie headers that exceed fasthttp's 4KB default.
		base.ReadBufferSize = 32768
		base.WriteBufferSize = 16384
		c.httpClient = base
	}
	return c.httpClient
}

func generateUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("failed to generate UUID bytes: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// GetDeviceID returns the persisted JioHotstar web device UUID or generates one on first use.
func (c *Client) GetDeviceID() string {
	c.deviceMu.Lock()
	defer c.deviceMu.Unlock()

	if store.KVS != nil {
		if id, err := store.Get(storeKeyDeviceID); err == nil && strings.TrimSpace(id) != "" {
			return strings.TrimSpace(id)
		}
	}

	id, err := generateUUIDv4()
	if err != nil {
		pkgUtils.SafeLogf("jiohotstar device ID generation failed: %v", err)
		return ""
	}
	if store.KVS != nil {
		if setErr := store.Set(storeKeyDeviceID, id); setErr != nil {
			pkgUtils.SafeLogf("failed to persist jiohotstar device ID: %v", setErr)
		}
	}
	return id
}

func (c *Client) bffURL(path string) string {
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	base := strings.TrimRight(c.Endpoints.BFFBaseURL, "/")
	if base == "" {
		base = urls.JioHotstarBFFBaseURL
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return base + path
}

func formatCookieHeader(cookies map[string]string) string {
	if len(cookies) == 0 {
		return ""
	}
	parts := make([]string, 0, len(cookies))
	for k, v := range cookies {
		if k != "" && v != "" {
			parts = append(parts, k+"="+v)
		}
	}
	return strings.Join(parts, "; ")
}

func mergeCookies(dst, src map[string]string) {
	for k, v := range src {
		if k != "" && v != "" {
			dst[k] = v
		}
	}
}

func decodeMaybeGzip(resp *fasthttp.Response) []byte {
	body := resp.Body()
	if strings.EqualFold(strings.TrimSpace(string(resp.Header.Peek(fasthttp.HeaderContentEncoding))), "gzip") {
		if unzipped, err := resp.BodyUncompressed(); err == nil {
			copied := make([]byte, len(unzipped))
			copy(copied, unzipped)
			return copied
		}
	}
	if len(body) >= 2 && body[0] == 0x1f && body[1] == 0x8b {
		if zr, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
			defer zr.Close()
			if unzipped, readErr := io.ReadAll(zr); readErr == nil {
				return unzipped
			}
		}
	}
	copied := make([]byte, len(body))
	copy(copied, body)
	return copied
}

func (c *Client) doHTTP(method, targetURL string, body []byte, reqHeaders map[string]string, cookies map[string]string) (int, map[string]string, map[string]string, []byte, error) {
	client := c.getHTTPClient()

	executeOnce := func() (int, map[string]string, map[string]string, []byte, error) {
		req := fasthttp.AcquireRequest()
		defer fasthttp.ReleaseRequest(req)
		resp := fasthttp.AcquireResponse()
		defer fasthttp.ReleaseResponse(resp)

		req.SetRequestURI(targetURL)
		req.Header.SetMethod(method)
		req.Header.SetUserAgent(headers.JioHotstarUserAgent)
		for k, v := range reqHeaders {
			if strings.EqualFold(k, headers.UserAgent) {
				req.Header.SetUserAgent(v)
				continue
			}
			req.Header.Set(k, v)
		}
		if cookieStr := formatCookieHeader(cookies); cookieStr != "" {
			req.Header.Set(fasthttp.HeaderCookie, cookieStr)
		}
		if len(body) > 0 {
			req.SetBody(body)
		}

		if err := client.DoRedirects(req, resp, 5); err != nil {
			return 0, nil, nil, nil, err
		}

		respHeaders := map[string]string{
			headers.JioHotstarUpdatedToken: strings.TrimSpace(string(resp.Header.Peek(headers.JioHotstarUpdatedToken))),
			headers.JioHotstarUserToken:    strings.TrimSpace(string(resp.Header.Peek(headers.JioHotstarUserToken))),
			"x-hs-user-login-state":        strings.TrimSpace(string(resp.Header.Peek("x-hs-user-login-state"))),
			fasthttp.HeaderContentType:     strings.TrimSpace(string(resp.Header.ContentType())),
		}

		respCookies := make(map[string]string)
		resp.Header.VisitAllCookie(func(key, value []byte) {
			var parsed fasthttp.Cookie
			if err := parsed.ParseBytes(value); err == nil {
				name := strings.TrimSpace(string(parsed.Key()))
				val := string(parsed.Value())
				if name != "" {
					respCookies[name] = val
				}
			}
		})

		return resp.StatusCode(), respHeaders, respCookies, decodeMaybeGzip(resp), nil
	}

	status, respHeaders, respCookies, respBody, err := executeOnce()
	if err != nil && method == fasthttp.MethodGet &&
		strings.Contains(err.Error(), "server closed connection before returning the first response byte") {
		status, respHeaders, respCookies, respBody, err = executeOnce()
	}
	return status, respHeaders, respCookies, respBody, err
}

func (c *Client) buildBFFHeaders(deviceID, userToken string) map[string]string {
	reqID, err := generateUUIDv4()
	if err != nil || reqID == "" {
		reqID = strconv.FormatInt(c.now().UnixNano(), 10)
	}
	out := map[string]string{
		headers.UserAgent:                 headers.JioHotstarUserAgent,
		headers.Accept:                    "*/*",
		headers.AcceptEncoding:            headers.AcceptEncodingGzip,
		headers.ContentType:               headers.ContentTypeJSON,
		headers.Origin:                    headers.JioHotstarOrigin,
		headers.Referer:                   headers.JioHotstarReferer,
		headers.JioHotstarPlatform:        "web",
		headers.JioHotstarCountryCode:     "in",
		headers.JioHotstarAcceptLangLower: "eng",
		headers.JioHotstarAcceptLanguage:  "eng",
		headers.JioHotstarRequestID:       reqID,
		headers.JioHotstarHSRequestID:     reqID,
		headers.JioHotstarDeviceID:        deviceID,
		headers.JioHotstarClientTargeting: fmt.Sprintf("ad_id:%s;user_lat:false;", deviceID),
		headers.JioHotstarIsRetry:         "false",
		headers.JioHotstarApp:             headers.JioHotstarAppVersionCode,
		headers.JioHotstarClient:          headers.JioHotstarClientHeaderValue,
	}
	if userToken != "" {
		out[headers.JioHotstarUserToken] = userToken
	}
	return out
}

func (c *Client) freshstartPayload(deviceID string, launchCount int) ([]byte, error) {
	body := map[string]any{
		"deeplink_url":     "",
		"mode":             0,
		"is_upgrade_shown": false,
		"app_launch_count": launchCount,
		"device_info": map[string]any{
			"device_ids": []map[string]any{
				{"id": deviceID, "type": 3},
			},
			"device_meta": map[string]string{
				"network_operator": "",
				"os_name":          "Windows",
				"os_version":       "134.0.0.0",
			},
		},
	}
	return json.Marshal(body)
}

// initGuestSession seeds Akamai web cookies from the home page and acquires a guest user token via /v2/freshstart.
func (c *Client) initGuestSession() error {
	deviceID := c.GetDeviceID()
	cookies := make(map[string]string)

	homeURL := strings.TrimSpace(c.Endpoints.HomePageURL)
	if homeURL != "" {
		homeHeaders := map[string]string{
			headers.UserAgent:      headers.JioHotstarUserAgent,
			headers.Accept:         "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
			headers.AcceptEncoding: headers.AcceptEncodingGzip,
		}
		_, _, homeCookies, _, err := c.doHTTP(fasthttp.MethodGet, homeURL, nil, homeHeaders, nil)
		if err != nil {
			return fmt.Errorf("failed to initialize jiohotstar home cookies: %w", err)
		}
		mergeCookies(cookies, homeCookies)
	}

	payload, err := c.freshstartPayload(deviceID, 1)
	if err != nil {
		return err
	}

	status, respHeaders, respCookies, body, err := c.doHTTP(
		fasthttp.MethodPost,
		c.bffURL("/v2/freshstart"),
		payload,
		c.buildBFFHeaders(deviceID, ""),
		cookies,
	)
	if err != nil {
		return fmt.Errorf("failed to initialize jiohotstar guest session: %w", err)
	}
	mergeCookies(cookies, respCookies)
	if status != fasthttp.StatusOK {
		return &APIError{
			StatusCode: status,
			Message:    fmt.Sprintf("freshstart failed with status %d: %s", status, strings.TrimSpace(string(body))),
		}
	}

	token := respHeaders[headers.JioHotstarUpdatedToken]
	if token == "" {
		token = respHeaders[headers.JioHotstarUserToken]
	}
	if token == "" {
		return errors.New("jiohotstar freshstart response missing user token header")
	}

	c.sessionMu.Lock()
	c.guestToken = token
	c.guestCookies = cookies
	c.sessionMu.Unlock()
	return nil
}

func (c *Client) ensureGuestSession() (string, map[string]string, error) {
	c.sessionMu.Lock()
	tok := c.guestToken
	cookiesCopy := make(map[string]string, len(c.guestCookies))
	mergeCookies(cookiesCopy, c.guestCookies)
	c.sessionMu.Unlock()

	if tok != "" {
		return tok, cookiesCopy, nil
	}
	if err := c.initGuestSession(); err != nil {
		return "", nil, err
	}

	c.sessionMu.Lock()
	tok = c.guestToken
	cookiesCopy = make(map[string]string, len(c.guestCookies))
	mergeCookies(cookiesCopy, c.guestCookies)
	c.sessionMu.Unlock()
	return tok, cookiesCopy, nil
}

// doBFFRequest performs a JioHotstar web BFF API request using either the stored logged-in session or a guest session.
func (c *Client) doBFFRequest(method, path string, payload []byte, useUserToken bool) (int, []byte, string, error) {
	deviceID := c.GetDeviceID()
	var token string
	cookies := make(map[string]string)

	if useUserToken {
		creds, err := c.ReadCredentials()
		if err != nil {
			return 0, nil, "", err
		}
		token = creds.UserToken
		mergeCookies(cookies, creds.Cookies)
	} else {
		var err error
		token, cookies, err = c.ensureGuestSession()
		if err != nil {
			return 0, nil, "", err
		}
	}

	status, respHeaders, respCookies, body, err := c.doHTTP(
		method,
		c.bffURL(path),
		payload,
		c.buildBFFHeaders(deviceID, token),
		cookies,
	)
	if err != nil {
		return 0, nil, "", err
	}

	updatedToken := respHeaders[headers.JioHotstarUpdatedToken]
	if updatedToken == "" {
		updatedToken = respHeaders[headers.JioHotstarUserToken]
	}

	if useUserToken {
		changed := len(respCookies) > 0
		if changed {
			mergeCookies(cookies, respCookies)
		}
		creds, _ := c.ReadCredentials()
		if creds != nil {
			shouldSave := changed
			if updatedToken != "" && updatedToken != creds.UserToken && !isGuestToken(updatedToken) {
				creds.UserToken = updatedToken
				shouldSave = true
			}
			if len(cookies) > 0 {
				creds.Cookies = cookies
			}
			if shouldSave {
				_ = c.WriteCredentials(creds)
			}
		}
	} else {
		c.sessionMu.Lock()
		if c.guestCookies == nil {
			c.guestCookies = make(map[string]string)
		}
		mergeCookies(c.guestCookies, respCookies)
		if updatedToken != "" {
			c.guestToken = updatedToken
		}
		c.sessionMu.Unlock()
	}

	return status, body, updatedToken, nil
}

func cdnCookieCacheKey(channelID, targetURL string) string {
	host := ""
	if parsed, err := url.Parse(targetURL); err == nil {
		host = strings.ToLower(parsed.Host)
	}
	return strings.TrimSpace(channelID) + "|" + host
}

// RecordCDNCookies caches CDN session cookies (such as hdntl) returned with a playlist response.
func (c *Client) RecordCDNCookies(channelID, targetURL string, cookies map[string]string) {
	if len(cookies) == 0 {
		return
	}
	key := cdnCookieCacheKey(channelID, targetURL)
	c.cdnCookiesMu.Lock()
	defer c.cdnCookiesMu.Unlock()

	merged := make(map[string]string, len(cookies))
	if existing, ok := c.cdnCookies[key]; ok {
		mergeCookies(merged, existing.cookies)
	}
	mergeCookies(merged, cookies)
	c.cdnCookies[key] = cdnCookieEntry{
		cookies:   merged,
		updatedAt: c.now(),
	}
}

// RecordCDNCookies caches CDN session cookies on the shared default client.
func RecordCDNCookies(channelID, targetURL string, cookies map[string]string) {
	defaultClient.RecordCDNCookies(channelID, targetURL, cookies)
}

// GetCDNCookieHeader returns the formatted Cookie header for cached JioHotstar CDN playback cookies.
func (c *Client) GetCDNCookieHeader(channelID, targetURL string) string {
	key := cdnCookieCacheKey(channelID, targetURL)
	c.cdnCookiesMu.Lock()
	defer c.cdnCookiesMu.Unlock()

	if entry, ok := c.cdnCookies[key]; ok && c.now().Sub(entry.updatedAt) <= cdnCookieCacheTTL {
		if headerVal := formatCookieHeader(entry.cookies); headerVal != "" {
			return headerVal
		}
	}

	prefix := strings.TrimSpace(channelID) + "|"
	for k, entry := range c.cdnCookies {
		if strings.HasPrefix(k, prefix) && c.now().Sub(entry.updatedAt) <= cdnCookieCacheTTL {
			if headerVal := formatCookieHeader(entry.cookies); headerVal != "" {
				return headerVal
			}
		}
	}
	return ""
}

// GetCDNCookieHeader returns the formatted CDN Cookie header from the shared default client.
func GetCDNCookieHeader(channelID, targetURL string) string {
	return defaultClient.GetCDNCookieHeader(channelID, targetURL)
}

func parseJWTClaims(token string) (map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return nil, errors.New("invalid JWT format")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("failed to decode JWT payload: %w", err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return nil, fmt.Errorf("failed to unmarshal JWT claims: %w", err)
	}
	return claims, nil
}

func parseJWTExpiry(token string) (time.Time, bool) {
	claims, err := parseJWTClaims(token)
	if err != nil {
		return time.Time{}, false
	}
	rawExp, ok := claims["exp"]
	if !ok {
		return time.Time{}, false
	}
	switch v := rawExp.(type) {
	case float64:
		return time.Unix(int64(v), 0), true
	case int64:
		return time.Unix(v, 0), true
	case string:
		parsed, parseErr := strconv.ParseInt(v, 10, 64)
		if parseErr != nil {
			return time.Time{}, false
		}
		return time.Unix(parsed, 0), true
	default:
		return time.Time{}, false
	}
}

// IsJioHotstarChannelID reports whether channelID identifies a JioHotstar channel.
func IsJioHotstarChannelID(channelID string) bool {
	return strings.HasPrefix(channelID, ChannelIDPrefix)
}

// RawChannelID strips the JioHotstar ID prefix when present.
func RawChannelID(channelID string) string {
	return strings.TrimPrefix(channelID, ChannelIDPrefix)
}

// ChannelID returns the prefixed JioHotstar channel ID used across JioTV Go.
func ChannelID(rawID string) string {
	if IsJioHotstarChannelID(rawID) {
		return rawID
	}
	return ChannelIDPrefix + rawID
}
