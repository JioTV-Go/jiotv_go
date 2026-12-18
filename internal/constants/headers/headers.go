package headers

// HTTP Header Names
const (
	// Standard HTTP headers
	ContentType    = "Content-Type"
	Accept         = "Accept"
	AcceptEncoding = "Accept-Encoding"
	UserAgent      = "User-Agent"
	Authorization  = "Authorization"
	Host           = "Host"
	AccessToken    = "accessToken"
	Origin         = "Origin"
	Referer        = "Referer"

	// Custom headers used by JioTV API
	DeviceType  = "devicetype"
	VersionCode = "versionCode"
	OS          = "os"
	XAPIKey     = "x-api-key"

	// Headers required by the premium provider APIs
	XAccessToken = "X-AccessToken"
	XVersionCode = "X-VersionCode"
	XPlatform    = "X-Platform"

	// Headers required by Zee5 APIs
	Zee5DeviceID         = "device_id"
	Zee5GuestToken       = "x-z5-guest-token"
	Zee5Esk              = "esk"
	Zee5AccessTokenLower = "x-access-token"

	// Headers required by JioHotstar web BFF APIs
	JioHotstarPlatform        = "X-HS-Platform"
	JioHotstarCountryCode     = "X-Country-Code"
	JioHotstarAcceptLanguage  = "X-HS-Accept-language"
	JioHotstarAcceptLangLower = "accept-language"
	JioHotstarRequestID       = "X-Request-Id"
	JioHotstarHSRequestID     = "x-hs-request-id"
	JioHotstarDeviceID        = "x-hs-device-id"
	JioHotstarClientTargeting = "X-HS-Client-Targeting"
	JioHotstarIsRetry         = "x-hs-is-retry"
	JioHotstarApp             = "x-hs-app"
	JioHotstarClient          = "X-HS-Client"
	JioHotstarUserToken       = "x-hs-usertoken"
	JioHotstarUpdatedToken    = "x-hs-updatedusertoken"
)

// HTTP Header Values
const (
	// Content types
	ContentTypeJSON            = "application/json"
	ContentTypeJSONCharsetUTF8 = "application/json; charset=utf-8"

	// Accept values
	AcceptJSON         = "application/json"
	AcceptEncodingGzip = "gzip"

	// User agents
	UserAgentOkHttp = "okhttp/4.12.0"
	UserAgentPlayTV = "plaYtv/7.1.8 (Linux;Android 8.1.0) ExoPlayerLib/2.11.7"

	// Device info
	DeviceTypePhone = "phone"
	OSAndroid       = "android"
	// VersionCode422 mirrors BuildConfig.VERSION_CODE of the current JioTV app
	// (v7.1.8). Several APIs reject stale builds, so keep this in step with the
	// app rather than pinning an older value.
	VersionCode422 = "422"

	// Platform values for the X-Platform header used by premium provider APIs
	PlatformAndroid       = "android"
	PlatformAndroidMobile = "android_mobile"

	// APIKeyJio mirrors BuildConfig.API_KEY of the current JioTV app (v7.1.8).
	APIKeyJio = "l7xx938b6684ee9e4bbe8831a9a682b8e19f"

	// Zee5 header values
	Zee5Origin           = "https://www.zee5.com"
	Zee5Referer          = "https://www.zee5.com/"
	Zee5UserAgent        = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/135.0.0.0 Safari/537.36"
	Zee5AndroidUserAgent = "Dalvik/2.1.0 (Linux; U; Android 16; A015)"

	// JioHotstar header values
	JioHotstarOrigin            = "https://www.hotstar.com"
	JioHotstarReferer           = "https://www.hotstar.com/in"
	JioHotstarCDNReferer        = "https://www.hotstar.com/"
	JioHotstarUserAgent         = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36"
	JioHotstarAppVersionCode    = "261207000"
	JioHotstarClientHeaderValue = "platform:web;app_version:26.12.07.0;browser:Chrome;schema_version:0.0.1918;os:Windows;os_version:10;browser_version:134.0.0.0"
)
