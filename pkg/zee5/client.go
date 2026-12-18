package zee5

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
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
	// ChannelIDPrefix is prepended to raw Zee5 channel IDs in merged channel listings.
	ChannelIDPrefix = "zee5_"

	eskSecret               = "__gBQaZLiNdGN9UsCKZaloghz9t9StWLSD__"
	storeKeyDeviceID        = "zee5_deviceId"
	storeKeyAccessToken     = "zee5_accessToken"
	storeKeyRefreshToken    = "zee5_refreshToken"
	storeKeyLastRefreshTime = "zee5_lastTokenRefreshTime"
	storeKeyLoginIdentifier = "zee5_loginIdentifier"

	platformTokenRefreshWindow = 5 * time.Minute
	accessTokenRefreshWindow   = 30 * time.Minute
	channelsCacheTTL           = 15 * time.Minute
	subscriptionCacheTTL       = 10 * time.Minute
)

var (
	// ErrNotLoggedIn indicates that no Zee5 user credentials are stored.
	ErrNotLoggedIn = errors.New("not logged in to zee5")
	// ErrInvalidIdentifier indicates the login phone number or email failed validation.
	ErrInvalidIdentifier = errors.New("invalid mobile number or email")
	// ErrSubscriptionRequired indicates Zee5 rejected playback due to missing subscription entitlement.
	ErrSubscriptionRequired = errors.New("zee5 subscription required")
	// ErrAuthRequired indicates Zee5 requires sign-in to play the requested stream.
	ErrAuthRequired = errors.New("zee5 authentication required")
)

// APIError wraps upstream Zee5 HTTP or API errors while allowing callers to inspect sentinel causes.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
	Err        error
}

// Error formats a concise error message describing the Zee5 API failure.
func (e *APIError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		if e.Code != "" {
			return fmt.Sprintf("zee5 error (%s): %s", e.Code, e.Message)
		}
		return fmt.Sprintf("zee5 error: %s", e.Message)
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("zee5 request failed with status %d", e.StatusCode)
}

// Unwrap returns the underlying sentinel error for errors.Is matching.
func (e *APIError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Endpoints holds Zee5 upstream API URLs so tests can point them at local mock servers.
type Endpoints struct {
	LaunchAPIURL      string
	ChannelsAPIURL    string
	SinglePlaybackURL string
	EPGURL            string
	SendOTPURL        string
	VerifyOTPURL      string
	RenewTokenURL     string
	SubscriptionURL   string
	ImageBaseURL      string
}

// DefaultEndpoints returns the production Zee5 API endpoint URLs.
func DefaultEndpoints() Endpoints {
	return Endpoints{
		LaunchAPIURL:      urls.Zee5LaunchAPIURL,
		ChannelsAPIURL:    urls.Zee5ChannelsAPIURL,
		SinglePlaybackURL: urls.Zee5SinglePlaybackURL,
		EPGURL:            urls.Zee5EPGURL,
		SendOTPURL:        urls.Zee5SendOTPURL,
		VerifyOTPURL:      urls.Zee5VerifyOTPURL,
		RenewTokenURL:     urls.Zee5RenewTokenURL,
		SubscriptionURL:   urls.Zee5SubscriptionURL,
		ImageBaseURL:      urls.Zee5ImageBaseURL,
	}
}

type platformTokenSlot struct {
	mu    sync.Mutex
	token string
	exp   time.Time
}

// Client manages Zee5 API authentication, caching, channel listing, playback resolution, and EPG queries.
type Client struct {
	Endpoints Endpoints

	httpMu     sync.Mutex
	httpClient *fasthttp.Client

	deviceMu sync.Mutex

	platform platformTokenSlot

	tokenMu      sync.Mutex
	refreshGroup singleflight.Group

	subMu        sync.Mutex
	hasActiveSub bool
	subCheckedAt time.Time
	subIdentity  string

	channelsMu        sync.Mutex
	cachedChannels    []LiveChannel
	channelsFetchedAt time.Time

	nowFunc func() time.Time
}

// NewClient constructs a Zee5 client initialized with production endpoints.
func NewClient() *Client {
	return &Client{
		Endpoints: DefaultEndpoints(),
	}
}

var defaultClient = NewClient()

// Default returns the shared package-level Zee5 client.
func Default() *Client {
	return defaultClient
}

// ResetForTesting restores the default client endpoints, HTTP client, and caches for offline tests.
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

// InvalidateCaches clears cached platform tokens, subscription status, and channel metadata.
func (c *Client) InvalidateCaches() {
	c.platform.clear()

	c.invalidateSubscriptionCache()

	c.channelsMu.Lock()
	c.cachedChannels = nil
	c.channelsFetchedAt = time.Time{}
	c.channelsMu.Unlock()
}

func (s *platformTokenSlot) clear() {
	s.mu.Lock()
	s.token = ""
	s.exp = time.Time{}
	s.mu.Unlock()
}

func (c *Client) invalidateSubscriptionCache() {
	c.subMu.Lock()
	c.hasActiveSub = false
	c.subCheckedAt = time.Time{}
	c.subIdentity = ""
	c.subMu.Unlock()
}

func (c *Client) getHTTPClient() *fasthttp.Client {
	c.httpMu.Lock()
	defer c.httpMu.Unlock()
	if c.httpClient == nil {
		c.httpClient = pkgUtils.GetRequestClient()
	}
	return c.httpClient
}

// GenerateUUIDv4 creates a random RFC 4122 version 4 UUID string.
func GenerateUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("failed to generate random bytes for UUID: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// GetDeviceID returns the persisted Zee5 device UUID or generates and stores one on first use.
func (c *Client) GetDeviceID() string {
	c.deviceMu.Lock()
	defer c.deviceMu.Unlock()

	if id, err := store.Get(storeKeyDeviceID); err == nil && strings.TrimSpace(id) != "" {
		return strings.TrimSpace(id)
	}

	id, err := GenerateUUIDv4()
	if err != nil {
		pkgUtils.SafeLogf("zee5 device ID generation failed: %v", err)
		return ""
	}
	if setErr := store.Set(storeKeyDeviceID, id); setErr != nil {
		pkgUtils.SafeLogf("failed to persist zee5 device ID: %v", setErr)
	}
	return id
}

// ComputeEsk computes the base64 Esk request signature required by Zee5 auth and user APIs.
func ComputeEsk(deviceID string, now time.Time) string {
	raw := deviceID + eskSecret + strconv.FormatInt(now.UnixMilli(), 10)
	return base64.StdEncoding.EncodeToString([]byte(raw))
}

func (c *Client) authHeaders(deviceID string, includeEsk bool, accessToken string) map[string]string {
	reqHeaders := map[string]string{
		headers.Accept:         headers.AcceptJSON,
		headers.Origin:         headers.Zee5Origin,
		headers.Referer:        headers.Zee5Referer,
		headers.Zee5DeviceID:   deviceID,
		headers.Zee5GuestToken: deviceID,
	}
	if includeEsk {
		reqHeaders[headers.Zee5Esk] = ComputeEsk(deviceID, time.Now())
	}
	if accessToken != "" {
		reqHeaders[headers.Authorization] = "Bearer " + accessToken
	}
	return reqHeaders
}

// doAuthRequest executes Zee5 auth/OTP requests that still require web Origin/Referer headers.
func (c *Client) doAuthRequest(method, targetURL string, body []byte, customHeaders map[string]string, contentType string) (int, []byte, error) {
	baseHeaders := map[string]string{
		headers.Accept:  headers.AcceptJSON,
		headers.Origin:  headers.Zee5Origin,
		headers.Referer: headers.Zee5Referer,
	}
	return c.doRequestWithOptions(method, targetURL, body, baseHeaders, customHeaders, contentType, headers.Zee5UserAgent)
}

func (c *Client) doRequest(method, targetURL string, body []byte, customHeaders map[string]string, contentType string) (int, []byte, error) {
	baseHeaders := map[string]string{
		headers.Accept: headers.AcceptJSON,
	}
	return c.doRequestWithOptions(method, targetURL, body, baseHeaders, customHeaders, contentType, headers.Zee5AndroidUserAgent)
}

func (c *Client) doRequestWithOptions(method, targetURL string, body []byte, baseHeaders, customHeaders map[string]string, contentType, userAgent string) (int, []byte, error) {
	reqHeaders := make(map[string]string, len(baseHeaders)+len(customHeaders))
	for k, v := range baseHeaders {
		reqHeaders[k] = v
	}
	for k, v := range customHeaders {
		reqHeaders[k] = v
	}

	resp, err := pkgUtils.MakeHTTPRequest(pkgUtils.HTTPRequestConfig{
		URL:         targetURL,
		Method:      method,
		Body:        body,
		Headers:     reqHeaders,
		UserAgent:   userAgent,
		ContentType: contentType,
	}, c.getHTTPClient())
	if err != nil {
		return 0, nil, err
	}
	defer fasthttp.ReleaseResponse(resp)

	bodyCopy := make([]byte, len(resp.Body()))
	copy(bodyCopy, resp.Body())
	return resp.StatusCode(), bodyCopy, nil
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

type launchResponse struct {
	PlatformToken struct {
		Token string `json:"token"`
	} `json:"platform_token"`
}

// GetPlatformToken fetches and caches the Zee5 Android app platform JWT used across channel, EPG, and playback requests.
func (c *Client) GetPlatformToken() (string, error) {
	c.platform.mu.Lock()
	defer c.platform.mu.Unlock()

	now := c.now()
	if c.platform.token != "" && c.platform.exp.Sub(now) > platformTokenRefreshWindow {
		return c.platform.token, nil
	}
	if strings.TrimSpace(c.Endpoints.LaunchAPIURL) == "" {
		return "", errors.New("zee5 launch API URL is empty")
	}

	status, body, err := c.doRequest(fasthttp.MethodGet, c.Endpoints.LaunchAPIURL, nil, nil, "")
	if err != nil {
		return "", fmt.Errorf("failed to fetch zee5 launch token: %w", err)
	}
	if status != fasthttp.StatusOK {
		return "", fmt.Errorf("zee5 launch API returned status %d: %s", status, string(body))
	}

	var parsed launchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("failed to decode zee5 launch response: %w", err)
	}
	if parsed.PlatformToken.Token == "" {
		return "", errors.New("zee5 launch response missing platform_token.token")
	}

	exp, ok := parseJWTExpiry(parsed.PlatformToken.Token)
	if !ok {
		exp = now.Add(12 * time.Hour)
	}
	c.platform.token = parsed.PlatformToken.Token
	c.platform.exp = exp
	return c.platform.token, nil
}

func (c *Client) invalidatePlatformToken() {
	c.platform.clear()
}

// IsZee5ChannelID reports whether channelID identifies a Zee5 channel.
func IsZee5ChannelID(channelID string) bool {
	return strings.HasPrefix(channelID, ChannelIDPrefix)
}

// RawChannelID strips the Zee5 ID prefix when present.
func RawChannelID(channelID string) string {
	return strings.TrimPrefix(channelID, ChannelIDPrefix)
}

// ChannelID returns the prefixed channel identifier used across JioTV Go.
func ChannelID(rawID string) string {
	if IsZee5ChannelID(rawID) {
		return rawID
	}
	return ChannelIDPrefix + rawID
}
