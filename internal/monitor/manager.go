package monitor

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"live-recorder/internal/domain"
	"live-recorder/internal/platform"
	"live-recorder/internal/recorder"
)

// MonitorEventHandler receives events triggered by the monitoring manager.
type MonitorEventHandler interface {
	OnUserStatusChanged(prev domain.UserStatus, curr domain.UserStatus)
	OnMonitorError(user domain.UserConfig, err error)
	OnLiveDetected(user domain.UserConfig)
}

// Manager coordinates all UserMonitors, synchronizes configurations, and triggers recordings.
type Manager struct {
	mu           sync.RWMutex
	monitors     map[domain.UserKey]*UserMonitor
	users        map[domain.UserKey]domain.UserConfig
	registry     *platform.Registry
	recordings   *recorder.Manager
	interval     time.Duration
	eventHandler MonitorEventHandler
	retryCount   int
	retryDelay   time.Duration
	attempts     map[domain.UserKey]*recordingAttempt
	manualStops  map[domain.UserKey]struct{}
	ctx          context.Context
	cancel       context.CancelFunc
	closing      bool
}

// NewManager creates a new Monitor Manager.
func NewManager(
	registry *platform.Registry,
	recordings *recorder.Manager,
	interval time.Duration,
	eventHandler MonitorEventHandler,
) *Manager {
	return &Manager{
		monitors:     make(map[domain.UserKey]*UserMonitor),
		users:        make(map[domain.UserKey]domain.UserConfig),
		registry:     registry,
		recordings:   recordings,
		interval:     interval,
		eventHandler: eventHandler,
		retryCount:   defaultRecordingRetryCount,
		retryDelay:   defaultRecordingRetryDelay,
		attempts:     make(map[domain.UserKey]*recordingAttempt),
		manualStops:  make(map[domain.UserKey]struct{}),
	}
}

func (m *Manager) clientFor(user domain.UserConfig) (platform.Client, error) {
	return m.registry.ClientFor(user.Platform)
}

// Start starts the monitor manager with a parent context.
func (m *Manager) Start(parentCtx context.Context) {
	m.mu.Lock()
	m.ctx, m.cancel = context.WithCancel(parentCtx)
	m.closing = false

	for _, mon := range m.monitors {
		mon.Start(m.ctx)
	}
	m.mu.Unlock()
}

// Stop cleanly terminates all user monitors.
func (m *Manager) Stop() {
	m.mu.Lock()
	m.closing = true
	if m.cancel != nil {
		m.cancel()
	}
	for userID, attempt := range m.attempts {
		if attempt.cancel != nil {
			attempt.cancel()
		}
		delete(m.attempts, userID)
	}
	var mons []*UserMonitor
	for _, mon := range m.monitors {
		mons = append(mons, mon)
	}
	m.mu.Unlock()

	for _, mon := range mons {
		mon.Stop()
	}
}

// SyncUsers dynamically updates the list of monitored users:
// - Adds monitors for new users
// - Updates alias and shouldRecord for existing users
// - Stops and removes monitors for removed users
// - Note: Removing a user does NOT stop any active recording session.
func (m *Manager) SyncUsers(userList []domain.UserConfig) {
	type userUpdate struct {
		mon          *UserMonitor
		aliasChanged bool
		newAlias     string
		autoChanged  bool
		newAuto      bool
	}
	type unknownPlatform struct {
		user domain.UserConfig
		err  error
	}
	var updates []userUpdate
	var monsToStop []*UserMonitor
	var removedKeys []domain.UserKey
	var unknown []unknownPlatform

	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return
	}

	activeKeys := make(map[domain.UserKey]struct{}, len(userList))
	for _, user := range userList {
		if user.Platform == "" {
			user.Platform = m.registry.DefaultID()
		}
		key := user.Key()
		activeKeys[key] = struct{}{}
		existingMon, exists := m.monitors[key]

		if !exists {
			client, err := m.clientFor(user)
			if err != nil {
				unknown = append(unknown, unknownPlatform{user: user, err: err})
				continue
			}
			m.users[key] = user
			mon := NewUserMonitor(user, client, m.interval, m)
			m.monitors[key] = mon
			if m.ctx != nil {
				mon.Start(m.ctx)
			}
		} else {
			oldUser := m.users[key]
			m.users[key] = user
			upd := userUpdate{mon: existingMon}
			if oldUser.Alias != user.Alias {
				upd.aliasChanged = true
				upd.newAlias = user.Alias
			}
			if oldUser.ShouldRecord != user.ShouldRecord {
				upd.autoChanged = true
				upd.newAuto = user.ShouldRecord
			}
			if upd.aliasChanged || upd.autoChanged {
				updates = append(updates, upd)
			}
		}
	}

	// Remove deleted users
	for key, mon := range m.monitors {
		if _, keep := activeKeys[key]; !keep {
			monsToStop = append(monsToStop, mon)
			removedKeys = append(removedKeys, key)
			delete(m.monitors, key)
			delete(m.users, key)
			delete(m.manualStops, key)
		}
	}
	m.mu.Unlock()

	for _, key := range removedKeys {
		m.cancelAttempt(key)
	}

	for _, item := range unknown {
		m.OnQueryError(item.user, item.err)
	}

	// Apply updates to existing monitors outside of lock to prevent re-entrant deadlock with OnUserStatusChanged
	for _, upd := range updates {
		if upd.aliasChanged {
			upd.mon.SetAlias(upd.newAlias)
		}
		if upd.autoChanged {
			upd.mon.SetAutoRecord(upd.newAuto)
		}
	}

	// Stop deleted monitors outside of lock to avoid blocking while holding m.mu
	for _, mon := range monsToStop {
		mon.Stop()
	}
}

// GetUserStatus returns the status of a specific user.
func (m *Manager) GetUserStatus(key domain.UserKey) (domain.UserStatus, error) {
	m.mu.RLock()
	mon, exists := m.monitors[key]
	m.mu.RUnlock()

	if !exists {
		return domain.UserStatus{}, fmt.Errorf("usuario no encontrado: %s", key)
	}
	return mon.Status(), nil
}

// GetAllUserStatuses returns the current status of all monitored users.
func (m *Manager) GetAllUserStatuses() []domain.UserStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()

	statuses := make([]domain.UserStatus, 0, len(m.monitors))
	for _, mon := range m.monitors {
		statuses = append(statuses, mon.Status())
	}
	return statuses
}

// SetAutoRecord modifies the automatic recording preference for a user.
func (m *Manager) SetAutoRecord(key domain.UserKey, enabled bool) error {
	m.mu.Lock()
	mon, exists := m.monitors[key]
	if !exists {
		m.mu.Unlock()
		return fmt.Errorf("usuario no encontrado: %s", key)
	}
	user := m.users[key]
	user.ShouldRecord = enabled
	m.users[key] = user
	m.mu.Unlock()

	mon.SetAutoRecord(enabled)
	if !enabled {
		m.cancelAutoAttempt(key)
	}
	status := mon.Status()

	// If enabled and user is currently live and not recording, trigger auto recording
	if enabled && status.LiveState == domain.LiveStateLive && !m.recordings.Has(key) {
		m.triggerRecording(user, domain.RecordingOriginAuto)
	}

	return nil
}

// SetQuality selects the recording quality for a user from the qualities
// currently reported by its platform.
func (m *Manager) SetQuality(key domain.UserKey, quality string) error {
	m.mu.RLock()
	mon, exists := m.monitors[key]
	m.mu.RUnlock()
	if !exists || mon == nil {
		return fmt.Errorf("usuario no encontrado: %s", key)
	}
	return mon.SetQuality(quality)
}

func (m *Manager) qualityFor(key domain.UserKey) string {
	m.mu.RLock()
	mon := m.monitors[key]
	m.mu.RUnlock()
	if mon == nil {
		return ""
	}
	status := mon.Status()
	if status.SelectedQuality != "" {
		return status.SelectedQuality
	}
	if len(status.AvailableQualities) > 0 {
		return status.AvailableQualities[0]
	}
	return ""
}

// StartRecording manually initiates a recording for a user.
func (m *Manager) StartRecording(key domain.UserKey) (string, error) {
	m.mu.RLock()
	user, exists := m.users[key]
	mon, monExists := m.monitors[key]
	m.mu.RUnlock()

	if !exists || !monExists {
		return "", fmt.Errorf("usuario no encontrado: %s", key)
	}

	status := mon.Status()
	if status.LiveState != domain.LiveStateLive {
		return "", fmt.Errorf("el usuario %s (%s) no está transmitiendo en directo actualmente", user.Alias, key)
	}
	if m.recordings.Has(key) {
		return "", fmt.Errorf("ya existe una sesión de grabación activa para %s (%s)", user.Alias, key)
	}

	return m.triggerRecording(user, domain.RecordingOriginManual)
}

// StopRecording terminates an active recording session for a user. This is an
// explicit user stop, so the manager must not automatically start recording
// again when the session finishes.
func (m *Manager) StopRecording(key domain.UserKey) error {
	m.mu.Lock()
	_, exists := m.monitors[key]
	if exists {
		m.manualStops[key] = struct{}{}
	}
	m.mu.Unlock()

	if !exists {
		return fmt.Errorf("usuario no encontrado: %s", key)
	}

	m.cancelAttempt(key)

	err := m.recordings.Stop(key)
	if err != nil {
		return err
	}

	// The recording session notifies OnRecordingStopping before it tears the
	// pipeline down, and OnRecordingStopped/OnRecordingFailed once it is
	// finalized. Do not set the state here: the session may already have
	// reported idle, and writing stopping afterwards would leave the user
	// stuck in "stopping".
	return nil
}

func (m *Manager) triggerRecording(user domain.UserConfig, origin domain.RecordingOrigin) (string, error) {
	attempt := m.beginAttempt(user.Key(), origin)
	return m.triggerRecordingAttempt(user, origin, attempt)
}

func (m *Manager) triggerRecordingAttempt(user domain.UserConfig, origin domain.RecordingOrigin, attempt *recordingAttempt) (string, error) {
	key := user.Key()
	if !m.attemptCurrent(key, attempt) {
		return "", fmt.Errorf("intento de grabación cancelado para %s (%s)", user.Alias, key)
	}

	client, err := m.registry.ClientFor(user.Platform)
	if err != nil {
		m.scheduleRetry(key, attempt)
		return "", fmt.Errorf("plataforma no soportada para %s: %w", user.Alias, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	liveURL, err := client.GetLiveURL(ctx, user.ID)
	if err != nil {
		slog.Error("Error al obtener URL del directo",
			"platform", user.Platform,
			"user_id", user.ID,
			"alias", user.Alias,
			"error", err,
		)
		m.scheduleRetry(key, attempt)
		return "", fmt.Errorf("error al obtener URL del directo para %s: %w", user.Alias, err)
	}
	if liveURL == "" {
		slog.Error("No se encontró URL de directo para el usuario",
			"platform", user.Platform,
			"user_id", user.ID,
			"alias", user.Alias,
		)
		m.scheduleRetry(key, attempt)
		return "", fmt.Errorf("no se encontró URL de directo para %s", user.Alias)
	}
	if !m.attemptCurrent(key, attempt) {
		return "", fmt.Errorf("intento de grabación cancelado para %s (%s)", user.Alias, key)
	}

	session, err := m.recordings.Start(user, liveURL, m.qualityFor(key), origin)
	if err != nil {
		slog.Error("No se pudo iniciar la grabación",
			"platform", user.Platform,
			"user_id", user.ID,
			"alias", user.Alias,
			"error", err,
		)
		m.scheduleRetry(key, attempt)
		return "", err
	}
	if !m.attemptCurrent(key, attempt) {
		session.Stop()
		return "", fmt.Errorf("intento de grabación cancelado para %s (%s)", user.Alias, key)
	}

	m.mu.RLock()
	mon := m.monitors[key]
	m.mu.RUnlock()
	if mon != nil {
		mon.SetRecordingState(domain.RecordingStateStarting, session.SessionID)
	}

	return session.SessionID, nil
}

// Implementation of MonitorCallback:

func (m *Manager) OnUserStatusChanged(prev domain.UserStatus, curr domain.UserStatus) {
	key := curr.Key()
	if curr.LiveState != domain.LiveStateLive {
		m.cancelAttempt(key)
	}
	if m.eventHandler != nil {
		m.eventHandler.OnUserStatusChanged(prev, curr)
	}
}

func (m *Manager) OnQueryError(user domain.UserConfig, err error) {
	if m.eventHandler != nil {
		m.eventHandler.OnMonitorError(user, err)
	}
}

func (m *Manager) OnLiveDetected(user domain.UserConfig) {
	key := user.Key()
	m.mu.RLock()
	mon := m.monitors[key]
	m.mu.RUnlock()

	if m.eventHandler != nil {
		m.eventHandler.OnLiveDetected(user)
	}

	// Check auto record condition
	if mon != nil {
		status := mon.Status()
		if status.AutoRecordEnabled && !m.recordings.Has(key) {
			go func() {
				_, _ = m.triggerRecording(user, domain.RecordingOriginAuto)
			}()
		}
	}
}

// UpdateRecordingState updates the recording state inside a UserMonitor when recording lifecycle events occur.
func (m *Manager) UpdateRecordingState(key domain.UserKey, state domain.RecordingState, sessionID string) {
	m.mu.RLock()
	mon, exists := m.monitors[key]
	m.mu.RUnlock()

	if exists && mon != nil {
		mon.SetRecordingState(state, sessionID)
	}
}

// RefreshUser asks the UserMonitor for a key to query the platform
// immediately, for example after a recording ends and the live status may
// have changed.
func (m *Manager) RefreshUser(key domain.UserKey) {
	m.mu.RLock()
	mon := m.monitors[key]
	m.mu.RUnlock()

	if mon != nil {
		mon.Refresh()
	}
}
