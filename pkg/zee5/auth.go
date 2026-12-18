package zee5

import (
	"encoding/json"
	"fmt"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jiotv-go/jiotv_go/v3/internal/constants/headers"
	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
	pkgUtils "github.com/jiotv-go/jiotv_go/v3/pkg/utils"
	"github.com/valyala/fasthttp"
)

// Credentials holds the persisted Zee5 authentication tokens and login identity.
type Credentials struct {
	AccessToken          string
	RefreshToken         string
	LastTokenRefreshTime string
	LoginIdentifier      string
}

type otpStatusResponse struct {
	Code         int    `json:"code"`
	Message      string `json:"message"`
	ErrorCode    any    `json:"error_code"`
	ErrorMessage string `json:"error_msg"`
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	TokenType    string `json:"token_type"`
	Code         int    `json:"code"`
	Message      string `json:"message"`
	ErrorMessage string `json:"error_msg"`
}

type subscriptionRecord struct {
	ID              string `json:"id"`
	State           string `json:"state"`
	SubscriptionEnd string `json:"subscription_end"`
}

// NormalizeIdentifier validates an email address or phone number and returns the Zee5 JSON field name and formatted value.
func NormalizeIdentifier(raw string) (string, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", ErrInvalidIdentifier
	}

	if strings.Contains(trimmed, "@") {
		if strings.ContainsAny(trimmed, " \t\r\n") {
			return "", "", fmt.Errorf("%w: email must not contain spaces", ErrInvalidIdentifier)
		}
		addr, err := mail.ParseAddress(trimmed)
		if err != nil || addr.Address != trimmed || !strings.Contains(strings.SplitN(trimmed, "@", 2)[1], ".") {
			return "", "", fmt.Errorf("%w: invalid email address", ErrInvalidIdentifier)
		}
		return "email", trimmed, nil
	}

	var digits strings.Builder
	for _, r := range trimmed {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case r == '+' || r == '-' || r == ' ' || r == '(' || r == ')':
			continue
		default:
			return "", "", fmt.Errorf("%w: unsupported characters in phone number", ErrInvalidIdentifier)
		}
	}

	clean := digits.String()
	if len(clean) == 10 {
		clean = "91" + clean
	}
	if len(clean) < 10 || len(clean) > 15 {
		return "", "", fmt.Errorf("%w: phone number must be 10 digits or include country code", ErrInvalidIdentifier)
	}
	return "phoneno", clean, nil
}

func extractAPIError(status int, body []byte) error {
	var parsed otpStatusResponse
	if err := json.Unmarshal(body, &parsed); err == nil {
		msg := strings.TrimSpace(parsed.Message)
		if msg == "" {
			msg = strings.TrimSpace(parsed.ErrorMessage)
		}
		code := ""
		if parsed.Code != 0 {
			code = strconv.Itoa(parsed.Code)
		} else if parsed.ErrorCode != nil {
			code = fmt.Sprint(parsed.ErrorCode)
		}
		if msg != "" {
			return &APIError{
				StatusCode: status,
				Code:       code,
				Message:    msg,
			}
		}
	}
	return &APIError{
		StatusCode: status,
		Message:    strings.TrimSpace(string(body)),
	}
}

// SendOTP requests a Zee5 verification OTP via mobile SMS or email.
func (c *Client) SendOTP(identifier string) error {
	field, normalized, err := NormalizeIdentifier(identifier)
	if err != nil {
		return err
	}

	deviceID := c.GetDeviceID()
	payload, err := json.Marshal(map[string]string{
		field: normalized,
	})
	if err != nil {
		return fmt.Errorf("failed to marshal zee5 sendotp payload: %w", err)
	}

	status, body, err := c.doAuthRequest(
		fasthttp.MethodPost,
		c.Endpoints.SendOTPURL,
		payload,
		c.authHeaders(deviceID, true, ""),
		headers.ContentTypeJSON,
	)
	if err != nil {
		return fmt.Errorf("failed to request zee5 OTP: %w", err)
	}
	if status != fasthttp.StatusOK {
		return extractAPIError(status, body)
	}

	var resp otpStatusResponse
	if err := json.Unmarshal(body, &resp); err == nil && resp.Code != 0 {
		return extractAPIError(status, body)
	}
	return nil
}

// SendOTP requests a Zee5 verification OTP using the shared default client.
func SendOTP(identifier string) error {
	return defaultClient.SendOTP(identifier)
}

// VerifyOTP verifies the Zee5 OTP for mobile or email and persists the resulting tokens.
func (c *Client) VerifyOTP(identifier, otp string) (*Credentials, error) {
	field, normalized, err := NormalizeIdentifier(identifier)
	if err != nil {
		return nil, err
	}

	cleanOTP := strings.TrimSpace(otp)
	if cleanOTP == "" {
		return nil, &APIError{Message: "OTP cannot be empty"}
	}

	deviceID := c.GetDeviceID()
	payload, err := json.Marshal(map[string]string{
		field:         normalized,
		"otp":         cleanOTP,
		"guest_token": deviceID,
		"platform":    "PWA",
		"version":     "5.2.1",
	})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal zee5 verifyotp payload: %w", err)
	}

	status, body, err := c.doAuthRequest(
		fasthttp.MethodPost,
		c.Endpoints.VerifyOTPURL,
		payload,
		c.authHeaders(deviceID, true, ""),
		headers.ContentTypeJSON,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to verify zee5 OTP: %w", err)
	}
	if status != fasthttp.StatusOK {
		return nil, extractAPIError(status, body)
	}

	var resp tokenResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("failed to decode zee5 verifyotp response: %w", err)
	}
	if resp.Code != 0 || resp.AccessToken == "" || resp.RefreshToken == "" {
		return nil, extractAPIError(status, body)
	}

	creds := &Credentials{
		AccessToken:          resp.AccessToken,
		RefreshToken:         resp.RefreshToken,
		LastTokenRefreshTime: strconv.FormatInt(time.Now().Unix(), 10),
		LoginIdentifier:      normalized,
	}
	if err := WriteCredentials(creds); err != nil {
		return nil, fmt.Errorf("failed to save zee5 credentials: %w", err)
	}

	c.invalidateSubscriptionCache()
	return creds, nil
}

// VerifyOTP verifies a Zee5 OTP using the shared default client.
func VerifyOTP(identifier, otp string) (*Credentials, error) {
	return defaultClient.VerifyOTP(identifier, otp)
}

// GetCredentials loads stored Zee5 credentials from the persistent TOML store.
func GetCredentials() (*Credentials, error) {
	accessToken, err := store.Get(storeKeyAccessToken)
	if err != nil || strings.TrimSpace(accessToken) == "" {
		return nil, ErrNotLoggedIn
	}

	refreshToken, err := store.Get(storeKeyRefreshToken)
	if err != nil || strings.TrimSpace(refreshToken) == "" {
		return nil, ErrNotLoggedIn
	}

	lastRefreshTime, _ := store.Get(storeKeyLastRefreshTime)
	identifier, _ := store.Get(storeKeyLoginIdentifier)

	return &Credentials{
		AccessToken:          accessToken,
		RefreshToken:         refreshToken,
		LastTokenRefreshTime: lastRefreshTime,
		LoginIdentifier:      identifier,
	}, nil
}

// WriteCredentials persists Zee5 credentials via batch store writes.
func WriteCredentials(creds *Credentials) error {
	if creds == nil {
		return nil
	}
	refreshAt := creds.LastTokenRefreshTime
	if refreshAt == "" {
		refreshAt = strconv.FormatInt(time.Now().Unix(), 10)
	}
	sets := map[string]string{
		storeKeyAccessToken:     creds.AccessToken,
		storeKeyRefreshToken:    creds.RefreshToken,
		storeKeyLastRefreshTime: refreshAt,
	}
	if creds.LoginIdentifier != "" {
		sets[storeKeyLoginIdentifier] = creds.LoginIdentifier
	}
	return pkgUtils.ExecuteBatchStoreOperations(pkgUtils.BatchStoreOperations{
		Sets: sets,
	})
}

// IsLoggedIn reports whether valid Zee5 credentials are currently stored.
func IsLoggedIn() bool {
	creds, err := GetCredentials()
	return err == nil && creds != nil && creds.AccessToken != ""
}

// GetUserIdentifier returns the stored phone number or email used for Zee5 login, or empty string.
func GetUserIdentifier() string {
	val, err := store.Get(storeKeyLoginIdentifier)
	if err != nil {
		return ""
	}
	return formatDisplayIdentifier(val)
}

func formatDisplayIdentifier(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(trimmed, "@") {
		return trimmed
	}
	var digits strings.Builder
	for _, r := range trimmed {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	switch {
	case len(d) == 10:
		return "+91 " + d[:5] + " " + d[5:]
	case len(d) == 12 && strings.HasPrefix(d, "91"):
		return "+91 " + d[2:7] + " " + d[7:]
	case len(d) == 11 && strings.HasPrefix(d, "0"):
		return "+91 " + d[1:6] + " " + d[6:]
	default:
		return trimmed
	}
}

// Logout clears stored Zee5 credentials and resets cached subscription state.
func (c *Client) Logout() error {
	err := pkgUtils.ExecuteBatchStoreOperations(pkgUtils.BatchStoreOperations{
		Deletes: []string{
			storeKeyAccessToken,
			storeKeyRefreshToken,
			storeKeyLastRefreshTime,
			storeKeyLoginIdentifier,
		},
	})
	c.invalidateSubscriptionCache()
	return err
}

// Logout clears stored Zee5 credentials on the shared default client.
func Logout() error {
	return defaultClient.Logout()
}

func (c *Client) needsRefresh(creds *Credentials) bool {
	if exp, ok := parseJWTExpiry(creds.AccessToken); ok {
		return time.Until(exp) <= accessTokenRefreshWindow
	}
	if creds.LastTokenRefreshTime == "" {
		return true
	}
	ts, err := strconv.ParseInt(creds.LastTokenRefreshTime, 10, 64)
	if err != nil {
		return true
	}
	// Zee5 access tokens default to 96 hours; refresh proactively after 24 hours if JWT claims were absent.
	return time.Since(time.Unix(ts, 0)) > 24*time.Hour
}

// EnsureFreshTokens refreshes the Zee5 access token when expired or nearing expiry.
func (c *Client) EnsureFreshTokens() error {
	return c.refreshTokens(false)
}

// ForceRefreshTokens forces a Zee5 access token renewal using the stored refresh token.
func (c *Client) ForceRefreshTokens() error {
	return c.refreshTokens(true)
}

func (c *Client) refreshTokens(force bool) error {
	creds, err := GetCredentials()
	if err != nil {
		return err
	}
	if !force && !c.needsRefresh(creds) {
		return nil
	}

	_, err, _ = c.refreshGroup.Do("refresh", func() (any, error) {
		c.tokenMu.Lock()
		defer c.tokenMu.Unlock()

		latest, getErr := GetCredentials()
		if getErr != nil {
			return nil, getErr
		}
		if !force && !c.needsRefresh(latest) {
			return nil, nil
		}

		deviceID := c.GetDeviceID()
		renewURL := c.Endpoints.RenewTokenURL + "?refresh_token=" + url.QueryEscape(latest.RefreshToken)
		status, body, reqErr := c.doAuthRequest(
			fasthttp.MethodPost,
			renewURL,
			[]byte("{}"),
			c.authHeaders(deviceID, true, ""),
			headers.ContentTypeJSON,
		)
		if reqErr != nil {
			return nil, fmt.Errorf("failed to renew zee5 token: %w", reqErr)
		}
		if status != fasthttp.StatusOK {
			return nil, extractAPIError(status, body)
		}

		var resp tokenResponse
		if unmarshalErr := json.Unmarshal(body, &resp); unmarshalErr != nil {
			return nil, fmt.Errorf("failed to decode zee5 token renew response: %w", unmarshalErr)
		}
		if resp.AccessToken == "" {
			return nil, extractAPIError(status, body)
		}

		nextRefresh := resp.RefreshToken
		if nextRefresh == "" {
			nextRefresh = latest.RefreshToken
		}
		updated := &Credentials{
			AccessToken:          resp.AccessToken,
			RefreshToken:         nextRefresh,
			LastTokenRefreshTime: strconv.FormatInt(time.Now().Unix(), 10),
			LoginIdentifier:      latest.LoginIdentifier,
		}
		if writeErr := WriteCredentials(updated); writeErr != nil {
			return nil, fmt.Errorf("failed to persist refreshed zee5 credentials: %w", writeErr)
		}
		c.invalidateSubscriptionCache()
		return nil, nil
	})
	return err
}

// EnsureFreshTokens refreshes Zee5 credentials on the shared default client if needed.
func EnsureFreshTokens() error {
	return defaultClient.EnsureFreshTokens()
}

// HasActiveSubscription reports whether the logged-in Zee5 account currently holds an active subscription.
func (c *Client) HasActiveSubscription() bool {
	creds, err := GetCredentials()
	if err != nil || creds == nil {
		return false
	}

	c.subMu.Lock()
	if time.Since(c.subCheckedAt) < subscriptionCacheTTL && c.subIdentity == creds.LoginIdentifier {
		cached := c.hasActiveSub
		c.subMu.Unlock()
		return cached
	}
	c.subMu.Unlock()

	if refreshErr := c.EnsureFreshTokens(); refreshErr == nil {
		if latest, getErr := GetCredentials(); getErr == nil {
			creds = latest
		}
	}

	status, body, reqErr := c.doRequest(
		fasthttp.MethodGet,
		c.Endpoints.SubscriptionURL,
		nil,
		map[string]string{
			headers.Accept:        headers.AcceptJSON,
			headers.Authorization: "Bearer " + creds.AccessToken,
		},
		"",
	)

	active := false
	if reqErr == nil && status == fasthttp.StatusOK {
		var subs []subscriptionRecord
		if unmarshalErr := json.Unmarshal(body, &subs); unmarshalErr == nil {
			now := time.Now()
			for _, sub := range subs {
				if isSubscriptionRecordActive(sub, now) {
					active = true
					break
				}
			}
		}
	}

	c.subMu.Lock()
	c.hasActiveSub = active
	c.subCheckedAt = time.Now()
	c.subIdentity = creds.LoginIdentifier
	c.subMu.Unlock()
	return active
}

func isSubscriptionRecordActive(sub subscriptionRecord, now time.Time) bool {
	state := strings.TrimSpace(strings.ToLower(sub.State))
	if state != "" && state != "activated" && state != "active" {
		return false
	}
	if strings.TrimSpace(sub.SubscriptionEnd) != "" {
		if endAt, err := time.Parse(time.RFC3339, sub.SubscriptionEnd); err == nil {
			return endAt.After(now)
		}
	}
	return sub.ID != "" || state == "activated" || state == "active"
}

// HasActiveSubscription reports whether the default client's Zee5 account holds an active subscription.
func HasActiveSubscription() bool {
	return defaultClient.HasActiveSubscription()
}
