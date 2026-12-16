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
	if !slices.Equal(qualities, []string{"worst", "best"}) {
		t.Errorf("qualities = %v, want [worst best]", qualities)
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
