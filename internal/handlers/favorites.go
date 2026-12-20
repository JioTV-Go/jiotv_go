package handlers

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/gofiber/fiber/v2"
	internalUtils "github.com/jiotv-go/jiotv_go/v3/internal/utils"
	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
)

// Favourite channels are kept in the runtime store (next to the login), not
// only in the browser, so they survive clearing browser data and are shared
// by every browser and device that uses this server.
const (
	favoritesStoreKey = "favoriteChannels"
	// maxFavorites caps the saved list; the channel list has ~1100 entries.
	maxFavorites = 500
)

// favoriteIDPattern matches JioTV ("143"), Sony ("sl291") and custom
// ("cc_news") channel IDs.
var favoriteIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type favoritesPayload struct {
	Result []string `json:"result"`
}

// sanitizeFavorites trims, drops invalid IDs and duplicates (keeping the
// first occurrence, so the user's order is preserved) and caps the length.
func sanitizeFavorites(ids []string) []string {
	clean := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if !favoriteIDPattern.MatchString(id) {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
		if len(clean) == maxFavorites {
			break
		}
	}
	return clean
}

// loadFavorites returns the saved favourites and whether any were ever saved.
func loadFavorites() ([]string, bool, error) {
	raw, err := store.Get(favoritesStoreKey)
	if errors.Is(err, store.ErrKeyNotFound) {
		return []string{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		// A corrupt value should not break the page: treat it as empty.
		return []string{}, false, nil
	}
	return sanitizeFavorites(ids), true, nil
}

// FavoritesHandler returns the favourite channel IDs saved on the server.
// "saved" is false until a list has been stored once, which lets a browser
// upload the favourites it kept locally before this existed.
func FavoritesHandler(c *fiber.Ctx) error {
	ids, saved, err := loadFavorites()
	if err != nil {
		return internalUtils.InternalServerError(c, err)
	}
	return c.JSON(fiber.Map{"result": ids, "saved": saved})
}

// SaveFavoritesHandler replaces the saved favourites with the posted list
// ({"result": ["143", ...]}) and returns the list as stored.
func SaveFavoritesHandler(c *fiber.Ctx) error {
	var payload favoritesPayload
	if err := json.Unmarshal(c.Body(), &payload); err != nil || payload.Result == nil {
		return internalUtils.BadRequestError(c, `Expected JSON like {"result": ["143"]}`)
	}
	ids := sanitizeFavorites(payload.Result)
	encoded, err := json.Marshal(ids)
	if err != nil {
		return internalUtils.InternalServerError(c, err)
	}
	if err := store.Set(favoritesStoreKey, string(encoded)); err != nil {
		return internalUtils.InternalServerError(c, err)
	}
	return c.JSON(fiber.Map{"result": ids, "saved": true})
}
