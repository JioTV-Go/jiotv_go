package television

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jiotv-go/jiotv_go/v3/pkg/jiohotstar"
	"github.com/jiotv-go/jiotv_go/v3/pkg/zee5"
)

func TestChannelUnmarshalSetsProviderMetadata(t *testing.T) {
	cases := []struct {
		name         string
		payload      string
		wantSub      bool
		wantProvider string
		wantSource   string
	}{
		{
			name:         "premium JioTV channel",
			payload:      `{"channel_id": 143, "channel_name": "Star Plus", "business_type": "premium"}`,
			wantSub:      true,
			wantProvider: "jiotv",
			wantSource:   "jiotv",
		},
		{
			name:         "free JioTV channel",
			payload:      `{"channel_id": 144, "channel_name": "Aaj Tak", "business_type": "free"}`,
			wantSub:      false,
			wantProvider: "",
			wantSource:   "jiotv",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var ch Channel
			if err := json.Unmarshal([]byte(tc.payload), &ch); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if ch.RequiresSubscription != tc.wantSub || ch.SubscriptionProvider != tc.wantProvider || ch.Source != tc.wantSource {
				t.Fatalf("got sub=%v provider=%q source=%q, want sub=%v provider=%q source=%q",
					ch.RequiresSubscription, ch.SubscriptionProvider, ch.Source,
					tc.wantSub, tc.wantProvider, tc.wantSource)
			}
		})
	}
}

func TestMergeJioTVAndZee5ChannelsPrefersJioTV(t *testing.T) {
	jio := []Channel{
		{ID: "144", Name: "Aaj Tak", Category: 12, Source: "jiotv"},
		{ID: "510", Name: "Zee Punjab Haryana HP", Category: 12, Source: "jiotv"},
		{ID: "511", Name: "Zee MP Chattisgarh", Category: 12, Source: "jiotv"},
		{ID: "512", Name: "Zee Rajasthan", Category: 12, Source: "jiotv"},
		{ID: "513", Name: "Zee UP UK", Category: 12, Source: "jiotv"},
		{ID: "514", Name: "Zee Business", Category: 16, Source: "jiotv"},
		{ID: "515", Name: "Zee Kannada", Category: 5, Source: "jiotv"},
		{ID: "516", Name: "News 18 India", Category: 12, Source: "jiotv"},
	}

	zee := []Channel{
		{ID: "zee5_aajtak", Name: "Aaj Tak", Category: 12, Source: "zee5"},
		{ID: "zee5_phhp", Name: "Zee Punjab Haryana Himachal Pradesh", Category: 12, Source: "zee5"},
		{ID: "zee5_mpcg", Name: "Zee Madhya Pradesh Chhattisgarh", Category: 12, Source: "zee5"},
		{ID: "zee5_raj", Name: "Zee Rajasthan News", Category: 12, Source: "zee5"},
		{ID: "zee5_upuk", Name: "Zee News Uttar Pradesh Uttrakhand", Category: 12, Source: "zee5"},
		{ID: "zee5_biz", Name: "Zee Business", Category: 12, Source: "zee5"},
		{ID: "zee5_knnews", Name: "Zee Kannada News", Category: 12, Source: "zee5"},
		{ID: "zee5_zeecafe", Name: "Zee Cafe HD", Category: 5, RequiresSubscription: true, SubscriptionProvider: "zee5", Source: "zee5"},
	}

	merged := MergeJioTVAndZee5Channels(jio, zee)

	gotIDs := make(map[string]bool, len(merged))
	for _, ch := range merged {
		gotIDs[ch.ID] = true
	}

	// All JioTV channels stay
	for _, ch := range jio {
		if !gotIDs[ch.ID] {
			t.Fatalf("missing JioTV channel %s (%s)", ch.ID, ch.Name)
		}
	}

	// Overlapping Zee5 channels dropped in favor of JioTV
	for _, dropped := range []string{"zee5_aajtak", "zee5_phhp", "zee5_mpcg", "zee5_raj", "zee5_upuk", "zee5_biz"} {
		if gotIDs[dropped] {
			t.Fatalf("expected overlapping Zee5 channel %s to be dropped in favor of JioTV", dropped)
		}
	}

	// Distinct Zee5 channels kept (Zee Kannada News stays separate from Zee Kannada entertainment)
	for _, kept := range []string{"zee5_knnews", "zee5_zeecafe"} {
		if !gotIDs[kept] {
			t.Fatalf("expected non-overlapping Zee5 channel %s to be kept", kept)
		}
	}
}

func TestChannelsZee5OnlySkipsUnauthenticatedJioTV(t *testing.T) {
	origFetchZee5 := fetchZee5LiveChannels
	origFetchHotstar := fetchJioHotstarLiveChannels
	origIsZee5 := isZee5LoggedIn
	origIsHotstar := isJioHotstarLoggedIn
	origIsJio := isJioTVLoggedIn
	t.Cleanup(func() {
		fetchZee5LiveChannels = origFetchZee5
		fetchJioHotstarLiveChannels = origFetchHotstar
		isZee5LoggedIn = origIsZee5
		isJioHotstarLoggedIn = origIsHotstar
		isJioTVLoggedIn = origIsJio
	})

	jioCalled := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jioCalled = true
		_, _ = w.Write([]byte(`{"code":200,"result":[{"channel_id":144,"channel_name":"Aaj Tak"}]}`))
	}))
	defer srv.Close()

	origURL := channelsDefaultURL
	channelsDefaultURL = srv.URL
	t.Cleanup(func() {
		channelsDefaultURL = origURL
	})

	isJioTVLoggedIn = func() bool { return false }
	isZee5LoggedIn = func() bool { return true }
	isJioHotstarLoggedIn = func() bool { return false }
	fetchJioHotstarLiveChannels = func() ([]jiohotstar.LiveChannel, error) { return nil, nil }
	fetchZee5LiveChannels = func() ([]zee5.LiveChannel, error) {
		return []zee5.LiveChannel{
			{
				ID:                   "zee5_0-9-aajtak",
				RawID:                "0-9-aajtak",
				Name:                 "Aaj Tak",
				Category:             12,
				Language:             1,
				RequiresSubscription: true,
			},
		}, nil
	}

	resp, err := Channels()
	if err != nil {
		t.Fatalf("Channels failed: %v", err)
	}
	if jioCalled {
		t.Fatal("expected JioTV API not to be queried when only Zee5 is signed in")
	}
	if len(resp.Result) != 1 || resp.Result[0].ID != "zee5_0-9-aajtak" || resp.Result[0].RequiresSubscription || resp.Result[0].SubscriptionProvider != "" {
		t.Fatalf("unexpected channels response: %+v", resp.Result)
	}
}

func TestMergeProviderChannelsPrefersJioTVOverJioHotstar(t *testing.T) {
	jio := []Channel{
		{ID: "516", Name: "News 18 India", Category: 12, Source: "jiotv"},
		{ID: "517", Name: "CNBC TV18 Prime HD", Category: 16, Source: "jiotv"},
		{ID: "518", Name: "News18 Uttar Pradesh Uttarakhand", Category: 12, Source: "jiotv"},
		{ID: "519", Name: "News18 Assam North East", Category: 12, Source: "jiotv"},
	}

	hotstar := convertJioHotstarChannels([]jiohotstar.LiveChannel{
		{ID: "jh_1271387918", RawID: "1271387918", Name: "News18 India", Category: 12, Language: 1, RequiresSubscription: false},
		{ID: "jh_1271508908", RawID: "1271508908", Name: "CNBC TV18 Prime", Category: 16, Language: 6, RequiresSubscription: false},
		{ID: "jh_1271387922", RawID: "1271387922", Name: "News18 UP Uttarakhand", Category: 12, Language: 1, RequiresSubscription: false},
		{ID: "jh_1271387934", RawID: "1271387934", Name: "News18 Assam NE", Category: 12, Language: 14, RequiresSubscription: false},
		{ID: "jh_1540072843", RawID: "1540072843", Name: "TATA IPL TV", LogoURL: "https://img10.hotstar.com/ipl.jpg", Category: 8, Language: 1, RequiresSubscription: true},
	})

	merged := MergeProviderChannels(jio, hotstar)

	gotIDs := make(map[string]bool, len(merged))
	for _, ch := range merged {
		gotIDs[ch.ID] = true
		if ch.ID == "jh_1540072843" {
			if ch.SubscriptionProvider != "jiohotstar" || ch.Source != "jiohotstar" || !ch.RequiresSubscription {
				t.Fatalf("unexpected JioHotstar channel metadata: %+v", ch)
			}
		}
	}

	for _, dropped := range []string{"jh_1271387918", "jh_1271508908", "jh_1271387922", "jh_1271387934"} {
		if gotIDs[dropped] {
			t.Fatalf("expected overlapping JioHotstar news channel %s to be dropped in favor of JioTV", dropped)
		}
	}
	if !gotIDs["jh_1540072843"] {
		t.Fatal("expected unique JioHotstar sports channel TATA IPL TV to be kept")
	}
}

func TestChannelsJioHotstarOnlySkipsUnauthenticatedJioTV(t *testing.T) {
	origFetchZee5 := fetchZee5LiveChannels
	origFetchHotstar := fetchJioHotstarLiveChannels
	origIsZee5 := isZee5LoggedIn
	origIsHotstar := isJioHotstarLoggedIn
	origIsJio := isJioTVLoggedIn
	t.Cleanup(func() {
		fetchZee5LiveChannels = origFetchZee5
		fetchJioHotstarLiveChannels = origFetchHotstar
		isZee5LoggedIn = origIsZee5
		isJioHotstarLoggedIn = origIsHotstar
		isJioTVLoggedIn = origIsJio
	})

	jioCalled := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jioCalled = true
		_, _ = w.Write([]byte(`{"code":200,"result":[{"channel_id":516,"channel_name":"News18 India"}]}`))
	}))
	defer srv.Close()

	origURL := channelsDefaultURL
	channelsDefaultURL = srv.URL
	t.Cleanup(func() {
		channelsDefaultURL = origURL
	})

	isJioTVLoggedIn = func() bool { return false }
	isZee5LoggedIn = func() bool { return false }
	isJioHotstarLoggedIn = func() bool { return true }
	fetchZee5LiveChannels = func() ([]zee5.LiveChannel, error) { return nil, nil }
	fetchJioHotstarLiveChannels = func() ([]jiohotstar.LiveChannel, error) {
		return []jiohotstar.LiveChannel{
			{
				ID:                   "jh_1540072843",
				RawID:                "1540072843",
				Name:                 "TATA IPL TV",
				Category:             8,
				Language:             1,
				RequiresSubscription: true,
			},
		}, nil
	}

	resp, err := Channels()
	if err != nil {
		t.Fatalf("Channels failed: %v", err)
	}
	if jioCalled {
		t.Fatal("expected JioTV API not to be queried when only JioHotstar is signed in")
	}
	if len(resp.Result) != 1 || resp.Result[0].ID != "jh_1540072843" || resp.Result[0].SubscriptionProvider != "jiohotstar" {
		t.Fatalf("unexpected channels response: %+v", resp.Result)
	}
}
