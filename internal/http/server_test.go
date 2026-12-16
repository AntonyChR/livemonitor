package webhttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"live-recorder/internal/api"
	"live-recorder/internal/app"
	"live-recorder/internal/config"
	"live-recorder/internal/domain"
)

type fakeService struct {
	status    domain.GlobalStatus
	settings  config.Settings
	platforms []domain.PlatformInfo
	sessionID string
	liveURL   string
	err       error

	added        []domain.UserConfig
	lastSettings *config.Settings
	autoKey      *domain.UserKey
	autoEnabled  bool
	quality      string
	stoppedKey   *domain.UserKey
}

func (f *fakeService) GetGlobalStatus(context.Context) domain.GlobalStatus { return f.status }
func (f *fakeService) GetUserStatus(context.Context, domain.UserKey) (domain.UserStatus, error) {
	return domain.UserStatus{}, f.err
}
func (f *fakeService) SetAutoRecord(_ context.Context, key domain.UserKey, enabled bool) error {
	f.autoKey = &key
	f.autoEnabled = enabled
	return f.err
}
func (f *fakeService) SetQuality(_ context.Context, _ domain.UserKey, quality string) error {
	f.quality = quality
	return f.err
}
func (f *fakeService) StartRecording(context.Context, domain.UserKey) (string, error) {
	return f.sessionID, f.err
}
func (f *fakeService) StopRecording(_ context.Context, key domain.UserKey) error {
	f.stoppedKey = &key
	return f.err
}
func (f *fakeService) GetLiveURL(context.Context, domain.UserKey) (string, error) {
	return f.liveURL, f.err
}
func (f *fakeService) StartMonitoring(context.Context) error { return nil }
func (f *fakeService) Shutdown(context.Context) error        { return nil }
func (f *fakeService) Subscribe(context.Context, int) (<-chan app.Event, func(), domain.GlobalStatus) {
	ch := make(chan app.Event)
	close(ch)
	return ch, func() {}, f.status
}
func (f *fakeService) ReloadUsers(context.Context, []domain.UserConfig) {}
func (f *fakeService) AddUser(_ context.Context, user domain.UserConfig) error {
	f.added = append(f.added, user)
	return f.err
}
func (f *fakeService) GetSettings() config.Settings { return f.settings }
func (f *fakeService) UpdateSettings(settings config.Settings) error {
	f.lastSettings = &settings
	if f.err != nil {
		return f.err
	}
	f.settings = settings
	return nil
}
func (f *fakeService) Platforms() []domain.PlatformInfo { return f.platforms }
func (f *fakeService) DefaultPlatform() string          { return f.settings.DefaultPlatform }
func (f *fakeService) Summary() string                  { return "ninguna" }

func newTestServer(svc app.Service) *httptest.Server {
	assets := fstest.MapFS{
		"index.html": {Data: []byte("<html>LiveMonitor</html>")},
		"styles.css": {Data: []byte("body { color: white; }")},
		"app.js":     {Data: []byte("console.log('LiveMonitor');")},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return httptest.NewServer(NewServer(svc, assets, logger).Handler())
}

func TestServerServesStaticAssets(t *testing.T) {
	svc := &fakeService{settings: config.DefaultSettings()}
	srv := newTestServer(svc)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "LiveMonitor") {
		t.Fatalf("GET / = %d %q", resp.StatusCode, string(body))
	}

	for _, asset := range []string{"/styles.css", "/app.js"} {
		resp, err = http.Get(srv.URL + asset)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d", asset, resp.StatusCode)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s Cache-Control = %q, want no-cache", asset, got)
		}
	}
}

func TestServerAPI(t *testing.T) {
	key := domain.UserKey{Platform: "douyin", ID: "101"}
	svc := &fakeService{
		status: domain.GlobalStatus{
			State: domain.BackendStateRunning,
			Users: []domain.UserStatus{{Platform: "douyin", ID: "101", Alias: "Ana"}},
		},
		settings:  config.DefaultSettings(),
		platforms: []domain.PlatformInfo{{ID: "douyin", Name: "Douyin"}},
		sessionID: "session-1",
		liveURL:   "https://live.douyin.com/123",
	}
	srv := newTestServer(svc)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	var status domain.GlobalStatus
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if status.State != domain.BackendStateRunning || len(status.Users) != 1 {
		t.Errorf("unexpected status response: %+v", status)
	}

	resp, err = http.Get(srv.URL + "/api/platforms")
	if err != nil {
		t.Fatal(err)
	}
	var platforms []domain.PlatformInfo
	if err := json.NewDecoder(resp.Body).Decode(&platforms); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(platforms) != 1 || platforms[0].ID != "douyin" {
		t.Errorf("unexpected platforms: %+v", platforms)
	}

	userPayload := []byte(`{"platform":"douyin","id":"202","alias":"Bob","should_record":false}`)
	resp, err = http.Post(srv.URL+"/api/users", "application/json", bytes.NewReader(userPayload))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || len(svc.added) != 1 || svc.added[0].ID != "202" {
		t.Errorf("AddUser response = %d, added=%+v", resp.StatusCode, svc.added)
	}

	autoPayload, _ := json.Marshal(api.SetAutoRecordRequest{Key: key, Enabled: true})
	resp, err = http.Post(srv.URL+"/api/users/auto", "application/json", bytes.NewReader(autoPayload))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || svc.autoKey == nil || *svc.autoKey != key || !svc.autoEnabled {
		t.Errorf("SetAutoRecord response = %d, key=%v enabled=%v", resp.StatusCode, svc.autoKey, svc.autoEnabled)
	}

	qualityPayload, _ := json.Marshal(api.SetQualityRequest{Key: key, Quality: "worst"})
	resp, err = http.Post(srv.URL+"/api/users/quality", "application/json", bytes.NewReader(qualityPayload))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || svc.quality != "worst" {
		t.Errorf("SetQuality response = %d, quality=%q", resp.StatusCode, svc.quality)
	}

	keyPayload, _ := json.Marshal(api.UserKeyRequest{Key: key})
	resp, err = http.Post(srv.URL+"/api/users/record/start", "application/json", bytes.NewReader(keyPayload))
	if err != nil {
		t.Fatal(err)
	}
	var started api.StartRecordingResponse
	if err := json.NewDecoder(resp.Body).Decode(&started); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if started.SessionID != "session-1" {
		t.Errorf("session id = %q, want session-1", started.SessionID)
	}

	resp, err = http.Post(srv.URL+"/api/users/live-url", "application/json", bytes.NewReader(keyPayload))
	if err != nil {
		t.Fatal(err)
	}
	var liveURL api.LiveURLResponse
	if err := json.NewDecoder(resp.Body).Decode(&liveURL); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if liveURL.LiveURL != "https://live.douyin.com/123" {
		t.Errorf("live URL = %q, want https://live.douyin.com/123", liveURL.LiveURL)
	}

	next := svc.settings
	next.Quality = "worst"
	settingsPayload, _ := json.Marshal(next)
	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/settings", bytes.NewReader(settingsPayload))
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || svc.lastSettings == nil || svc.lastSettings.Quality != "worst" {
		t.Errorf("UpdateSettings response = %d, settings=%+v", resp.StatusCode, svc.lastSettings)
	}
}

func TestServerMapsErrors(t *testing.T) {
	svc := &fakeService{
		settings: config.DefaultSettings(),
		err:      errors.New("usuario no encontrado: douyin:404"),
	}
	srv := newTestServer(svc)
	defer srv.Close()

	payload := []byte(`{"key":{"platform":"douyin","id":"404"}}`)
	resp, err := http.Post(srv.URL+"/api/users/record/stop", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	var apiErr api.ErrorResponse
	if err := json.NewDecoder(resp.Body).Decode(&apiErr); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(apiErr.Error, "no encontrado") {
		t.Errorf("error response = %d %+v", resp.StatusCode, apiErr)
	}
}
