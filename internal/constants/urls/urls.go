package urls

// Domain constants
const (
	// JioTV API domains
	JioTVAPIDomain = "jiotvapi.media.jio.com"
	TVMediaDomain  = "tv.media.jio.com"
	JioTVCDNDomain = "jiotvapi.cdn.jio.com"

	// Auth and API domains
	AuthMediaDomain = "auth.media.jio.com"
	APIJioDomain    = "api.jio.com"

	// EPG and data domains
	JioTVDataCDNDomain    = "jiotv.data.cdn.jio.com"
	JioTVCatchupCDNDomain = "jiotv.catchup.cdn.jio.com"
)

// Complete URL endpoints
const (
	// Authentication URLs
	RefreshTokenURL    = "https://auth.media.jio.com/tokenservice/apis/v1/refreshtoken?langId=6"
	RefreshSSOTokenURL = "https://tv.media.jio.com/apis/v2.0/loginotp/refresh?langId=6"

	// Channel listing URLs
	ChannelsAPIURL = "https://jiotvapi.cdn.jio.com/apis/v3.1/getMobileChannelList/get/?langId=6&os=android&devicetype=phone&usertype=JIO&version=315&langId=6"
	ChannelURL     = "https://jiotv.data.cdn.jio.com/apis/v3.1/getMobileChannelList/get/?os=android&devicetype=phone&usertype=tvYR7NSNn7rymo3F"

	// Premium provider URLs
	PlansAPIURL                = "https://tv.media.jio.com/apis/v2.1/plans/get?langId=6"
	ActivePlansAPIURL          = "https://jiotvapi.media.jio.com/userservice/apis/v1/plans"
	ProviderConfigAPIBaseURL   = "https://api-jiotv.media.jio.com"
	ProviderMetadataAPIBaseURL = "https://content-jiotv.media.jio.com"

	// Image base path for premium catalog artwork returned as relative paths
	ImageBaseURL = "https://img.media.jio.com/"

	// EPG URLs
	EPGURL            = "https://jiotv.data.cdn.jio.com/apis/v1.3/getepg/get?offset=%d&channel_id=%d"
	EPGPosterURL      = "https://jiotv.catchup.cdn.jio.com/dare_images/shows"
	EPGPosterURLSlash = "https://jiotv.catchup.cdn.jio.com/dare_images/shows/"

	// Zee5 API URLs
	Zee5LaunchAPIURL      = "https://launchapi.zee5.com/appconfig?country=IN&platform_name=android_app&lang=en&version=1"
	Zee5ChannelsAPIURL    = "https://gwapi.zee5.com/v1/channel?country=IN&translation=en&page=1&page_size=500"
	Zee5SinglePlaybackURL = "https://spapi.zee5.com/singlePlayback/getDetails/secure"
	Zee5EPGURL            = "https://gwapi.zee5.com/v1/epg"
	Zee5SendOTPURL        = "https://auth.zee5.com/v1/user/sendotp"
	Zee5VerifyOTPURL      = "https://auth.zee5.com/v1/user/verifyotp"
	Zee5RenewTokenURL     = "https://auth.zee5.com/v1/user/renew"
	Zee5SubscriptionURL   = "https://subscriptionapi.zee5.com/v1/subscription?translation=en&country=IN&include_all=true"
	Zee5ImageBaseURL      = "https://akamaividz2.zee5.com/image/upload/w_360,h_203,c_scale,f_webp,q_auto:eco/resources/"

	// JioHotstar web URLs
	JioHotstarBaseURL          = "https://www.hotstar.com"
	JioHotstarHomePageURL      = "https://www.hotstar.com/in"
	JioHotstarBFFBaseURL       = "https://www.hotstar.com/api/internal/bff"
	JioHotstarSitemapLiveTVURL = "https://www.hotstar.com/in/new-sitemap-LIVE_TV-1.xml"
	JioHotstarSitemapShowURL   = "https://www.hotstar.com/in/new-sitemap-SHOW_LIVE-1.xml"
	JioHotstarSitemapNewsURL   = "https://www.hotstar.com/in/new-sitemap-NEWS_LIVE-1.xml"
	JioHotstarSitemapSportURL  = "https://www.hotstar.com/in/new-sitemap-SPORT_LIVE-1.xml"
	JioHotstarImageBaseURL     = "https://img10.hotstar.com/image/upload/f_auto/"
)

// URL path patterns (for string formatting)
const (
	// Playback URL patterns
	PlaybackAPIPath = "/playback/apis/v1.1/geturl?langId=6"
)
