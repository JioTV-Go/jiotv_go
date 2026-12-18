package television

import (
	"sort"
	"strings"

	"github.com/jiotv-go/jiotv_go/v3/pkg/jiohotstar"
	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
	"github.com/jiotv-go/jiotv_go/v3/pkg/utils"
	"github.com/jiotv-go/jiotv_go/v3/pkg/zee5"
)

var (
	channelsDefaultURL          = CHANNELS_API_URL
	fetchZee5LiveChannels       = zee5.GetChannels
	fetchJioHotstarLiveChannels = jiohotstar.GetChannels
	isZee5LoggedIn              = func() bool {
		return store.KVS != nil && zee5.IsLoggedIn()
	}
	isJioHotstarLoggedIn = func() bool {
		return store.KVS != nil && jiohotstar.IsLoggedIn()
	}
	isJioTVLoggedIn = func() bool {
		if store.KVS == nil {
			return false
		}
		creds, err := utils.GetJIOTVCredentials()
		return err == nil && creds != nil && creds.AccessToken != "" && creds.SSOToken != "" && creds.CRM != ""
	}
)

var tokenExpansions = map[string][]string{
	"up":          {"uttar", "pradesh"},
	"uk":          {"uttarakhand"},
	"uttrakhand":  {"uttarakhand"},
	"mp":          {"madhya", "pradesh"},
	"cg":          {"chhattisgarh"},
	"chattisgarh": {"chhattisgarh"},
	"hp":          {"himachal", "pradesh"},
	"ne":          {"north", "east"},
}

// CanonicalChannelKeys builds primary and optional News/Business-specific deduplication keys for a channel.
func CanonicalChannelKeys(name string, category int) (string, string) {
	lower := strings.ToLower(strings.TrimSpace(name))
	lower = strings.ReplaceAll(lower, "&", " and ")

	var normalizedRunes strings.Builder
	normalizedRunes.Grow(len(lower) + 4)
	lastSpace := true
	var lastClass byte // 'a' = letter, 'd' = digit, 0 = other
	for _, r := range lower {
		isLetter := r >= 'a' && r <= 'z'
		isDigit := r >= '0' && r <= '9'
		if isLetter || isDigit {
			cls := byte('a')
			if isDigit {
				cls = 'd'
			}
			// Split letter<->digit boundaries so "News18" and "News 18" tokenize identically.
			if !lastSpace && lastClass != 0 && lastClass != cls {
				normalizedRunes.WriteByte(' ')
			}
			normalizedRunes.WriteRune(r)
			lastSpace = false
			lastClass = cls
		} else if !lastSpace {
			normalizedRunes.WriteByte(' ')
			lastSpace = true
			lastClass = 0
		}
	}

	rawTokens := strings.Fields(normalizedRunes.String())
	if len(rawTokens) == 0 {
		return "", ""
	}

	tokens := make([]string, 0, len(rawTokens)+2)
	for _, tok := range rawTokens {
		if expanded, ok := tokenExpansions[tok]; ok {
			tokens = append(tokens, expanded...)
		} else {
			tokens = append(tokens, tok)
		}
	}

	sortedPrimary := make([]string, len(tokens))
	copy(sortedPrimary, tokens)
	sort.Strings(sortedPrimary)
	primaryKey := strings.Join(sortedPrimary, " ")

	// Secondary matching strips standalone "news" and "hd" ONLY for News (12) / Business (16) channels
	// when at least two tokens remain, so "Zee Rajasthan News" matches "Zee Rajasthan" and
	// "CNBC TV18 Prime HD" matches "CNBC TV18 Prime" without colliding entertainment channels.
	secondaryKey := ""
	if category == 12 || category == 16 {
		withoutModifiers := make([]string, 0, len(sortedPrimary))
		for _, tok := range sortedPrimary {
			if tok != "news" && tok != "hd" {
				withoutModifiers = append(withoutModifiers, tok)
			}
		}
		if len(withoutModifiers) >= 2 && len(withoutModifiers) < len(sortedPrimary) {
			secondaryKey = strings.Join(withoutModifiers, " ")
		} else if len(withoutModifiers) >= 2 {
			secondaryKey = primaryKey
		}
	}

	return primaryKey, secondaryKey
}

// MergeJioTVAndZee5Channels combines JioTV and Zee5 channel lists while preferring JioTV on duplicates.
func MergeJioTVAndZee5Channels(jioChannels, zee5Channels []Channel) []Channel {
	return MergeProviderChannels(jioChannels, zee5Channels)
}

// MergeProviderChannels appends channels from additional providers in priority order while preferring earlier providers on duplicates.
func MergeProviderChannels(primary []Channel, incoming ...[]Channel) []Channel {
	totalExtra := 0
	for _, list := range incoming {
		totalExtra += len(list)
	}
	if totalExtra == 0 {
		return primary
	}

	primarySeen := make(map[string]struct{}, len(primary)+totalExtra)
	newsSecondarySeen := make(map[string]struct{}, len(primary)+totalExtra)

	recordChannel := func(ch Channel) {
		pKey, sKey := CanonicalChannelKeys(ch.Name, ch.Category)
		if pKey != "" {
			primarySeen[pKey] = struct{}{}
		}
		if sKey != "" {
			newsSecondarySeen[sKey] = struct{}{}
		}
	}

	merged := make([]Channel, 0, len(primary)+totalExtra)
	for _, ch := range primary {
		recordChannel(ch)
		merged = append(merged, ch)
	}

	for _, providerChannels := range incoming {
		for _, ch := range providerChannels {
			pKey, sKey := CanonicalChannelKeys(ch.Name, ch.Category)
			if pKey != "" {
				if _, exists := primarySeen[pKey]; exists {
					continue
				}
				if ch.Category == 12 || ch.Category == 16 {
					if _, exists := newsSecondarySeen[pKey]; exists {
						continue
					}
				}
			}
			if sKey != "" {
				if _, exists := newsSecondarySeen[sKey]; exists {
					continue
				}
			}
			recordChannel(ch)
			merged = append(merged, ch)
		}
	}

	return merged
}

func convertZee5Channels(raw []zee5.LiveChannel) []Channel {
	channels := make([]Channel, 0, len(raw))
	for _, item := range raw {
		channels = append(channels, Channel{
			ID:                   item.ID,
			Name:                 item.Name,
			LogoURL:              item.LogoURL,
			Category:             item.Category,
			Language:             item.Language,
			IsHD:                 item.IsHD,
			IsCatchupAvailable:   false,
			RequiresSubscription: false,
			SubscriptionProvider: "",
			Source:               "zee5",
		})
	}
	return channels
}

func convertJioHotstarChannels(raw []jiohotstar.LiveChannel) []Channel {
	channels := make([]Channel, 0, len(raw))
	for _, item := range raw {
		subProvider := ""
		if item.RequiresSubscription {
			subProvider = "jiohotstar"
		}
		channels = append(channels, Channel{
			ID:                   item.ID,
			Name:                 item.Name,
			LogoURL:              item.LogoURL,
			Category:             item.Category,
			Language:             item.Language,
			IsHD:                 item.IsHD,
			IsCatchupAvailable:   false,
			RequiresSubscription: item.RequiresSubscription,
			SubscriptionProvider: subProvider,
			Source:               "jiohotstar",
		})
	}
	return channels
}
