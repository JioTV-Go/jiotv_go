package handlers

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/proxy"
	"github.com/jiotv-go/jiotv_go/v3/internal/constants/headers"
	internalUtils "github.com/jiotv-go/jiotv_go/v3/internal/utils"
	"github.com/jiotv-go/jiotv_go/v3/pkg/secureurl"
	"github.com/jiotv-go/jiotv_go/v3/pkg/utils"
	"github.com/jiotv-go/jiotv_go/v3/pkg/zee5"
	"github.com/valyala/fasthttp"
)

type zee5SendOTPRequest struct {
	Identifier string `json:"identifier"`
	Number     string `json:"number"`
	Email      string `json:"email"`
}

func (r *zee5SendOTPRequest) resolveIdentifier() string {
	for _, candidate := range []string{r.Identifier, r.Number, r.Email} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

type zee5VerifyOTPRequest struct {
	Identifier string `json:"identifier"`
	Number     string `json:"number"`
	Email      string `json:"email"`
	OTP        string `json:"otp"`
}

func (r *zee5VerifyOTPRequest) resolveIdentifier() string {
	for _, candidate := range []string{r.Identifier, r.Number, r.Email} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

var (
	zee5SendOTPFunc      = zee5.SendOTP
	zee5VerifyOTPFunc    = zee5.VerifyOTP
	zee5LogoutFunc       = zee5.Logout
	zee5LivePlaybackFunc = zee5.LivePlaybackURL
	zee5FetchEPGFunc     = zee5.FetchChannelEPG
	zee5ProxyHTTPClient  *fasthttp.Client
	zee5URIAttrPattern   = regexp.MustCompile(`URI="([^"]+)"`)
)

func getZee5ProxyClient() *fasthttp.Client {
	if zee5ProxyHTTPClient != nil {
		return zee5ProxyHTTPClient
	}
	if TV != nil && TV.Client != nil {
		return TV.Client
	}
	zee5ProxyHTTPClient = utils.GetRequestClient()
	return zee5ProxyHTTPClient
}

// Zee5SendOTPHandler sends a Zee5 verification OTP to a mobile number or email address.
func Zee5SendOTPHandler(c *fiber.Ctx) error {
	formBody := new(zee5SendOTPRequest)
	if err := c.BodyParser(formBody); err != nil {
		utils.SafeLogf("Invalid Zee5 sendOTP payload: %v", err)
		return internalUtils.BadRequestError(c, "Invalid JSON")
	}

	identifier := formBody.resolveIdentifier()
	if err := internalUtils.CheckFieldExist(c, "Mobile number or email", identifier != ""); err != nil {
		return err
	}

	if err := zee5SendOTPFunc(identifier); err != nil {
		utils.SafeLogf("Zee5 sendOTP error: %v", err)
		if errors.Is(err, zee5.ErrInvalidIdentifier) {
			return internalUtils.BadRequestError(c, err.Error())
		}
		return internalUtils.InternalServerError(c, err)
	}

	return c.JSON(fiber.Map{
		"status":  true,
		"message": "OTP sent successfully",
	})
}

// Zee5VerifyOTPHandler verifies a Zee5 OTP and stores credentials independently of JioTV login.
func Zee5VerifyOTPHandler(c *fiber.Ctx) error {
	formBody := new(zee5VerifyOTPRequest)
	if err := c.BodyParser(formBody); err != nil {
		utils.SafeLogf("Invalid Zee5 verifyOTP payload: %v", err)
		return internalUtils.BadRequestError(c, "Invalid JSON")
	}

	identifier := formBody.resolveIdentifier()
	if err := internalUtils.CheckFieldExist(c, "Mobile number or email", identifier != ""); err != nil {
		return err
	}

	otp := strings.TrimSpace(formBody.OTP)
	if err := internalUtils.CheckFieldExist(c, "OTP", otp != ""); err != nil {
		return err
	}

	creds, err := zee5VerifyOTPFunc(identifier, otp)
	if err != nil {
		utils.SafeLogf("Zee5 verifyOTP error: %v", err)
		if errors.Is(err, zee5.ErrInvalidIdentifier) {
			return internalUtils.BadRequestError(c, err.Error())
		}
		var apiErr *zee5.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 {
			return internalUtils.ErrorResponse(c, apiErr.StatusCode, apiErr.Error())
		}
		return internalUtils.ErrorResponse(c, fiber.StatusUnauthorized, err)
	}

	return c.JSON(fiber.Map{
		"status":     true,
		"identifier": creds.LoginIdentifier,
	})
}

// Zee5LogoutHandler clears persisted Zee5 credentials without signing out of JioTV.
func Zee5LogoutHandler(c *fiber.Ctx) error {
	if !isLogoutDisabled {
		if err := zee5LogoutFunc(); err != nil {
			utils.SafeLogf("Zee5 logout error: %v", err)
			return internalUtils.InternalServerError(c, "Internal server error")
		}
	}
	return c.Redirect("/", fiber.StatusFound)
}

func liveZee5Redirect(c *fiber.Ctx, id, quality string) error {
	liveURL, err := zee5LivePlaybackFunc(id)
	if err != nil {
		utils.SafeLogf("Zee5 live playback lookup failed for %s: %v", id, err)
		if errors.Is(err, zee5.ErrSubscriptionRequired) {
			return internalUtils.ErrorResponse(c, fiber.StatusForbidden, "Zee5 subscription required to play this channel")
		}
		if errors.Is(err, zee5.ErrAuthRequired) {
			return internalUtils.ErrorResponse(c, fiber.StatusUnauthorized, "Sign in with Zee5 to play this channel")
		}
		return internalUtils.InternalServerError(c, err)
	}

	codedURL, err := secureurl.EncryptURL(liveURL)
	if err != nil {
		utils.SafeLogf("Zee5 URL encryption failed for %s: %v", id, err)
		return internalUtils.ForbiddenError(c, err)
	}

	redirectURL := "/zee5/render.m3u8?auth=" + codedURL + "&channel_key_id=" + url.QueryEscape(id)
	if quality != "" {
		redirectURL += "&q=" + url.QueryEscape(quality)
	}
	return c.Redirect(redirectURL, fiber.StatusFound)
}

func decodeResponseBody(resp *fasthttp.Response) []byte {
	body := resp.Body()
	if strings.EqualFold(string(resp.Header.Peek(fiber.HeaderContentEncoding)), "gzip") {
		if unzipped, gunzipErr := resp.BodyUncompressed(); gunzipErr == nil {
			body = unzipped
		}
	}
	return body
}

// Zee5RenderHandler fetches a Zee5 HLS manifest and rewrites its playlist, map, key, and segment URIs through local proxy routes.
func Zee5RenderHandler(c *fiber.Ctx) error {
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
	req.Header.SetUserAgent(headers.Zee5AndroidUserAgent)
	req.Header.Set(headers.Accept, "*/*")

	client := getZee5ProxyClient()
	if err := client.DoRedirects(req, resp, 5); err != nil {
		utils.SafeLogf("Zee5 manifest proxy error for %s: %v", channelID, err)
		return internalUtils.InternalServerError(c, err)
	}

	statusCode := resp.StatusCode()
	body := decodeResponseBody(resp)

	if statusCode != fasthttp.StatusOK {
		c.Set(fiber.HeaderContentType, string(resp.Header.ContentType()))
		c.Response().Header.Del(fiber.HeaderServer)
		return c.Status(statusCode).Send(body)
	}

	effectiveURL := req.URI().String()
	rewritten, err := RewriteZee5M3U8(string(body), effectiveURL, channelID)
	if err != nil {
		utils.SafeLogf("Zee5 M3U8 rewrite error for %s: %v", channelID, err)
		return internalUtils.InternalServerError(c, err)
	}

	c.Set(fiber.HeaderContentType, "application/vnd.apple.mpegurl")
	c.Response().Header.Del(fiber.HeaderServer)
	internalUtils.SetMustRevalidateHeader(c, 3)
	return c.Status(fasthttp.StatusOK).SendString(rewritten)
}

// Zee5RenderSegmentHandler proxies Zee5 HLS segments and fMP4 initialization chunks with required Zee5 CDN headers.
func Zee5RenderSegmentHandler(c *fiber.Ctx) error {
	return proxyZee5Asset(c)
}

// Zee5RenderKeyHandler proxies Zee5 HLS encryption keys with required Zee5 CDN headers.
func Zee5RenderKeyHandler(c *fiber.Ctx) error {
	return proxyZee5Asset(c)
}

func proxyZee5Asset(c *fiber.Ctx) error {
	decodedURL, err := internalUtils.DecryptURLParam("auth", c.Query("auth"))
	if err != nil {
		return internalUtils.BadRequestError(c, err.Error())
	}

	c.Request().Header.Set(headers.UserAgent, headers.Zee5AndroidUserAgent)
	c.Request().Header.Del(headers.Origin)
	c.Request().Header.Del(headers.Referer)
	c.Request().Header.Del(fiber.HeaderCookie)
	c.Request().Header.Del(fiber.HeaderHost)

	if err := proxy.Do(c, decodedURL, getZee5ProxyClient()); err != nil {
		return err
	}
	c.Response().Header.Del(fiber.HeaderServer)
	c.Response().Header.Del(fiber.HeaderSetCookie)
	return nil
}

// RewriteZee5M3U8 resolves relative references inside a Zee5 HLS manifest and encrypts upstream URIs into local proxy routes.
func RewriteZee5M3U8(manifest, baseURLStr, channelKeyID string) (string, error) {
	baseURL, err := url.Parse(baseURLStr)
	if err != nil {
		return "", fmt.Errorf("invalid base manifest URL %q: %w", baseURLStr, err)
	}

	escapedChannelID := url.QueryEscape(channelKeyID)

	return rewriteProviderM3U8(manifest, baseURL, func(resolved *url.URL, routeOverride string) (string, error) {
		if resolved.RawQuery == "" && !strings.Contains(resolved.Path, "hdntl=") {
			if strings.Contains(baseURL.RawQuery, "hdntl=") || strings.Contains(baseURL.RawQuery, "hdnts=") {
				resolved.RawQuery = baseURL.RawQuery
			}
		}

		coded, encErr := secureurl.EncryptURL(resolved.String())
		if encErr != nil {
			return "", encErr
		}

		route := routeOverride
		if route == "" {
			lowerPath := strings.ToLower(resolved.Path)
			switch {
			case strings.HasSuffix(lowerPath, ".m3u8"):
				route = "/zee5/render.m3u8"
			case strings.HasSuffix(lowerPath, ".key") || strings.HasSuffix(lowerPath, ".pkey"):
				route = "/zee5/render.key"
			default:
				route = "/zee5/render.seg"
			}
		}
		return route + "?auth=" + coded + "&channel_key_id=" + escapedChannelID, nil
	}, "/zee5/render.key", "/zee5/render.seg")
}

func rewriteProviderM3U8(
	manifest string,
	baseURL *url.URL,
	buildProxyURL func(resolved *url.URL, routeOverride string) (string, error),
	keyRoute string,
	mapRoute string,
) (string, error) {
	lines := strings.Split(manifest, "\n")

	rewriteURI := func(rawRef string, routeOverride string) (string, error) {
		refURL, parseErr := url.Parse(strings.TrimSpace(rawRef))
		if parseErr != nil {
			return rawRef, nil
		}
		resolved := baseURL.ResolveReference(refURL)
		return buildProxyURL(resolved, routeOverride)
	}

	for i, rawLine := range lines {
		hasCR := strings.HasSuffix(rawLine, "\r")
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}

		var updated string
		if strings.HasPrefix(trimmed, "#") {
			routeOverride := ""
			switch {
			case strings.HasPrefix(trimmed, "#EXT-X-KEY"):
				routeOverride = keyRoute
			case strings.HasPrefix(trimmed, "#EXT-X-MAP"):
				routeOverride = mapRoute
			}

			var replaceErr error
			updated = zee5URIAttrPattern.ReplaceAllStringFunc(trimmed, func(match string) string {
				sub := zee5URIAttrPattern.FindStringSubmatch(match)
				if len(sub) < 2 {
					return match
				}
				proxied, rErr := rewriteURI(sub[1], routeOverride)
				if rErr != nil {
					replaceErr = rErr
					return match
				}
				return `URI="` + proxied + `"`
			})
			if replaceErr != nil {
				return "", replaceErr
			}
		} else {
			proxied, rErr := rewriteURI(trimmed, "")
			if rErr != nil {
				return "", rErr
			}
			updated = proxied
		}

		if hasCR {
			updated += "\r"
		}
		lines[i] = updated
	}

	return strings.Join(lines, "\n"), nil
}
