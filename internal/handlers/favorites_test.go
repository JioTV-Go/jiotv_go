package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
)

type favoritesResponse struct {
	Result []string `json:"result"`
	Saved  bool     `json:"saved"`
}

func newFavoritesApp(t *testing.T) *fiber.App {
	t.Helper()
	cleanup, err := store.SetupTestPathPrefix()
	if err != nil {
		t.Fatalf("SetupTestPathPrefix: %v", err)
	}
	t.Cleanup(cleanup)
	if err := store.Init(); err != nil {
		t.Fatalf("store.Init: %v", err)
	}
	app := fiber.New()
	app.Get("/favorites", FavoritesHandler)
	app.Post("/favorites", SaveFavoritesHandler)
	return app
}

func doFavorites(t *testing.T, app *fiber.App, method, body string) (int, favoritesResponse) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, "/favorites", reader)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("%s /favorites: %v", method, err)
	}
	defer resp.Body.Close()
	var decoded favoritesResponse
	raw, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(raw, &decoded)
	return resp.StatusCode, decoded
}

func TestFavoritesStartEmptyAndUnsaved(t *testing.T) {
	app := newFavoritesApp(t)
	status, got := doFavorites(t, app, http.MethodGet, "")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if got.Saved || len(got.Result) != 0 {
		t.Fatalf("got %+v, want empty and unsaved", got)
	}
}

func TestFavoritesPersistInTheStore(t *testing.T) {
	app := newFavoritesApp(t)

	status, saved := doFavorites(t, app, http.MethodPost, `{"result": ["143", " sl291 ", "bad id!", "143", "cc_news"]}`)
	if status != http.StatusOK {
		t.Fatalf("POST status = %d, want 200", status)
	}
	want := []string{"143", "sl291", "cc_news"}
	if !reflect.DeepEqual(saved.Result, want) {
		t.Fatalf("POST result = %v, want %v", saved.Result, want)
	}

	// Re-open the store from disk, as a server restart would.
	if err := store.Init(); err != nil {
		t.Fatalf("store.Init after restart: %v", err)
	}
	status, got := doFavorites(t, app, http.MethodGet, "")
	if status != http.StatusOK || !got.Saved || !reflect.DeepEqual(got.Result, want) {
		t.Fatalf("GET after restart = %d %+v, want saved %v", status, got, want)
	}
}

func TestFavoritesCanBeCleared(t *testing.T) {
	app := newFavoritesApp(t)
	doFavorites(t, app, http.MethodPost, `{"result": ["143"]}`)
	status, got := doFavorites(t, app, http.MethodPost, `{"result": []}`)
	if status != http.StatusOK || len(got.Result) != 0 {
		t.Fatalf("clear = %d %+v, want empty list", status, got)
	}
	_, got = doFavorites(t, app, http.MethodGet, "")
	if !got.Saved || len(got.Result) != 0 {
		t.Fatalf("GET after clear = %+v, want saved and empty", got)
	}
}

func TestFavoritesRejectsMalformedBody(t *testing.T) {
	app := newFavoritesApp(t)
	for _, body := range []string{`not json`, `{"other": 1}`, `["143"]`} {
		status, _ := doFavorites(t, app, http.MethodPost, body)
		if status != http.StatusBadRequest {
			t.Errorf("POST %q status = %d, want 400", body, status)
		}
	}
}

func TestSanitizeFavoritesCapsLength(t *testing.T) {
	ids := make([]string, 0, maxFavorites+20)
	for i := 0; i < maxFavorites+20; i++ {
		ids = append(ids, "c"+strings.Repeat("x", i%5)+string(rune('a'+i%26))+strings.Repeat("0", i/26))
	}
	if got := len(sanitizeFavorites(ids)); got > maxFavorites {
		t.Fatalf("len = %d, want at most %d", got, maxFavorites)
	}
}
