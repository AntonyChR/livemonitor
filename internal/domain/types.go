package domain

import (
	"time"
)

// LiveState represents the streaming status of a user.
type LiveState string

const (
	LiveStateUnknown LiveState = "unknown"
	LiveStateOffline LiveState = "offline"
	LiveStateLive    LiveState = "live"
)

// RecordingState represents the state of a recording session.
type RecordingState string

const (
	RecordingStateIdle      RecordingState = "idle"
	RecordingStateStarting  RecordingState = "starting"
	RecordingStateRecording RecordingState = "recording"
	RecordingStateStopping  RecordingState = "stopping"
	RecordingStateFailed    RecordingState = "failed"
)

// RecordingOrigin specifies whether a recording was triggered automatically or manually.
type RecordingOrigin string

const (
	RecordingOriginAuto   RecordingOrigin = "auto"
	RecordingOriginManual RecordingOrigin = "manual"
)

// UserKey uniquely identifies a user inside one platform. User IDs are only
// unique per platform, so the platform is part of every identity.
type UserKey struct {
	Platform string `json:"platform"`
	ID       string `json:"id"`
}

// String returns a stable, human-readable representation of the key.
func (k UserKey) String() string {
	return k.Platform + ":" + k.ID
}

// UserConfig defines the configuration for a monitored user.
type UserConfig struct {
	ID           string `json:"id" toml:"id"`
	Alias        string `json:"alias" toml:"alias"`
	ShouldRecord bool   `json:"should_record" toml:"should_record"`
	Platform     string `json:"platform,omitempty" toml:"platform,omitempty"`
}

// Key returns the platform-scoped identity of the user.
func (u UserConfig) Key() UserKey {
	return UserKey{Platform: u.Platform, ID: u.ID}
}

// UserStatus represents the complete runtime status of a user.
type UserStatus struct {
	Platform           string         `json:"platform"`
	ID                 string         `json:"id"`
	Alias              string         `json:"alias"`
	LiveState          LiveState      `json:"live_state"`
	LastQuerySuccess   *time.Time     `json:"last_query_success,omitempty"`
	LastQueryError     string         `json:"last_query_error,omitempty"`
	AutoRecordEnabled  bool           `json:"auto_record_enabled"`
	RecordingState     RecordingState `json:"recording_state"`
	ActiveSessionID    string         `json:"active_session_id,omitempty"`
	AvailableQualities []string       `json:"available_qualities,omitempty"`
	SelectedQuality    string         `json:"selected_quality,omitempty"`
}

// Key returns the platform-scoped identity of the user.
func (u UserStatus) Key() UserKey {
	return UserKey{Platform: u.Platform, ID: u.ID}
}

// PlatformInfo describes a platform available to the application.
type PlatformInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// RecordingSessionInfo contains observable information about an active or completed recording session.
type RecordingSessionInfo struct {
	SessionID     string          `json:"session_id"`
	Platform      string          `json:"platform"`
	UserID        string          `json:"user_id"`
	Alias         string          `json:"alias"`
	LiveURL       string          `json:"live_url"`
	OutputPath    string          `json:"output_path"`
	State         RecordingState  `json:"state"`
	Origin        RecordingOrigin `json:"origin"`
	CreatedAt     time.Time       `json:"created_at"`
	StartedAt     *time.Time      `json:"started_at,omitempty"`
	MediaTimeUs   int64           `json:"media_time_us"`
	FailureReason string          `json:"failure_reason,omitempty"`
}

// UserKey returns the platform-scoped identity of the session owner.
func (r RecordingSessionInfo) UserKey() UserKey {
	return UserKey{Platform: r.Platform, ID: r.UserID}
}

// BackendState represents the lifecycle status of the backend service.
type BackendState string

const (
	BackendStateStarting BackendState = "starting"
	BackendStateRunning  BackendState = "running"
	BackendStateStopping BackendState = "stopping"
	BackendStateStopped  BackendState = "stopped"
)

// GlobalStatus represents a complete snapshot of the backend state.
type GlobalStatus struct {
	State            BackendState           `json:"state"`
	Users            []UserStatus           `json:"users"`
	ActiveRecordings []RecordingSessionInfo `json:"active_recordings"`
	Timestamp        time.Time              `json:"timestamp"`
}
