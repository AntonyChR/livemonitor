// Package api contains the small JSON request/response types shared by the
// HTTP server and the browser UI client.
package api

import "live-recorder/internal/domain"

// ErrorResponse is returned for any failed API request.
type ErrorResponse struct {
	Error string `json:"error"`
}

// UserKeyRequest identifies a user in an action request.
type UserKeyRequest struct {
	Key domain.UserKey `json:"key"`
}

// SetAutoRecordRequest updates the automatic recording preference of a user.
type SetAutoRecordRequest struct {
	Key     domain.UserKey `json:"key"`
	Enabled bool           `json:"enabled"`
}

// SetQualityRequest updates the selected recording quality of a user.
type SetQualityRequest struct {
	Key     domain.UserKey `json:"key"`
	Quality string         `json:"quality"`
}

// StartRecordingResponse is returned when a manual recording starts.
type StartRecordingResponse struct {
	SessionID string `json:"session_id"`
}

// LiveURLResponse is returned when resolving a user's live page URL.
type LiveURLResponse struct {
	LiveURL string `json:"live_url"`
}
