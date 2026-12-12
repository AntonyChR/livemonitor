package tiktok

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"live-recorder/internal/domain"
	"live-recorder/internal/platform"
)

func TestClientImplementsPlatformContract(t *testing.T) {
	var _ platform.Client = NewClient(5 * time.Second)
}

func TestClientIdentityAndValidation(t *testing.T) {
	client := NewClient(5 * time.Second)

	if client.ID() != "tiktok" {
		t.Errorf("ID() = %q, want tiktok", client.ID())
	}
	if client.Name() != "TikTok" {
		t.Errorf("Name() = %q, want TikTok", client.Name())
	}

	for _, valid := range []string{"user", "user.name", "user_name", "User123"} {
		if err := client.ValidateUserID(valid); err != nil {
			t.Errorf("ValidateUserID(%q) rejected a valid ID: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "a", "with space", "user-name", "this_name_is_way_too_long_for_tiktok"} {
		if err := client.ValidateUserID(invalid); err == nil {
			t.Errorf("ValidateUserID(%q) accepted an invalid ID", invalid)
		}
	}
}

func TestParseLiveStatus(t *testing.T) {
	live, _, err := ParseLiveStatus([]byte(`{"data":{"user":{"status":2}}}`), "user")
	if err != nil {
		t.Fatalf("ParseLiveStatus failed: %v", err)
	}
	if live.State != domain.LiveStateLive {
		t.Errorf("status = %s, want live", live.State)
	}

	offline, _, err := ParseLiveStatus([]byte(`{"data":{"user":{"status":0}}}`), "user")
	if err != nil {
		t.Fatalf("ParseLiveStatus failed: %v", err)
	}
	if offline.State != domain.LiveStateOffline {
		t.Errorf("status = %s, want offline", offline.State)
	}

	if _, _, err := ParseLiveStatus([]byte(`not-json`), "user"); err == nil {
		t.Error("invalid JSON was accepted")
	}
}

func TestGetLiveStatusReturnsQualities(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"user":{"status":2}}}`))
	}))
	defer server.Close()

	client := NewClient(5*time.Second, WithBaseURL(server.URL), WithHTTPClient(server.Client()))
	status, qualities, err := client.GetLiveStatus(context.Background(), "user")
	if err != nil {
		t.Fatalf("GetLiveStatus failed: %v", err)
	}
	if status.State != domain.LiveStateLive {
		t.Errorf("state = %s, want live", status.State)
	}
	if !slices.Equal(qualities, []string{"worst"}) {
		t.Errorf("qualities = %v, want [worst]", qualities)
	}
}

func TestGetLiveURL(t *testing.T) {
	client := NewClient(5 * time.Second)
	url, err := client.GetLiveURL(context.Background(), "user")
	if err != nil {
		t.Fatalf("GetLiveURL failed: %v", err)
	}
	if want := "https://www.tiktok.com/@user/live"; url != want {
		t.Errorf("GetLiveURL() = %q, want %q", url, want)
	}
}
