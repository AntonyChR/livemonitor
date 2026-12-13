package douyin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"live-recorder/internal/domain"
)

func TestParseLiveStatus(t *testing.T) {
	t.Run("selecciona la sala del usuario coincidente", func(t *testing.T) {
		jsonResp := `{
			"status_code": 0,
			"data": [
				{
					"user_live": [
						{"user_id_str": "111", "live_status": 1, "room_id_str": "999"},
						{"user_id_str": "222", "live_status": "1", "room_id_str": "888"}
					]
				}
			]
		}`
		parsed, err := ParseLiveStatus([]byte(jsonResp), "222")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if parsed.Status.State != domain.LiveStateLive {
			t.Errorf("expected status live, got %s", parsed.Status.State)
		}
		if parsed.RoomID != "888" {
			t.Errorf("expected room ID 888, got %s", parsed.RoomID)
		}

		// The public result must not expose Douyin's room ID.
		status, err := ParseLiveStatus([]byte(jsonResp), "222")
		if err != nil {
			t.Fatalf("unexpected public parse error: %v", err)
		}
		if status.Status.State!= domain.LiveStateLive {
			t.Errorf("expected public status live, got %s", status.Status.State)
		}
	})

	t.Run("distingue offline de respuesta incompleta o desconocida", func(t *testing.T) {
		offlineResp := `{
			"status_code": 0,
			"data": [
				{
					"user_live": [
						{"user_id_str": "123", "live_status": 0}
					]
				}
			]
		}`
		status, err := ParseLiveStatus([]byte(offlineResp), "123")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if status.Status.State!= domain.LiveStateOffline {
			t.Errorf("expected status offline, got %s", status.Status.State)
		}

		invalidBodies := []string{
			"",
			"null",
			"{}",
			`{"status_code": 0, "data": []}`,
			`{"status_code": 0, "data": [{"user_live": [{"user_id_str": "123", "live_status": 4}]}]}`,
			`{"status_code": 0, "data": [{"user_live": [{"user_id_str": "123", "live_status": 1}]}]}`, // missing room_id
			`{"status_code": 1, "data": []}`,
		}

		for _, body := range invalidBodies {
			_, err := ParseLiveStatus([]byte(body), "123")
			if err == nil {
				t.Errorf("expected error for body %q, got nil", body)
			}
		}
	})
}

func TestClient_IdentityAndValidation(t *testing.T) {
	client := NewClient(5 * time.Second)
	if client.ID() != "douyin" {
		t.Errorf("ID() = %q, want douyin", client.ID())
	}
	if client.Name() == "" {
		t.Error("Name() should not be empty")
	}
	if err := client.ValidateUserID("7513525489341449273"); err != nil {
		t.Errorf("numeric ID rejected: %v", err)
	}
	if err := client.ValidateUserID("not-numeric"); err == nil {
		t.Error("non-numeric ID was accepted")
	}
}

func TestClient_GetLiveStatusReturnsQualities(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{
			"status_code": 0,
			"data": [{"user_live": [
				{"user_id_str": "111", "live_status": 1, "room_id_str": "12345"}
			]}]
		}`))
	}))
	defer server.Close()

	client := NewClient(5*time.Second, WithBaseURL(server.URL), WithHTTPClient(server.Client()))
	status, qualities, err := client.GetLiveStatus(context.Background(), "111")
	if err != nil {
		t.Fatalf("GetLiveStatus failed: %v", err)
	}
	if status.State != domain.LiveStateLive {
		t.Errorf("state = %s, want live", status.State)
	}
	if !slices.Equal(qualities, []string{"sd1"}) {
		t.Errorf("qualities = %v, want [sd1]", qualities)
	}
}

func TestClient_GetLiveURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/webcast/distribution/check_user_live_status/"):
			userID := r.URL.Query().Get("user_ids")
			switch userID {
			case "111":
				_, _ = w.Write([]byte(`{
					"status_code": 0,
					"data": [{"user_live": [
						{"user_id_str": "111", "live_status": 1, "room_id_str": "12345"}
					]}]
				}`))
			case "222":
				_, _ = w.Write([]byte(`{
					"status_code": 0,
					"data": [{"user_live": [
						{"user_id_str": "222", "live_status": 1, "room_id_str": "99999"}
					]}]
				}`))
			default:
				_, _ = w.Write([]byte(`{
					"status_code": 0,
					"data": [{"user_live": [
						{"user_id_str": "333", "live_status": 0}
					]}]
				}`))
			}
		case strings.HasPrefix(r.URL.Path, "/webcast/room/info_by_scene/"):
			roomID := r.URL.Query().Get("room_id")
			switch roomID {
			case "12345":
				_, _ = w.Write([]byte(`{
					"data": {"owner": {"web_rid": "68833110264"}}
				}`))
			case "99999":
				_, _ = w.Write([]byte(`{"data": {"owner": null}}`))
			default:
				http.Error(w, "not found", http.StatusNotFound)
			}
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewClient(5*time.Second, WithBaseURL(server.URL), WithHTTPClient(server.Client()))

	ctx := context.Background()
	liveURL, err := client.GetLiveURL(ctx, "111")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "https://live.douyin.com/68833110264"
	if liveURL != expected {
		t.Errorf("expected %s, got %s", expected, liveURL)
	}

	liveURL, err = client.GetLiveURL(ctx, "222")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if liveURL != "" {
		t.Errorf("expected empty live URL, got %s", liveURL)
	}

	if _, err := client.GetLiveURL(ctx, "333"); err == nil {
		t.Error("expected error resolving a live URL for an offline user")
	}
}
