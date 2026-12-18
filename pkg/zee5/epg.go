package zee5

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/valyala/fasthttp"
)

// EPGProgramme matches the programme schema expected by the web player EPG endpoints.
type EPGProgramme struct {
	StartEpoch    int64    `json:"startEpoch"`
	EndEpoch      int64    `json:"endEpoch"`
	Showname      string   `json:"showname"`
	Description   string   `json:"description"`
	EpisodePoster string   `json:"episodePoster"`
	Keywords      []string `json:"keywords"`
}

// EPGResponse matches the JSON structure served by /epg/:channelID/:offset.
type EPGResponse struct {
	ServerDate string         `json:"serverDate"`
	EPG        []EPGProgramme `json:"epg"`
}

type rawEPGResponse struct {
	Items []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Items []struct {
			ID          string          `json:"id"`
			Title       string          `json:"title"`
			Description string          `json:"description"`
			StartTime   string          `json:"start_time"`
			EndTime     string          `json:"end_time"`
			Image       json.RawMessage `json:"image"`
			ListImage   string          `json:"list_image"`
			Genres      json.RawMessage `json:"genres"`
		} `json:"items"`
	} `json:"items"`
}

// FetchChannelEPG queries Zee5's live TV schedule API and formats programs into JioTV Go EPG JSON.
func (c *Client) FetchChannelEPG(channelID string, offset int) ([]byte, int, error) {
	rawID := strings.TrimSpace(RawChannelID(channelID))
	if rawID == "" {
		return nil, fasthttp.StatusBadRequest, fmt.Errorf("channel ID cannot be empty")
	}

	query := url.Values{}
	query.Set("channels", rawID)
	query.Set("start", strconv.Itoa(offset))
	query.Set("end", strconv.Itoa(offset))
	query.Set("page_size", "500")
	query.Set("country", "IN")
	query.Set("translation", "en")

	targetURL := c.Endpoints.EPGURL
	if strings.Contains(targetURL, "?") {
		targetURL += "&" + query.Encode()
	} else {
		targetURL += "?" + query.Encode()
	}

	status, body, err := c.doRequest(fasthttp.MethodGet, targetURL, nil, nil, "")
	if err != nil {
		return nil, 0, fmt.Errorf("failed to fetch zee5 EPG: %w", err)
	}
	if status != fasthttp.StatusOK {
		return body, status, nil
	}

	var parsed rawEPGResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fasthttp.StatusInternalServerError, fmt.Errorf("failed to decode zee5 EPG response: %w", err)
	}

	baseImageURL := c.Endpoints.ImageBaseURL
	if baseImageURL == "" {
		baseImageURL = DefaultEndpoints().ImageBaseURL
	}
	if !strings.HasSuffix(baseImageURL, "/") {
		baseImageURL += "/"
	}

	out := EPGResponse{
		ServerDate: time.Now().Format(time.RFC3339),
		EPG:        make([]EPGProgramme, 0),
	}

	for _, channelBlock := range parsed.Items {
		for _, prog := range channelBlock.Items {
			startTime, startErr := parseZee5EPGTime(prog.StartTime)
			endTime, endErr := parseZee5EPGTime(prog.EndTime)
			if startErr != nil || endErr != nil {
				continue
			}

			poster := resolveEPGPoster(prog.ID, prog.ListImage, prog.Image, baseImageURL)
			keywords := parseEPGKeywords(prog.Genres)

			out.EPG = append(out.EPG, EPGProgramme{
				StartEpoch:    startTime.UnixMilli(),
				EndEpoch:      endTime.UnixMilli(),
				Showname:      prog.Title,
				Description:   prog.Description,
				EpisodePoster: poster,
				Keywords:      keywords,
			})
		}
	}

	encoded, err := json.Marshal(out)
	if err != nil {
		return nil, fasthttp.StatusInternalServerError, fmt.Errorf("failed to marshal zee5 EPG response: %w", err)
	}
	return encoded, fasthttp.StatusOK, nil
}

func resolveEPGPoster(progID, listImage string, rawImage json.RawMessage, baseImageURL string) string {
	poster := strings.TrimSpace(listImage)
	if poster == "" && len(rawImage) > 0 {
		var imgStr string
		if err := json.Unmarshal(rawImage, &imgStr); err == nil && strings.TrimSpace(imgStr) != "" {
			poster = strings.TrimSpace(imgStr)
		} else {
			var imgObj struct {
				List  string `json:"list"`
				Cover string `json:"cover"`
			}
			if err := json.Unmarshal(rawImage, &imgObj); err == nil {
				candidate := strings.TrimSpace(imgObj.List)
				if candidate == "" {
					candidate = strings.TrimSpace(imgObj.Cover)
				}
				if candidate != "" {
					poster = candidate
				}
			}
		}
	}

	if poster == "" {
		return ""
	}
	if strings.HasPrefix(poster, "http://") || strings.HasPrefix(poster, "https://") {
		return poster
	}
	poster = strings.TrimPrefix(poster, "/")
	if progID != "" {
		return baseImageURL + progID + "/list/" + poster
	}
	return baseImageURL + poster
}

func parseEPGKeywords(rawGenres json.RawMessage) []string {
	if len(rawGenres) == 0 {
		return []string{}
	}

	var genreObjs []rawGenre
	if err := json.Unmarshal(rawGenres, &genreObjs); err == nil {
		keywords := make([]string, 0, len(genreObjs))
		for _, g := range genreObjs {
			val := strings.TrimSpace(g.Value)
			if val == "" {
				val = strings.TrimSpace(g.ID)
			}
			if val != "" {
				keywords = append(keywords, val)
			}
		}
		return keywords
	}

	var genreStrings []string
	if err := json.Unmarshal(rawGenres, &genreStrings); err == nil {
		return genreStrings
	}

	return []string{}
}

// FetchChannelEPG queries Zee5's live TV schedule API using the shared default client.
func FetchChannelEPG(channelID string, offset int) ([]byte, int, error) {
	return defaultClient.FetchChannelEPG(channelID, offset)
}

func parseZee5EPGTime(raw string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	for _, layout := range []string{
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
	} {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported EPG timestamp format %q", raw)
}
