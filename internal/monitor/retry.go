package monitor

import (
	"context"
	"log/slog"
	"time"

	"live-recorder/internal/domain"
)

const (
	defaultRecordingRetryCount = 3
	defaultRecordingRetryDelay = 5 * time.Second
)

// recordingAttempt tracks the retries of one recording episode for a user.
type recordingAttempt struct {
	retries int
	origin  domain.RecordingOrigin
	cancel  context.CancelFunc
}

// SetRecordingRetryPolicy updates how many times a failed recording start is
// retried and how long to wait between attempts.
func (m *Manager) SetRecordingRetryPolicy(count int, delay time.Duration) {
	if count < 0 {
		count = 0
	}
	if delay < 0 {
		delay = 0
	}
	m.mu.Lock()
	m.retryCount = count
	m.retryDelay = delay
	m.mu.Unlock()
}

func (m *Manager) beginAttempt(key domain.UserKey, origin domain.RecordingOrigin) *recordingAttempt {
	m.mu.Lock()
	delete(m.manualStops, key)
	if previous := m.attempts[key]; previous != nil && previous.cancel != nil {
		previous.cancel()
	}
	attempt := &recordingAttempt{origin: origin}
	m.attempts[key] = attempt
	m.mu.Unlock()
	return attempt
}

// beginRestartAttempt creates a new retry episode for a recording that ended,
// unless the user explicitly stopped it or the manager is shutting down.
func (m *Manager) beginRestartAttempt(key domain.UserKey, origin domain.RecordingOrigin) (*recordingAttempt, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing {
		return nil, false
	}
	if _, stopped := m.manualStops[key]; stopped {
		delete(m.manualStops, key)
		return nil, false
	}
	if previous := m.attempts[key]; previous != nil && previous.cancel != nil {
		previous.cancel()
	}
	attempt := &recordingAttempt{origin: origin}
	m.attempts[key] = attempt
	return attempt, true
}

func (m *Manager) consumeManualStop(key domain.UserKey) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, stopped := m.manualStops[key]; stopped {
		delete(m.manualStops, key)
		return true
	}
	return false
}

func (m *Manager) attemptCurrent(key domain.UserKey, attempt *recordingAttempt) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return !m.closing && m.attempts[key] == attempt
}

func (m *Manager) cancelAttempt(key domain.UserKey) {
	m.cancelAttemptIf(key, nil)
}

func (m *Manager) cancelAutoAttempt(key domain.UserKey) {
	origin := domain.RecordingOriginAuto
	m.cancelAttemptIf(key, &origin)
}

func (m *Manager) cancelAttemptIf(key domain.UserKey, origin *domain.RecordingOrigin) {
	m.mu.Lock()
	attempt := m.attempts[key]
	if attempt != nil && (origin == nil || attempt.origin == *origin) {
		if attempt.cancel != nil {
			attempt.cancel()
		}
		delete(m.attempts, key)
	}
	m.mu.Unlock()
}

func (m *Manager) scheduleRetry(key domain.UserKey, attempt *recordingAttempt) {
	m.mu.Lock()
	if m.attempts[key] != attempt {
		m.mu.Unlock()
		return
	}
	if m.closing || m.ctx == nil || m.retryCount <= 0 || attempt.retries >= m.retryCount {
		retries := attempt.retries
		if attempt.cancel != nil {
			attempt.cancel()
		}
		delete(m.attempts, key)
		m.mu.Unlock()
		if retries > 0 {
			slog.Warn("Reintentos de grabación agotados",
				"user_key", key.String(),
				"reintentos", retries,
			)
		} else {
			slog.Warn("Grabación fallida; reintentos deshabilitados", "user_key", key.String())
		}
		return
	}

	attempt.retries++
	attemptNumber := attempt.retries
	maxRetries := m.retryCount
	delay := m.retryDelay
	ctx, cancel := context.WithCancel(m.ctx)
	attempt.cancel = cancel
	m.mu.Unlock()

	go func() {
		timer := time.NewTimer(delay)
		defer timer.Stop()

		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}

		m.mu.Lock()
		if m.attempts[key] != attempt {
			m.mu.Unlock()
			return
		}
		attempt.cancel = nil
		m.mu.Unlock()

		// A failed session is removed by the recorder manager right after
		// its failure callback returns. Wait for that before retrying, even
		// when the configured delay is zero.
		if !m.waitForSessionEnd(key, attempt) {
			return
		}

		user, ok := m.retryTarget(key, attempt.origin)
		if !ok {
			m.cancelAttempt(key)
			return
		}

		slog.Info("Reintentando inicio de grabación",
			"platform", user.Platform,
			"user_id", user.ID,
			"alias", user.Alias,
			"intento", attemptNumber,
			"max_reintentos", maxRetries,
			"espera_segundos", delay.Seconds(),
		)
		_, _ = m.triggerRecordingAttempt(user, attempt.origin, attempt)
	}()
}

// waitForSessionEnd waits briefly for a failed session to leave the recorder
// manager. It returns false when the attempt was canceled or the manager
// keeps tracking a session for too long.
func (m *Manager) waitForSessionEnd(key domain.UserKey, attempt *recordingAttempt) bool {
	deadline := time.Now().Add(2 * time.Second)
	for m.recordings.Has(key) {
		if !m.attemptCurrent(key, attempt) {
			return false
		}
		if time.Now().After(deadline) {
			m.cancelAttempt(key)
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return m.attemptCurrent(key, attempt)
}

func (m *Manager) retryTarget(key domain.UserKey, origin domain.RecordingOrigin) (domain.UserConfig, bool) {
	m.mu.RLock()
	user, exists := m.users[key]
	mon := m.monitors[key]
	closing := m.closing
	m.mu.RUnlock()

	if !exists || mon == nil || closing {
		return domain.UserConfig{}, false
	}
	status := mon.Status()
	if status.LiveState != domain.LiveStateLive {
		return domain.UserConfig{}, false
	}
	if origin == domain.RecordingOriginAuto && !status.AutoRecordEnabled {
		return domain.UserConfig{}, false
	}
	if m.recordings.Has(key) {
		return domain.UserConfig{}, false
	}
	return user, true
}

// HandleRecordingConfirmed clears the retry state once FFmpeg reports
// progress and the recording is actually running.
func (m *Manager) HandleRecordingConfirmed(key domain.UserKey) {
	m.cancelAttempt(key)
}

// HandleRecordingEnded handles a recording that has finalized. If the user is
// still live and the stop was not requested explicitly, a new recording
// episode is started using the configured retry policy.
func (m *Manager) HandleRecordingEnded(info domain.RecordingSessionInfo) {
	key := info.UserKey()
	if m.consumeManualStop(key) {
		m.cancelAttempt(key)
		return
	}
	m.cancelAttempt(key)
	m.restartRecordingIfLive(info)
}

// HandleRecordingFailed schedules another attempt when the session failed
// before confirming its first frame. Failures after recording started are
// treated like an unexpected end and restart when the user is still live.
func (m *Manager) HandleRecordingFailed(info domain.RecordingSessionInfo) {
	key := info.UserKey()
	if m.consumeManualStop(key) {
		m.cancelAttempt(key)
		return
	}
	if info.StartedAt != nil {
		m.cancelAttempt(key)
		m.restartRecordingIfLive(info)
		return
	}

	m.mu.RLock()
	attempt := m.attempts[key]
	m.mu.RUnlock()
	if attempt == nil {
		return
	}
	m.scheduleRetry(key, attempt)
}

func (m *Manager) restartRecordingIfLive(info domain.RecordingSessionInfo) {
	key := info.UserKey()
	user, ok := m.restartUser(key, info.Origin)
	if !ok {
		return
	}

	live, err := m.verifyLive(user)
	if err != nil {
		slog.Warn("No se pudo verificar si el usuario sigue activo tras finalizar la grabación; se intentará reiniciar",
			"platform", user.Platform,
			"user_id", user.ID,
			"alias", user.Alias,
			"error", err,
		)
	} else if !live {
		return
	}

	attempt, ok := m.beginRestartAttempt(key, info.Origin)
	if !ok {
		return
	}

	go func() {
		if !m.waitForSessionEnd(key, attempt) {
			return
		}
		user, ok := m.restartUser(key, attempt.origin)
		if !ok || m.recordings.Has(key) {
			m.cancelAttempt(key)
			return
		}

		slog.Info("Reiniciando grabación tras finalizar la sesión",
			"platform", user.Platform,
			"user_id", user.ID,
			"alias", user.Alias,
			"origin", attempt.origin,
		)
		_, _ = m.triggerRecordingAttempt(user, attempt.origin, attempt)
	}()
}

func (m *Manager) restartUser(key domain.UserKey, origin domain.RecordingOrigin) (domain.UserConfig, bool) {
	m.mu.RLock()
	user, exists := m.users[key]
	mon := m.monitors[key]
	closing := m.closing
	m.mu.RUnlock()

	if !exists || mon == nil || closing {
		return domain.UserConfig{}, false
	}
	if origin == domain.RecordingOriginAuto && !mon.Status().AutoRecordEnabled {
		return domain.UserConfig{}, false
	}
	return user, true
}

func (m *Manager) verifyLive(user domain.UserConfig) (bool, error) {
	client, err := m.registry.ClientFor(user.Platform)
	if err != nil {
		return false, err
	}

	m.mu.RLock()
	baseCtx := m.ctx
	m.mu.RUnlock()
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(baseCtx, 30*time.Second)
	defer cancel()

	status, _, err := client.GetLiveStatus(ctx, user.ID)
	if err != nil {
		return false, err
	}
	return status.State == domain.LiveStateLive, nil
}
