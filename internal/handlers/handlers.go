package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jiotv-go/jiotv_go/v3/internal/config"
	"github.com/jiotv-go/jiotv_go/v3/internal/constants/headers"
	"github.com/jiotv-go/jiotv_go/v3/internal/constants/urls"
	internalUtils "github.com/jiotv-go/jiotv_go/v3/internal/utils"
	"github.com/jiotv-go/jiotv_go/v3/pkg/jiohotstar"
	"github.com/jiotv-go/jiotv_go/v3/pkg/secureurl"
	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
	"github.com/jiotv-go/jiotv_go/v3/pkg/television"
	"github.com/jiotv-go/jiotv_go/v3/pkg/utils"
	"github.com/jiotv-go/jiotv_go/v3/pkg/zee5"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/proxy"
	"golang.org/x/sync/singleflight"
)

var (
	TV                *television.Television
	DisableTSHandler  bool
	isLogoutDisabled  bool
	Title             string
	EnableDRM         bool
	renderHDNEACache  sync.Map
	tokenRefreshGroup singleflight.Group
	// renderChannelDeadCache marks a channel that just exhausted every quality
	// candidate and still got a 404 - i.e. its manifest path genuinely doesn't
	// exist right now, not a transient auth hiccup. A live player keeps
	// polling /render.m3u8 every few seconds regardless, and without this each
	// poll would independently re-run the full recovery dance (fetch a fresh
	// live URL, retry, try every quality candidate), hammering Jio's live-URL
	// API for a channel that isn't coming back within the cooldown window.
	renderChannelDeadCache sync.Map
)

const (
	REFRESH_TOKEN_URL     = urls.RefreshTokenURL
	REFRESH_SSO_TOKEN_URL = urls.RefreshSSOTokenURL
	PLAYER_USER_AGENT     = headers.UserAgentPlayTV
	REQUEST_USER_AGENT    = headers.UserAgentOkHttp
	hdneaCacheTTL         = 60 * time.Second // Aggressive TTL: 60 seconds (tokens expire ~90-120s, keep cache short)
	hdneaRefreshLeadTime  = 20 * time.Second
	// renderChannelDeadCacheTTL mirrors the JioTV Android app's own default
	// cooldown for a channel that failed to come up (BroadcastUnicastModel's
	// BTUS_RETRY_TIMER default, 60s) before it tries bootstrapping again.
	renderChannelDeadCacheTTL = 60 * time.Second
)

type hdneaCacheEntry struct {
	Token     string
	UpdatedAt time.Time
}

func isChannelRecentlyDead(channelID string) bool {
	if channelID == "" {
		return false
	}
	fetchedAtRaw, ok := renderChannelDeadCache.Load(channelID)
	if !ok {
		return false
	}
	fetchedAt, ok := fetchedAtRaw.(time.Time)
	if !ok || time.Since(fetchedAt) > renderChannelDeadCacheTTL {
		renderChannelDeadCache.Delete(channelID)
		return false
	}
	return true
}

func markChannelDead(channelID string) {
	if channelID == "" {
		return
	}
	renderChannelDeadCache.Store(channelID, time.Now())
}

func clearChannelDead(channelID string) {
	if channelID == "" {
		return
	}
	renderChannelDeadCache.Delete(channelID)
}

// truncateToken returns first 10 and last 10 chars of token for logging
func truncateToken(token string) string {
	if len(token) == 0 {
		return "(empty)"
	}
	if len(token) <= 20 {
		return token
	}
	return token[:10] + "..." + token[len(token)-10:]
}

// Init initializes the necessary operations required for the handlers to work.
func Init() {
	if config.Cfg.Title != "" {
		Title = config.Cfg.Title
	} else {
		Title = "JioTV Go"
	}
	DisableTSHandler = config.Cfg.DisableTSHandler
	isLogoutDisabled = config.Cfg.DisableLogout
	EnableDRM = config.Cfg.DRM // DRM is enabled by default in the config, only channels that support DRM will use it
	if DisableTSHandler {
		utils.Log.Println("TS Handler disabled!. All TS video requests will be served directly from JioTV servers.")
	}
	if !EnableDRM {
		utils.Log.Println("If you're not using IPTV Client. We strongly recommend enabling DRM for accessing channels without any issues! Either enable by setting environment variable JIOTV_DRM=true or by setting DRM: true in config. For more info Read https://telegram.me/jiotv_go/128")
	} else {
		utils.Log.Printf("Successfully loaded %d DRM channels", len(drmList))
	}
	// Generate a new device ID if not present
	utils.GetDeviceID()
	// Get credentials from file
	credentials, err := utils.GetJIOTVCredentials()
	// Initialize TV object with nil credentials initially
	TV = television.New(nil)
	if err != nil {
		utils.Log.Println("Login error!", err)
	} else {
		// If AccessToken is present, validate on first use
		if credentials.AccessToken != "" && credentials.RefreshToken == "" {
			utils.Log.Println("Warning: AccessToken present but RefreshToken is missing. Token refresh may fail.")
		}
		// If SsoToken is present, validate on first use
		if credentials.SSOToken != "" && credentials.UniqueID == "" {
			utils.Log.Println("Warning: SSOToken present but UniqueID is missing. Token refresh may fail.")
		}
		// Initialize TV object with credentials
		TV = television.New(credentials)
	}

	// Initialize custom channels at startup if configured
	television.InitCustomChannels()
}

// ErrorMessageHandler handles error messages
// Responds with 500 status code and error message
func ErrorMessageHandler(c *fiber.Ctx, err error) error {
	if err != nil {
		return internalUtils.InternalServerError(c, err.Error())
	}
	return nil
}

// isCustomChannel checks if a given channel ID is a custom channel
func isCustomChannel(channelID string) bool {
	if config.Cfg.CustomChannelsFile == "" {
		return false
	}

	// Check direct lookup with the provided ID
	if _, exists := television.GetCustomChannelByID(channelID); exists {
		return true
	}

	return false
}

// IndexHandler handles the index page for `/` route
func IndexHandler(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	// Get all channels
	channels, err := television.Channels()
	if err != nil {
		return ErrorMessageHandler(c, err)
	}

	premiumProviders, premiumErr := television.PremiumProviders()
	if premiumErr != nil {
		utils.SafeLogf("Unable to fetch premium providers: %v", premiumErr)
	}

	// Get language and category from query params
	language := c.Query("language")
	category := c.Query("category")

	// Process logo URLs for all channels
	hostURL := c.Protocol() + "://" + c.Hostname()
	for i, channel := range channels.Result {
		if strings.HasPrefix(channel.LogoURL, "http://") || strings.HasPrefix(channel.LogoURL, "https://") {
			// Custom channel with full URL, use as-is
			channels.Result[i].LogoURL = channel.LogoURL
		} else {
			// Regular channel with relative path, add proxy prefix
			channels.Result[i].LogoURL = hostURL + "/jtvimage/" + channel.LogoURL
		}
	}

	jioLoggedIn := store.KVS != nil && utils.CheckLoggedIn()
	zee5LoggedIn := store.KVS != nil && zee5.IsLoggedIn()
	jioHotstarLoggedIn := store.KVS != nil && jiohotstar.IsLoggedIn()

	// Context data for index page
	indexContext := fiber.Map{
		"Title":                    Title,
		"Channels":                 nil,
		"PremiumProviders":         premiumProviders,
		"IsNotLoggedIn":            !jioLoggedIn && !zee5LoggedIn && !jioHotstarLoggedIn,
		"IsJioLoggedIn":            jioLoggedIn,
		"JioTVUserIdentifier":      utils.GetJioTVUserIdentifier(),
		"IsZee5LoggedIn":           zee5LoggedIn,
		"Zee5UserIdentifier":       zee5.GetUserIdentifier(),
		"IsJioHotstarLoggedIn":     jioHotstarLoggedIn,
		"JioHotstarUserIdentifier": jiohotstar.GetUserIdentifier(),
		"Categories":               television.CategoryMap,
		"Languages":                television.LanguageMap,
		"Qualities": map[string]string{
			"auto":   "Quality (Auto)",
			"high":   "High",
			"medium": "Medium",
			"low":    "Low",
		},
	}

	// Filter channels by query params if provided
	if language != "" || category != "" {
		var categories []int
		if category != "" {
			for _, catStr := range strings.Split(category, ",") {
				catVal, err := strconv.Atoi(strings.TrimSpace(catStr))
				if err == nil {
					categories = append(categories, catVal)
				}
			}
		}
		var languages []int
		if language != "" {
			for _, langStr := range strings.Split(language, ",") {
				langVal, err := strconv.Atoi(strings.TrimSpace(langStr))
				if err == nil {
					languages = append(languages, langVal)
				}
			}
		}
		channels_list := television.FilterChannelsByDefaults(channels.Result, categories, languages)
		indexContext["Channels"] = channels_list
		return c.Render("views/index", indexContext)
	}

	// If no query parameters are provided, use default config filtering
	if len(config.Cfg.DefaultCategories) > 0 || len(config.Cfg.DefaultLanguages) > 0 {
		channels_list := television.FilterChannelsByDefaults(channels.Result, config.Cfg.DefaultCategories, config.Cfg.DefaultLanguages)
		indexContext["Channels"] = channels_list
		return c.Render("views/index", indexContext)
	}

	// If no query params and no default config, return all channels
	indexContext["Channels"] = channels.Result
	return c.Render("views/index", indexContext)
}

// checkFieldExist checks if the field is provided in the request.
// If not, send a bad request response
func checkFieldExist(field string, check bool, c *fiber.Ctx) error {
	return internalUtils.CheckFieldExist(c, field, check)
}

func isLikelyHLSURL(streamURL string) bool {
	if streamURL == "" {
		return false
	}
	urlLower := strings.ToLower(streamURL)
	return strings.Contains(urlLower, ".m3u8")
}

func isAbsoluteHTTPURL(streamURL string) bool {
	if streamURL == "" {
		return false
	}
	urlLower := strings.ToLower(streamURL)
	if !(strings.HasPrefix(urlLower, "http://") || strings.HasPrefix(urlLower, "https://")) {
		return false
	}
	parsed, err := url.Parse(streamURL)
	return err == nil && parsed.Scheme != "" && parsed.Host != ""
}

func absoluteBaseFromLiveResult(liveResult *television.LiveURLOutput) string {
	if liveResult == nil {
		return ""
	}

	candidates := []string{
		liveResult.Bitrates.Auto,
		liveResult.Bitrates.High,
		liveResult.Bitrates.Medium,
		liveResult.Bitrates.Low,
		liveResult.Result,
		liveResult.Mpd.Result,
		liveResult.Mpd.Bitrates.Auto,
		liveResult.Mpd.Bitrates.High,
		liveResult.Mpd.Bitrates.Medium,
		liveResult.Mpd.Bitrates.Low,
	}

	for _, candidate := range candidates {
		if !isAbsoluteHTTPURL(candidate) {
			continue
		}
		parsed, err := url.Parse(candidate)
		if err == nil && parsed.Scheme != "" && parsed.Host != "" {
			return parsed.Scheme + "://" + parsed.Host
		}
	}

	return ""
}

func toAbsoluteStreamURL(streamURL string, liveResult *television.LiveURLOutput) string {
	if streamURL == "" {
		return ""
	}
	if isAbsoluteHTTPURL(streamURL) {
		return streamURL
	}
	if strings.HasPrefix(streamURL, "//") {
		return "https:" + streamURL
	}

	// Handle host without scheme: jiotv.example.com/path/file.m3u8
	firstPart := strings.SplitN(streamURL, "/", 2)[0]
	if strings.Contains(firstPart, ".") && !strings.HasPrefix(streamURL, "/") {
		return "https://" + streamURL
	}

	if !strings.HasPrefix(streamURL, "/") {
		streamURL = "/" + streamURL
	}

	base := absoluteBaseFromLiveResult(liveResult)
	if base == "" {
		base = "https://" + urls.JioTVCDNDomain
	}

	return base + streamURL
}

func stripHDNEAFromURL(streamURL string) string {
	if streamURL == "" {
		return streamURL
	}
	parsed, err := url.Parse(streamURL)
	if err != nil {
		return streamURL
	}
	query := parsed.Query()
	query.Del("hdnea")
	query.Del("__hdnea__")
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func extractHDNEAFromURL(streamURL string) string {
	if streamURL == "" {
		return ""
	}
	parsed, err := url.Parse(streamURL)
	if err != nil {
		return ""
	}
	query := parsed.Query()
	if token := query.Get("__hdnea__"); token != "" {
		return token
	}
	if token := query.Get("hdnea"); token != "" {
		return token
	}
	return ""
}

func hdneaRemainingLifetime(token string) (time.Duration, bool) {
	if token == "" {
		return 0, false
	}

	parts := strings.Split(token, "~")
	for _, part := range parts {
		if strings.HasPrefix(part, "exp=") {
			expirationStr := strings.TrimPrefix(part, "exp=")
			expirationUnix, err := strconv.ParseInt(expirationStr, 10, 64)
			if err != nil {
				return 0, false
			}
			expirationTime := time.Unix(expirationUnix, 0)
			return time.Until(expirationTime), true
		}
	}

	return 0, false
}

func extractLiveResultHDNEA(liveResult *television.LiveURLOutput) string {
	if liveResult == nil {
		return ""
	}

	candidates := []string{
		liveResult.Bitrates.Auto,
		liveResult.Bitrates.High,
		liveResult.Bitrates.Medium,
		liveResult.Bitrates.Low,
		liveResult.Result,
		liveResult.Mpd.Bitrates.Auto,
		liveResult.Mpd.Bitrates.High,
		liveResult.Mpd.Bitrates.Medium,
		liveResult.Mpd.Bitrates.Low,
		liveResult.Mpd.Result,
	}

	for _, candidate := range candidates {
		if token := extractHDNEAFromURL(candidate); token != "" {
			return token
		}
	}

	return liveResult.Hdnea
}

func liveResultNeedsRefresh(liveResult *television.LiveURLOutput) bool {
	hdneaToken := extractLiveResultHDNEA(liveResult)
	remaining, ok := hdneaRemainingLifetime(hdneaToken)
	return ok && remaining <= hdneaRefreshLeadTime
}

// refreshChannelToken safely fetches a fresh stream using singleflight to prevent multiple
// concurrent API requests for the same channel ID when a token expires (thundering herd).
func refreshChannelToken(channelID string) (*television.LiveURLOutput, error) {
	if channelID == "" {
		return nil, fmt.Errorf("empty channel ID")
	}

	// Use singleflight to ensure only one concurrent TV.Live request per channelID
	v, err, _ := tokenRefreshGroup.Do(channelID, func() (interface{}, error) {
		return TV.Live(channelID)
	})

	if err != nil {
		return nil, err
	}

	result, ok := v.(*television.LiveURLOutput)
	if !ok {
		return nil, fmt.Errorf("unexpected type from singleflight")
	}

	return result, nil
}

func refreshLiveResultIfNeeded(channelID string, liveResult *television.LiveURLOutput) (*television.LiveURLOutput, error) {
	if channelID == "" || liveResult == nil || !liveResultNeedsRefresh(liveResult) {
		return liveResult, nil
	}

	utils.Log.Printf("HDNEA token is near expiry for channel %s; refreshing live URL", channelID)
	refreshedResult, err := refreshChannelToken(channelID)
	if err != nil {
		return liveResult, err
	}

	if refreshedResult == nil {
		return liveResult, nil
	}

	return refreshedResult, nil
}

// mediaURIExtension returns the file extension (".m3u8", ".ts" or ".aac") of a
// matched media URI, or "" if none apply. The matching pattern deliberately
// consumes a trailing query string, so a catchup URI such as
// "...m3u8?vbegin=...&vend=..." must be tested by its path rather than by the
// whole match: checking the whole match leaves every catchup URI unmatched,
// which breaks playback with a demuxer error.
func mediaURIExtension(match []byte) string {
	path := match
	if queryIndex := bytes.IndexByte(match, '?'); queryIndex != -1 {
		path = match[:queryIndex]
	}
	for _, ext := range []string{".m3u8", ".ts", ".aac"} {
		if bytes.HasSuffix(path, []byte(ext)) {
			return ext
		}
	}
	return ""
}

// hdneaCacheKey namespaces cached HDNEA tokens by stream kind. Live and
// catchup URLs for the same channel are signed with different ACLs, so a
// token cached for one is rejected with HTTP 400 when replayed against the
// other; see the caller in RenderHandler.
func hdneaCacheKey(channelID, streamURL string) string {
	if channelID == "" {
		return ""
	}
	if strings.Contains(strings.ToLower(streamURL), "catchup") {
		return channelID + "|catchup"
	}
	return channelID
}

func getCachedHDNEA(channelID string) string {
	if channelID == "" {
		return ""
	}
	entryRaw, ok := renderHDNEACache.Load(channelID)
	if !ok {
		return ""
	}
	entry, ok := entryRaw.(hdneaCacheEntry)
	if !ok {
		renderHDNEACache.Delete(channelID)
		return ""
	}
	if entry.Token == "" || time.Since(entry.UpdatedAt) > hdneaCacheTTL {
		renderHDNEACache.Delete(channelID)
		return ""
	}
	return entry.Token
}

func setCachedHDNEA(channelID, token string) {
	if channelID == "" || token == "" {
		return
	}
	renderHDNEACache.Store(channelID, hdneaCacheEntry{Token: token, UpdatedAt: time.Now()})
}

func selectBestLiveHLSURL(liveResult *television.LiveURLOutput, quality string) string {
	if liveResult == nil {
		return ""
	}

	// Try requested quality first.
	selected := internalUtils.SelectQuality(quality, liveResult.Bitrates.Auto, liveResult.Bitrates.High, liveResult.Bitrates.Medium, liveResult.Bitrates.Low)
	if selected != "" {
		return selected
	}

	// Then try any other HLS bitrate that is available.
	for _, candidate := range []string{liveResult.Bitrates.High, liveResult.Bitrates.Auto, liveResult.Bitrates.Medium, liveResult.Bitrates.Low} {
		if candidate != "" {
			return candidate
		}
	}

	// Some newer Jio channels return playable HLS in result instead of bitrates.
	if isLikelyHLSURL(liveResult.Result) {
		return liveResult.Result
	}

	// Safety fallback when MPD block contains an HLS URL (rare, but seen in API drift cases).
	if isLikelyHLSURL(liveResult.Mpd.Result) {
		return liveResult.Mpd.Result
	}

	return ""
}

func selectBestLiveMPDURL(liveResult *television.LiveURLOutput, quality string) string {
	if liveResult == nil {
		return ""
	}

	selected := internalUtils.SelectQuality(quality, liveResult.Mpd.Bitrates.Auto, liveResult.Mpd.Bitrates.High, liveResult.Mpd.Bitrates.Medium, liveResult.Mpd.Bitrates.Low)
	if selected != "" {
		return selected
	}

	for _, candidate := range []string{liveResult.Mpd.Bitrates.High, liveResult.Mpd.Bitrates.Auto, liveResult.Mpd.Bitrates.Medium, liveResult.Mpd.Bitrates.Low} {
		if candidate != "" {
			return candidate
		}
	}

	return liveResult.Mpd.Result
}

// LiveHandler handles the live channel stream route `/live/:id.m3u8`.
func LiveHandler(c *fiber.Ctx) error {
	id := c.Params("id")
	// remove suffix .m3u8 if exists
	id = strings.Replace(id, ".m3u8", "", 1)

	// Check if this is a custom channel - serve directly for custom channels
	if isCustomChannel(id) {
		channel, exists := television.GetCustomChannelByID(id)
		if !exists {
			utils.Log.Printf("Custom channel with ID %s not found", id)
			return internalUtils.NotFoundError(c, fmt.Sprintf("Custom channel with ID %s not found", id))
		}
		// For custom channels, redirect directly to the m3u8 URL (no render pipeline needed)
		return c.Redirect(channel.URL, fiber.StatusFound)
	}

	if zee5.IsZee5ChannelID(id) {
		if strings.TrimSpace(c.Params("quality")) != "" {
			return liveZee5Redirect(c, id, c.Params("quality"))
		}
		return liveZee5Redirect(c, id, "")
	}

	if jiohotstar.IsJioHotstarChannelID(id) {
		return liveJioHotstarRedirect(c, id, c.Params("quality"))
	}

	// For regular JioTV channels, ensure tokens are fresh before making API call
	if err := EnsureFreshTokens(); err != nil {
		utils.Log.Printf("Failed to ensure fresh tokens: %v", err)
		// Continue with the request - tokens might still work
	}

	liveResult, err := TV.Live(id)
	if err != nil {
		utils.Log.Println(err)
		return internalUtils.InternalServerError(c, err)
	}

	liveURL := selectBestLiveHLSURL(liveResult, "auto")
	if liveURL == "" {
		error_message := "No stream found for channel id: " + id + "Status: " + liveResult.Message
		utils.Log.Println(error_message)
		utils.Log.Println(liveResult)
		return internalUtils.NotFoundError(c, error_message)
	}
	liveURL = toAbsoluteStreamURL(liveURL, liveResult)
	if liveResult.Hdnea != "" {
		setCachedHDNEA(id, liveResult.Hdnea)
	}
	// quote url as it will be passed as a query parameter
	// It is required to quote the url as it may contain special characters like ? and &

	coded_url, err := secureurl.EncryptURL(liveURL)
	if err != nil {
		utils.Log.Println(err)
		return internalUtils.ForbiddenError(c, err)
	}
	redirectURL := "/render.m3u8?auth=" + coded_url + "&channel_key_id=" + id
	return c.Redirect(redirectURL, fiber.StatusFound)
}

// LiveQualityHandler handles the live channel stream route `/live/:quality/:id.m3u8`.
func LiveQualityHandler(c *fiber.Ctx) error {
	quality := c.Params("quality")
	id := c.Params("id")
	// remove suffix .m3u8 if exists
	id = strings.Replace(id, ".m3u8", "", 1)

	// Check if this is a custom channel - serve directly for custom channels
	if isCustomChannel(id) {
		channel, exists := television.GetCustomChannelByID(id)
		if !exists {
			utils.Log.Printf("Custom channel with ID %s not found", id)
			return internalUtils.NotFoundError(c, fmt.Sprintf("Custom channel with ID %s not found", id))
		}
		// For custom channels, redirect directly to the m3u8 URL (no render pipeline needed)
		return c.Redirect(channel.URL, fiber.StatusFound)
	}

	if zee5.IsZee5ChannelID(id) {
		if strings.TrimSpace(c.Params("quality")) != "" {
			return liveZee5Redirect(c, id, c.Params("quality"))
		}
		return liveZee5Redirect(c, id, "")
	}

	if jiohotstar.IsJioHotstarChannelID(id) {
		return liveJioHotstarRedirect(c, id, quality)
	}

	// For regular JioTV channels, ensure tokens are fresh before making API call
	if err := EnsureFreshTokens(); err != nil {
		utils.Log.Printf("Failed to ensure fresh tokens: %v", err)
		// Continue with the request - tokens might still work
	}

	liveResult, err := TV.Live(id)
	if err != nil {
		utils.Log.Println(err)
		return internalUtils.InternalServerError(c, err)
	}
	// Channels with following IDs output audio only m3u8 when quality level is enforced
	if id == "1349" || id == "1322" {
		quality = "auto"
	}

	// select quality level based on query parameter and API fallbacks.
	liveURL := selectBestLiveHLSURL(liveResult, quality)
	if liveURL == "" {
		error_message := "No stream found for channel id: " + id + "Status: " + liveResult.Message
		utils.Log.Println(error_message)
		utils.Log.Println(liveResult)
		return internalUtils.NotFoundError(c, error_message)
	}
	liveURL = toAbsoluteStreamURL(liveURL, liveResult)
	if liveResult.Hdnea != "" {
		setCachedHDNEA(id, liveResult.Hdnea)
	}

	// quote url as it will be passed as a query parameter
	coded_url, err := secureurl.EncryptURL(liveURL)
	if err != nil {
		utils.Log.Println(err)
		return internalUtils.ForbiddenError(c, err)
	}
	redirectURL := "/render.m3u8?auth=" + coded_url + "&channel_key_id=" + id + "&q=" + quality
	return c.Redirect(redirectURL, fiber.StatusFound)
}

// RenderHandler handles M3U8 file for modification
// This handler shall replace JioTV server URLs with our own server URLs
func RenderHandler(c *fiber.Ctx) error {
	// URL to be rendered
	auth := c.Query("auth")
	if err := internalUtils.ValidateRequiredParam("auth", auth); err != nil {
		return err
	}
	// Channel ID to be used for key rendering
	channel_id := c.Query("channel_key_id")
	if err := internalUtils.ValidateRequiredParam("channel_key_id", channel_id); err != nil {
		return err
	}
	// decrypt url
	decoded_url, err := secureurl.DecryptURL(auth)
	if err != nil {
		utils.Log.Println(err)
		return err
	}

	decoded_url = toAbsoluteStreamURL(decoded_url, nil)

	hdneaKey := hdneaCacheKey(channel_id, decoded_url)

	// Always prefer a freshly cached HDNEA token if available to prevent 403s on expired URL tokens
	cachedHDNEA := getCachedHDNEA(hdneaKey)
	urlToken := extractHDNEAFromURL(decoded_url)

	renderURL := decoded_url
	if cachedHDNEA != "" {
		// We have a freshly fetched token from a recent recovery, use it instead of the potentially expired URL token
		renderURL = stripHDNEAFromURL(decoded_url)
	} else if urlToken != "" {
		cachedHDNEA = urlToken
	}

	// DEBUG: Log token selection
	if os.Getenv("JIOTV_DEBUG") == "true" {
		sourceStr := "cache"
		if cachedHDNEA == "" {
			sourceStr = "none"
		} else if cachedHDNEA == urlToken {
			sourceStr = "URL"
		}
		utils.Log.Printf("[DEBUG] Token selection - URL token: %s | Cached token: %s | Using: %s (source: %s)",
			truncateToken(urlToken), truncateToken(getCachedHDNEA(hdneaKey)), truncateToken(cachedHDNEA), sourceStr)
	}
	renderResult, statusCode, newHdnea := TV.Render(renderURL, cachedHDNEA)

	// DEBUG: Log token extraction and response
	if os.Getenv("JIOTV_DEBUG") == "true" {
		utils.Log.Printf("[DEBUG] Render response - Status: %d | Token from response: %s", statusCode, truncateToken(newHdnea))
	}

	// Always cache fresh token from response for fallback on next request
	if newHdnea != "" {
		setCachedHDNEA(hdneaKey, newHdnea)
		cachedHDNEA = newHdnea
	}

	// On authentication failure or 404, unify the retry logic by fetching a fresh stream URL
	if statusCode == fiber.StatusForbidden || statusCode == fiber.StatusUnauthorized || statusCode == fiber.StatusNotFound {
		// Clear the stale cached token
		if statusCode != fiber.StatusNotFound {
			renderHDNEACache.Delete(hdneaKey)
		}

		if os.Getenv("JIOTV_DEBUG") == "true" {
			utils.Log.Printf("[DEBUG] Auth failure or not found (Status %d) - fetching fresh live URL and auth", statusCode)
		}

		if statusCode == fiber.StatusNotFound && isChannelRecentlyDead(channel_id) {
			// This channel's manifest just 404'd across every quality candidate
			// within the last renderChannelDeadCacheTTL; skip re-running that
			// same expensive recovery for this poll and let the fresh 404 above
			// propagate as-is.
			if os.Getenv("JIOTV_DEBUG") == "true" {
				utils.Log.Printf("[DEBUG] RenderHandler - channel %s recently exhausted recovery, skipping", channel_id)
			}
		} else if channel_id != "" {
			if refreshedLiveResult, refreshErr := refreshChannelToken(channel_id); refreshErr == nil && refreshedLiveResult != nil {
				if freshToken := extractLiveResultHDNEA(refreshedLiveResult); freshToken != "" {
					setCachedHDNEA(hdneaKey, freshToken)
					cachedHDNEA = freshToken
				}

				if os.Getenv("JIOTV_DEBUG") == "true" {
					utils.Log.Printf("[DEBUG] RenderHandler recovery - harvested fresh token, retrying original URL")
				}

				// Retry the original decoded URL but stripped of any expired URL token,
				// using the freshly harvested cachedHDNEA token we just acquired.
				// This preserves the player's requested timeline sequence.
				renderURL = stripHDNEAFromURL(decoded_url)
				renderResult, statusCode, newHdnea = TV.Render(renderURL, cachedHDNEA)
				if newHdnea != "" {
					setCachedHDNEA(hdneaKey, newHdnea)
					cachedHDNEA = newHdnea
				}

				// If the original URL STILL returns 404 (stale manifest that truly no longer exists),
				// ONLY THEN do we fallback to the completely new base URL from TV.Live.
				if statusCode == fiber.StatusNotFound {
					retryQuality := c.Query("q")
					if retryQuality == "" {
						retryQuality = "auto"
					}
					qualityCandidates := []string{retryQuality, "auto", "high", "medium", "low"}
					triedURL := map[string]bool{renderURL: true}

					for _, candidateQuality := range qualityCandidates {
						candidateURL := selectBestLiveHLSURL(refreshedLiveResult, candidateQuality)
						candidateURL = toAbsoluteStreamURL(candidateURL, refreshedLiveResult)
						if candidateURL == "" || triedURL[candidateURL] {
							continue
						}
						triedURL[candidateURL] = true

						if os.Getenv("JIOTV_DEBUG") == "true" {
							utils.Log.Printf("[DEBUG] RenderHandler 404 recovery - trying new candidate URL for quality=%s", candidateQuality)
						}

						renderURL = candidateURL
						renderResult, statusCode, newHdnea = TV.Render(renderURL, cachedHDNEA)
						if newHdnea != "" {
							setCachedHDNEA(hdneaKey, newHdnea)
							cachedHDNEA = newHdnea
						}

						if statusCode == fiber.StatusOK {
							break
						}
					}

					// Every quality candidate still 404'd: this channel's manifest
					// genuinely doesn't exist right now, so stop the next several
					// polls from re-running this same recovery against Jio's API.
					if statusCode == fiber.StatusNotFound {
						markChannelDead(channel_id)
					} else {
						clearChannelDead(channel_id)
					}
				} else if statusCode == fiber.StatusOK {
					clearChannelDead(channel_id)
				}
			}
		}
	}
	// No client cookie: if upstream rotated __hdnea__, we'll embed the fresh token into rewritten URLs below

	// baseUrl is the part of the url excluding suffix file.m3u8 and params is the part of the url after the suffix
	split_url_by_params := strings.Split(renderURL, "?")
	baseStringUrl := split_url_by_params[0]
	// Pattern to match file names ending with .m3u8
	pattern := `[a-z0-9=\_\-A-Z\.]*\.m3u8`
	re := regexp.MustCompile(pattern)
	// Add baseUrl to all the file names ending with .m3u8
	baseUrl := []byte(re.ReplaceAllString(baseStringUrl, ""))
	params := ""
	if len(split_url_by_params) > 1 {
		params = split_url_by_params[1]
	}
	if params != "" {
		if parsedParams, parseErr := url.ParseQuery(params); parseErr == nil {
			parsedParams.Del("hdnea")
			parsedParams.Del("__hdnea__")
			encodedParams := parsedParams.Encode()
			if cachedHDNEA != "" {
				if encodedParams != "" {
					params = encodedParams + "&__hdnea__=" + cachedHDNEA
				} else {
					params = "__hdnea__=" + cachedHDNEA
				}
			} else {
				params = encodedParams
			}
		}
	} else if cachedHDNEA != "" {
		params = "__hdnea__=" + cachedHDNEA
	}

	// replacer replaces all the file names ending with .m3u8 and .ts with our own server URLs
	// More info: https://golang.org/pkg/regexp/#Regexp.ReplaceAllFunc
	replacer := func(match []byte) []byte {
		switch mediaURIExtension(match) {
		case ".m3u8":
			return television.ReplaceM3U8(baseUrl, match, params, channel_id, c.Query("q"))
		case ".ts":
			return television.ReplaceTS(baseUrl, match, params, channel_id)
		case ".aac":
			return television.ReplaceAAC(baseUrl, match, params, channel_id)
		default:
			return match
		}
	}

	// Match media URIs with optional query strings so catchup params like
	// ?vbegin=... are consumed as part of the replacement target.
	pattern = `[a-z0-9=\_\-A-Z\/\.]*\.(m3u8|ts|aac)(\?[^\s"']*)?`
	re = regexp.MustCompile(pattern)
	// Execute replacer function on renderResult
	renderResult = re.ReplaceAllFunc(renderResult, replacer)

	// replacer_key replaces all the URLs ending with .key and .pkey with our own server URLs
	replacer_key := func(match []byte) []byte {
		switch {
		case bytes.HasSuffix(match, []byte(".key")) || bytes.HasSuffix(match, []byte(".pkey")):
			return television.ReplaceKey(match, params, channel_id)
		default:
			return match
		}
	}

	// Pattern to match URLs ending with .key and .pkey
	pattern_key := `http[\S]+\.(pkey|key)`
	re_key := regexp.MustCompile(pattern_key)

	// Execute replacer_key function on renderResult
	renderResult = re_key.ReplaceAllFunc(renderResult, replacer_key)

	if statusCode != fiber.StatusOK {
		utils.Log.Println("Error rendering M3U8 file")
		utils.Log.Println(string(renderResult))
	}
	internalUtils.SetMustRevalidateHeader(c, 3)
	return c.Status(statusCode).Send(renderResult)
}

// SLHandler proxies requests to SonyLiv CDN
func SLHandler(c *fiber.Ctx) error {
	// Request path with query params
	url := "https://lin-gd-001-cf.slivcdn.com" + c.Path() + "?" + string(c.Request().URI().QueryString())
	if url[len(url)-1:] == "?" {
		url = url[:len(url)-1]
	}
	// Delete all browser headers
	internalUtils.SetPlayerHeaders(c, PLAYER_USER_AGENT)
	if err := proxy.Do(c, url, TV.Client); err != nil {
		return err
	}

	c.Response().Header.Del(fiber.HeaderServer)
	c.Response().Header.Add("Access-Control-Allow-Origin", "*")
	return nil
}

// RenderKeyHandler requests m3u8 key from JioTV server
func RenderKeyHandler(c *fiber.Ctx) error {
	channel_id := c.Query("channel_key_id")
	if err := internalUtils.ValidateRequiredParam("channel_key_id", channel_id); err != nil {
		return err
	}
	auth := c.Query("auth")
	// parse incoming hdnea query and set as request cookie only for upstream call (no client cookie)
	if hdnea := c.Query("hdnea"); hdnea != "" {
		c.Request().Header.SetCookie("__hdnea__", hdnea)
	}
	// decode url
	decoded_url, err := internalUtils.DecryptURLParam("auth", auth)
	if err != nil {
		return err
	}

	parsedURL, parseErr := url.Parse(decoded_url)
	if parseErr == nil {
		queryValues := parsedURL.Query()
		for key, values := range queryValues {
			if len(values) > 0 {
				c.Request().Header.SetCookie(key, values[0])
			}
		}
		if hdnea := queryValues.Get("hdnea"); hdnea != "" {
			c.Request().Header.SetCookie("__hdnea__", hdnea)
		} else if hdnea := queryValues.Get("__hdnea__"); hdnea != "" {
			c.Request().Header.SetCookie("__hdnea__", hdnea)
		}
	}

	// Copy headers from the Television headers map to the request
	for key, value := range TV.Headers {
		c.Request().Header.Set(key, value) // Assuming only one value for each header
	}
	c.Request().Header.Set("srno", "230203144000")
	c.Request().Header.Set("ssotoken", TV.SsoToken)
	c.Request().Header.Set("channelId", channel_id)
	// Strip browser-added headers before proxying upstream. The key endpoint
	// rejects requests carrying an Origin header with 403, which breaks
	// AES-128 channels for any browser-based player served from a different
	// origin (for example Jellyfin on :8096 requesting keys from :5001).
	internalUtils.SetPlayerHeaders(c, PLAYER_USER_AGENT)
	if err := proxy.Do(c, decoded_url, TV.Client); err != nil {
		return err
	}
	c.Response().Header.Del(fiber.HeaderServer)
	return nil
}

// RenderTSHandler loads TS file from JioTV server
func RenderTSHandler(c *fiber.Ctx) error {
	// Ensure tokens are fresh before proxying TS segments
	if err := EnsureFreshTokens(); err != nil {
		utils.Log.Printf("Failed to ensure fresh tokens before TS proxy: %v", err)
	}

	channelID := c.Query("channel_key_id")
	if err := internalUtils.ValidateRequiredParam("channel_key_id", channelID); err != nil {
		return err
	}
	auth := c.Query("auth")
	// parse incoming hdnea query and set as request cookie only for upstream call (no client cookie)
	if hdnea := c.Query("hdnea"); hdnea != "" {
		c.Request().Header.SetCookie("__hdnea__", hdnea)
	}
	// decode url
	decoded_url, err := internalUtils.DecryptURLParam("auth", auth)
	if err != nil {
		utils.Log.Panicln(err)
		return err
	}

	// Cache tokens by stream kind: catchup and live ACLs are incompatible.
	hdneaKey := hdneaCacheKey(channelID, decoded_url)
	cachedHDNEA := getCachedHDNEA(hdneaKey)
	if cachedHDNEA != "" {
		c.Request().Header.SetCookie("__hdnea__", cachedHDNEA)
		// We should also replace the token in the URL if it's there
		decoded_url = stripHDNEAFromURL(decoded_url)
	} else if len(c.Request().Header.Cookie("__hdnea__")) == 0 && strings.Contains(decoded_url, "hdnea=") {
		// Check if decoded_url has hdnea or __hdnea__ and set cookie if not already set
		// This is crucial when hdnea is embedded in the encrypted auth URL but not in the request query params
		qIdx := strings.Index(decoded_url, "?")
		if qIdx != -1 {
			params := decoded_url[qIdx+1:]
			for _, p := range strings.Split(params, "&") {
				if strings.HasPrefix(p, "hdnea=") {
					c.Request().Header.SetCookie("__hdnea__", strings.TrimPrefix(p, "hdnea="))
					break
				}
				if strings.HasPrefix(p, "__hdnea__=") {
					c.Request().Header.SetCookie("__hdnea__", strings.TrimPrefix(p, "__hdnea__="))
					break
				}
			}
		}
	}

	if err := internalUtils.ProxyRequest(c, decoded_url, TV.Client, PLAYER_USER_AGENT); err != nil {
		return err
	}

	statusCode := c.Response().StatusCode()
	if statusCode == fiber.StatusForbidden || statusCode == fiber.StatusUnauthorized {
		if os.Getenv("JIOTV_DEBUG") == "true" {
			utils.Log.Printf("[DEBUG] RenderTSHandler got %d response - forcing refresh and retrying", statusCode)
		}

		c.Response().Reset()
		c.Request().Header.DelCookie("__hdnea__")

		retryUrl := stripHDNEAFromURL(decoded_url)
		if channelID != "" {
			if refreshedResult, refreshErr := refreshChannelToken(channelID); refreshErr == nil && refreshedResult != nil {
				if refreshedHDNEA := extractLiveResultHDNEA(refreshedResult); refreshedHDNEA != "" {
					setCachedHDNEA(channelID, refreshedHDNEA)
					c.Request().Header.SetCookie("__hdnea__", refreshedHDNEA)
				}
			}
		}

		if err := internalUtils.ProxyRequest(c, retryUrl, TV.Client, PLAYER_USER_AGENT); err != nil {
			return err
		}
	}

	return nil
}

func setChannelPlaybackURLs(channels []television.Channel, hostURL string) {
	for i := range channels {
		useDRMRoute := EnableDRM && ((jiohotstar.IsJioHotstarChannelID(channels[i].ID) && channels[i].RequiresSubscription) ||
			(!zee5.IsZee5ChannelID(channels[i].ID) && !jiohotstar.IsJioHotstarChannelID(channels[i].ID) && utils.ContainsString(channels[i].ID, drmList)))
		if useDRMRoute {
			channels[i].URL = fmt.Sprintf("%s/live/mpd/%s", hostURL, channels[i].ID)
			channels[i].KeyURL = fmt.Sprintf("%s/live/key/%s", hostURL, channels[i].ID)
			continue
		}

		channels[i].URL = fmt.Sprintf("%s/live/%s", hostURL, channels[i].ID)
		channels[i].KeyURL = ""
	}
}

// ChannelsHandler fetch all channels from JioTV API
// Also to generate M3U playlist
func ChannelsHandler(c *fiber.Ctx) error {

	quality := strings.TrimSpace(c.Query("q"))
	splitCategory := strings.TrimSpace(c.Query("c"))
	languages := strings.TrimSpace(c.Query("l"))
	skipGenres := strings.TrimSpace(c.Query("sg"))
	subFilter := strings.TrimSpace(c.Query("sub"))
	apiResponse, err := television.Channels()
	if err != nil {
		return ErrorMessageHandler(c, err)
	}
	// hostUrl should be request URL like http://localhost:5001
	hostURL := strings.ToLower(c.Protocol()) + "://" + c.Hostname()

	// Check if the query parameter "type" is set to "m3u"
	if c.Query("type") == "m3u" {
		// Create an M3U playlist
		m3uContent := GenerateM3UPlaylist(apiResponse.Result, hostURL, quality, splitCategory, languages, skipGenres, subFilter)

		// Set the Content-Disposition header for file download
		c.Set("Content-Disposition", "attachment; filename=jiotv_playlist.m3u")
		c.Set("Content-Type", "application/vnd.apple.mpegurl") // Set the video M3U MIME type
		return c.SendStream(strings.NewReader(m3uContent))
	}

	setChannelPlaybackURLs(apiResponse.Result, hostURL)

	return c.JSON(apiResponse)
}

// PremiumProvidersHandler lists premium providers detected on the account.
func PremiumProvidersHandler(c *fiber.Ctx) error {
	if err := EnsureFreshTokens(); err != nil {
		utils.Log.Printf("Failed to ensure fresh tokens for premium providers: %v", err)
	}

	premiumProviders, err := television.PremiumProviders()
	if err != nil {
		return ErrorMessageHandler(c, err)
	}

	return c.JSON(fiber.Map{
		"result": premiumProviders,
	})
}

// PremiumProviderCatalogHandler returns in-app catalog entries for a premium provider.
func PremiumProviderCatalogHandler(c *fiber.Ctx) error {
	if err := EnsureFreshTokens(); err != nil {
		utils.Log.Printf("Failed to ensure fresh tokens for premium catalog: %v", err)
	}

	providerIdentifier := c.Params("id")
	page, _ := strconv.Atoi(c.Query("page", "0"))
	limit, _ := strconv.Atoi(c.Query("limit", "60"))

	catalogResult, err := television.PremiumProviderCatalog(providerIdentifier, page, limit)
	if err != nil {
		return ErrorMessageHandler(c, err)
	}

	return c.JSON(catalogResult)
}

// PremiumProviderWatchHandler renders a premium provider page with playable catalog cards.
func PremiumProviderWatchHandler(c *fiber.Ctx) error {
	if err := EnsureFreshTokens(); err != nil {
		utils.Log.Printf("Failed to ensure fresh tokens for premium provider page: %v", err)
	}

	providerIdentifier := c.Params("id")
	page, _ := strconv.Atoi(c.Query("page", "0"))
	limit, _ := strconv.Atoi(c.Query("limit", "60"))

	catalogResult, err := television.PremiumProviderCatalog(providerIdentifier, page, limit)
	if err != nil {
		return ErrorMessageHandler(c, err)
	}

	providerName := providerIdentifier
	providerURL := ""
	premiumProviders, providersErr := television.PremiumProviders()
	if providersErr == nil {
		for _, provider := range premiumProviders {
			if strings.EqualFold(provider.ProviderID, catalogResult.ProviderID) || strings.EqualFold(provider.ID, providerIdentifier) {
				if provider.Name != "" {
					providerName = provider.Name
				}
				providerURL = provider.URL
				break
			}
		}
	}

	return c.Render("views/premium_provider", fiber.Map{
		"Title":        Title,
		"ProviderName": providerName,
		"ProviderID":   catalogResult.ProviderID,
		"ProviderURL":  providerURL,
		"Code":         catalogResult.Code,
		"Message":      catalogResult.Message,
		"Items":        catalogResult.Result,
	})
}

// PremiumProviderPlayHandler resolves a premium stream and redirects to the in-app player.
func PremiumProviderPlayHandler(c *fiber.Ctx) error {
	if err := EnsureFreshTokens(); err != nil {
		utils.Log.Printf("Failed to ensure fresh tokens for premium play: %v", err)
	}

	playRequest := television.PremiumProviderPlayRequest{
		StreamType:    c.Query("streamType"),
		ChannelID:     c.Query("channelId"),
		ContentID:     c.Query("contentId"),
		SubCategoryID: c.Query("subCategoryId"),
	}

	playbackResult, err := television.PremiumProviderPlayback(c.Params("id"), playRequest)
	if err != nil {
		if errors.Is(err, television.ErrPremiumNotSubscribed) {
			// Pass the message as a string: ErrorResponse marshals the value, and
			// an error value would serialise as an empty object.
			return internalUtils.ForbiddenError(c, err.Error())
		}
		if errors.Is(err, television.ErrPremiumUpstreamUnavailable) {
			return internalUtils.ErrorResponse(c, fiber.StatusBadGateway, err.Error())
		}
		return ErrorMessageHandler(c, err)
	}

	// Premium provider content is usually DASH protected by Widevine, so it
	// has to be rendered by the DRM player rather than the HLS player.
	if playbackResult.HasDRMStream() {
		drmMpdOutput, drmErr := buildDrmMpdOutput(playbackResult, c.Params("id"), c.Query("q"))
		if drmErr != nil {
			return internalUtils.InternalServerError(c, drmErr)
		}
		if drmMpdOutput.IsDRM {
			return c.Render("views/player_drm", fiber.Map{
				"play_url":     drmMpdOutput.PlayUrl,
				"license_url":  drmMpdOutput.LicenseUrl,
				"channel_host": drmMpdOutput.Tv_url_host,
				"channel_path": drmMpdOutput.Tv_url_path,
			})
		}
	}

	playbackURL := television.ResolvePlaybackURL(playbackResult)
	if playbackURL == "" {
		return internalUtils.NotFoundError(c, "No playable stream found for this premium item")
	}

	encryptedURL, err := secureurl.EncryptURL(playbackURL)
	if err != nil {
		return internalUtils.ForbiddenError(c, err)
	}

	redirectURL := "/premium/player?auth=" + url.QueryEscape(encryptedURL) + "&provider=" + url.QueryEscape(c.Params("id"))
	if playbackResult.Hdnea != "" {
		redirectURL += "&hdnea=" + url.QueryEscape(playbackResult.Hdnea)
	}
	return c.Redirect(redirectURL, fiber.StatusFound)
}

// PremiumPlayerHandler serves the HLS player for premium provider streams.
func PremiumPlayerHandler(c *fiber.Ctx) error {
	authToken := c.Query("auth")
	if authToken == "" {
		return internalUtils.BadRequestError(c, "Missing auth query parameter")
	}

	providerID := c.Query("provider", "premium")
	playURL := "/render.m3u8?auth=" + url.QueryEscape(authToken) + "&channel_key_id=" + url.QueryEscape(providerID)
	if hdnea := c.Query("hdnea"); hdnea != "" {
		playURL += "&hdnea=" + url.QueryEscape(hdnea)
	}

	internalUtils.SetCacheHeader(c, 3600)
	return c.Render("views/player_hls", fiber.Map{
		"play_url": playURL,
	})
}

// PlayHandler loads HTML Page with video player iframe embedded with video URL
// URL is generated from the channel ID
func PlayHandler(c *fiber.Ctx) error {
	id := c.Params("id")
	quality := c.Query("q")
	if quality == "" {
		quality = "auto"
	}

	// Ensure tokens are fresh before making API call for JioTV channels
	if !isCustomChannel(id) && !zee5.IsZee5ChannelID(id) && !jiohotstar.IsJioHotstarChannelID(id) {
		if err := EnsureFreshTokens(); err != nil {
			utils.SafeLogf("Failed to ensure fresh tokens: %v", err)
			// Continue with the request - tokens might still work
		}
	}

	var player_url string
	if jiohotstar.IsJioHotstarChannelID(id) {
		player_url = "/mpd/" + id + "?q=" + quality
	} else if EnableDRM {
		// Sony channels should always use DRM player for consistency
		// This avoids routing issues and 403 errors from mixed player usage
		// While SONY_LIST was deprecated and its contents merged with drmList,
		// we keep the check in case this needs to be reverted
		if utils.ContainsString(id, drmList) {
			player_url = "/mpd/" + id + "?q=" + quality
		} else if isCustomChannel(id) || zee5.IsZee5ChannelID(id) {
			player_url = "/player/" + id + "?q=" + quality
		} else {
			player_url = "/mpd/" + id + "?q=" + quality
		}
	} else {
		player_url = "/player/" + id + "?q=" + quality
	}
	playerURLJSON, _ := json.Marshal(player_url)
	// Dynamic player route selection (DRM vs HLS, tokens, config) must never be pinned by browser cache.
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Render("views/play", fiber.Map{
		"Title":         Title,
		"player_url":    player_url,
		"player_url_js": template.JS(playerURLJSON),
		"ChannelID":     id,
	})
}

// PlayerHandler loads Web Player to stream live TV
func PlayerHandler(c *fiber.Ctx) error {
	id := c.Params("id")
	quality := c.Query("q")
	play_url := utils.BuildHLSPlayURL(quality, id)
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Render("views/player_hls", fiber.Map{
		"play_url": play_url,
	})
}

// FaviconHandler Responds for favicon.ico request
func FaviconHandler(c *fiber.Ctx) error {
	return c.Redirect("/static/favicon.ico", fiber.StatusMovedPermanently)
}

// PlaylistHandler is the route for generating M3U playlist only
// For user convenience, redirect to /channels?type=m3u
func PlaylistHandler(c *fiber.Ctx) error {
	quality := c.Query("q")
	splitCategory := c.Query("c")
	languages := c.Query("l")
	skipGenres := c.Query("sg")
	subFilter := c.Query("sub")
	return c.Redirect("/channels?type=m3u&q="+quality+"&c="+splitCategory+"&l="+languages+"&sg="+skipGenres+"&sub="+subFilter, fiber.StatusMovedPermanently)
}

// ImageHandler loads image from JioTV server
func ImageHandler(c *fiber.Ctx) error {
	url := "https://jiotv.catchup.cdn.jio.com/dare_images/images/" + c.Params("file")
	return internalUtils.ProxyRequest(c, url, TV.Client, REQUEST_USER_AGENT)
}

// DASHTimeHandler serves a UTC timestamp for DASH clock sync (UTCTiming).
// The proxied MPD's segment timeline is stamped with the upstream CDN's
// clock, so this returns the CDN's extrapolated clock when one has been
// observed (see recordCdnPublishTime), falling back to the machine clock
// before the first MPD fetch. Serving the machine clock directly stalls live
// playback whenever it differs from the CDN clock: players compute the live
// edge minutes away from the actual segments.
func DASHTimeHandler(c *fiber.Ctx) error {
	now := time.Now().UTC()
	if cdn, ok := cdnNow(); ok {
		now = cdn.UTC()
	}
	// The Shaka player reads the Date header when clockSyncUri uses the
	// http-head UTCTiming scheme, so make sure it is present even if the
	// HTTP framework does not add it automatically.
	c.Set("Date", now.Format(http.TimeFormat))
	return c.SendString(now.Format("2006-01-02T15:04:05.000Z"))
}

// GenerateM3UPlaylist generates an M3U playlist string from a list of channels
func GenerateM3UPlaylist(channels []television.Channel, hostURL, quality, splitCategory, languages, skipGenres, subFilter string) string {
	var m3uContent strings.Builder
	m3uContent.WriteString("#EXTM3U x-tvg-url=\"")
	m3uContent.WriteString(hostURL)
	m3uContent.WriteString("/epg.xml.gz\"\n")
	logoURL := hostURL + "/jtvimage"

	for _, channel := range channels {
		if languages != "" && !utils.ContainsString(television.LanguageMap[channel.Language], strings.Split(languages, ",")) {
			continue
		}

		if skipGenres != "" && utils.ContainsString(television.CategoryMap[channel.Category], strings.Split(skipGenres, ",")) {
			continue
		}

		switch subFilter {
		case "hide":
			if channel.RequiresSubscription {
				continue
			}
		case "only":
			if !channel.RequiresSubscription {
				continue
			}
		}

		var channelURL string
		var kodiProps string

		useDRMPlaylist := EnableDRM && ((jiohotstar.IsJioHotstarChannelID(channel.ID) && channel.RequiresSubscription) ||
			(!zee5.IsZee5ChannelID(channel.ID) && !jiohotstar.IsJioHotstarChannelID(channel.ID) && utils.ContainsString(channel.ID, drmList)))
		if useDRMPlaylist {
			if quality != "" {
				channelURL = fmt.Sprintf("%s/live/mpd/%s?q=%s", hostURL, channel.ID, quality)
			} else {
				channelURL = fmt.Sprintf("%s/live/mpd/%s", hostURL, channel.ID)
			}

			// Generate KODIPROP tags for Widevine DRM
			kodiProps = fmt.Sprintf("#KODIPROP:inputstream=inputstream.adaptive\n#KODIPROP:inputstream.adaptive.manifest_type=mpd\n#KODIPROP:inputstream.adaptive.license_type=com.widevine.alpha\n#KODIPROP:inputstream.adaptive.license_key=%s/live/key/%s", hostURL, channel.ID)
			if quality != "" {
				kodiProps += "?q=" + quality
			}
			kodiProps += "\n"
		} else {
			if quality != "" {
				channelURL = fmt.Sprintf("%s/live/%s/%s.m3u8", hostURL, quality, channel.ID)
			} else {
				channelURL = fmt.Sprintf("%s/live/%s.m3u8", hostURL, channel.ID)
			}
		}

		var channelLogoURL string
		if strings.HasPrefix(channel.LogoURL, "http://") || strings.HasPrefix(channel.LogoURL, "https://") {
			// Custom channel with full URL
			channelLogoURL = channel.LogoURL
		} else {
			// Regular channel with relative path
			channelLogoURL = fmt.Sprintf("%s/%s", logoURL, channel.LogoURL)
		}

		var groupTitle string
		switch splitCategory {
		case "split":
			groupTitle = fmt.Sprintf("%s - %s", television.CategoryMap[channel.Category], television.LanguageMap[channel.Language])
		case "language":
			groupTitle = television.LanguageMap[channel.Language]
		default:
			groupTitle = television.CategoryMap[channel.Category]
		}

		fmt.Fprintf(&m3uContent, "#EXTINF:-1 tvg-id=%q tvg-name=%q tvg-logo=%q tvg-language=%q tvg-type=%q group-title=%q, %s\n%s%s\n",
			channel.ID, channel.Name, channelLogoURL, television.LanguageMap[channel.Language], television.CategoryMap[channel.Category],
			groupTitle, channel.Name, kodiProps, channelURL)
	}

	return m3uContent.String()
}
