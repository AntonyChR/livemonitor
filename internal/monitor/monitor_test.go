package monitor

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"live-recorder/internal/config"
	"live-recorder/internal/domain"
	"live-recorder/internal/platform"
	"live-recorder/internal/recorder"
)

// mockPlatformClient implements platform.Client for monitor tests.
type mockPlatformClient struct {
	platformID string
	name       string
	mu         sync.Mutex
	statusMap  map[string]platform.LiveStatus
	errorMap   map[string]error
	liveURLs   map[string]string
	queryCount map[string]int
	qualities  []string
}

func newMockPlatformClient() *mockPlatformClient {
	return &mockPlatformClient{
		platformID: "douyin",
		name:       "Douyin",
		statusMap:  make(map[string]platform.LiveStatus),
		errorMap:   make(map[string]error),
		liveURLs:   make(map[string]string),
		queryCount: make(map[string]int),
		qualities:  []string{"sd1"},
	}
}

func (m *mockPlatformClient) ID() string   { return m.platformID }
func (m *mockPlatformClient) Name() string { return m.name }

func (m *mockPlatformClient) ValidateUserID(userID string) error { return nil }

func (m *mockPlatformClient) GetLiveStatus(ctx context.Context, userID string) (platform.LiveStatus, []string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.queryCount[userID]++

	if err, ok := m.errorMap[userID]; ok && err != nil {
		return platform.LiveStatus{}, nil, err
	}
	if status, ok := m.statusMap[userID]; ok {
		return status, m.qualities, nil
	}
	return platform.LiveStatus{State: domain.LiveStateOffline}, m.qualities, nil
}

func (m *mockPlatformClient) GetLiveURL(ctx context.Context, userID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.liveURLs[userID]; ok {
		return u, nil
	}
	return "https://live.douyin.com/" + userID, nil
}

func testKey(id string) domain.UserKey {
	return domain.UserKey{Platform: "douyin", ID: id}
}

func testRegistry(client platform.Client) *platform.Registry {
	registry, err := platform.NewRegistry("douyin", client)
	if err != nil {
		panic(err)
	}
	return registry
}

type mockRunner struct{}

func (r *mockRunner) StartPipeline(prodArgs, consArgs []string) (recorder.ProcessPipeline, error) {
	return newMockPipeline(), nil
}

type mockPipeline struct {
	done chan struct{}
	once sync.Once
}

func newMockPipeline() *mockPipeline {
	return &mockPipeline{done: make(chan struct{})}
}

func (p *mockPipeline) Producer() recorder.ProcessHandle { return nil }
func (p *mockPipeline) Consumer() recorder.ProcessHandle { return nil }
func (p *mockPipeline) ProgressReader() io.Reader        { return nil }
func (p *mockPipeline) StopOrderly(prodTimeout, f, t, k time.Duration) error {
	p.once.Do(func() { close(p.done) })
	return nil
}
func (p *mockPipeline) Wait() (recorder.ProcessResult, recorder.ProcessResult) {
	<-p.done
	return recorder.ProcessResult{}, recorder.ProcessResult{}
}
func (p *mockPipeline) Close() error {
	p.once.Do(func() { close(p.done) })
	return nil
}

// stopRacePipeline reports progress and then blocks the orderly stop until
// the session listener has observed the final stopped state.
type stopRacePipeline struct {
	stopOnce  sync.Once
	stopped   chan struct{}
	stopAsked chan struct{}
}

func newStopRacePipeline() *stopRacePipeline {
	return &stopRacePipeline{
		stopped:   make(chan struct{}),
		stopAsked: make(chan struct{}),
	}
}

func (p *stopRacePipeline) Producer() recorder.ProcessHandle { return nil }
func (p *stopRacePipeline) Consumer() recorder.ProcessHandle { return nil }
func (p *stopRacePipeline) ProgressReader() io.Reader {
	return strings.NewReader("out_time_us=1000000\n")
}
func (p *stopRacePipeline) StopOrderly(prodTimeout, f, t, k time.Duration) error {
	p.stopOnce.Do(func() { close(p.stopAsked) })
	<-p.stopped
	return nil
}
func (p *stopRacePipeline) Wait() (recorder.ProcessResult, recorder.ProcessResult) {
	<-p.stopAsked
	return recorder.ProcessResult{}, recorder.ProcessResult{}
}
func (p *stopRacePipeline) Close() error { return nil }

type stopRaceRunner struct {
	pipelines chan *stopRacePipeline
}

func newStopRaceRunner() *stopRaceRunner {
	return &stopRaceRunner{pipelines: make(chan *stopRacePipeline, 1)}
}

func (r *stopRaceRunner) StartPipeline(prodArgs, consArgs []string) (recorder.ProcessPipeline, error) {
	p := newStopRacePipeline()
	r.pipelines <- p
	return p, nil
}

type recordingStateListener struct {
	manager   *Manager
	finalized chan struct{}
	once      sync.Once
}

func (l *recordingStateListener) OnRecordingStarted(info domain.RecordingSessionInfo) {
	l.manager.UpdateRecordingState(info.UserKey(), domain.RecordingStateRecording, info.SessionID)
	l.manager.HandleRecordingConfirmed(info.UserKey())
}
func (l *recordingStateListener) OnRecordingStopping(info domain.RecordingSessionInfo) {
	l.manager.UpdateRecordingState(info.UserKey(), domain.RecordingStateStopping, info.SessionID)
}
func (l *recordingStateListener) OnRecordingStopped(info domain.RecordingSessionInfo) {
	l.manager.UpdateRecordingState(info.UserKey(), domain.RecordingStateIdle, "")
	l.manager.HandleRecordingEnded(info)
	l.once.Do(func() { close(l.finalized) })
}
func (l *recordingStateListener) OnRecordingFailed(info domain.RecordingSessionInfo, reason string) {
	l.manager.UpdateRecordingState(info.UserKey(), domain.RecordingStateFailed, "")
	l.manager.HandleRecordingFailed(info)
	l.once.Do(func() { close(l.finalized) })
}

type mockMonitorEventHandler struct {
	mu            sync.Mutex
	statusChanges []struct {
		prev domain.UserStatus
		curr domain.UserStatus
	}
	errors []struct {
		user domain.UserConfig
		err  error
	}
	liveEvents []struct {
		user domain.UserConfig
	}
}

func (h *mockMonitorEventHandler) OnUserStatusChanged(prev domain.UserStatus, curr domain.UserStatus) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.statusChanges = append(h.statusChanges, struct {
		prev domain.UserStatus
		curr domain.UserStatus
	}{prev, curr})
}

func (h *mockMonitorEventHandler) OnMonitorError(user domain.UserConfig, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.errors = append(h.errors, struct {
		user domain.UserConfig
		err  error
	}{user, err})
}

func (h *mockMonitorEventHandler) OnLiveDetected(user domain.UserConfig) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.liveEvents = append(h.liveEvents, struct {
		user domain.UserConfig
	}{user})
}

func TestUserMonitor_TransitionsAndErrors(t *testing.T) {
	client := newMockPlatformClient()
	client.statusMap["123"] = platform.LiveStatus{State: domain.LiveStateOffline}

	handler := &mockMonitorEventHandler{}
	user := domain.UserConfig{Platform: "douyin", ID: "123", Alias: "Ana", ShouldRecord: true}
	mon := NewUserMonitor(user, client, 20*time.Millisecond, nil)

	// Initial Poll: Offline
	mon.PollOnce(context.Background())
	if mon.Status().LiveState != domain.LiveStateOffline {
		t.Errorf("expected offline, got %s", mon.Status().LiveState)
	}

	// Transition to Live
	client.mu.Lock()
	client.statusMap["123"] = platform.LiveStatus{State: domain.LiveStateLive}
	client.mu.Unlock()

	mon.PollOnce(context.Background())
	if mon.Status().LiveState != domain.LiveStateLive {
		t.Errorf("expected live, got %s", mon.Status().LiveState)
	}

	// Platform error: state becomes unknown and the error is recorded.
	client.mu.Lock()
	client.errorMap["123"] = errors.New("timeout de red")
	client.mu.Unlock()

	mon.PollOnce(context.Background())
	if mon.Status().LiveState != domain.LiveStateUnknown {
		t.Errorf("expected unknown state during error, got %s", mon.Status().LiveState)
	}
	if mon.Status().LastQueryError != "timeout de red" {
		t.Errorf("expected last query error recorded, got %s", mon.Status().LastQueryError)
	}

	// Transition to Offline
	client.mu.Lock()
	client.errorMap["123"] = nil
	client.statusMap["123"] = platform.LiveStatus{State: domain.LiveStateOffline}
	client.mu.Unlock()

	mon.PollOnce(context.Background())
	if mon.Status().LiveState != domain.LiveStateOffline {
		t.Errorf("expected offline, got %s", mon.Status().LiveState)
	}
	if mon.Status().LastQueryError != "" {
		t.Errorf("expected error cleared, got %s", mon.Status().LastQueryError)
	}
	_ = handler
}

func TestUserMonitor_PollsWhileRecording(t *testing.T) {
	client := newMockPlatformClient()
	client.statusMap["124"] = platform.LiveStatus{State: domain.LiveStateLive}
	user := domain.UserConfig{Platform: "douyin", ID: "124", Alias: "Recording"}
	mon := NewUserMonitor(user, client, time.Hour, nil)

	mon.PollOnce(context.Background())
	if mon.Status().LiveState != domain.LiveStateLive {
		t.Fatalf("expected live, got %s", mon.Status().LiveState)
	}
	mon.SetRecordingState(domain.RecordingStateRecording, "session-1")

	client.mu.Lock()
	client.statusMap["124"] = platform.LiveStatus{State: domain.LiveStateOffline}
	client.mu.Unlock()

	mon.PollOnce(context.Background())
	if mon.Status().LiveState != domain.LiveStateOffline {
		t.Fatalf("expected offline while recording state is active, got %s", mon.Status().LiveState)
	}
}

func TestUserMonitor_RefreshTriggersImmediatePoll(t *testing.T) {
	client := newMockPlatformClient()
	client.statusMap["125"] = platform.LiveStatus{State: domain.LiveStateLive}
	user := domain.UserConfig{Platform: "douyin", ID: "125", Alias: "Refresh"}
	mon := NewUserMonitor(user, client, time.Hour, nil)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mon.Start(ctx)
	defer mon.Stop()

	deadline := time.Now().Add(time.Second)
	for mon.Status().LiveState != domain.LiveStateLive {
		if time.Now().After(deadline) {
			t.Fatal("monitor did not perform its initial poll")
		}
		time.Sleep(5 * time.Millisecond)
	}

	client.mu.Lock()
	client.statusMap["125"] = platform.LiveStatus{State: domain.LiveStateOffline}
	client.mu.Unlock()

	mon.Refresh()
	deadline = time.Now().Add(time.Second)
	for mon.Status().LiveState != domain.LiveStateOffline {
		if time.Now().After(deadline) {
			t.Fatalf("refresh did not update status; got %s", mon.Status().LiveState)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestMonitorManager_AutoRecordAndManualStart(t *testing.T) {
	client := newMockPlatformClient()
	dir := t.TempDir()
	opts := config.DefaultSettings()
	opts.DefaultUserListFile = filepath.Join(dir, "users.toml")
	opts.OutputDirectory = filepath.Join(dir, "videos")

	runner := &mockRunner{}
	recorders := recorder.NewManager(opts, runner, nil)
	handler := &mockMonitorEventHandler{}

	manager := NewManager(testRegistry(client), recorders, 50*time.Millisecond, handler)

	user1 := domain.UserConfig{ID: "101", Alias: "Alice", ShouldRecord: true}
	user2 := domain.UserConfig{ID: "102", Alias: "Bob", ShouldRecord: false}

	manager.SyncUsers([]domain.UserConfig{user1, user2})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	manager.Start(ctx)
	defer manager.Stop()

	// Wait for initial poll to complete
	deadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		st, _ := manager.GetUserStatus(testKey("101"))
		if st.LiveState != domain.LiveStateUnknown {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	st1, err := manager.GetUserStatus(testKey("101"))
	if err != nil || st1.LiveState != domain.LiveStateOffline {
		t.Errorf("expected offline initially, got %v (err: %v)", st1.LiveState, err)
	}

	// Make user1 live -> should trigger auto recording
	client.mu.Lock()
	client.statusMap["101"] = platform.LiveStatus{State: domain.LiveStateLive}
	client.mu.Unlock()

	// Wait for monitor loop to pick up live
	deadline = time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		st, _ := manager.GetUserStatus(testKey("101"))
		if st.LiveState == domain.LiveStateLive {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	st1, _ = manager.GetUserStatus(testKey("101"))
	if st1.LiveState != domain.LiveStateLive {
		t.Errorf("expected live state for user1, got %s", st1.LiveState)
	}

	// Make user2 live -> Bob has ShouldRecord = false, should NOT auto record
	client.mu.Lock()
	client.statusMap["102"] = platform.LiveStatus{State: domain.LiveStateLive}
	client.mu.Unlock()

	deadline = time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		st, _ := manager.GetUserStatus(testKey("102"))
		if st.LiveState == domain.LiveStateLive {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	if recorders.Has(testKey("102")) {
		t.Error("Bob should not have an active recording since autoRecord was false")
	}

	// Manual start for Bob (who is live)
	sessionID, err := manager.StartRecording(testKey("102"))
	if err != nil {
		t.Fatalf("unexpected error starting manual recording for Bob: %v", err)
	}
	if sessionID == "" {
		t.Error("expected non-empty session ID")
	}
	if !recorders.Has(testKey("102")) {
		t.Error("expected active recording for Bob after manual start")
	}

	// Manual stop
	err = manager.StopRecording(testKey("102"))
	if err != nil {
		t.Fatalf("unexpected error stopping recording: %v", err)
	}
}

type flakyRunner struct {
	mu       sync.Mutex
	failures int
	attempts int
}

func (r *flakyRunner) StartPipeline(prodArgs, consArgs []string) (recorder.ProcessPipeline, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts++
	if r.attempts <= r.failures {
		return nil, errors.New("fallo simulado al iniciar el pipeline")
	}
	return newMockPipeline(), nil
}

func (r *flakyRunner) attemptCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.attempts
}

func TestStopRecordingEndsInIdle(t *testing.T) {
	opts := config.DefaultSettings()
	runner := newStopRaceRunner()
	listener := &recordingStateListener{finalized: make(chan struct{})}
	recorders := recorder.NewManager(opts, runner, listener)
	manager := NewManager(testRegistry(newMockPlatformClient()), recorders, time.Second, &mockMonitorEventHandler{})
	listener.manager = manager

	user := domain.UserConfig{Platform: "douyin", ID: "400", Alias: "StopRace"}
	manager.SyncUsers([]domain.UserConfig{user})

	session, err := recorders.Start(user, "https://live.douyin.com/test", "sd1", domain.RecordingOriginManual)
	if err != nil {
		t.Fatalf("starting recording: %v", err)
	}
	manager.UpdateRecordingState(user.Key(), domain.RecordingStateStarting, session.SessionID)
	pipeline := <-runner.pipelines
	listener.finalized = pipeline.stopped

	// Wait until progress has been observed, so the session has a start time
	// and its stop reports "stopped" instead of "failed".
	deadline := time.Now().Add(time.Second)
	for {
		status, err := manager.GetUserStatus(user.Key())
		if err != nil {
			t.Fatal(err)
		}
		if status.RecordingState == domain.RecordingStateRecording {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("recording did not start")
		}
		time.Sleep(time.Millisecond)
	}

	if err := manager.StopRecording(user.Key()); err != nil {
		t.Fatalf("stopping recording: %v", err)
	}

	select {
	case <-listener.finalized:
	default:
		t.Fatal("recording did not finalize before StopRecording returned")
	}

	status, err := manager.GetUserStatus(user.Key())
	if err != nil {
		t.Fatal(err)
	}
	if status.RecordingState != domain.RecordingStateIdle {
		t.Errorf("recording state after stop = %q, want idle", status.RecordingState)
	}

	select {
	case <-runner.pipelines:
		t.Error("recording restarted after an explicit stop")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestRecordingRetrySucceeds(t *testing.T) {
	client := newMockPlatformClient()
	client.statusMap["500"] = platform.LiveStatus{State: domain.LiveStateLive}

	opts := config.DefaultSettings()
	runner := &flakyRunner{failures: 1}
	listener := &recordingStateListener{finalized: make(chan struct{})}
	recorders := recorder.NewManager(opts, runner, listener)
	manager := NewManager(testRegistry(client), recorders, 20*time.Millisecond, &mockMonitorEventHandler{})
	listener.manager = manager
	manager.SetRecordingRetryPolicy(2, 10*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	manager.Start(ctx)
	defer func() {
		manager.Stop()
		cancel()
	}()
	manager.SyncUsers([]domain.UserConfig{{ID: "500", Alias: "Retry"}})

	deadline := time.Now().Add(time.Second)
	for {
		status, err := manager.GetUserStatus(testKey("500"))
		if err != nil {
			t.Fatal(err)
		}
		if status.LiveState == domain.LiveStateLive {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("user did not become live")
		}
		time.Sleep(5 * time.Millisecond)
	}

	if _, err := manager.StartRecording(testKey("500")); err != nil {
		t.Fatalf("unexpected error starting recording: %v", err)
	}

	deadline = time.Now().Add(time.Second)
	for runner.attemptCount() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("recording was not retried; attempts=%d", runner.attemptCount())
		}
		time.Sleep(5 * time.Millisecond)
	}
	deadline = time.Now().Add(time.Second)
	for !recorders.Has(testKey("500")) {
		if time.Now().After(deadline) {
			t.Fatal("retried recording session was not created")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := runner.attemptCount(); got != 2 {
		t.Errorf("start attempts = %d, want 2", got)
	}
	_ = manager.StopRecording(testKey("500"))
}

func TestRecordingRetryStopsAfterLimit(t *testing.T) {
	client := newMockPlatformClient()
	client.statusMap["501"] = platform.LiveStatus{State: domain.LiveStateLive}

	opts := config.DefaultSettings()
	runner := &flakyRunner{failures: 100}
	listener := &recordingStateListener{finalized: make(chan struct{})}
	recorders := recorder.NewManager(opts, runner, listener)
	manager := NewManager(testRegistry(client), recorders, 20*time.Millisecond, &mockMonitorEventHandler{})
	listener.manager = manager
	manager.SetRecordingRetryPolicy(2, 5*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	manager.Start(ctx)
	defer func() {
		manager.Stop()
		cancel()
	}()
	manager.SyncUsers([]domain.UserConfig{{ID: "501", Alias: "RetryLimit"}})

	deadline := time.Now().Add(time.Second)
	for {
		status, err := manager.GetUserStatus(testKey("501"))
		if err != nil {
			t.Fatal(err)
		}
		if status.LiveState == domain.LiveStateLive {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("user did not become live")
		}
		time.Sleep(5 * time.Millisecond)
	}

	if _, err := manager.StartRecording(testKey("501")); err != nil {
		t.Fatalf("unexpected error starting recording: %v", err)
	}

	deadline = time.Now().Add(time.Second)
	for runner.attemptCount() < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("retries did not run; attempts=%d", runner.attemptCount())
		}
		time.Sleep(5 * time.Millisecond)
	}

	time.Sleep(50 * time.Millisecond)
	if got := runner.attemptCount(); got != 3 {
		t.Errorf("start attempts = %d, want 3 (initial + 2 retries)", got)
	}
}

func TestMonitorManager_IndependentMonitors(t *testing.T) {
	client := newMockPlatformClient()
	opts := config.DefaultSettings()
	recorders := recorder.NewManager(opts, &mockRunner{}, nil)
	handler := &mockMonitorEventHandler{}

	manager := NewManager(testRegistry(client), recorders, 50*time.Millisecond, handler)

	user1 := domain.UserConfig{ID: "201", Alias: "SlowFailing", ShouldRecord: false}
	user2 := domain.UserConfig{ID: "202", Alias: "Working", ShouldRecord: false}

	// User 201 has persistent network errors
	client.mu.Lock()
	client.errorMap["201"] = errors.New("platform error")
	client.statusMap["202"] = platform.LiveStatus{State: domain.LiveStateLive}
	client.mu.Unlock()

	manager.SyncUsers([]domain.UserConfig{user1, user2})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	manager.Start(ctx)
	defer manager.Stop()

	// Wait for user 202 to be marked Live despite 201 failing
	deadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		st, _ := manager.GetUserStatus(testKey("202"))
		if st.LiveState == domain.LiveStateLive {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	st2, _ := manager.GetUserStatus(testKey("202"))
	if st2.LiveState != domain.LiveStateLive {
		t.Errorf("user 202 should be live despite user 201 failing, got %s", st2.LiveState)
	}

	st1, _ := manager.GetUserStatus(testKey("201"))
	if st1.LastQueryError == "" {
		t.Error("user 201 should have query error recorded")
	}
}

func TestMonitorManager_QualitySelection(t *testing.T) {
	client := newMockPlatformClient()
	client.qualities = []string{"sd1", "sd2"}
	client.statusMap["700"] = platform.LiveStatus{State: domain.LiveStateLive}

	opts := config.DefaultSettings()
	recorders := recorder.NewManager(opts, &mockRunner{}, nil)
	manager := NewManager(testRegistry(client), recorders, 20*time.Millisecond, &mockMonitorEventHandler{})
	manager.SyncUsers([]domain.UserConfig{{Platform: "douyin", ID: "700", Alias: "Quality"}})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	manager.Start(ctx)
	defer manager.Stop()

	deadline := time.Now().Add(time.Second)
	for {
		status, err := manager.GetUserStatus(testKey("700"))
		if err != nil {
			t.Fatal(err)
		}
		if len(status.AvailableQualities) > 0 {
			if status.SelectedQuality != "sd1" {
				t.Fatalf("default quality = %q, want sd1", status.SelectedQuality)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("qualities were not reported")
		}
		time.Sleep(5 * time.Millisecond)
	}

	if err := manager.SetQuality(testKey("700"), "sd2"); err != nil {
		t.Fatalf("SetQuality failed: %v", err)
	}
	status, _ := manager.GetUserStatus(testKey("700"))
	if status.SelectedQuality != "sd2" {
		t.Errorf("selected quality = %q, want sd2", status.SelectedQuality)
	}
	if err := manager.SetQuality(testKey("700"), "best"); err == nil {
		t.Error("unsupported quality was accepted")
	}

	if _, err := manager.StartRecording(testKey("700")); err != nil {
		t.Fatalf("StartRecording failed: %v", err)
	}
	session, ok := recorders.Get(testKey("700"))
	if !ok {
		t.Fatal("recording session was not created")
	}
	if session.Quality != "sd2" {
		t.Errorf("session quality = %q, want sd2", session.Quality)
	}
	_ = manager.StopRecording(testKey("700"))
}

func TestMonitorManager_IdentityIsPlatformScoped(t *testing.T) {
	douyinClient := newMockPlatformClient()
	twitchClient := newMockPlatformClient()
	twitchClient.platformID = "twitch"
	twitchClient.name = "Twitch"

	registry, err := platform.NewRegistry("douyin", douyinClient, twitchClient)
	if err != nil {
		t.Fatal(err)
	}

	opts := config.DefaultSettings()
	recorders := recorder.NewManager(opts, &mockRunner{}, nil)
	manager := NewManager(registry, recorders, time.Second, &mockMonitorEventHandler{})

	manager.SyncUsers([]domain.UserConfig{
		{Platform: "douyin", ID: "42", Alias: "DouyinUser"},
		{Platform: "twitch", ID: "42", Alias: "TwitchUser"},
	})

	if got := len(manager.GetAllUserStatuses()); got != 2 {
		t.Fatalf("expected 2 platform-scoped users, got %d", got)
	}

	for _, key := range []domain.UserKey{
		{Platform: "douyin", ID: "42"},
		{Platform: "twitch", ID: "42"},
	} {
		status, err := manager.GetUserStatus(key)
		if err != nil {
			t.Fatalf("GetUserStatus(%s) failed: %v", key, err)
		}
		if status.Key() != key {
			t.Errorf("status key = %s, want %s", status.Key(), key)
		}
	}
}

func TestMonitorManager_SyncUsersAttributeChangeDeadlock(t *testing.T) {
	client := newMockPlatformClient()
	opts := config.DefaultSettings()
	recorders := recorder.NewManager(opts, &mockRunner{}, nil)
	handler := &mockMonitorEventHandler{}

	manager := NewManager(testRegistry(client), recorders, 50*time.Millisecond, handler)

	user1 := domain.UserConfig{ID: "301", Alias: "OriginalAlias", ShouldRecord: false}
	manager.SyncUsers([]domain.UserConfig{user1})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	manager.Start(ctx)
	defer manager.Stop()

	// Wait for initial poll to set user to offline
	deadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		st, _ := manager.GetUserStatus(testKey("301"))
		if st.LiveState == domain.LiveStateOffline {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	st, err := manager.GetUserStatus(testKey("301"))
	if err != nil || st.LiveState != domain.LiveStateOffline {
		t.Fatalf("expected user to be offline, got %s (err: %v)", st.LiveState, err)
	}

	// Now simulate a users file change: update alias and shouldRecord for existing offline user
	user1Updated := domain.UserConfig{ID: "301", Alias: "UpdatedAlias", ShouldRecord: true}

	done := make(chan struct{})
	go func() {
		manager.SyncUsers([]domain.UserConfig{user1Updated})
		close(done)
	}()

	select {
	case <-done:
		// Succeeded without deadlock
	case <-time.After(2 * time.Second):
		t.Fatal("SyncUsers deadlocked while updating user attributes!")
	}

	// Verify updated attributes
	stUpdated, err := manager.GetUserStatus(testKey("301"))
	if err != nil {
		t.Fatalf("failed to get user status: %v", err)
	}
	if stUpdated.Alias != "UpdatedAlias" {
		t.Errorf("expected alias 'UpdatedAlias', got '%s'", stUpdated.Alias)
	}
	if !stUpdated.AutoRecordEnabled {
		t.Error("expected autoRecordEnabled to be true")
	}

	// Also test SetAutoRecord on offline user to ensure no deadlock
	doneSetAuto := make(chan struct{})
	go func() {
		_ = manager.SetAutoRecord(testKey("301"), false)
		close(doneSetAuto)
	}()

	select {
	case <-doneSetAuto:
		// Succeeded without deadlock
	case <-time.After(2 * time.Second):
		t.Fatal("SetAutoRecord deadlocked for offline user!")
	}
}

type delayedReader struct {
	data  []byte
	delay time.Duration
	sent  bool
}

func (r *delayedReader) Read(p []byte) (int, error) {
	if r.sent {
		return 0, io.EOF
	}
	time.Sleep(r.delay)
	r.sent = true
	return copy(p, r.data), nil
}

type endingPipeline struct {
	progress io.Reader
	done     chan struct{}
	once     sync.Once
}

func newEndingPipeline(progress io.Reader) *endingPipeline {
	return &endingPipeline{progress: progress, done: make(chan struct{})}
}

func (p *endingPipeline) Producer() recorder.ProcessHandle { return nil }
func (p *endingPipeline) Consumer() recorder.ProcessHandle { return nil }
func (p *endingPipeline) ProgressReader() io.Reader        { return p.progress }
func (p *endingPipeline) StopOrderly(prodTimeout, f, t, k time.Duration) error {
	p.once.Do(func() { close(p.done) })
	return nil
}
func (p *endingPipeline) Wait() (recorder.ProcessResult, recorder.ProcessResult) {
	return recorder.ProcessResult{}, recorder.ProcessResult{}
}
func (p *endingPipeline) Close() error {
	p.once.Do(func() { close(p.done) })
	return nil
}

type endingRunner struct {
	mu       sync.Mutex
	attempts int
	active   chan struct{}
}

func (r *endingRunner) StartPipeline(prodArgs, consArgs []string) (recorder.ProcessPipeline, error) {
	r.mu.Lock()
	r.attempts++
	attempt := r.attempts
	r.mu.Unlock()

	if attempt == 1 {
		return newEndingPipeline(&delayedReader{
			data:  []byte("out_time_us=1000000\n"),
			delay: 30 * time.Millisecond,
		}), nil
	}

	p := newMockPipeline()
	select {
	case r.active <- struct{}{}:
	default:
	}
	return p, nil
}

func (r *endingRunner) Attempts() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.attempts
}

type countingRunner struct {
	mu       sync.Mutex
	attempts int
}

func (r *countingRunner) StartPipeline(prodArgs, consArgs []string) (recorder.ProcessPipeline, error) {
	r.mu.Lock()
	r.attempts++
	r.mu.Unlock()
	return newMockPipeline(), nil
}

func (r *countingRunner) Attempts() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.attempts
}

func TestRecordingRestartsAutomaticallyWhenStillLive(t *testing.T) {
	client := newMockPlatformClient()
	client.statusMap["800"] = platform.LiveStatus{State: domain.LiveStateLive}

	opts := config.DefaultSettings()
	opts.WatchdogInterval = 10 * time.Millisecond
	opts.StartupTimeout = time.Second
	opts.InactivityTimeout = time.Second

	runner := &endingRunner{active: make(chan struct{}, 1)}
	listener := &recordingStateListener{finalized: make(chan struct{})}
	recorders := recorder.NewManager(opts, runner, listener)
	manager := NewManager(testRegistry(client), recorders, 20*time.Millisecond, &mockMonitorEventHandler{})
	listener.manager = manager
	manager.SetRecordingRetryPolicy(2, 20*time.Millisecond)

	key := testKey("800")
	manager.SyncUsers([]domain.UserConfig{{Platform: "douyin", ID: "800", Alias: "Restart"}})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	manager.Start(ctx)
	defer manager.Stop()

	deadline := time.Now().Add(time.Second)
	for {
		status, err := manager.GetUserStatus(key)
		if err != nil {
			t.Fatal(err)
		}
		if status.LiveState == domain.LiveStateLive {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("user did not become live")
		}
		time.Sleep(5 * time.Millisecond)
	}

	if _, err := manager.StartRecording(key); err != nil {
		t.Fatalf("StartRecording failed: %v", err)
	}

	select {
	case <-runner.active:
	case <-time.After(2 * time.Second):
		t.Fatalf("recording did not restart after ending; attempts=%d", runner.Attempts())
	}
	if got := runner.Attempts(); got < 2 {
		t.Fatalf("expected at least 2 recording attempts, got %d", got)
	}

	_ = manager.StopRecording(key)
}

func TestExplicitStopDoesNotRestart(t *testing.T) {
	client := newMockPlatformClient()
	client.statusMap["801"] = platform.LiveStatus{State: domain.LiveStateLive}

	opts := config.DefaultSettings()
	opts.WatchdogInterval = 10 * time.Millisecond
	opts.StartupTimeout = time.Second
	opts.InactivityTimeout = time.Second

	runner := &countingRunner{}
	listener := &recordingStateListener{finalized: make(chan struct{})}
	recorders := recorder.NewManager(opts, runner, listener)
	manager := NewManager(testRegistry(client), recorders, 20*time.Millisecond, &mockMonitorEventHandler{})
	listener.manager = manager
	manager.SetRecordingRetryPolicy(2, 20*time.Millisecond)

	key := testKey("801")
	manager.SyncUsers([]domain.UserConfig{{Platform: "douyin", ID: "801", Alias: "NoRestart"}})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	manager.Start(ctx)
	defer manager.Stop()

	deadline := time.Now().Add(time.Second)
	for {
		status, err := manager.GetUserStatus(key)
		if err != nil {
			t.Fatal(err)
		}
		if status.LiveState == domain.LiveStateLive {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("user did not become live")
		}
		time.Sleep(5 * time.Millisecond)
	}

	if _, err := manager.StartRecording(key); err != nil {
		t.Fatalf("StartRecording failed: %v", err)
	}
	if err := manager.StopRecording(key); err != nil {
		t.Fatalf("StopRecording failed: %v", err)
	}

	time.Sleep(150 * time.Millisecond)
	if got := runner.Attempts(); got != 1 {
		t.Fatalf("recording restarted after explicit stop; attempts=%d", got)
	}
}
