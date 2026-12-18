package jiohotstar

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
	"github.com/valyala/fasthttp"
)

const (
	defaultSendOTPPath   = "/v2/pages/1/spaces/1/widgets/8?action=sendOtp&page_enum=login&qrCode=true"
	defaultVerifyOTPPath = "/v2/pages/1/spaces/1/widgets/9?action=verifyOtp&page_enum=login&qrCode=true"
)

// Credentials holds the persisted JioHotstar web session token, phone number, and cookies.
type Credentials struct {
	UserToken string            `json:"user_token"`
	Phone     string            `json:"phone"`
	Cookies   map[string]string `json:"cookies,omitempty"`
}

type subClaims struct {
	Phone         string `json:"phone"`
	Name          string `json:"name"`
	Type          string `json:"type"`
	CountryCode   string `json:"countryCode"`
	Subscriptions map[string]map[string]struct {
		Status string `json:"status"`
		Expiry string `json:"expiry"`
	} `json:"subscriptions"`
}

// NormalizePhone validates an Indian 10-digit mobile number and returns its stripped 10-digit form.
func NormalizePhone(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ErrInvalidPhone
	}

	var digits strings.Builder
	for _, r := range trimmed {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case r == '+' || r == '-' || r == ' ' || r == '(' || r == ')':
			continue
		default:
			return "", ErrInvalidPhone
		}
	}

	clean := digits.String()
	switch {
	case len(clean) == 12 && strings.HasPrefix(clean, "91"):
		clean = clean[2:]
	case len(clean) == 11 && strings.HasPrefix(clean, "0"):
		clean = clean[1:]
	}

	if len(clean) != 10 || clean[0] < '6' || clean[0] > '9' {
		return "", ErrInvalidPhone
	}
	return clean, nil
}

func parseSubClaims(token string) (*subClaims, bool) {
	claims, err := parseJWTClaims(token)
	if err != nil {
		return nil, false
	}
	rawSub, ok := claims["sub"]
	if !ok {
		return nil, false
	}

	var data []byte
	switch v := rawSub.(type) {
	case string:
		data = []byte(v)
	case map[string]any:
		encoded, encErr := json.Marshal(v)
		if encErr != nil {
			return nil, false
		}
		data = encoded
	default:
		return nil, false
	}

	var parsed subClaims
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, false
	}
	return &parsed, true
}

func isGuestToken(token string) bool {
	if strings.TrimSpace(token) == "" {
		return true
	}
	sub, ok := parseSubClaims(token)
	if !ok {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(sub.Type), "guest")
}

func extractBFFSendOTPURL(body []byte) string {
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ""
	}

	var walk func(v any) string
	walk = func(v any) string {
		switch node := v.(type) {
		case map[string]any:
			if lwp, ok := node["login_with_phone"].(map[string]any); ok {
				if u := findFetchWidgetURL(lwp); u != "" {
					return u
				}
			}
			for _, val := range node {
				if u := walk(val); u != "" {
					return u
				}
			}
		case []any:
			for _, item := range node {
				if u := walk(item); u != "" {
					return u
				}
			}
		}
		return ""
	}
	return walk(parsed)
}

func extractBFFVerifyOTPURL(body []byte) string {
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ""
	}
	var walkVerify func(v any) string
	walkVerify = func(v any) string {
		switch node := v.(type) {
		case map[string]any:
			if btn, ok := node["verify_otp_button"].(map[string]any); ok {
				if u := findFetchWidgetURL(btn); u != "" {
					return u
				}
			}
			for _, val := range node {
				if u := walkVerify(val); u != "" {
					return u
				}
			}
		case []any:
			for _, item := range node {
				if u := walkVerify(item); u != "" {
					return u
				}
			}
		}
		return ""
	}
	if u := walkVerify(parsed); u != "" {
		return u
	}
	// Fallback: only accept a fetch_widget URL that explicitly targets verifyOtp.
	var walkAction func(v any) string
	walkAction = func(v any) string {
		switch node := v.(type) {
		case map[string]any:
			if fw, ok := node["fetch_widget"].(map[string]any); ok {
				if u, ok := fw["url"].(string); ok && strings.Contains(u, "verifyOtp") {
					return strings.TrimSpace(u)
				}
			}
			for _, val := range node {
				if u := walkAction(val); u != "" {
					return u
				}
			}
		case []any:
			for _, item := range node {
				if u := walkAction(item); u != "" {
					return u
				}
			}
		}
		return ""
	}
	return walkAction(parsed)
}

func findFetchWidgetURL(v any) string {
	switch node := v.(type) {
	case map[string]any:
		if fw, ok := node["fetch_widget"].(map[string]any); ok {
			if u, ok := fw["url"].(string); ok && strings.TrimSpace(u) != "" {
				return strings.TrimSpace(u)
			}
		}
		for _, val := range node {
			if u := findFetchWidgetURL(val); u != "" {
				return u
			}
		}
	case []any:
		for _, item := range node {
			if u := findFetchWidgetURL(item); u != "" {
				return u
			}
		}
	}
	return ""
}

func extractBFFErrorMessage(status int, body []byte) string {
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		msg := strings.TrimSpace(string(body))
		if msg != "" {
			return msg
		}
		return fmt.Sprintf("jiohotstar request failed with status %d", status)
	}

	if failure, ok := parsed["failure"].(map[string]any); ok {
		for _, key := range []string{"error_message", "message", "display_message"} {
			if s, ok := failure[key].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	if errObj, ok := parsed["error"].(map[string]any); ok {
		for _, key := range []string{"error_message", "message", "display_message", "error_code"} {
			if s, ok := errObj[key].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	if errs, ok := parsed["errors"].([]any); ok {
		for _, item := range errs {
			if m, ok := item.(map[string]any); ok {
				for _, key := range []string{"error_message", "message", "display_message"} {
					if s, ok := m[key].(string); ok && strings.TrimSpace(s) != "" {
						return strings.TrimSpace(s)
					}
				}
			} else if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}

	for _, key := range []string{"error_message", "message", "error"} {
		if s, ok := parsed[key].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}

	// VerifyOtpWidget places inline validation errors inside widget_wrapper.widget.data.error_message
	var walk func(v any) string
	walk = func(v any) string {
		switch node := v.(type) {
		case map[string]any:
			for _, key := range []string{"error_message", "error_msg"} {
				if s, ok := node[key].(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
			for _, val := range node {
				if m := walk(val); m != "" {
					return m
				}
			}
		case []any:
			for _, item := range node {
				if m := walk(item); m != "" {
					return m
				}
			}
		}
		return ""
	}
	if msg := walk(parsed); msg != "" {
		return msg
	}
	return fmt.Sprintf("jiohotstar request failed with status %d", status)
}

// RestrictedDevice describes a logged-in JioHotstar session returned when the concurrent device limit is reached.
type RestrictedDevice struct {
	DeviceName     string `json:"device_name"`
	DeviceLocation string `json:"device_location"`
	DeviceStatus   string `json:"device_status"`
	DeviceType     string `json:"device_type"`
	IsActive       bool   `json:"is_active"`
	SessionID      string `json:"session_id"`
	DeviceID       string `json:"device_id"`
	LogoutURL      string `json:"-"`
}

// DeviceLimitError is returned when JioHotstar requires logging out an existing device before login can complete.
type DeviceLimitError struct {
	Message string             `json:"message"`
	Devices []RestrictedDevice `json:"devices"`
}

func (e *DeviceLimitError) Error() string {
	if e == nil || strings.TrimSpace(e.Message) == "" {
		return "JioHotstar device limit reached. Select a logged-in device to log out."
	}
	return e.Message
}

type widgetWrapperJSON struct {
	Template string `json:"template"`
	Widget   struct {
		WidgetCommons struct {
			Name string `json:"name"`
		} `json:"widget_commons"`
	} `json:"widget"`
}

func firstNonEmptyTemplate(wrappers ...widgetWrapperJSON) string {
	var first string
	for _, w := range wrappers {
		for _, cand := range []string{w.Template, w.Widget.WidgetCommons.Name} {
			s := strings.TrimSpace(cand)
			if s == "" {
				continue
			}
			switch s {
			case "DeviceRestrictionContainerWidget", "DeviceManagerWidget", "LoginSuccessWidget",
				"AutoTriggeredActionsWidget", "VerifyOtpWidget", "SimpleMessageErrorWidget":
				return s
			}
			if first == "" {
				first = s
			}
		}
	}
	return first
}

func extractWidgetTemplate(body []byte) string {
	var parsed struct {
		Success struct {
			WidgetWrapper widgetWrapperJSON `json:"widget_wrapper"`
			Page          struct {
				Spaces map[string]struct {
					WidgetWrappers []widgetWrapperJSON `json:"widget_wrappers"`
				} `json:"spaces"`
			} `json:"page"`
		} `json:"success"`
		WidgetWrapper widgetWrapperJSON `json:"widget_wrapper"`
		Page          struct {
			Spaces map[string]struct {
				WidgetWrappers []widgetWrapperJSON `json:"widget_wrappers"`
			} `json:"spaces"`
		} `json:"page"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ""
	}
	wrappers := []widgetWrapperJSON{parsed.Success.WidgetWrapper, parsed.WidgetWrapper}
	for _, sp := range parsed.Success.Page.Spaces {
		wrappers = append(wrappers, sp.WidgetWrappers...)
	}
	for _, sp := range parsed.Page.Spaces {
		wrappers = append(wrappers, sp.WidgetWrappers...)
	}
	return firstNonEmptyTemplate(wrappers...)
}

// SendOTP initiates a JioHotstar web phone OTP challenge for a 10-digit Indian mobile number.
func (c *Client) SendOTP(phone string) error {
	cleanPhone, err := NormalizePhone(phone)
	if err != nil {
		return err
	}

	if err := c.initGuestSession(); err != nil {
		return fmt.Errorf("failed to start jiohotstar login session: %w", err)
	}

	sendPath := defaultSendOTPPath
	if st, loginBody, _, loginErr := c.doBFFRequest(fasthttp.MethodGet, "/v2/pages/login", nil, false); loginErr == nil && st == fasthttp.StatusOK {
		if dynamicURL := extractBFFSendOTPURL(loginBody); dynamicURL != "" {
			sendPath = dynamicURL
		}
	}

	reqBody, err := json.Marshal(map[string]any{
		"body": map[string]any{
			"@type":           "type.googleapis.com/feature.login.InitiatePhoneLoginRequest",
			"phone_number":    cleanPhone,
			"initiate_by":     0,
			"recaptcha_token": "",
		},
	})
	if err != nil {
		return fmt.Errorf("failed to marshal jiohotstar sendOtp payload: %w", err)
	}

	status, body, _, err := c.doBFFRequest(fasthttp.MethodPost, sendPath, reqBody, false)
	if err != nil {
		return fmt.Errorf("failed to send jiohotstar OTP: %w", err)
	}
	if status != fasthttp.StatusOK {
		return &APIError{
			StatusCode: status,
			Message:    extractBFFErrorMessage(status, body),
		}
	}

	if errMsg := extractWidgetInlineError(body); errMsg != "" {
		return &APIError{
			StatusCode: status,
			Message:    errMsg,
		}
	}

	verifyPath := extractBFFVerifyOTPURL(body)
	if verifyPath == "" {
		verifyPath = defaultVerifyOTPPath
	}

	c.sessionMu.Lock()
	c.pendingSendOTPURL = sendPath
	c.pendingVerifyURL = verifyPath
	c.pendingPhone = cleanPhone
	c.sessionMu.Unlock()
	return nil
}

func extractWidgetInlineError(body []byte) string {
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ""
	}
	if _, hasFailure := parsed["failure"]; hasFailure {
		return extractBFFErrorMessage(fasthttp.StatusBadRequest, body)
	}
	if _, hasErr := parsed["error"]; hasErr {
		if msg := extractBFFErrorMessage(fasthttp.StatusBadRequest, body); msg != "" {
			return msg
		}
	}
	switch extractWidgetTemplate(body) {
	case "DeviceRestrictionContainerWidget", "DeviceManagerWidget", "LoginSuccessWidget", "AutoTriggeredActionsWidget":
		return ""
	}
	var walk func(v any) string
	walk = func(v any) string {
		switch node := v.(type) {
		case map[string]any:
			for _, key := range []string{"error_message", "error_msg"} {
				if s, ok := node[key].(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
			for _, val := range node {
				if s := walk(val); s != "" {
					return s
				}
			}
		case []any:
			for _, item := range node {
				if s := walk(item); s != "" {
					return s
				}
			}
		}
		return ""
	}
	return walk(parsed)
}

// SendOTP requests a JioHotstar OTP using the shared default client.
func SendOTP(phone string) error {
	return defaultClient.SendOTP(phone)
}

// VerifyOTP verifies a JioHotstar mobile OTP and persists the logged-in web session.
func (c *Client) VerifyOTP(phone, otp string) (*Credentials, error) {
	cleanPhone, err := NormalizePhone(phone)
	if err != nil {
		return nil, err
	}
	cleanOTP := strings.TrimSpace(otp)
	if cleanOTP == "" {
		return nil, &APIError{StatusCode: fasthttp.StatusBadRequest, Message: "OTP cannot be empty"}
	}

	c.sessionMu.Lock()
	verifyPath := defaultVerifyOTPPath
	if c.pendingPhone == cleanPhone && c.pendingVerifyURL != "" {
		verifyPath = c.pendingVerifyURL
	}
	hasGuest := c.guestToken != ""
	c.sessionMu.Unlock()

	if !hasGuest {
		if err := c.initGuestSession(); err != nil {
			return nil, fmt.Errorf("failed to initialize jiohotstar verification session: %w", err)
		}
	}

	reqBody, err := json.Marshal(map[string]any{
		"body": map[string]any{
			"@type":             "type.googleapis.com/feature.login.VerifyPhoneLoginRequest",
			"verification_code": cleanOTP,
			"phone_number":      cleanPhone,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal jiohotstar verifyOtp payload: %w", err)
	}

	status, body, updatedToken, err := c.doBFFRequest(fasthttp.MethodPost, verifyPath, reqBody, false)
	if err != nil {
		return nil, fmt.Errorf("failed to verify jiohotstar OTP: %w", err)
	}
	if status != fasthttp.StatusOK {
		return nil, &APIError{
			StatusCode: status,
			Message:    extractBFFErrorMessage(status, body),
		}
	}

	if inlineErr := extractWidgetInlineError(body); inlineErr != "" {
		return nil, &APIError{
			StatusCode: fasthttp.StatusUnauthorized,
			Message:    inlineErr,
		}
	}

	tmpl := extractWidgetTemplate(body)
	latestToken := updatedToken
	if tmpl == "DeviceRestrictionContainerWidget" || tmpl == "DeviceManagerWidget" {
		return nil, c.captureDeviceRestriction(cleanPhone, latestToken, body)
	}
	if latestToken == "" || isGuestToken(latestToken) || (tmpl != "" && tmpl != "LoginSuccessWidget") {
		msg := extractBFFErrorMessage(fasthttp.StatusUnauthorized, body)
		if msg == fmt.Sprintf("jiohotstar request failed with status %d", fasthttp.StatusUnauthorized) {
			msg = "OTP verification failed or did not return an authenticated JioHotstar session"
		}
		return nil, &APIError{
			StatusCode: fasthttp.StatusUnauthorized,
			Message:    msg,
		}
	}

	return c.finishLogin(cleanPhone, latestToken)
}

func (c *Client) finishLogin(cleanPhone, userToken string) (*Credentials, error) {
	if strings.TrimSpace(userToken) == "" || isGuestToken(userToken) {
		return nil, &APIError{
			StatusCode: fasthttp.StatusUnauthorized,
			Message:    "JioHotstar login completed without an authenticated user token",
		}
	}

	resolvedPhone := cleanPhone
	if sub, ok := parseSubClaims(userToken); ok && strings.TrimSpace(sub.Phone) != "" {
		if p, normErr := NormalizePhone(sub.Phone); normErr == nil {
			resolvedPhone = p
		}
	}

	c.sessionMu.Lock()
	cookiesCopy := make(map[string]string, len(c.guestCookies))
	mergeCookies(cookiesCopy, c.guestCookies)
	c.sessionMu.Unlock()

	creds := &Credentials{
		UserToken: userToken,
		Phone:     resolvedPhone,
		Cookies:   cookiesCopy,
	}
	if err := c.WriteCredentials(creds); err != nil {
		return nil, fmt.Errorf("failed to save jiohotstar credentials: %w", err)
	}

	c.InvalidateCaches()
	return creds, nil
}

func (c *Client) captureDeviceRestriction(cleanPhone, latestToken string, body []byte) error {
	devices := extractRestrictedDevices(body)
	if len(devices) == 0 {
		return &APIError{
			StatusCode: fasthttp.StatusConflict,
			Message:    "JioHotstar device limit reached, but no logged-in devices were returned",
		}
	}

	c.sessionMu.Lock()
	c.pendingRestrictedPhone = cleanPhone
	if latestToken != "" && !isGuestToken(latestToken) {
		c.pendingRestrictedToken = latestToken
	} else {
		c.pendingRestrictedToken = ""
	}
	c.pendingRestrictedDevices = devices
	c.sessionMu.Unlock()

	return &DeviceLimitError{
		Message: "JioHotstar device limit reached. Select a logged-in device to log out.",
		Devices: devices,
	}
}

// LogoutRestrictedDevice terminates the selected JioHotstar session from a pending device-limit challenge and completes login.
func (c *Client) LogoutRestrictedDevice(sessionID, deviceID string) (*Credentials, error) {
	sessionID = strings.TrimSpace(sessionID)
	deviceID = strings.TrimSpace(deviceID)
	if sessionID == "" && deviceID == "" {
		return nil, &APIError{StatusCode: fasthttp.StatusBadRequest, Message: "Session or device ID is required"}
	}

	c.sessionMu.Lock()
	phone := c.pendingRestrictedPhone
	latestToken := c.pendingRestrictedToken
	devices := make([]RestrictedDevice, len(c.pendingRestrictedDevices))
	copy(devices, c.pendingRestrictedDevices)
	c.sessionMu.Unlock()

	if len(devices) == 0 {
		return nil, &APIError{StatusCode: fasthttp.StatusBadRequest, Message: "No pending JioHotstar device-limit session. Request a new OTP."}
	}

	var target *RestrictedDevice
	for i := range devices {
		d := &devices[i]
		if (sessionID == "" || d.SessionID == sessionID) && (deviceID == "" || d.DeviceID == deviceID) {
			target = d
			break
		}
	}
	if target == nil || strings.TrimSpace(target.LogoutURL) == "" {
		return nil, &APIError{StatusCode: fasthttp.StatusBadRequest, Message: "Selected JioHotstar device was not found or cannot be logged out"}
	}

	// Match Hotstar DeviceManagerWidget (chunk 5297): wrap TerminateSessionRequest inside outer "body".
	terminatePayload, err := json.Marshal(map[string]any{
		"body": map[string]any{
			"@type": "type.googleapis.com/feature.language.TerminateSessionRequest",
			"session_details": []map[string]any{
				{
					"session_id":          target.SessionID,
					"device_id":           target.DeviceID,
					"device_trust_status": 0,
				},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to encode device logout request: %w", err)
	}

	status, respBody, stepToken, reqErr := c.doBFFRequest(fasthttp.MethodPost, target.LogoutURL, terminatePayload, false)
	if reqErr != nil {
		return nil, fmt.Errorf("failed to log out JioHotstar device: %w", reqErr)
	}
	if status != fasthttp.StatusOK {
		return nil, &APIError{
			StatusCode: status,
			Message:    extractBFFErrorMessage(status, respBody),
		}
	}
	if inlineErr := extractWidgetInlineError(respBody); inlineErr != "" {
		return nil, &APIError{
			StatusCode: fasthttp.StatusUnauthorized,
			Message:    inlineErr,
		}
	}
	if stepToken != "" && !isGuestToken(stepToken) {
		latestToken = stepToken
	}

	nextTmpl := extractWidgetTemplate(respBody)
	if nextTmpl == "AutoTriggeredActionsWidget" {
		if actionURL := extractFetchWidgetURL(respBody); actionURL != "" {
			aStatus, aBody, aToken, aErr := c.doBFFRequest(fasthttp.MethodPost, actionURL, []byte("{}"), false)
			if aErr != nil {
				return nil, fmt.Errorf("failed to complete JioHotstar login after device logout: %w", aErr)
			}
			if aStatus != fasthttp.StatusOK {
				return nil, &APIError{
					StatusCode: aStatus,
					Message:    extractBFFErrorMessage(aStatus, aBody),
				}
			}
			if aToken != "" && !isGuestToken(aToken) {
				latestToken = aToken
			}
			respBody = aBody
			nextTmpl = extractWidgetTemplate(aBody)
		}
	}

	if nextTmpl == "DeviceRestrictionContainerWidget" || nextTmpl == "DeviceManagerWidget" {
		return nil, c.captureDeviceRestriction(phone, latestToken, respBody)
	}
	if latestToken == "" || isGuestToken(latestToken) {
		return nil, &APIError{
			StatusCode: fasthttp.StatusUnauthorized,
			Message:    "JioHotstar device logout succeeded, but no authenticated user token was issued",
		}
	}
	return c.finishLogin(phone, latestToken)
}

// LogoutRestrictedDevice terminates the selected JioHotstar session using the shared default client.
func LogoutRestrictedDevice(sessionID, deviceID string) (*Credentials, error) {
	return defaultClient.LogoutRestrictedDevice(sessionID, deviceID)
}

// VerifyOTP verifies a JioHotstar OTP using the shared default client.
func VerifyOTP(phone, otp string) (*Credentials, error) {
	return defaultClient.VerifyOTP(phone, otp)
}

// ReadCredentials loads persisted JioHotstar credentials from store.
func (c *Client) ReadCredentials() (*Credentials, error) {
	if store.KVS == nil {
		return nil, ErrNotLoggedIn
	}
	token, err := store.Get(storeKeyUserToken)
	if err != nil || strings.TrimSpace(token) == "" {
		return nil, ErrNotLoggedIn
	}
	phone, _ := store.Get(storeKeyPhone)

	cookies := make(map[string]string)
	if rawCookies, cookieErr := store.Get(storeKeyCookies); cookieErr == nil && strings.TrimSpace(rawCookies) != "" {
		_ = json.Unmarshal([]byte(rawCookies), &cookies)
	}

	return &Credentials{
		UserToken: strings.TrimSpace(token),
		Phone:     strings.TrimSpace(phone),
		Cookies:   cookies,
	}, nil
}

// ReadCredentials loads persisted JioHotstar credentials via the shared default client.
func ReadCredentials() (*Credentials, error) {
	return defaultClient.ReadCredentials()
}

// WriteCredentials persists JioHotstar credentials into store.
func (c *Client) WriteCredentials(creds *Credentials) error {
	if creds == nil || strings.TrimSpace(creds.UserToken) == "" {
		return ErrNotLoggedIn
	}
	if store.KVS == nil {
		return errors.New("store is not initialized")
	}

	if err := store.Set(storeKeyUserToken, strings.TrimSpace(creds.UserToken)); err != nil {
		return err
	}
	if strings.TrimSpace(creds.Phone) != "" {
		if err := store.Set(storeKeyPhone, strings.TrimSpace(creds.Phone)); err != nil {
			return err
		}
	}
	if len(creds.Cookies) > 0 {
		if encoded, err := json.Marshal(creds.Cookies); err == nil {
			_ = store.Set(storeKeyCookies, string(encoded))
		}
	}
	return nil
}

// WriteCredentials persists JioHotstar credentials via the shared default client.
func WriteCredentials(creds *Credentials) error {
	return defaultClient.WriteCredentials(creds)
}

// IsLoggedIn reports whether valid authenticated JioHotstar credentials are present in store.
func (c *Client) IsLoggedIn() bool {
	creds, err := c.ReadCredentials()
	if err != nil || creds == nil || creds.UserToken == "" || isGuestToken(creds.UserToken) {
		return false
	}
	if exp, ok := parseJWTExpiry(creds.UserToken); ok && !c.now().Before(exp) {
		return false
	}
	return true
}

// IsLoggedIn reports whether JioHotstar credentials are configured on the default client.
func IsLoggedIn() bool {
	return defaultClient.IsLoggedIn()
}

// GetUserIdentifier returns the stored JioHotstar account phone number for UI status display.
func (c *Client) GetUserIdentifier() string {
	creds, err := c.ReadCredentials()
	if err != nil || creds == nil {
		return ""
	}
	phone := strings.TrimSpace(creds.Phone)
	if phone == "" {
		if sub, ok := parseSubClaims(creds.UserToken); ok {
			phone = strings.TrimSpace(sub.Phone)
		}
	}
	return formatDisplayPhone(phone)
}

func formatDisplayPhone(raw string) string {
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

type bffDeviceInfo struct {
	DeviceName     string          `json:"device_name"`
	DeviceLocation string          `json:"device_location"`
	DeviceStatus   string          `json:"device_status"`
	IsActive       bool            `json:"is_active"`
	SessionID      string          `json:"session_id"`
	DeviceID       string          `json:"device_id"`
	DeviceType     string          `json:"device_type"`
	CreatedAt      int64           `json:"created_at"`
	LoginTime      int64           `json:"login_time"`
	LastActiveAt   int64           `json:"last_active_at"`
	LogoutButton   *bffButtonBlock `json:"logout_button"`
}

type bffButtonBlock struct {
	Text    string          `json:"text"`
	Actions json.RawMessage `json:"actions"`
}

type bffDeviceList struct {
	Title       string          `json:"title"`
	DevicesInfo []bffDeviceInfo `json:"devices_info"`
	Dialog      *struct {
		Data *struct {
			PrimaryButton *bffButtonBlock `json:"primary_button"`
		} `json:"data"`
	} `json:"dialog"`
}

func extractFetchWidgetURL(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ""
	}
	var walk func(v any) string
	walk = func(v any) string {
		switch node := v.(type) {
		case map[string]any:
			for _, key := range []string{"fetch_widget", "http_request_commons"} {
				if sub, ok := node[key].(map[string]any); ok {
					if u, ok := sub["url"].(string); ok && strings.TrimSpace(u) != "" {
						return strings.TrimSpace(u)
					}
				}
			}
			for _, val := range node {
				if s := walk(val); s != "" {
					return s
				}
			}
		case []any:
			for _, item := range node {
				if s := walk(item); s != "" {
					return s
				}
			}
		}
		return ""
	}
	return walk(parsed)
}

func extractRestrictedDevices(body []byte) []RestrictedDevice {
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}
	var out []RestrictedDevice
	seen := make(map[string]struct{})
	var walk func(v any)
	walk = func(v any) {
		switch node := v.(type) {
		case map[string]any:
			if rawLists, ok := node["device_lists"]; ok {
				encoded, err := json.Marshal(rawLists)
				if err == nil {
					var lists []bffDeviceList
					if json.Unmarshal(encoded, &lists) == nil {
						for _, dl := range lists {
							var dialogURL string
							if dl.Dialog != nil && dl.Dialog.Data != nil && dl.Dialog.Data.PrimaryButton != nil {
								dialogURL = extractFetchWidgetURL(dl.Dialog.Data.PrimaryButton.Actions)
							}
							for _, d := range dl.DevicesInfo {
								sid := strings.TrimSpace(d.SessionID)
								did := strings.TrimSpace(d.DeviceID)
								if sid == "" && did == "" {
									continue
								}
								// Prefer confirmation dialog action when present (mirrors chunk 5297 DeviceManagerWidget),
								// falling back to direct logout_button fetch_widget action.
								u := dialogURL
								if u == "" && d.LogoutButton != nil {
									u = extractFetchWidgetURL(d.LogoutButton.Actions)
								}
								if u == "" && d.LogoutButton != nil {
									continue
								}
								if u == "" {
									continue
								}
								key := sid + "|" + did
								if _, exists := seen[key]; exists {
									continue
								}
								seen[key] = struct{}{}
								out = append(out, RestrictedDevice{
									DeviceName:     strings.TrimSpace(d.DeviceName),
									DeviceLocation: strings.TrimSpace(d.DeviceLocation),
									DeviceStatus:   strings.TrimSpace(d.DeviceStatus),
									DeviceType:     strings.TrimSpace(d.DeviceType),
									IsActive:       d.IsActive,
									SessionID:      sid,
									DeviceID:       did,
									LogoutURL:      u,
								})
							}
						}
					}
				}
			}
			for _, val := range node {
				walk(val)
			}
		case []any:
			for _, item := range node {
				walk(item)
			}
		}
	}
	walk(parsed)
	return out
}

// GetUserIdentifier returns the stored JioHotstar phone identifier from the default client.
func GetUserIdentifier() string {
	return defaultClient.GetUserIdentifier()
}

// HasActiveSubscription checks the JioHotstar JWT claims for any non-expired subscription entry.
func (c *Client) HasActiveSubscription() bool {
	creds, err := c.ReadCredentials()
	if err != nil || creds == nil || creds.UserToken == "" {
		return false
	}
	sub, ok := parseSubClaims(creds.UserToken)
	if !ok || len(sub.Subscriptions) == 0 {
		return false
	}
	now := c.now()
	for _, plans := range sub.Subscriptions {
		for _, plan := range plans {
			if strings.TrimSpace(plan.Expiry) != "" {
				if exp, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(plan.Expiry)); parseErr == nil {
					if exp.After(now) {
						return true
					}
					continue
				}
			}
			if strings.EqualFold(strings.TrimSpace(plan.Status), "S") {
				return true
			}
		}
	}
	return false
}

// HasActiveSubscription checks whether the stored JioHotstar user token includes an active plan.
func HasActiveSubscription() bool {
	return defaultClient.HasActiveSubscription()
}

// EnsureFreshSession calls /v2/start when the stored JioHotstar token is near expiry to pick up rotated tokens.
func (c *Client) EnsureFreshSession() error {
	creds, err := c.ReadCredentials()
	if err != nil || creds == nil || creds.UserToken == "" {
		return ErrNotLoggedIn
	}
	if exp, ok := parseJWTExpiry(creds.UserToken); ok && exp.Sub(c.now()) > tokenRefreshWindow {
		return nil
	}

	_, err, _ = c.refreshGroup.Do("refresh", func() (any, error) {
		payload, mErr := c.freshstartPayload(c.GetDeviceID(), 2)
		if mErr != nil {
			return nil, mErr
		}
		status, body, _, reqErr := c.doBFFRequest(fasthttp.MethodPost, "/v2/start", payload, true)
		if reqErr != nil {
			return nil, reqErr
		}
		if status != fasthttp.StatusOK {
			return nil, &APIError{
				StatusCode: status,
				Message:    extractBFFErrorMessage(status, body),
			}
		}
		return nil, nil
	})
	return err
}

// Logout clears persisted JioHotstar credentials without disturbing JioTV or Zee5 sessions.
func (c *Client) Logout() error {
	c.InvalidateCaches()
	if store.KVS == nil {
		return nil
	}
	for _, key := range []string{storeKeyUserToken, storeKeyPhone, storeKeyCookies} {
		if err := store.Delete(key); err != nil {
			return err
		}
	}
	return nil
}

// Logout clears persisted JioHotstar credentials via the shared default client.
func Logout() error {
	return defaultClient.Logout()
}
