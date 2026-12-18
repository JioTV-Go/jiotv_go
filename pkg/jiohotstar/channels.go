package jiohotstar

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/jiotv-go/jiotv_go/v3/internal/constants/headers"
	"github.com/valyala/fasthttp"
)

const (
	playerCapabilitiesJSON  = `{"ads":["non_ssai"],"audio_channel":["stereo"],"container":["fmp4","ts"],"dvr":["short"],"dynamic_range":["sdr"],"encryption":["plain","widevine"],"ladder":["web","tv","phone"],"package":["dash","hls"],"resolution":["sd","hd"],"video_codec":["h264"],"true_resolution":["sd","hd"]}`
	playerDRMParametersJSON = `{"hdcp_version":["HDCP_V1"],"widevine_security_level":["SW_SECURE_DECODE","SW_SECURE_CRYPTO"],"playready_security_level":[]}`
	ent24x7TrayPath         = "/v2/pages/tray_details?tray_id=tp-ed_COSks94EEAEaAQAwATgA&tray_title=Entertainment+24X7&tray_type=reco-editorial"
)

// PlaybackAsset describes a resolved JioHotstar stream URL and optional Widevine license URL.
type PlaybackAsset struct {
	URL        string
	LicenseURL string
	IsDRM      bool
}

// LiveChannel describes a verified JioHotstar linear or live channel mapped to JioTV Go taxonomy IDs.
type LiveChannel struct {
	ID                   string
	RawID                string
	Name                 string
	LogoURL              string
	Category             int
	Language             int
	IsHD                 bool
	RequiresSubscription bool
	WatchFilter          string
}

type sitemapURLSet struct {
	URLs []struct {
		Loc string `xml:"loc"`
	} `xml:"url"`
}

type discoveredCandidate struct {
	RawID         string
	Name          string
	LogoPath      string
	Language      int
	Category      int
	WatchFilter   string
	SourceKind    string // live_tv, show_live, news_live, sport_live, bff_live
	FromBFFLive   bool
	FromWatchMeta bool
	IsHD          bool
	ExplicitSub   *bool
}

type knownChannelFallback struct {
	Title    string
	Category int
	Language int
	LogoPath string
}

var knownLinearFallbacks = map[string]knownChannelFallback{
	"1540072843": {Title: "TATA IPL TV", Category: 8, Language: 1, LogoPath: "sources/r1/cms/prod/1057/1782285911057-b"},
	"1540072704": {Title: "ICC Champions TV", Category: 8, Language: 1, LogoPath: "sources/r1/cms/prod/8651/1782285268651-b"},
	"1540072851": {Title: "Star Sports Cricket Classics", Category: 8, Language: 1, LogoPath: "sources/r1/cms/prod/7739/1782284837739-b"},
	"1540072848": {Title: "Follow The Blues", Category: 8, Language: 1, LogoPath: "sources/r1/cms/prod/9080/1793261069080-b"},
	"1540073134": {Title: "Star Vijay Classics", Category: 5, Language: 8, LogoPath: "sources/r1/cms/prod/9026/1783431949026-h"},
	"1540074035": {Title: "Star Vijay Kalakkal Comedy", Category: 5, Language: 8, LogoPath: "sources/r1/cms/prod/8806/1783431318806-h"},
	"1540074041": {Title: "Star Vijay Super Singer", Category: 13, Language: 8, LogoPath: "sources/r1/cms/prod/9408/1783431839408-h"},
	"1540074038": {Title: "Star Vijay Movie Time", Category: 6, Language: 8, LogoPath: "sources/r1/cms/prod/551/1783431460551-h"},
	"1540074032": {Title: "Star Vijay Fun Games", Category: 5, Language: 8, LogoPath: "sources/r1/cms/prod/1469/1783430931469-h"},
	"1540089964": {Title: "Savdhaan India - Crime 24/7", Category: 5, Language: 1, LogoPath: "sources/r1/cms/prod/3723/1796911263723-h"},
	"1271698275": {Title: "BBS20: 24 HRS Channel", Category: 5, Language: 1, LogoPath: "sources/r1/cms/prod/8464/1788708838464-b"},
	"1271698289": {Title: "BBS10: 24X7 Stream", Category: 5, Language: 8, LogoPath: "sources/r1/cms/prod/945/1788866480945-b"},
	"1271698292": {Title: "BBS10: 24X7 Stream", Category: 5, Language: 11, LogoPath: "sources/r1/cms/prod/1963/1793019361963-b"},
	"1271698294": {Title: "BBS13: 24X7 Stream", Category: 5, Language: 13, LogoPath: "sources/r1/cms/prod/7246/1788706787246-b"},
}

// knownLinearTVChannels lists JioHotstar's /in/tv/<slug>/<id>/live/watch (LIVE_TV) channels
// whose watch pages exist in BFF even though they are omitted from new-sitemap-LIVE_TV-1.xml.
var knownLinearTVChannels = map[string]knownChannelFallback{
	"1260000025": {Title: "Star Sports Hindi 1", Category: 8, Language: 1, LogoPath: "sources/r1/cms/prod/7198/597198-h"},
	"1260000035": {Title: "Star Sports 1", Category: 8, Language: 6, LogoPath: "sources/r1/cms/prod/7194/597194-h"},
	"1260000033": {Title: "Star Sports 2", Category: 8, Language: 6, LogoPath: "sources/r1/cms/prod/7196/597196-h"},
	"1260000034": {Title: "Star Sports Select HD1", Category: 8, Language: 6, LogoPath: "sources/r1/cms/prod/7226/597226-h"},
	"1260000024": {Title: "Star Sports Select HD2", Category: 8, Language: 6, LogoPath: "sources/r1/cms/prod/7227/597227-h"},
	"1260000017": {Title: "StarPlus", Category: 5, Language: 1, LogoPath: "sources/r1/cms/prod/7049/597049-h"},
	"1260000031": {Title: "Star Bharat", Category: 5, Language: 1, LogoPath: "sources/r1/cms/prod/7236/597236-h"},
	"1260000040": {Title: "Star Gold", Category: 6, Language: 1, LogoPath: "sources/r1/cms/prod/7211/597211-h"},
	"1260000020": {Title: "Star Utsav", Category: 5, Language: 1, LogoPath: "sources/r1/cms/prod/104/1739269240104-i"},
	"1260000018": {Title: "Star Vijay", Category: 5, Language: 8, LogoPath: "sources/r1/cms/prod/7209/597209-h"},
	"1260000016": {Title: "Star Maa", Category: 5, Language: 11, LogoPath: "sources/r1/cms/prod/7230/597230-h"},
	"1260000008": {Title: "Star Maa Movies", Category: 6, Language: 11, LogoPath: "sources/r1/cms/prod/7231/597231-h"},
	"1260000019": {Title: "Maa Gold", Category: 6, Language: 11, LogoPath: "sources/r1/cms/prod/7234/597234-h"},
	"1260000014": {Title: "Star Jalsha", Category: 5, Language: 5, LogoPath: "sources/r1/cms/prod/7087/1739269057087-i"},
	"1260000039": {Title: "Jalsha Movies", Category: 6, Language: 5, LogoPath: "sources/r1/cms/prod/7202/597202-h"},
	"1260000006": {Title: "Star Pravah", Category: 5, Language: 2, LogoPath: "sources/r1/cms/prod/7216/597216-h"},
	"1260000002": {Title: "Star Suvarna", Category: 5, Language: 13, LogoPath: "sources/r1/cms/prod/6127/1739269326127-i"},
	"1260000043": {Title: "Star Suvarna Plus", Category: 6, Language: 13, LogoPath: "sources/r1/cms/prod/7203/597203-h"},
	"1260000012": {Title: "Asianet", Category: 5, Language: 7, LogoPath: "sources/r1/cms/prod/7199/597199-h"},
	"1260000004": {Title: "Asianet Plus", Category: 5, Language: 7, LogoPath: "sources/r1/cms/prod/975/1739269410975-i"},
	"1260000042": {Title: "Asianet Movies", Category: 6, Language: 7, LogoPath: "sources/r1/cms/prod/7215/597215-h"},
}

var slugAcronyms = map[string]string{
	"tv":    "TV",
	"tv18":  "TV18",
	"ipl":   "IPL",
	"icc":   "ICC",
	"tata":  "TATA",
	"cnbc":  "CNBC",
	"cnn":   "CNN",
	"ne":    "NE",
	"up":    "UP",
	"mp":    "MP",
	"ncr":   "NCR",
	"hrs":   "HRS",
	"24x7":  "24X7",
	"bbs":   "BBS",
	"bbs10": "BBS10",
	"bbs13": "BBS13",
	"bbs20": "BBS20",
}

// GetChannels discovers, verifies, maps, and caches JioHotstar live channels.
func (c *Client) GetChannels() ([]LiveChannel, error) {
	c.channelsMu.Lock()
	if len(c.cachedChannels) > 0 && c.now().Sub(c.channelsFetchedAt) < channelsCacheTTL {
		out := make([]LiveChannel, len(c.cachedChannels))
		copy(out, c.cachedChannels)
		c.channelsMu.Unlock()
		return out, nil
	}
	c.channelsMu.Unlock()

	candidates, err := c.discoverCandidates()
	if err != nil {
		return nil, err
	}

	mapped := c.finalizeCandidates(candidates)

	c.channelsMu.Lock()
	c.cachedChannels = make([]LiveChannel, len(mapped))
	copy(c.cachedChannels, mapped)
	c.channelsFetchedAt = c.now()
	c.channelsMu.Unlock()

	return mapped, nil
}

// GetChannels fetches, maps, and caches JioHotstar live channels using the default client.
func GetChannels() ([]LiveChannel, error) {
	return defaultClient.GetChannels()
}

func (c *Client) discoverCandidates() (map[string]*discoveredCandidate, error) {
	var mu sync.Mutex
	candidates := make(map[string]*discoveredCandidate)
	orderedIDs := make([]string, 0, 40)

	upsert := func(item discoveredCandidate) {
		if strings.TrimSpace(item.RawID) == "" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		existing, exists := candidates[item.RawID]
		if !exists {
			copyItem := item
			candidates[item.RawID] = &copyItem
			orderedIDs = append(orderedIDs, item.RawID)
			return
		}
		if item.FromBFFLive {
			existing.FromBFFLive = true
		}
		if item.LogoPath != "" && existing.LogoPath == "" {
			existing.LogoPath = item.LogoPath
		}
		if item.Name != "" && (existing.Name == "" || (item.FromBFFLive && !strings.Contains(item.Name, "-"))) {
			existing.Name = item.Name
		}
		if item.Language != 0 && existing.Language == 0 {
			existing.Language = item.Language
		}
		if item.Category != 0 && (existing.Category == 0 || item.Category != 5) {
			existing.Category = item.Category
		}
		if item.WatchFilter != "" {
			existing.WatchFilter = item.WatchFilter
		}
		if item.IsHD {
			existing.IsHD = true
		}
	}

	type sitemapSpec struct {
		url        string
		sourceKind string
		filter     string
	}
	// Only fetch linear broadcast news sitemaps (plus knownLinearTVChannels below).
	// Hotstar's LIVE_TV-1, SHOW_LIVE-1, and SPORT_LIVE-1 sitemaps contain thematic 24x7
	// clip/show replay FAST streams (e.g. Star Vijay Super Singer, Savdhaan India 24/7,
	// TATA IPL TV, BBS10) rather than actual linear TV broadcast channels.
	sitemaps := []sitemapSpec{
		{url: c.Endpoints.SitemapNewsURL, sourceKind: "news_live", filter: "content_type=clip"},
	}

	var wg sync.WaitGroup
	var anySitemapErr error
	var sitemapSuccess int

	for _, sm := range sitemaps {
		if strings.TrimSpace(sm.url) == "" {
			continue
		}
		wg.Add(1)
		go func(spec sitemapSpec) {
			defer wg.Done()
			items, smErr := c.fetchSitemapCandidates(spec.url, spec.sourceKind, spec.filter)
			mu.Lock()
			if smErr != nil {
				anySitemapErr = smErr
			} else {
				sitemapSuccess++
			}
			mu.Unlock()
			for _, it := range items {
				upsert(it)
			}
		}(sm)
	}

	// Query the live_news BFF page concurrently for linear broadcast news channels.
	useUser := c.IsLoggedIn()
	bffPaths := []struct {
		path        string
		onlyWithTag bool
		defaultCat  int
	}{
		{path: "/v2/pages/live_news", onlyWithTag: false, defaultCat: 12},
	}

	if strings.TrimSpace(c.Endpoints.BFFBaseURL) != "" {
		// Ensure session is primed before spinning goroutines so freshstart isn't called redundantly.
		if !useUser {
			_, _, _ = c.ensureGuestSession()
		}
		for _, bp := range bffPaths {
			wg.Add(1)
			go func(spec struct {
				path        string
				onlyWithTag bool
				defaultCat  int
			}) {
				defer wg.Done()
				items, bffErr := c.fetchBFFCandidates(spec.path, spec.onlyWithTag, spec.defaultCat, useUser)
				if bffErr != nil {
					return
				}
				for _, it := range items {
					upsert(it)
				}
			}(bp)
		}
	}

	wg.Wait()

	if len(candidates) == 0 && anySitemapErr != nil && sitemapSuccess == 0 {
		return nil, anySitemapErr
	}

	// Include linear LIVE_TV channels omitted from Hotstar's public LIVE_TV sitemap
	// (such as Star Sports 1, Star Sports Hindi 1, Star Sports 2, Select 1/2, and Star network channels).
	for rawID, meta := range knownLinearTVChannels {
		upsert(discoveredCandidate{
			RawID:         rawID,
			Name:          meta.Title,
			LogoPath:      meta.LogoPath,
			Language:      meta.Language,
			Category:      meta.Category,
			WatchFilter:   "content_type=live_tv",
			SourceKind:    "live_tv",
			FromWatchMeta: true,
		})
	}

	// Enrich/verify candidates via /v2/pages/watch when logged in:
	// - Validate sport_live items from sitemaps actually have an active stream_type == STREAM_LIVE URL.
	// - Fill missing logos/languages/official titles for linear LIVE_TV / SHOW_LIVE items.
	if useUser && strings.TrimSpace(c.Endpoints.BFFBaseURL) != "" {
		var verifyWg sync.WaitGroup
		sem := make(chan struct{}, 4)

		mu.Lock()
		idsSnapshot := make([]string, len(orderedIDs))
		copy(idsSnapshot, orderedIDs)
		mu.Unlock()

		for _, id := range idsSnapshot {
			cand := candidates[id]
			if cand == nil {
				continue
			}
			needsProbe := cand.SourceKind == "live_tv" && (cand.LogoPath == "" || cand.Language == 0)
			if !needsProbe {
				continue
			}

			verifyWg.Add(1)
			go func(item *discoveredCandidate) {
				defer verifyWg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				res, err := c.probeWatchMetadata(item.RawID, item.WatchFilter)
				if err != nil {
					return
				}
				mu.Lock()
				defer mu.Unlock()
				if item.SourceKind == "sport_live" && !res.hasPlayableLiveURL {
					// Stale match sitemap entry (archived / no longer STREAM_LIVE).
					delete(candidates, item.RawID)
					return
				}
				if res.hasPlayableLiveURL && item.SourceKind == "sport_live" {
					item.FromBFFLive = true
				}
				if res.title != "" {
					item.Name = res.title
					item.FromWatchMeta = true
				}
				if res.logoPath != "" {
					item.LogoPath = res.logoPath
				}
				if res.language != 0 {
					item.Language = res.language
				}
				if res.contentType != "" && item.WatchFilter == "" {
					item.WatchFilter = "content_type=" + res.contentType
				}
			}(cand)
		}
		verifyWg.Wait()
	} else {
		// Unauthenticated mode cannot probe SPORT_LIVE URLs for expiration; keep only items actively marked LIVE in BFF trays.
		mu.Lock()
		for id, cand := range candidates {
			if cand.SourceKind == "sport_live" && !cand.FromBFFLive {
				delete(candidates, id)
			}
		}
		mu.Unlock()
	}

	return candidates, nil
}

func (c *Client) finalizeCandidates(candidates map[string]*discoveredCandidate) []LiveChannel {
	out := make([]LiveChannel, 0, len(candidates))

	// Deterministic sort order before duplicate resolution: sports/tv -> show_live -> news_live, then numeric ID
	rawList := make([]*discoveredCandidate, 0, len(candidates))
	for _, cand := range candidates {
		rawList = append(rawList, cand)
	}
	sort.SliceStable(rawList, func(i, j int) bool {
		pi := sourcePriority(rawList[i].SourceKind)
		pj := sourcePriority(rawList[j].SourceKind)
		if pi != pj {
			return pi < pj
		}
		return rawList[i].RawID < rawList[j].RawID
	})

	// Count title occurrences across different languages so e.g. BBS10 Tamil vs Telugu stays distinct,
	// while exact same-title + same-language duplicates (such as Savdhaan India duplicate IDs) collapse cleanly.
	titleLangSet := make(map[string]map[int]struct{})
	resolvedList := make([]LiveChannel, 0, len(rawList))

	for _, cand := range rawList {
		fb, hasFB := knownLinearFallbacks[cand.RawID]

		title := cleanChannelTitle(cand.Name)
		if (title == "" || (!cand.FromBFFLive && !cand.FromWatchMeta)) && hasFB && fb.Title != "" {
			title = fb.Title
		}
		if title == "" {
			title = cand.RawID
		}

		lang := cand.Language
		if lang == 0 && hasFB {
			lang = fb.Language
		}
		if lang == 0 {
			lang = inferLanguageFromText(title)
		}

		cat := cand.Category
		if hasFB && fb.Category != 0 {
			cat = fb.Category
		}
		if cat == 0 {
			cat = inferCategoryFromText(title, cand.SourceKind)
		}

		logoPath := cand.LogoPath
		if logoPath == "" && hasFB {
			logoPath = fb.LogoPath
		}
		logoURL := c.buildImageURL(logoPath)

		watchFilter := cand.WatchFilter
		if watchFilter == "" {
			watchFilter = "content_type=clip"
		}

		requiresSub := cat != 12 && cat != 16

		normTitle := normalizeDedupeTitle(title)
		if titleLangSet[normTitle] == nil {
			titleLangSet[normTitle] = make(map[int]struct{})
		}
		titleLangSet[normTitle][lang] = struct{}{}

		resolvedList = append(resolvedList, LiveChannel{
			ID:                   ChannelID(cand.RawID),
			RawID:                cand.RawID,
			Name:                 title,
			LogoURL:              logoURL,
			Category:             cat,
			Language:             lang,
			IsHD:                 cand.IsHD || strings.Contains(strings.ToUpper(title), "HD"),
			RequiresSubscription: requiresSub,
			WatchFilter:          watchFilter,
		})
	}

	seenTitleLang := make(map[string]struct{}, len(resolvedList))
	for _, ch := range resolvedList {
		normTitle := normalizeDedupeTitle(ch.Name)
		dedupeKey := normTitle + "|" + strconv.Itoa(ch.Language)
		if _, dup := seenTitleLang[dedupeKey]; dup {
			continue
		}
		seenTitleLang[dedupeKey] = struct{}{}

		if len(titleLangSet[normTitle]) > 1 && ch.Language != 0 {
			if langName := mapLanguageIDToName(ch.Language); langName != "" {
				ch.Name = ch.Name + " (" + langName + ")"
			}
		}
		out = append(out, ch)
	}

	return out
}

func sourcePriority(kind string) int {
	switch kind {
	case "bff_live", "sport_live":
		return 0
	case "live_tv":
		return 1
	case "show_live":
		return 2
	case "news_live":
		return 3
	default:
		return 4
	}
}

func (c *Client) fetchSitemapCandidates(sitemapURL, sourceKind, defaultFilter string) ([]discoveredCandidate, error) {
	status, _, _, body, err := c.doHTTP(fasthttp.MethodGet, sitemapURL, nil, map[string]string{
		headers.Accept:         "application/xml,text/xml,*/*",
		headers.AcceptEncoding: headers.AcceptEncodingGzip,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch jiohotstar sitemap %s: %w", sitemapURL, err)
	}
	if status != fasthttp.StatusOK {
		return nil, fmt.Errorf("jiohotstar sitemap %s returned status %d", sitemapURL, status)
	}

	var parsed sitemapURLSet
	if err := xml.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("failed to decode jiohotstar sitemap %s: %w", sitemapURL, err)
	}

	items := make([]discoveredCandidate, 0, len(parsed.URLs))
	for _, u := range parsed.URLs {
		rawID, slug := parseWatchURLSlugAndID(u.Loc)
		if rawID == "" {
			continue
		}
		title := humanizeSlug(slug)
		cat := inferCategoryFromText(title, sourceKind)
		lang := inferLanguageFromText(title)
		items = append(items, discoveredCandidate{
			RawID:       rawID,
			Name:        title,
			Category:    cat,
			Language:    lang,
			WatchFilter: defaultFilter,
			SourceKind:  sourceKind,
		})
	}
	return items, nil
}

func parseWatchURLSlugAndID(rawURL string) (string, string) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", ""
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	for i, seg := range parts {
		if len(seg) >= 6 && isAllDigits(seg) {
			slug := ""
			if i > 0 {
				slug = parts[i-1]
			}
			return seg, slug
		}
	}
	return "", ""
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (c *Client) fetchBFFCandidates(path string, onlyWithLiveBadge bool, defaultCat int, useUserToken bool) ([]discoveredCandidate, error) {
	status, body, _, err := c.doBFFRequest(fasthttp.MethodGet, path, nil, useUserToken)
	if err != nil {
		return nil, err
	}
	if status != fasthttp.StatusOK {
		return nil, fmt.Errorf("jiohotstar BFF %s returned status %d", path, status)
	}
	return extractBFFPageCandidates(body, onlyWithLiveBadge, defaultCat), nil
}

func extractBFFPageCandidates(body []byte, onlyWithLiveBadge bool, defaultCat int) []discoveredCandidate {
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}

	var out []discoveredCandidate
	var walk func(v any)
	walk = func(v any) {
		switch node := v.(type) {
		case map[string]any:
			if cand, ok := parseBFFCardNode(node, onlyWithLiveBadge, defaultCat); ok {
				out = append(out, cand)
				return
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

func parseBFFCardNode(node map[string]any, onlyWithLiveBadge bool, defaultCat int) (discoveredCandidate, bool) {
	actions, hasActions := node["actions"].(map[string]any)
	if !hasActions {
		return discoveredCandidate{}, false
	}

	pageURL := extractWatchPageURL(actions)
	if pageURL == "" {
		return discoveredCandidate{}, false
	}

	contentID, filter := parseBFFWatchURL(pageURL)
	if contentID == "" {
		if cid, ok := node["content_id"].(string); ok {
			contentID = strings.TrimSpace(cid)
		}
	}
	if contentID == "" {
		return discoveredCandidate{}, false
	}

	hasLiveBadge := nodeHasLiveBadge(node)
	if onlyWithLiveBadge && !hasLiveBadge {
		return discoveredCandidate{}, false
	}

	title := extractCardTitle(node)
	logoPath := extractCardImage(node)
	lang := extractCardLanguage(node)
	cat := defaultCat
	if cat == 0 {
		cat = inferCategoryFromText(title, "bff_live")
	}

	return discoveredCandidate{
		RawID:       contentID,
		Name:        title,
		LogoPath:    logoPath,
		Language:    lang,
		Category:    cat,
		WatchFilter: filter,
		SourceKind:  "bff_live",
		FromBFFLive: true,
	}, true
}

func extractWatchPageURL(actions map[string]any) string {
	clicks, ok := actions["on_click"].([]any)
	if !ok {
		return ""
	}
	for _, rawClick := range clicks {
		clickMap, ok := rawClick.(map[string]any)
		if !ok {
			continue
		}
		if pn, ok := clickMap["page_navigation"].(map[string]any); ok {
			if pu, ok := pn["page_url"].(string); ok && strings.Contains(pu, "/watch") {
				return pu
			}
		}
	}
	return ""
}

func parseBFFWatchURL(pageURL string) (string, string) {
	parsed, err := url.Parse(pageURL)
	if err != nil {
		return "", ""
	}
	q := parsed.Query()
	return strings.TrimSpace(q.Get("content_id")), strings.TrimSpace(q.Get("filters"))
}

func nodeHasLiveBadge(node map[string]any) bool {
	if lb, ok := node["live_badge"]; ok && lb != nil {
		return true
	}
	for _, key := range []string{"spotlight_info", "badge"} {
		if m, ok := node[key].(map[string]any); ok {
			if bt, ok := m["badge_type"].(string); ok && strings.EqualFold(bt, "LIVE") {
				return true
			}
			if bt, ok := m["badge_text"].(string); ok && strings.EqualFold(bt, "LIVE") {
				return true
			}
		}
	}
	if meta, ok := node["live_info"].(map[string]any); ok {
		if status, ok := meta["status"].(string); ok && strings.EqualFold(status, "LIVE") {
			return true
		}
	}
	return false
}

func extractCardTitle(node map[string]any) string {
	if footer, ok := node["footer"].(map[string]any); ok {
		if t, ok := footer["title"].(string); ok && strings.TrimSpace(t) != "" {
			return strings.TrimSpace(t)
		}
	}
	if ecp, ok := node["expanded_content_poster"].(map[string]any); ok {
		if ci, ok := ecp["content_info"].(map[string]any); ok {
			if t, ok := ci["title"].(string); ok && strings.TrimSpace(t) != "" {
				return strings.TrimSpace(t)
			}
		}
	}
	if img, ok := node["image"].(map[string]any); ok {
		if alt, ok := img["alt"].(string); ok && strings.TrimSpace(alt) != "" {
			return strings.TrimSpace(alt)
		}
	}
	if t, ok := node["title"].(string); ok {
		return strings.TrimSpace(t)
	}
	return ""
}

func extractCardImage(node map[string]any) string {
	if img, ok := node["image"].(map[string]any); ok {
		if src, ok := img["src"].(string); ok && strings.TrimSpace(src) != "" {
			return strings.TrimSpace(src)
		}
	}
	if ecp, ok := node["expanded_content_poster"].(map[string]any); ok {
		if img, ok := ecp["image"].(map[string]any); ok {
			if src, ok := img["src"].(string); ok && strings.TrimSpace(src) != "" {
				return strings.TrimSpace(src)
			}
		}
	}
	return ""
}

func extractCardLanguage(node map[string]any) int {
	if ecp, ok := node["expanded_content_poster"].(map[string]any); ok {
		if ci, ok := ecp["content_info"].(map[string]any); ok {
			if langs, ok := ci["languages"].([]any); ok {
				for _, item := range langs {
					if m, ok := item.(map[string]any); ok {
						if val, ok := m["value"].(string); ok {
							if id := mapLanguageNameToID(val); id != 0 {
								return id
							}
						}
					}
				}
			}
		}
	}
	return 0
}

type watchMetaProbe struct {
	title              string
	logoPath           string
	language           int
	contentType        string
	streamType         string
	hasPlayableLiveURL bool
	playbackURL        string
	licenseURL         string
	isDRM              bool
	err                error
}

func (c *Client) probeWatchMetadata(rawID, watchFilter string) (watchMetaProbe, error) {
	w, err := c.fetchWatchPage(rawID, watchFilter)
	if err != nil {
		return watchMetaProbe{}, err
	}
	return parseWatchPageResult(w), nil
}

func (c *Client) fetchWatchPage(rawID, watchFilter string) ([]byte, error) {
	return c.fetchWatchPageWithDRM(rawID, watchFilter, true)
}

func (c *Client) fetchWatchPageWithDRM(rawID, watchFilter string, allowDRM bool) ([]byte, error) {
	filter := strings.TrimSpace(watchFilter)
	if filter == "" {
		filter = "content_type=clip"
	}
	q := url.Values{}
	q.Set("content_id", RawChannelID(rawID))
	q.Set("filters", filter)
	capabilities := playerCapabilitiesJSON
	if allowDRM {
		q.Set("drm_parameters", playerDRMParametersJSON)
	} else {
		capabilities = strings.Replace(capabilities, `["plain","widevine"]`, `["plain"]`, 1)
	}
	q.Set("client_capabilities", capabilities)

	path := "/v2/pages/watch?" + q.Encode()
	status, body, _, err := c.doBFFRequest(fasthttp.MethodGet, path, nil, true)
	if err != nil {
		return nil, err
	}
	if status == fasthttp.StatusUnauthorized {
		if refreshErr := c.EnsureFreshSession(); refreshErr == nil {
			status, body, _, err = c.doBFFRequest(fasthttp.MethodGet, path, nil, true)
			if err != nil {
				return nil, err
			}
		}
	}
	if status != fasthttp.StatusOK {
		return nil, &APIError{
			StatusCode: status,
			Message:    extractBFFErrorMessage(status, body),
		}
	}
	return body, nil
}

type watchMediaEntry struct {
	ContentURL   string `json:"content_url"`
	LicenseURL   string `json:"license_url"`
	PlaybackTags string `json:"playback_tags"`
}

type watchPagePayload struct {
	Success struct {
		Page struct {
			Spaces map[string]struct {
				WidgetWrappers []struct {
					Template string `json:"template"`
					Widget   struct {
						Data struct {
							PlayerConfig struct {
								MediaAssetV2 struct {
									Primary  watchMediaEntry `json:"primary"`
									Fallback watchMediaEntry `json:"fallback"`
								} `json:"media_asset_v2"`
								MediaAsset struct {
									Primary  watchMediaEntry `json:"primary"`
									Fallback watchMediaEntry `json:"fallback"`
								} `json:"media_asset"`
								ContentMetadata struct {
									ContentType    string `json:"content_type"`
									StreamType     string `json:"stream_type"`
									AudioLanguages []struct {
										Name string `json:"name"`
									} `json:"audio_languages"`
									TitleCutout struct {
										Alt string `json:"alt"`
									} `json:"title_cutout"`
								} `json:"content_metadata"`
								CastImage struct {
									Src string `json:"src"`
									Alt string `json:"alt"`
								} `json:"cast_image"`
							} `json:"player_config"`
							PlayerErrorWidget map[string]any `json:"player_error_widget"`
						} `json:"data"`
					} `json:"widget"`
				} `json:"widget_wrappers"`
			} `json:"spaces"`
		} `json:"page"`
	} `json:"success"`
}

func firstWatchMediaEntry(entries ...watchMediaEntry) watchMediaEntry {
	for _, entry := range entries {
		if strings.TrimSpace(entry.ContentURL) != "" {
			return entry
		}
	}
	return watchMediaEntry{}
}

func parseWatchPageResult(body []byte) watchMetaProbe {
	return parseWatchPageResultWithDRM(body, true)
}

func parseWatchPageResultWithDRM(body []byte, allowDRM bool) watchMetaProbe {
	var parsed watchPagePayload
	if err := json.Unmarshal(body, &parsed); err != nil {
		return watchMetaProbe{err: fmt.Errorf("failed to decode jiohotstar watch response: %w", err)}
	}

	var result watchMetaProbe
	playerSpace, ok := parsed.Success.Page.Spaces["player"]
	if !ok {
		return watchMetaProbe{err: errors.New("jiohotstar watch response missing player space")}
	}

	for _, wr := range playerSpace.WidgetWrappers {
		if wr.Template != "PlayerWidget" {
			continue
		}
		pc := wr.Widget.Data.PlayerConfig
		result.streamType = strings.TrimSpace(pc.ContentMetadata.StreamType)
		result.contentType = strings.TrimSpace(pc.ContentMetadata.ContentType)
		result.logoPath = strings.TrimSpace(pc.CastImage.Src)
		result.title = cleanChannelTitle(pc.CastImage.Alt)
		if result.title == "" {
			result.title = cleanChannelTitle(pc.ContentMetadata.TitleCutout.Alt)
		}
		for _, a := range pc.ContentMetadata.AudioLanguages {
			if langID := mapLanguageNameToID(a.Name); langID != 0 {
				result.language = langID
				break
			}
		}

		chosen := firstWatchMediaEntry(
			pc.MediaAssetV2.Primary,
			pc.MediaAsset.Primary,
			pc.MediaAssetV2.Fallback,
			pc.MediaAsset.Fallback,
		)
		if !allowDRM {
			chosen = watchMediaEntry{}
			for _, entry := range []watchMediaEntry{pc.MediaAssetV2.Primary, pc.MediaAsset.Primary, pc.MediaAssetV2.Fallback, pc.MediaAsset.Fallback} {
				u, err := url.Parse(strings.TrimSpace(entry.ContentURL))
				if err == nil && u.Host != "" && strings.HasSuffix(strings.ToLower(u.Path), ".m3u8") && strings.TrimSpace(entry.LicenseURL) == "" && !strings.Contains(strings.ToLower(entry.PlaybackTags), "widevine") {
					chosen = entry
					break
				}
			}
		}
		streamURL := strings.TrimSpace(chosen.ContentURL)
		licenseURL := strings.TrimSpace(chosen.LicenseURL)
		tagsLower := strings.ToLower(chosen.PlaybackTags)

		result.playbackURL = streamURL
		result.licenseURL = licenseURL
		if parsedURL, parseErr := url.Parse(streamURL); parseErr == nil {
			result.isDRM = licenseURL != "" ||
				strings.Contains(tagsLower, "widevine") ||
				strings.HasSuffix(strings.ToLower(parsedURL.Path), ".mpd")
		} else {
			result.isDRM = licenseURL != "" || strings.Contains(tagsLower, "widevine")
		}
		result.hasPlayableLiveURL = streamURL != "" && (result.streamType == "" || strings.EqualFold(result.streamType, "STREAM_LIVE"))

		if streamURL == "" && len(wr.Widget.Data.PlayerErrorWidget) > 0 {
			result.err = classifyPlayerErrorWidget(wr.Widget.Data.PlayerErrorWidget)
		}
		return result
	}

	return watchMetaProbe{err: errors.New("jiohotstar watch response missing PlayerWidget")}
}

func classifyPlayerErrorWidget(widgetData map[string]any) error {
	raw, _ := json.Marshal(widgetData)
	lower := strings.ToLower(string(raw))

	switch {
	case strings.Contains(lower, "journey=login") || strings.Contains(lower, `"log in"`) || strings.Contains(lower, `"login"`):
		return &APIError{
			StatusCode: fasthttp.StatusUnauthorized,
			Message:    "Sign in with JioHotstar to play this channel",
			Err:        ErrAuthRequired,
		}
	case strings.Contains(lower, "subscribe") || strings.Contains(lower, "upgrade") ||
		strings.Contains(lower, "paywall") || strings.Contains(lower, "super") ||
		strings.Contains(lower, "premium") || strings.Contains(lower, "plan"):
		return &APIError{
			StatusCode: fasthttp.StatusForbidden,
			Message:    "JioHotstar subscription required to play this channel",
			Err:        ErrSubscriptionRequired,
		}
	default:
		return &APIError{
			StatusCode: fasthttp.StatusNotFound,
			Message:    "jiohotstar stream is currently offline or unavailable",
		}
	}
}

// ResolvePlaybackAsset resolves an authenticated JioHotstar live stream URL and optional Widevine license URL.
func (c *Client) ResolvePlaybackAsset(channelID string) (*PlaybackAsset, error) {
	return c.resolvePlaybackAsset(channelID, true)
}

// ResolveClearPlaybackAsset requests a provider-supplied clear HLS stream.
func (c *Client) ResolveClearPlaybackAsset(channelID string) (*PlaybackAsset, error) {
	return c.resolvePlaybackAsset(channelID, false)
}

func (c *Client) resolvePlaybackAsset(channelID string, allowDRM bool) (*PlaybackAsset, error) {
	rawID := RawChannelID(strings.TrimSpace(channelID))
	if rawID == "" {
		return nil, errors.New("empty jiohotstar channel ID")
	}

	if !c.IsLoggedIn() {
		return nil, &APIError{
			StatusCode: fasthttp.StatusUnauthorized,
			Message:    "Sign in with JioHotstar to play this channel",
			Err:        ErrAuthRequired,
		}
	}

	_ = c.EnsureFreshSession()

	watchFilter := ""
	c.channelsMu.Lock()
	for _, ch := range c.cachedChannels {
		if ch.RawID == rawID && ch.WatchFilter != "" {
			watchFilter = ch.WatchFilter
			break
		}
	}
	c.channelsMu.Unlock()
	if watchFilter == "" {
		if _, isLinearTV := knownLinearTVChannels[rawID]; isLinearTV {
			watchFilter = "content_type=live_tv"
		} else {
			watchFilter = "content_type=clip"
		}
	}

	body, err := c.fetchWatchPageWithDRM(rawID, watchFilter, allowDRM)
	if err != nil {
		if errors.Is(err, ErrNotLoggedIn) {
			return nil, &APIError{StatusCode: fasthttp.StatusUnauthorized, Message: "Sign in with JioHotstar to play this channel", Err: ErrAuthRequired}
		}
		return nil, err
	}

	probe := parseWatchPageResultWithDRM(body, allowDRM)
	if probe.playbackURL != "" {
		return &PlaybackAsset{
			URL:        probe.playbackURL,
			LicenseURL: probe.licenseURL,
			IsDRM:      probe.isDRM,
		}, nil
	}
	if probe.err != nil {
		// Retry once on transient session auth errors if /v2/start can refresh the token.
		if errors.Is(probe.err, ErrAuthRequired) {
			if refreshErr := c.EnsureFreshSession(); refreshErr == nil {
				if retryBody, retryErr := c.fetchWatchPageWithDRM(rawID, watchFilter, allowDRM); retryErr == nil {
					retryProbe := parseWatchPageResultWithDRM(retryBody, allowDRM)
					if retryProbe.playbackURL != "" {
						return &PlaybackAsset{
							URL:        retryProbe.playbackURL,
							LicenseURL: retryProbe.licenseURL,
							IsDRM:      retryProbe.isDRM,
						}, nil
					}
					if retryProbe.err != nil {
						return nil, retryProbe.err
					}
				}
			}
		}
		return nil, probe.err
	}

	return nil, &APIError{
		StatusCode: fasthttp.StatusNotFound,
		Message:    "jiohotstar live stream is currently offline or unavailable",
	}
}

// ResolveClearPlaybackAsset resolves a clear HLS stream using the default client.
func ResolveClearPlaybackAsset(channelID string) (*PlaybackAsset, error) {
	return defaultClient.ResolveClearPlaybackAsset(channelID)
}

// ResolvePlaybackAsset resolves the live stream URL and Widevine license URL using the default JioHotstar client.
func ResolvePlaybackAsset(channelID string) (*PlaybackAsset, error) {
	return defaultClient.ResolvePlaybackAsset(channelID)
}

// LivePlaybackURL resolves an authenticated live stream URL for a JioHotstar channel ID.
func (c *Client) LivePlaybackURL(channelID string) (string, error) {
	asset, err := c.ResolvePlaybackAsset(channelID)
	if err != nil {
		return "", err
	}
	return asset.URL, nil
}

// LivePlaybackURL resolves the live stream URL using the default JioHotstar client.
func LivePlaybackURL(channelID string) (string, error) {
	return defaultClient.LivePlaybackURL(channelID)
}

func (c *Client) buildImageURL(src string) string {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		return trimmed
	}
	base := strings.TrimSpace(c.Endpoints.ImageBaseURL)
	if base == "" {
		base = DefaultEndpoints().ImageBaseURL
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return base + strings.TrimPrefix(trimmed, "/")
}

func cleanChannelTitle(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return ""
	}
	t = strings.TrimSpace(strings.TrimSuffix(t, "[Deferred]"))
	t = strings.TrimSpace(strings.TrimSuffix(t, "(Deferred)"))
	return t
}

func normalizeDedupeTitle(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	lastSpace := true
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func humanizeSlug(slug string) string {
	s := strings.TrimSpace(slug)
	if s == "" {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(s), "-deferred") {
		s = s[:len(s)-len("-deferred")]
	}
	if strings.HasSuffix(strings.ToLower(s), "-24-7") {
		s = s[:len(s)-len("-24-7")] + "-24/7"
	}
	parts := strings.Split(s, "-")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		lower := strings.ToLower(p)
		if upper, ok := slugAcronyms[lower]; ok {
			out = append(out, upper)
			continue
		}
		runes := []rune(lower)
		runes[0] = unicode.ToUpper(runes[0])
		out = append(out, string(runes))
	}
	return strings.Join(out, " ")
}

func inferCategoryFromText(text, sourceKind string) int {
	lower := strings.ToLower(strings.TrimSpace(text))
	switch {
	case sourceKind == "news_live" || strings.Contains(lower, "cnbc"):
		if strings.Contains(lower, "cnbc") || strings.Contains(lower, "bajar") || strings.Contains(lower, "awaaz") || strings.Contains(lower, "business") {
			return 16
		}
		return 12
	case strings.Contains(lower, "news"):
		return 12
	case sourceKind == "sport_live" || strings.Contains(lower, "ipl") || strings.Contains(lower, "icc") ||
		strings.Contains(lower, "sports") || strings.Contains(lower, "cricket") ||
		strings.Contains(lower, "follow the blues"):
		return 8
	case strings.Contains(lower, "movie"):
		return 6
	case strings.Contains(lower, "singer") || strings.Contains(lower, "music"):
		return 13
	case strings.Contains(lower, "kid"):
		return 7
	default:
		return 5
	}
}

func inferLanguageFromText(text string) int {
	lower := strings.ToLower(strings.TrimSpace(text))
	switch {
	case strings.Contains(lower, "star vijay") || strings.Contains(lower, "tamil"):
		return 8
	case strings.Contains(lower, "telugu"):
		return 11
	case strings.Contains(lower, "kannada"):
		return 13
	case strings.Contains(lower, "malayalam"):
		return 7
	case strings.Contains(lower, "bangla") || strings.Contains(lower, "bengali"):
		return 5
	case strings.Contains(lower, "gujarati") || strings.Contains(lower, "bajar"):
		return 9
	case strings.Contains(lower, "marathi"):
		return 2
	case strings.Contains(lower, "odia"):
		return 10
	case strings.Contains(lower, "punjab"):
		return 3
	case strings.Contains(lower, "assam"):
		return 14
	case strings.Contains(lower, "cnn") || strings.Contains(lower, "cnbc tv18"):
		return 6
	case strings.Contains(lower, "hindi") || strings.Contains(lower, "india") ||
		strings.Contains(lower, "awaaz") || strings.Contains(lower, "ipl") ||
		strings.Contains(lower, "icc") || strings.Contains(lower, "cricket") ||
		strings.Contains(lower, "blues") || strings.Contains(lower, "savdhaan"):
		return 1
	default:
		return 0
	}
}

func mapLanguageNameToID(raw string) int {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "hi", "hin", "hindi":
		return 1
	case "mr", "mar", "marathi":
		return 2
	case "pa", "pan", "punjabi":
		return 3
	case "ur", "urd", "urdu":
		return 4
	case "bn", "ben", "bengali", "bangla":
		return 5
	case "en", "eng", "english":
		return 6
	case "ml", "mal", "malayalam":
		return 7
	case "ta", "tam", "tamil":
		return 8
	case "gu", "guj", "gujarati":
		return 9
	case "or", "ori", "odia":
		return 10
	case "te", "tel", "telugu":
		return 11
	case "bh", "bho", "bhojpuri":
		return 12
	case "kn", "kan", "kannada":
		return 13
	case "as", "asm", "assamese":
		return 14
	case "ne", "nep", "nepali":
		return 15
	case "fr", "fre", "french":
		return 16
	default:
		return 0
	}
}

func mapLanguageIDToName(id int) string {
	switch id {
	case 1:
		return "Hindi"
	case 2:
		return "Marathi"
	case 3:
		return "Punjabi"
	case 4:
		return "Urdu"
	case 5:
		return "Bengali"
	case 6:
		return "English"
	case 7:
		return "Malayalam"
	case 8:
		return "Tamil"
	case 9:
		return "Gujarati"
	case 10:
		return "Odia"
	case 11:
		return "Telugu"
	case 12:
		return "Bhojpuri"
	case 13:
		return "Kannada"
	case 14:
		return "Assamese"
	case 15:
		return "Nepali"
	case 16:
		return "French"
	default:
		return ""
	}
}
