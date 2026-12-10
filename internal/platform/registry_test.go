package platform

import (
	"context"
	"testing"

	"live-recorder/internal/domain"
)

type fakeClient struct {
	id    string
	name  string
	valid map[string]bool
}

func (f *fakeClient) ID() string   { return f.id }
func (f *fakeClient) Name() string { return f.name }
func (f *fakeClient) ValidateUserID(userID string) error {
	return nil
}
func (f *fakeClient) GetLiveStatus(context.Context, string) (LiveStatus, []string, error) {
	return LiveStatus{State: domain.LiveStateOffline}, []string{"worst"}, nil
}
func (f *fakeClient) GetLiveURL(context.Context, string) (string, error) {
	return "https://example.com/live", nil
}

func TestRegistry(t *testing.T) {
	douyin := &fakeClient{id: "douyin", name: "Douyin"}
	twitch := &fakeClient{id: "twitch", name: "Twitch"}

	registry, err := NewRegistry("douyin", douyin, twitch)
	if err != nil {
		t.Fatalf("NewRegistry failed: %v", err)
	}

	if got, ok := registry.Get("twitch"); !ok || got.ID() != "twitch" {
		t.Fatalf("Get(twitch) = %v, %v", got, ok)
	}
	if got := registry.DefaultID(); got != "douyin" {
		t.Errorf("DefaultID() = %q, want douyin", got)
	}
	if _, ok := registry.Default(); !ok {
		t.Error("default client not found")
	}

	infos := registry.List()
	if len(infos) != 2 || infos[0].ID != "douyin" || infos[1].ID != "twitch" {
		t.Errorf("List() = %+v, want sorted douyin, twitch", infos)
	}

	if _, err := NewRegistry("youtube", douyin); err == nil {
		t.Error("unknown default platform was accepted")
	}
	if _, err := NewRegistry("douyin", douyin, &fakeClient{id: "douyin"}); err == nil {
		t.Error("duplicate platform was accepted")
	}
	if _, err := NewRegistry("douyin", nil); err == nil {
		t.Error("nil client was accepted")
	}

	if _, err := registry.ClientFor("unknown"); err == nil {
		t.Error("ClientFor accepted an unknown platform")
	}
}
