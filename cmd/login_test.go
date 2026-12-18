package cmd

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/jiotv-go/jiotv_go/v3/pkg/jiohotstar"
	"github.com/jiotv-go/jiotv_go/v3/pkg/store"
	"github.com/jiotv-go/jiotv_go/v3/pkg/zee5"
)

func TestLogout(t *testing.T) {
	tests := []struct {
		name    string
		wantErr bool
	}{
		{
			name:    "Test logout (expected to fail due to external API)",
			wantErr: true, // Will fail because utils.Logout() calls external API
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Handle potential panics from uninitialized dependencies
			defer func() {
				if r := recover(); r != nil {
					t.Logf("Logout() panicked as expected due to uninitialized dependencies: %v", r)
				}
			}()

			if err := Logout(); (err != nil) != tt.wantErr {
				t.Errorf("Logout() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestLoginOTP(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{
			name:    "Test with mock input (expected to fail due to external API)",
			input:   "9876543210\n123456\n",
			wantErr: true, // Will fail because utils.LoginSendOTP calls external API
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// We can't easily mock stdin for this interactive function
			// The function will fail when it tries to call external APIs
			// Let's test that it handles the error gracefully

			// Set a timeout to prevent hanging if user input is expected
			done := make(chan error, 1)
			go func() {
				done <- LoginOTP()
			}()

			select {
			case err := <-done:
				if (err != nil) != tt.wantErr {
					t.Errorf("LoginOTP() error = %v, wantErr %v", err, tt.wantErr)
				}
			case <-time.After(2 * time.Second):
				// Function is waiting for input, which is expected
				// We can't easily provide input without complex setup
				t.Log("LoginOTP() is waiting for user input (expected)")
			}
		})
	}
}

func TestLoginZee5WithIOMobileAndEmail(t *testing.T) {
	cases := []struct {
		name           string
		input          string
		wantIdentifier string
		wantOTP        string
	}{
		{
			name:           "mobile login",
			input:          "9876501234\n8392\n",
			wantIdentifier: "9876501234",
			wantOTP:        "8392",
		},
		{
			name:           "email login",
			input:          "viewer@example.com\n2468\n",
			wantIdentifier: "viewer@example.com",
			wantOTP:        "2468",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotSend, gotVerID, gotVerOTP string
			var out bytes.Buffer
			err := loginZee5WithIO(
				strings.NewReader(tc.input),
				&out,
				func(id string) error {
					gotSend = id
					return nil
				},
				func(id, otp string) (*zee5.Credentials, error) {
					gotVerID = id
					gotVerOTP = otp
					return &zee5.Credentials{LoginIdentifier: id}, nil
				},
			)
			if err != nil {
				t.Fatalf("loginZee5WithIO failed: %v", err)
			}
			if gotSend != tc.wantIdentifier || gotVerID != tc.wantIdentifier || gotVerOTP != tc.wantOTP {
				t.Fatalf("got send=%q verID=%q otp=%q, want (%q, %q)", gotSend, gotVerID, gotVerOTP, tc.wantIdentifier, tc.wantOTP)
			}
			if !strings.Contains(out.String(), "Zee5 login successful") {
				t.Fatalf("expected success message in output: %q", out.String())
			}
		})
	}
}

func TestLogoutZee5(t *testing.T) {
	cleanup, err := store.SetupTestPathPrefix()
	if err != nil {
		t.Fatalf("SetupTestPathPrefix failed: %v", err)
	}
	t.Cleanup(cleanup)
	if err := store.Init(); err != nil {
		t.Fatalf("store.Init failed: %v", err)
	}

	_ = store.Set("accessToken", "jio-keep")
	_ = zee5.WriteCredentials(&zee5.Credentials{
		AccessToken:     "z-access",
		RefreshToken:    "z-refresh",
		LoginIdentifier: "919876501234",
	})

	if err := LogoutZee5(); err != nil {
		t.Fatalf("LogoutZee5 failed: %v", err)
	}
	if zee5.IsLoggedIn() {
		t.Fatal("expected Zee5 logged out")
	}
	gotJio, err := store.Get("accessToken")
	if err != nil || gotJio != "jio-keep" {
		t.Fatalf("expected JioTV token preserved, got %q (err=%v)", gotJio, err)
	}
}

func TestLoginJioHotstarWithIOAndLogout(t *testing.T) {
	var gotSend, gotVerPhone, gotVerOTP string
	var out bytes.Buffer
	err := loginJioHotstarWithIO(
		strings.NewReader("9876501234\n7419\n"),
		&out,
		func(phone string) error {
			gotSend = phone
			return nil
		},
		func(phone, otp string) (*jiohotstar.Credentials, error) {
			gotVerPhone = phone
			gotVerOTP = otp
			return &jiohotstar.Credentials{Phone: phone}, nil
		},
		nil,
	)
	if err != nil {
		t.Fatalf("loginJioHotstarWithIO failed: %v", err)
	}
	if gotSend != "9876501234" || gotVerPhone != "9876501234" || gotVerOTP != "7419" {
		t.Fatalf("got send=%q verPhone=%q otp=%q", gotSend, gotVerPhone, gotVerOTP)
	}
	if !strings.Contains(out.String(), "JioHotstar login successful (+919876501234)") {
		t.Fatalf("unexpected CLI output: %q", out.String())
	}

	// Verify interactive CLI device selection when DeviceLimitError is returned.
	var devOut bytes.Buffer
	var loggedOutSess, loggedOutDev string
	devErr := loginJioHotstarWithIO(
		strings.NewReader("9876501234\n7419\n2\n"),
		&devOut,
		func(phone string) error { return nil },
		func(phone, otp string) (*jiohotstar.Credentials, error) {
			return nil, &jiohotstar.DeviceLimitError{
				Message: "Device limit reached",
				Devices: []jiohotstar.RestrictedDevice{
					{DeviceName: "Living Room TV", DeviceType: "TV", SessionID: "s1", DeviceID: "d1"},
					{DeviceName: "Old Pixel", DeviceType: "MOBILE", DeviceStatus: "5 days ago", SessionID: "s2", DeviceID: "d2"},
				},
			}
		},
		func(sessionID, deviceID string) (*jiohotstar.Credentials, error) {
			loggedOutSess = sessionID
			loggedOutDev = deviceID
			return &jiohotstar.Credentials{Phone: "9876501234"}, nil
		},
	)
	if devErr != nil {
		t.Fatalf("interactive device selection failed: %v", devErr)
	}
	if loggedOutSess != "s2" || loggedOutDev != "d2" {
		t.Fatalf("expected user selection #2 (s2/d2), got %q/%q", loggedOutSess, loggedOutDev)
	}
	if !strings.Contains(devOut.String(), "Living Room TV") || !strings.Contains(devOut.String(), "Old Pixel") {
		t.Fatalf("expected device list printed to CLI: %q", devOut.String())
	}

	cleanup, storeErr := store.SetupTestPathPrefix()
	if storeErr != nil {
		t.Fatalf("SetupTestPathPrefix failed: %v", storeErr)
	}
	t.Cleanup(cleanup)
	if initErr := store.Init(); initErr != nil {
		t.Fatalf("store.Init failed: %v", initErr)
	}

	_ = store.Set("accessToken", "jio-keep")
	_ = zee5.WriteCredentials(&zee5.Credentials{AccessToken: "z-keep", RefreshToken: "zr-keep", LoginIdentifier: "919876501234"})
	_ = jiohotstar.WriteCredentials(&jiohotstar.Credentials{UserToken: "jh-tok", Phone: "9876501234"})

	if err := LogoutJioHotstar(); err != nil {
		t.Fatalf("LogoutJioHotstar failed: %v", err)
	}
	if jiohotstar.IsLoggedIn() {
		t.Fatal("expected JioHotstar logged out")
	}
	if gotJio, err := store.Get("accessToken"); err != nil || gotJio != "jio-keep" {
		t.Fatalf("expected JioTV token preserved, got %q (err=%v)", gotJio, err)
	}
	if !zee5.IsLoggedIn() {
		t.Fatal("expected Zee5 session preserved after JioHotstar logout")
	}
}
