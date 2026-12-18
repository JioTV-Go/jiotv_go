package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/proxy"
	"github.com/jiotv-go/jiotv_go/v3/internal/constants/headers"
	internalUtils "github.com/jiotv-go/jiotv_go/v3/internal/utils"
	"github.com/jiotv-go/jiotv_go/v3/pkg/jiohotstar"
	"github.com/jiotv-go/jiotv_go/v3/pkg/secureurl"
	"github.com/jiotv-go/jiotv_go/v3/pkg/utils"
	"github.com/valyala/fasthttp"
)

type jioHotstarSendOTPRequest struct {
	Phone      string `json:"phone"`
	Number     string `json:"number"`
	Identifier string `json:"identifier"`
}

func (r *jioHotstarSendOTPRequest) resolvePhone() string {
	for _, candidate := range []string{r.Phone, r.Number, r.Identifier} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

type jioHotstarVerifyOTPRequest struct {
	Phone      string `json:"phone"`
	Number     string `json:"number"`
	Identifier string `json:"identifier"`
	OTP        string `json:"otp"`
}

func (r *jioHotstarVerifyOTPRequest) resolvePhone() string {
	for _, candidate := range []string{r.Phone, r.Number, r.Identifier} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

var (
	jioHotstarSendOTPFunc      = jiohotstar.SendOTP
	jioHotstarVerifyOTPFunc    = jiohotstar.VerifyOTP
	jioHotstarLogoutDeviceFunc = jiohotstar.LogoutRestrictedDevice
	jioHotstarLogoutFunc       = jiohotstar.Logout
	jioHotstarResolveAssetFunc = jiohotstar.ResolvePlaybackAsset
	jioHotstarResolveClearFunc = jiohotstar.ResolveClearPlaybackAsset
	jioHotstarLivePlaybackFunc = jiohotstar.LivePlaybackURL
	jioHotstarProxyHTTPClient  *fasthttp.Client
)

type jioHotstarLogoutDeviceRequest struct {
	SessionID string `json:"session_id"`
	DeviceID  string `json:"device_id"`
}

func getJioHotstarProxyClient() *fasthttp.Client {
	if jioHotstarProxyHTTPClient != nil {
		return jioHotstarProxyHTTPClient
	}
	if TV != nil && TV.Client != nil {
		return TV.Client
	}
	jioHotstarProxyHTTPClient = utils.GetRequestClient()
	return jioHotstarProxyHTTPClient
}

// JioHotstarSendOTPHandler initiates JioHotstar mobile OTP login without altering JioTV or Zee5 auth state.
func JioHotstarSendOTPHandler(c *fiber.Ctx) error {
	formBody := new(jioHotstarSendOTPRequest)
	if err := c.BodyParser(formBody); err != nil {
		utils.SafeLogf("Invalid JioHotstar sendOTP payload: %v", err)
		return internalUtils.BadRequestError(c, "Invalid JSON")
	}

	phone := formBody.resolvePhone()
	if err := internalUtils.CheckFieldExist(c, "Mobile number", phone != ""); err != nil {
		return err
	}

	if err := jioHotstarSendOTPFunc(phone); err != nil {
		utils.SafeLogf("JioHotstar sendOTP error: %v", err)
		if errors.Is(err, jiohotstar.ErrInvalidPhone) {
			return internalUtils.BadRequestError(c, err.Error())
		}
		var apiErr *jiohotstar.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 {
			return internalUtils.ErrorResponse(c, apiErr.StatusCode, apiErr.Error())
		}
		return internalUtils.InternalServerError(c, err)
	}

	return c.JSON(fiber.Map{
		"status":  true,
		"message": "OTP sent successfully",
	})
}

// JioHotstarVerifyOTPHandler verifies a JioHotstar OTP and persists the session independently of JioTV and Zee5.
func JioHotstarVerifyOTPHandler(c *fiber.Ctx) error {
	formBody := new(jioHotstarVerifyOTPRequest)
	if err := c.BodyParser(formBody); err != nil {
		utils.SafeLogf("Invalid JioHotstar verifyOTP payload: %v", err)
		return internalUtils.BadRequestError(c, "Invalid JSON")
	}

	phone := formBody.resolvePhone()
	if err := internalUtils.CheckFieldExist(c, "Mobile number", phone != ""); err != nil {
		return err
	}

	otp := strings.TrimSpace(formBody.OTP)
	if err := internalUtils.CheckFieldExist(c, "OTP", otp != ""); err != nil {
		return err
	}

	creds, err := jioHotstarVerifyOTPFunc(phone, otp)
	if err != nil {
		utils.SafeLogf("JioHotstar verifyOTP error: %v", err)
		return respondJioHotstarAuthError(c, err, fiber.StatusUnauthorized)
	}

	return c.JSON(fiber.Map{
		"status": true,
		"phone":  creds.Phone,
	})
}

func respondJioHotstarAuthError(c *fiber.Ctx, err error, fallbackStatus int) error {
	if errors.Is(err, jiohotstar.ErrInvalidPhone) {
		return internalUtils.BadRequestError(c, err.Error())
	}
	var limitErr *jiohotstar.DeviceLimitError
	if errors.As(err, &limitErr) {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"status":       false,
			"device_limit": true,
			"message":      limitErr.Error(),
			"devices":      limitErr.Devices,
		})
	}
	var apiErr *jiohotstar.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 {
		return internalUtils.ErrorResponse(c, apiErr.StatusCode, apiErr.Error())
	}
	return internalUtils.ErrorResponse(c, fallbackStatus, err)
}

// JioHotstarLogoutDeviceHandler logs out a user-selected logged-in device during JioHotstar device-limit login.
func JioHotstarLogoutDeviceHandler(c *fiber.Ctx) error {
	formBody := new(jioHotstarLogoutDeviceRequest)
	if err := c.BodyParser(formBody); err != nil {
		utils.SafeLogf("Invalid JioHotstar logoutDevice payload: %v", err)
		return internalUtils.BadRequestError(c, "Invalid JSON")
	}

	sessionID := strings.TrimSpace(formBody.SessionID)
	deviceID := strings.TrimSpace(formBody.DeviceID)
	if err := internalUtils.CheckFieldExist(c, "Session or Device ID", sessionID != "" || deviceID != ""); err != nil {
		return err
	}

	creds, err := jioHotstarLogoutDeviceFunc(sessionID, deviceID)
	if err != nil {
		utils.SafeLogf("JioHotstar logoutDevice error: %v", err)
		return respondJioHotstarAuthError(c, err, fiber.StatusUnauthorized)
	}

	return c.JSON(fiber.Map{
		"status": true,
		"phone":  creds.Phone,
	})
}

// JioHotstarLogoutHandler clears persisted JioHotstar credentials without signing out of JioTV or Zee5.
func JioHotstarLogoutHandler(c *fiber.Ctx) error {
	if !isLogoutDisabled {
		if err := jioHotstarLogoutFunc(); err != nil {
			utils.SafeLogf("JioHotstar logout error: %v", err)
			return internalUtils.InternalServerError(c, "Internal server error")
		}
	}
	return c.Redirect("/", fiber.StatusFound)
}

func resolveJioHotstarStreamAsset(id string) (*jiohotstar.PlaybackAsset, error) {
	if jioHotstarResolveAssetFunc != nil {
		return jioHotstarResolveAssetFunc(id)
	}
	u, err := jioHotstarLivePlaybackFunc(id)
	if err != nil {
		return nil, err
	}
	return &jiohotstar.PlaybackAsset{URL: u}, nil
}

func renderJioHotstarPlayer(c *fiber.Ctx, id, quality string) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	asset, err := resolveJioHotstarStreamAsset(id)
	if err != nil || asset == nil || !asset.IsDRM || strings.TrimSpace(asset.LicenseURL) == "" {
		return c.Render("views/player_hls", fiber.Map{
			"play_url": utils.BuildHLSPlayURL(quality, id),
		})
	}

	encMPD, encErr := secureurl.EncryptURL(asset.URL)
	if encErr != nil {
		return internalUtils.ForbiddenError(c, encErr)
	}
	encLic, licErr := secureurl.EncryptURL(asset.LicenseURL)
	if licErr != nil {
		return internalUtils.ForbiddenError(c, licErr)
	}

	escapedID := url.QueryEscape(id)
	return c.Render("views/player_drm", fiber.Map{
		"play_url":                "/jiohotstar/render.mpd?auth=" + url.QueryEscape(encMPD) + "&channel_key_id=" + escapedID,
		"license_url":             "/jiohotstar/drm?auth=" + url.QueryEscape(encLic) + "&channel_key_id=" + escapedID,
		"channel_host":            "",
		"channel_path":            "",
		"hls_fallback_url":        "",
		"hls_player_fallback_url": "",
		"player_mode":             "hd",
	})
}

func liveJioHotstarRedirect(c *fiber.Ctx, id, quality string) error {
	var asset *jiohotstar.PlaybackAsset
	var err error
	if EnableDRM {
		asset, err = resolveJioHotstarStreamAsset(id)
	} else {
		asset, err = jioHotstarResolveClearFunc(id)
	}
	if err != nil {
		utils.SafeLogf("JioHotstar live playback lookup failed for %s: %v", id, err)
		if errors.Is(err, jiohotstar.ErrSubscriptionRequired) {
			return internalUtils.ErrorResponse(c, fiber.StatusForbidden, "JioHotstar subscription required to play this channel")
		}
		if errors.Is(err, jiohotstar.ErrAuthRequired) {
			return internalUtils.ErrorResponse(c, fiber.StatusUnauthorized, "Sign in with JioHotstar to play this channel")
		}
		var apiErr *jiohotstar.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == fiber.StatusNotFound {
			return internalUtils.NotFoundError(c, apiErr.Message)
		}
		return internalUtils.InternalServerError(c, err)
	}
	if asset == nil || (!EnableDRM && asset.IsDRM) {
		return internalUtils.NotFoundError(c, "No compatible JioHotstar stream available")
	}

	codedURL, err := secureurl.EncryptURL(asset.URL)
	if err != nil {
		utils.SafeLogf("JioHotstar URL encryption failed for %s: %v", id, err)
		return internalUtils.ForbiddenError(c, err)
	}

	targetRoute := "/jiohotstar/render.m3u8"
	if asset.IsDRM {
		targetRoute = "/jiohotstar/render.mpd"
	}
	redirectURL := targetRoute + "?auth=" + url.QueryEscape(codedURL) + "&channel_key_id=" + url.QueryEscape(id)
	if strings.TrimSpace(quality) != "" {
		redirectURL += "&q=" + url.QueryEscape(quality)
	}
	return c.Redirect(redirectURL, fiber.StatusFound)
}

func extractHeaderCookies(respHeader *fasthttp.ResponseHeader) map[string]string {
	out := make(map[string]string)
	respHeader.VisitAllCookie(func(key, value []byte) {
		var parsed fasthttp.Cookie
		if err := parsed.ParseBytes(value); err == nil {
			name := strings.TrimSpace(string(parsed.Key()))
			if name != "" {
				out[name] = string(parsed.Value())
			}
		}
	})
	return out
}

// JioHotstarRenderHandler fetches a JioHotstar HLS manifest, stores CDN hdntl cookies, and rewrites playlist/segment URLs cleanly.
func JioHotstarRenderHandler(c *fiber.Ctx) error {
	channelID := c.Query("channel_key_id")
	if err := internalUtils.ValidateRequiredParam("channel_key_id", channelID); err != nil {
		return internalUtils.BadRequestError(c, err.Error())
	}

	decodedURL, err := internalUtils.DecryptURLParam("auth", c.Query("auth"))
	if err != nil {
		return internalUtils.BadRequestError(c, err.Error())
	}

	req := fasthttp.AcquireRequest()
	defer fasthttp.ReleaseRequest(req)
	resp := fasthttp.AcquireResponse()
	defer fasthttp.ReleaseResponse(resp)

	req.SetRequestURI(decodedURL)
	req.Header.SetMethod(fasthttp.MethodGet)
	req.Header.SetUserAgent(headers.JioHotstarUserAgent)
	req.Header.Set(headers.Origin, headers.JioHotstarOrigin)
	req.Header.Set(headers.Referer, headers.JioHotstarCDNReferer)
	req.Header.Set(headers.Accept, "*/*")
	if cdnCookie := jiohotstar.GetCDNCookieHeader(channelID, decodedURL); cdnCookie != "" {
		req.Header.Set(fasthttp.HeaderCookie, cdnCookie)
	}

	client := getJioHotstarProxyClient()
	if err := client.DoRedirects(req, resp, 5); err != nil {
		utils.SafeLogf("JioHotstar manifest proxy error for %s: %v", channelID, err)
		return internalUtils.InternalServerError(c, err)
	}

	effectiveURL := req.URI().String()
	if cookies := extractHeaderCookies(&resp.Header); len(cookies) > 0 {
		jiohotstar.RecordCDNCookies(channelID, effectiveURL, cookies)
	}

	statusCode := resp.StatusCode()
	body := decodeResponseBody(resp)
	if statusCode != fasthttp.StatusOK {
		c.Set(fiber.HeaderContentType, string(resp.Header.ContentType()))
		c.Response().Header.Del(fiber.HeaderServer)
		return c.Status(statusCode).Send(body)
	}

	rewritten, err := RewriteJioHotstarM3U8(string(body), effectiveURL, channelID)
	if err != nil {
		utils.SafeLogf("JioHotstar M3U8 rewrite error for %s: %v", channelID, err)
		return internalUtils.InternalServerError(c, err)
	}

	c.Set(fiber.HeaderContentType, "application/vnd.apple.mpegurl")
	c.Response().Header.Del(fiber.HeaderServer)
	internalUtils.SetMustRevalidateHeader(c, 3)
	return c.Status(fasthttp.StatusOK).SendString(rewritten)
}

// JioHotstarRenderSegmentHandler proxies JioHotstar HLS segments and map/key chunks using captured CDN cookies.
func JioHotstarRenderSegmentHandler(c *fiber.Ctx) error {
	decodedURL, err := internalUtils.DecryptURLParam("auth", c.Query("auth"))
	if err != nil {
		return internalUtils.BadRequestError(c, err.Error())
	}
	channelID := c.Query("channel_key_id")

	c.Request().Header.Set(headers.UserAgent, headers.JioHotstarUserAgent)
	c.Request().Header.Set(headers.Origin, headers.JioHotstarOrigin)
	c.Request().Header.Set(headers.Referer, headers.JioHotstarCDNReferer)
	c.Request().Header.Del(fiber.HeaderHost)
	c.Request().Header.Del(fiber.HeaderCookie)
	if cdnCookie := jiohotstar.GetCDNCookieHeader(channelID, decodedURL); cdnCookie != "" {
		c.Request().Header.Set(fiber.HeaderCookie, cdnCookie)
	}

	if err := proxy.Do(c, decodedURL, getJioHotstarProxyClient()); err != nil {
		return err
	}

	if cookies := extractHeaderCookies(&c.Response().Header); len(cookies) > 0 && channelID != "" {
		jiohotstar.RecordCDNCookies(channelID, decodedURL, cookies)
	}
	c.Response().Header.Del(fiber.HeaderServer)
	c.Response().Header.Del(fiber.HeaderSetCookie)
	return nil
}

// RewriteJioHotstarM3U8 resolves relative URIs inside a JioHotstar manifest without copying master query tokens onto child URIs.
func RewriteJioHotstarM3U8(manifest, baseURLStr, channelKeyID string) (string, error) {
	baseURL, err := url.Parse(baseURLStr)
	if err != nil {
		return "", fmt.Errorf("invalid base manifest URL %q: %w", baseURLStr, err)
	}

	escapedChannelID := url.QueryEscape(channelKeyID)

	return rewriteProviderM3U8(manifest, baseURL, func(resolved *url.URL, routeOverride string) (string, error) {
		coded, encErr := secureurl.EncryptURL(resolved.String())
		if encErr != nil {
			return "", encErr
		}

		route := routeOverride
		if route == "" {
			if strings.HasSuffix(strings.ToLower(resolved.Path), ".m3u8") {
				route = "/jiohotstar/render.m3u8"
			} else {
				route = "/jiohotstar/render.seg"
			}
		}
		return route + "?auth=" + coded + "&channel_key_id=" + escapedChannelID, nil
	}, "/jiohotstar/render.seg", "/jiohotstar/render.seg")
}

var (
	jioHotstarMPDOpenRe = regexp.MustCompile(`<MPD[^>]*>`)
	jioHotstarBaseURLRe = regexp.MustCompile(`<BaseURL>(.*?)</BaseURL>`)
	jioHotstarPeriodRe  = regexp.MustCompile(`<Period(\s+[^>]*?)?\s*\/?>`)
)

// JioHotstarMpdHandler proxies and rewrites a JioHotstar DASH MPD manifest, recording CDN hdntl cookies
// and routing media/init segments through JioHotstarDashHandler.
func JioHotstarMpdHandler(c *fiber.Ctx) error {
	channelID := c.Query("channel_key_id")
	if err := internalUtils.ValidateRequiredParam("channel_key_id", channelID); err != nil {
		return internalUtils.BadRequestError(c, err.Error())
	}

	decodedURL, err := internalUtils.DecryptURLParam("auth", c.Query("auth"))
	if err != nil {
		return internalUtils.BadRequestError(c, err.Error())
	}

	parsedURL, err := url.Parse(decodedURL)
	if err != nil {
		return internalUtils.BadRequestError(c, "Invalid JioHotstar MPD URL")
	}

	pathParts := strings.Split(parsedURL.Path, "/")
	basePath := strings.Join(pathParts[:len(pathParts)-1], "/") + "/"
	scheme := parsedURL.Scheme
	if scheme == "" {
		scheme = "https"
	}
	origin := scheme + "://" + parsedURL.Host
	encHost, err := secureurl.EncryptURLDeterministic(origin)
	if err != nil {
		return internalUtils.ForbiddenError(c, err)
	}
	encPath, err := secureurl.EncryptURLDeterministic(basePath)
	if err != nil {
		return internalUtils.ForbiddenError(c, err)
	}

	req := fasthttp.AcquireRequest()
	defer fasthttp.ReleaseRequest(req)
	resp := fasthttp.AcquireResponse()
	defer fasthttp.ReleaseResponse(resp)

	req.SetRequestURI(decodedURL)
	req.Header.SetMethod(fasthttp.MethodGet)
	req.Header.SetUserAgent(headers.JioHotstarUserAgent)
	req.Header.Set(headers.Origin, headers.JioHotstarOrigin)
	req.Header.Set(headers.Referer, headers.JioHotstarCDNReferer)
	req.Header.Set(headers.Accept, "*/*")
	if cdnCookie := jiohotstar.GetCDNCookieHeader(channelID, decodedURL); cdnCookie != "" {
		req.Header.Set(fasthttp.HeaderCookie, cdnCookie)
	}

	client := getJioHotstarProxyClient()
	if err := client.DoRedirects(req, resp, 5); err != nil {
		utils.SafeLogf("JioHotstar MPD proxy error for %s: %v", channelID, err)
		return internalUtils.InternalServerError(c, err)
	}

	effectiveURL := req.URI().String()
	if cookies := extractHeaderCookies(&resp.Header); len(cookies) > 0 {
		jiohotstar.RecordCDNCookies(channelID, effectiveURL, cookies)
	}

	statusCode := resp.StatusCode()
	resBody := decodeResponseBody(resp)
	if statusCode != fasthttp.StatusOK {
		c.Set(fiber.HeaderContentType, string(resp.Header.ContentType()))
		c.Response().Header.Del(fiber.HeaderServer)
		return c.Status(statusCode).Send(resBody)
	}

	if pt, ok := extractPublishTime(resBody); ok {
		recordCdnPublishTime(pt)
	}

	localServerURL := c.Protocol() + "://" + c.Hostname()
	if !bytes.Contains(resBody, []byte("<UTCTiming")) {
		utcTiming := fmt.Sprintf(
			`<UTCTiming schemeIdUri="urn:mpeg:dash:utc:http-xsdate:2014" value="%s/dashtime"/>`,
			localServerURL,
		)
		resBody = jioHotstarMPDOpenRe.ReplaceAllFunc(resBody, func(match []byte) []byte {
			return append(append([]byte{}, match...), []byte(utcTiming)...)
		})
	}

	dashBaseURL := fmt.Sprintf("/jiohotstar/render.dash/host/%s/path/%s/ch/%s",
		url.PathEscape(encHost), url.PathEscape(encPath), url.PathEscape(channelID))
	if jioHotstarBaseURLRe.Match(resBody) {
		resBody = jioHotstarBaseURLRe.ReplaceAllFunc(resBody, func(_ []byte) []byte {
			return []byte(fmt.Sprintf("<BaseURL>%s/</BaseURL>", dashBaseURL))
		})
	} else {
		resBody = jioHotstarPeriodRe.ReplaceAllFunc(resBody, func(match []byte) []byte {
			return []byte(fmt.Sprintf("%s\n<BaseURL>%s/</BaseURL>", match, dashBaseURL))
		})
	}

	c.Set(fiber.HeaderContentType, "application/dash+xml")
	c.Response().Header.Del(fiber.HeaderServer)
	internalUtils.SetMustRevalidateHeader(c, 3)
	return c.Status(fasthttp.StatusOK).Send(resBody)
}

// JioHotstarDashHandler proxies DASH init and media segments for JioHotstar Widevine streams using stored CDN cookies.
func JioHotstarDashHandler(c *fiber.Ctx) error {
	requestPath := string(c.Request().URI().Path())
	requestQuery := string(c.Request().URI().QueryString())

	const prefix = "/jiohotstar/render.dash/host/"
	if !strings.HasPrefix(requestPath, prefix) {
		return internalUtils.BadRequestError(c, "Invalid JioHotstar DASH segment path")
	}
	trimmed := strings.TrimPrefix(requestPath, prefix)
	parts := strings.SplitN(trimmed, "/path/", 2)
	if len(parts) != 2 {
		return internalUtils.BadRequestError(c, "Missing DASH path parameter")
	}
	encHost := parts[0]
	chParts := strings.SplitN(parts[1], "/ch/", 2)
	if len(chParts) != 2 {
		return internalUtils.BadRequestError(c, "Missing channel parameter in DASH path")
	}
	encPath := chParts[0]
	restParts := strings.SplitN(chParts[1], "/", 2)
	channelID, _ := url.PathUnescape(restParts[0])
	relPath := "/"
	if len(restParts) == 2 && restParts[1] != "" {
		relPath = "/" + restParts[1]
	}

	proxyHost, err := secureurl.DecryptURL(encHost)
	if err != nil {
		return internalUtils.ForbiddenError(c, err)
	}
	proxyPath, err := secureurl.DecryptURL(encPath)
	if err != nil {
		return internalUtils.ForbiddenError(c, err)
	}

	proxyPath = strings.TrimSuffix(proxyPath, "/")
	proxyURI := relPath
	if requestQuery != "" {
		proxyURI += "?" + requestQuery
	}
	if !strings.HasPrefix(proxyHost, "http://") && !strings.HasPrefix(proxyHost, "https://") {
		proxyHost = "https://" + proxyHost
	}
	targetURL := fmt.Sprintf("%s%s%s", proxyHost, proxyPath, proxyURI)

	c.Request().Header.Set(headers.UserAgent, headers.JioHotstarUserAgent)
	c.Request().Header.Set(headers.Origin, headers.JioHotstarOrigin)
	c.Request().Header.Set(headers.Referer, headers.JioHotstarCDNReferer)
	c.Request().Header.Del(fiber.HeaderHost)
	c.Request().Header.Del(fiber.HeaderCookie)
	if cdnCookie := jiohotstar.GetCDNCookieHeader(channelID, targetURL); cdnCookie != "" {
		c.Request().Header.Set(fiber.HeaderCookie, cdnCookie)
	}

	if err := proxy.Do(c, targetURL, getJioHotstarProxyClient()); err != nil {
		return err
	}

	if cookies := extractHeaderCookies(&c.Response().Header); len(cookies) > 0 && channelID != "" {
		jiohotstar.RecordCDNCookies(channelID, targetURL, cookies)
	}
	c.Response().Header.Del(fiber.HeaderServer)
	c.Response().Header.Del(fiber.HeaderSetCookie)
	return nil
}

// JioHotstarDRMKeyHandler proxies Widevine license challenge POST requests for JioHotstar protected streams.
func JioHotstarDRMKeyHandler(c *fiber.Ctx) error {
	decodedURL, err := internalUtils.DecryptURLParam("auth", c.Query("auth"))
	if err != nil {
		return internalUtils.BadRequestError(c, err.Error())
	}

	c.Request().Header.Set(headers.UserAgent, headers.JioHotstarUserAgent)
	c.Request().Header.Set(headers.Origin, headers.JioHotstarOrigin)
	c.Request().Header.Set(headers.Referer, headers.JioHotstarCDNReferer)
	c.Request().Header.Set(headers.ContentType, "application/octet-stream")
	c.Request().Header.Del(fiber.HeaderHost)
	c.Request().Header.Del("Accept")
	c.Request().Header.Del(fiber.HeaderCookie)

	if err := proxy.Do(c, decodedURL, getJioHotstarProxyClient()); err != nil {
		return err
	}

	c.Response().Header.Del(fiber.HeaderServer)
	c.Response().Header.Del(fiber.HeaderSetCookie)
	return nil
}
