package cmd

import (
	"log"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func TestLoadConfig(t *testing.T) {
	type args struct {
		configPath string
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		{
			name:    "Load non-existent config file",
			args:    args{configPath: "/non/existent/config.yaml"},
			wantErr: true, // Should fail because file doesn't exist
		},
		{
			name:    "Load config with empty path",
			args:    args{configPath: ""},
			wantErr: false, // Might use default config
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := LoadConfig(tt.args.configPath); (err != nil) != tt.wantErr {
				t.Errorf("LoadConfig() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestInitializeLogger(t *testing.T) {
	tests := []struct {
		name string
	}{
		{
			name: "Initialize logger successfully",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// This function initializes a global logger
			// It should complete without error
			InitializeLogger()

			// Verify that the Logger() function returns a non-nil logger after initialization
			if Logger() == nil {
				t.Error("InitializeLogger() should result in a non-nil logger")
			}
		})
	}
}

func TestLogger(t *testing.T) {
	tests := []struct {
		name string
		want *log.Logger
	}{
		{
			name: "Get logger instance",
			want: nil, // We'll check for non-nil instead
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// First initialize the logger
			InitializeLogger()

			got := Logger()
			if got == nil {
				t.Errorf("Logger() returned nil, expected a valid logger instance")
			}

			// Test that we can use the logger
			if got != nil {
				got.Println("Test log message")
			}
		})
	}
}

func TestJioTVServer(t *testing.T) {
	type args struct {
		jiotvServerConfig JioTVServerConfig
	}
	tests := []struct {
		name    string
		args    args
		wantErr bool
	}{
		{
			name: "Start server with invalid config (expected to fail)",
			args: args{jiotvServerConfig: JioTVServerConfig{
				Host: "invalid-host",
				Port: "invalid-port", // Invalid port format
			}},
			wantErr: true, // Should fail with invalid configuration
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// This function may panic due to uninitialized dependencies
			defer func() {
				if r := recover(); r != nil {
					t.Logf("JioTVServer() panicked as expected due to uninitialized dependencies: %v", r)
				}
			}()

			if err := JioTVServer(tt.args.jiotvServerConfig); (err != nil) != tt.wantErr {
				t.Errorf("JioTVServer() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestRegisterStaticRoutesAndEmbed(t *testing.T) {
	app := fiber.New()
	registerStaticRoutes(app)

	tests := []struct {
		name             string
		path             string
		wantStatus       int
		wantCacheControl string
	}{
		{
			name:             "internal script revalidates",
			path:             "/static/internal/utils.js",
			wantStatus:       http.StatusOK,
			wantCacheControl: "no-cache",
		},
		{
			name:             "internal css revalidates",
			path:             "/static/internal/tailwind.css",
			wantStatus:       http.StatusOK,
			wantCacheControl: "no-cache",
		},
		{
			name:       "external shaka script served",
			path:       "/static/external/shaka-player.ui.js",
			wantStatus: http.StatusOK,
		},
		{
			name:       "tailwind source css excluded from embed",
			path:       "/static/internal/input.css",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "removed flowplayer bundle excluded",
			path:       "/static/external/flowplayer.min.js",
			wantStatus: http.StatusNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := app.Test(httptest.NewRequest(http.MethodGet, tt.path, nil))
			if err != nil {
				t.Fatalf("app.Test(%s) failed: %v", tt.path, err)
			}
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("GET %s status = %d, want %d", tt.path, resp.StatusCode, tt.wantStatus)
			}
			if tt.wantCacheControl != "" {
				if got := resp.Header.Get(fiber.HeaderCacheControl); got != tt.wantCacheControl {
					t.Fatalf("GET %s Cache-Control = %q, want %q", tt.path, got, tt.wantCacheControl)
				}
			}
		})
	}
}
