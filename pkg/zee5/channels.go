package zee5

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jiotv-go/jiotv_go/v3/internal/constants/headers"
	pkgUtils "github.com/jiotv-go/jiotv_go/v3/pkg/utils"
	"github.com/valyala/fasthttp"
)

// LiveChannel describes a Zee5 live TV channel mapped to JioTV Go taxonomy IDs.
type LiveChannel struct {
	ID                   string
	RawID                string
	Name                 string
	LogoURL              string
	Category             int
	Language             int
	IsHD                 bool
	RequiresSubscription bool
}

type rawGenre struct {
	ID    string `json:"id"`
	Value string `json:"value"`
}

type rawChannelImage struct {
	ChannelSquare string `json:"channel_square"`
	Square        string `json:"square"`
	ChannelList   string `json:"channel_list"`
	ChannelWeb    string `json:"channel_web"`
	List          string `json:"list"`
}

type rawChannel struct {
	ID           string          `json:"id"`
	Title        string          `json:"title"`
	ListImage    string          `json:"list_image"`
	Image        rawChannelImage `json:"image"`
	Genres       []rawGenre      `json:"genres"`
	Languages    []string        `json:"languages"`
	BusinessType string          `json:"business_type"`
	Tags         []string        `json:"tags"`
}

type rawChannelsResponse struct {
	Total int          `json:"total"`
	Items []rawChannel `json:"items"`
}

type spapiResponse struct {
	ErrorCode    string `json:"error_code"`
	ErrorMsg     string `json:"error_msg"`
	KeyOsDetails struct {
		VideoToken string `json:"video_token"`
		Sdrm       string `json:"sdrm"`
	} `json:"keyOsDetails"`
	AssetDetails struct {
		HLSURL string `json:"hls_url"`
		IsDRM  int    `json:"is_drm"`
	} `json:"assetDetails"`
}

var hdTitlePattern = regexp.MustCompile(`(?i)\bHD\b`)

// GetChannels fetches, maps, and caches Zee5 live TV channels.
func (c *Client) GetChannels() ([]LiveChannel, error) {
	c.channelsMu.Lock()
	if len(c.cachedChannels) > 0 && time.Since(c.channelsFetchedAt) < channelsCacheTTL {
		out := make([]LiveChannel, len(c.cachedChannels))
		copy(out, c.cachedChannels)
		c.channelsMu.Unlock()
		return out, nil
	}
	c.channelsMu.Unlock()

	rawItems, err := c.fetchRawChannels(true)
	if err != nil {
		return nil, err
	}

	mapped := make([]LiveChannel, 0, len(rawItems))
	for _, item := range rawItems {
		if strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.Title) == "" {
			continue
		}
		mapped = append(mapped, mapRawChannel(item, c.Endpoints.ImageBaseURL))
	}

	c.channelsMu.Lock()
	c.cachedChannels = make([]LiveChannel, len(mapped))
	copy(c.cachedChannels, mapped)
	c.channelsFetchedAt = time.Now()
	c.channelsMu.Unlock()

	return mapped, nil
}

// GetChannels fetches Zee5 live TV channels using the shared default client.
func GetChannels() ([]LiveChannel, error) {
	return defaultClient.GetChannels()
}

func (c *Client) fetchRawChannels(allowRetry bool) ([]rawChannel, error) {
	platformToken, err := c.GetPlatformToken()
	if err != nil {
		return nil, err
	}

	status, body, err := c.doRequest(
		fasthttp.MethodGet,
		c.Endpoints.ChannelsAPIURL,
		nil,
		map[string]string{
			headers.Zee5AccessTokenLower: platformToken,
		},
		"",
	)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch zee5 channels: %w", err)
	}
	if status == fasthttp.StatusUnauthorized && allowRetry {
		c.invalidatePlatformToken()
		return c.fetchRawChannels(false)
	}
	if status != fasthttp.StatusOK {
		return nil, extractAPIError(status, body)
	}

	var parsed rawChannelsResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("failed to decode zee5 channels response: %w", err)
	}
	return parsed.Items, nil
}

func buildZee5ChannelLogoURL(item rawChannel, imageBaseURL string) string {
	base := strings.TrimSpace(imageBaseURL)
	if base == "" {
		base = DefaultEndpoints().ImageBaseURL
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}

	ensureExt := func(name string) string {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" {
			return ""
		}
		lower := strings.ToLower(trimmed)
		if strings.HasSuffix(lower, ".png") || strings.HasSuffix(lower, ".jpg") || strings.HasSuffix(lower, ".jpeg") || strings.HasSuffix(lower, ".webp") {
			return trimmed
		}
		return trimmed + ".png"
	}

	squareBase := strings.ReplaceAll(base, "w_360,h_203,c_scale,", "w_256,h_256,c_fit,")
	squareBase = strings.ReplaceAll(squareBase, "w_360,h_203,c_scale/", "w_256,h_256,c_fit/")

	// Prefer the channel's full-color square icon (`square`) over `channel_square` (which is often
	// pure-white transparent wordmarks invisible on light tiles) and over `list_image` (programme thumbs).
	for _, variant := range []struct {
		folder string
		value  string
		root   string
	}{
		{folder: "square", value: item.Image.Square, root: squareBase},
		{folder: "channel_square", value: item.Image.ChannelSquare, root: squareBase},
		{folder: "channel_list", value: item.Image.ChannelList, root: base},
		{folder: "channel_web", value: item.Image.ChannelWeb, root: base},
	} {
		if file := ensureExt(variant.value); file != "" {
			return variant.root + item.ID + "/" + variant.folder + "/" + file
		}
	}

	if file := strings.TrimSpace(item.ListImage); file != "" {
		return base + item.ID + "/list/" + file
	}
	return ""
}

func mapRawChannel(item rawChannel, imageBaseURL string) LiveChannel {
	logoURL := buildZee5ChannelLogoURL(item, imageBaseURL)

	return LiveChannel{
		ID:                   ChannelID(item.ID),
		RawID:                item.ID,
		Name:                 strings.TrimSpace(item.Title),
		LogoURL:              logoURL,
		Category:             MapGenresToCategory(item.Genres),
		Language:             MapLanguagesToID(item.Languages),
		IsHD:                 isChannelHD(item.Title, item.Tags),
		RequiresSubscription: strings.EqualFold(strings.TrimSpace(item.BusinessType), "premium"),
	}
}

func isChannelHD(title string, tags []string) bool {
	if hdTitlePattern.MatchString(title) {
		return true
	}
	for _, tag := range tags {
		if strings.EqualFold(strings.TrimSpace(tag), "hd") {
			return true
		}
	}
	return false
}

// MapGenresToCategory converts Zee5 genre labels to JioTV Go category IDs.
func MapGenresToCategory(genres []rawGenre) int {
	for _, g := range genres {
		name := strings.ToLower(strings.TrimSpace(g.Value))
		if name == "" {
			name = strings.ToLower(strings.TrimSpace(g.ID))
		}
		switch {
		case strings.Contains(name, "business"):
			return 16
		case strings.Contains(name, "news"):
			return 12
		case strings.Contains(name, "movie") || strings.Contains(name, "cinema"):
			return 6
		case strings.Contains(name, "kid") || strings.Contains(name, "child"):
			return 7
		case strings.Contains(name, "sport"):
			return 8
		case strings.Contains(name, "music"):
			return 13
		case strings.Contains(name, "devotional") || strings.Contains(name, "spiritual") || strings.Contains(name, "religious") || strings.Contains(name, "mytholog"):
			return 15
		case strings.Contains(name, "lifestyle") || strings.Contains(name, "food") || strings.Contains(name, "fashion"):
			return 9
		case strings.Contains(name, "infotainment") || strings.Contains(name, "documentary") || strings.Contains(name, "factual"):
			return 10
		case strings.Contains(name, "educat"):
			return 17
		case strings.Contains(name, "shop"):
			return 18
		case strings.Contains(name, "entertain") || strings.Contains(name, "drama") || strings.Contains(name, "comedy") || strings.Contains(name, "reality"):
			return 5
		}
	}
	return 5
}

// MapLanguagesToID converts Zee5 language codes to JioTV Go language IDs.
func MapLanguagesToID(languages []string) int {
	for _, lang := range languages {
		switch strings.ToLower(strings.TrimSpace(lang)) {
		case "hi", "hindi":
			return 1
		case "mr", "marathi":
			return 2
		case "pa", "punjabi":
			return 3
		case "ur", "urdu":
			return 4
		case "bn", "bengali":
			return 5
		case "en", "english":
			return 6
		case "ml", "malayalam":
			return 7
		case "ta", "tamil":
			return 8
		case "gu", "gujarati":
			return 9
		case "or", "odia", "oriya":
			return 10
		case "te", "telugu":
			return 11
		case "hr", "bho", "bhojpuri":
			return 12
		case "kn", "kannada":
			return 13
		case "as", "assamese":
			return 14
		case "ne", "nepali":
			return 15
		case "fr", "french":
			return 16
		}
	}
	return 18
}

// LivePlaybackURL resolves the signed upstream HLS manifest URL for a Zee5 channel.
func (c *Client) LivePlaybackURL(channelID string) (string, error) {
	rawID := strings.TrimSpace(RawChannelID(channelID))
	if rawID == "" {
		return "", &APIError{Message: "channel ID cannot be empty"}
	}

	return c.resolveAndroidPlayback(rawID, true)
}

// LivePlaybackURL resolves the signed upstream HLS manifest URL using the shared default client.
func LivePlaybackURL(channelID string) (string, error) {
	return defaultClient.LivePlaybackURL(channelID)
}

func buildAndroidDeviceCapabilities(deviceID string) ([]byte, error) {
	return json.Marshal(map[string]any{
		"schema_version":   "1",
		"os_name":          "Android OS",
		"os_version":       "16",
		"platform_name":    "android",
		"platform_version": "36",
		"device_name":      "Nothing A015",
		"app_device_id":    deviceID,
		"app_name":         "android_app",
		"app_version":      "39.65.2",
		"player_capability": map[string][]string{
			"audio_channel": {"STEREO"},
			"video_codec":   {"H264", "HEVC"},
			"container":     {"FMP4", "MATROSKA", "TS", "WEBM"},
			"package":       {"DASH", "HLS", "MSS"},
			"resolution":    {"SD", "HD", "FHD"},
			"dynamic_range": {"SDR"},
		},
		"security_capability": map[string][]string{
			"drm_encryption":          {"WIDEVINE_AES_CBCS", "WIDEVINE_AES_CTR"},
			"widevine_security_level": {"L3"},
			"hdcp_version":            {"Unprotected"},
		},
	})
}

func (c *Client) resolveAndroidPlayback(rawID string, allowRetry bool) (string, error) {
	platformToken, err := c.GetPlatformToken()
	if err != nil {
		return "", err
	}

	deviceID := c.GetDeviceID()
	userType := "guest"
	accessToken := ""

	if creds, credErr := GetCredentials(); credErr == nil && creds != nil && creds.AccessToken != "" {
		if refreshErr := c.EnsureFreshTokens(); refreshErr != nil {
			pkgUtils.SafeLogf("zee5 token refresh warning before playback: %v", refreshErr)
		} else if latest, getErr := GetCredentials(); getErr == nil {
			creds = latest
		}
		accessToken = creds.AccessToken
		userType = resolveUserTypeFromJWT(accessToken)
	}

	ddPayload, err := buildAndroidDeviceCapabilities(deviceID)
	if err != nil {
		return "", fmt.Errorf("failed to marshal zee5 device capabilities: %w", err)
	}

	// Authorization must only be sent in the HTTP header; including it in the JSON body causes 401 Invalid Token.
	reqBody, err := json.Marshal(map[string]string{
		"x-access-token":   platformToken,
		"X-Z5-Guest-Token": deviceID,
		"x-dd-token":       base64.StdEncoding.EncodeToString(ddPayload),
	})
	if err != nil {
		return "", fmt.Errorf("failed to marshal zee5 playback request: %w", err)
	}

	query := url.Values{}
	query.Set("channel_id", rawID)
	query.Set("device_id", deviceID)
	query.Set("platform_name", headers.PlatformAndroidMobile)
	query.Set("translation", "en")
	query.Set("user_language", "en")
	query.Set("country", "IN")
	query.Set("state", "")
	query.Set("app_version", "39.65.2")
	query.Set("user_type", userType)
	query.Set("check_parental_control", "false")
	query.Set("version", "15")

	targetURL := c.Endpoints.SinglePlaybackURL
	if strings.Contains(targetURL, "?") {
		targetURL += "&" + query.Encode()
	} else {
		targetURL += "?" + query.Encode()
	}

	reqHeaders := map[string]string{
		headers.Accept: headers.AcceptJSON,
	}
	if accessToken != "" {
		reqHeaders[headers.Authorization] = "Bearer " + accessToken
	}

	status, body, reqErr := c.doRequest(fasthttp.MethodPost, targetURL, reqBody, reqHeaders, headers.ContentTypeJSON)
	if reqErr != nil {
		return "", fmt.Errorf("failed to request zee5 playback URL: %w", reqErr)
	}

	var parsed spapiResponse
	_ = json.Unmarshal(body, &parsed)

	if status == fasthttp.StatusUnauthorized || parsed.ErrorCode != "" {
		if allowRetry && strings.Contains(strings.ToLower(parsed.ErrorMsg), "token") {
			c.invalidatePlatformToken()
			if accessToken != "" {
				_ = c.ForceRefreshTokens()
			}
			return c.resolveAndroidPlayback(rawID, false)
		}

		msgLower := strings.ToLower(parsed.ErrorMsg)
		if parsed.ErrorCode == "3804" || strings.Contains(msgLower, "subscription") || strings.Contains(msgLower, "purchase") {
			return "", &APIError{
				StatusCode: status,
				Code:       parsed.ErrorCode,
				Message:    parsed.ErrorMsg,
				Err:        ErrSubscriptionRequired,
			}
		}
		if accessToken == "" && (status == fasthttp.StatusUnauthorized || status == fasthttp.StatusForbidden) {
			return "", &APIError{
				StatusCode: status,
				Code:       parsed.ErrorCode,
				Message:    parsed.ErrorMsg,
				Err:        ErrAuthRequired,
			}
		}
		if status != fasthttp.StatusOK || parsed.ErrorCode != "" {
			return "", &APIError{
				StatusCode: status,
				Code:       parsed.ErrorCode,
				Message:    parsed.ErrorMsg,
			}
		}
	}

	if status != fasthttp.StatusOK {
		return "", extractAPIError(status, body)
	}

	streamURL := strings.TrimSpace(parsed.KeyOsDetails.VideoToken)
	if streamURL == "" {
		candidate := strings.TrimSpace(parsed.AssetDetails.HLSURL)
		if strings.HasPrefix(candidate, "http://") || strings.HasPrefix(candidate, "https://") {
			streamURL = candidate
		}
	}
	if streamURL == "" {
		return "", &APIError{
			StatusCode: status,
			Message:    "zee5 playback response did not return an HLS stream URL",
		}
	}

	return streamURL, nil
}

func resolveUserTypeFromJWT(accessToken string) string {
	claims, err := parseJWTClaims(accessToken)
	if err == nil {
		if rawType, ok := claims["user_type"].(string); ok && strings.TrimSpace(rawType) != "" {
			return strings.ToLower(strings.TrimSpace(rawType))
		}
	}
	return "registered"
}
