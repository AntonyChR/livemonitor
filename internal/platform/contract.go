// Package platform defines the generic contract that every supported live
// streaming platform must implement.
package platform

import (
	"context"

	"live-recorder/internal/domain"
)

// LiveStatus is the platform-neutral result of querying whether a user is
// currently streaming.
type LiveStatus struct {
	State domain.LiveState `json:"state"`
}

// Client is the contract every platform implementation must satisfy. The rest
// of the application only depends on this interface, never on a concrete
// platform package.
type Client interface {
	// ID is the stable identifier stored in configuration, for example "douyin".
	ID() string
	// Name is the human-readable platform name shown in the UI.
	Name() string
	// ValidateUserID validates a platform-specific user ID.
	ValidateUserID(userID string) error
	// GetLiveStatus reports the current streaming state for a user and the
	// qualities the platform can provide.
	GetLiveStatus(ctx context.Context, userID string) (LiveStatus, []string, error)
	// GetLiveURL resolves the page URL that Streamlink can consume for a user.
	GetLiveURL(ctx context.Context, userID string) (string, error)
}
