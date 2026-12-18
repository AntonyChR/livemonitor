package recorder

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"live-recorder/internal/config"
	"live-recorder/internal/domain"
)

// SessionEventListener receives recording lifecycle updates.
type SessionEventListener interface {
	OnRecordingStarted(info domain.RecordingSessionInfo)
	OnRecordingStopping(info domain.RecordingSessionInfo)
	OnRecordingStopped(info domain.RecordingSessionInfo)
	OnRecordingFailed(info domain.RecordingSessionInfo, reason string)
}

// Session represents an individual recording session.
type Session struct {
	User          domain.UserConfig
	SessionID     string
	LiveURL       string
	Quality       string
	OutputPath    string
	Origin        domain.RecordingOrigin
	CreatedAt     time.Time
	StartedAt     *time.Time
	LastProgress  time.Time
	MediaTimeUs   int64
	FailureReason string

	state    domain.RecordingState
	pipeline ProcessPipeline
	options  config.Settings
	runner   ProcessRunner
	listener SessionEventListener
	onFinish func()

	done     chan struct{}
	stopOnce sync.Once
	mu       sync.RWMutex
	closed   atomic.Bool
}

func newSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// NewSession creates an unstarted recording session.
func NewSession(
	user domain.UserConfig,
	liveURL string,
	quality string,
	origin domain.RecordingOrigin,
	options config.Settings,
	runner ProcessRunner,
	listener SessionEventListener,
	onFinish func(),
) *Session {
	now := time.Now()
	outputPath := config.CreateOutputPath(options.OutputDirectory, user, quality)
	return &Session{
		User:         user,
		SessionID:    newSessionID(),
		LiveURL:      liveURL,
		Quality:      quality,
		OutputPath:   outputPath,
		Origin:       origin,
		CreatedAt:    now,
		LastProgress: now,
		state:        domain.RecordingStateStarting,
		options:      options,
		runner:       runner,
		listener:     listener,
		onFinish:     onFinish,
		done:         make(chan struct{}),
	}
}

// State returns the current recording state.
func (s *Session) State() domain.RecordingState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

// Info returns an immutable snapshot of the session info.
func (s *Session) Info() domain.RecordingSessionInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var startedAtCopy *time.Time
	if s.StartedAt != nil {
		t := *s.StartedAt
		startedAtCopy = &t
	}

	return domain.RecordingSessionInfo{
		SessionID:     s.SessionID,
		Platform:      s.User.Platform,
		UserID:        s.User.ID,
		Alias:         s.User.Alias,
		LiveURL:       s.LiveURL,
		OutputPath:    s.OutputPath,
		State:         s.state,
		Origin:        s.Origin,
		CreatedAt:     s.CreatedAt,
		StartedAt:     startedAtCopy,
		MediaTimeUs:   s.MediaTimeUs,
		FailureReason: s.FailureReason,
	}
}

// Done returns a channel that is closed when the session completes.
func (s *Session) Done() <-chan struct{} {
	return s.done
}

// Stop requests graceful termination of the session.
func (s *Session) Stop() {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		if s.state != domain.RecordingStateFailed {
			s.state = domain.RecordingStateStopping
		}
		info := s.infoLocked()
		pipe := s.pipeline
		s.mu.Unlock()

		if s.listener != nil {
			s.listener.OnRecordingStopping(info)
		}

		if pipe != nil {
			_ = pipe.StopOrderly(
				s.options.ProducerStopTimeout,
				s.options.FinalizeTimeout,
				s.options.TerminateTimeout,
				s.options.KillTimeout,
			)
		}
	})
}

func (s *Session) infoLocked() domain.RecordingSessionInfo {
	var startedAtCopy *time.Time
	if s.StartedAt != nil {
		t := *s.StartedAt
		startedAtCopy = &t
	}
	return domain.RecordingSessionInfo{
		SessionID:     s.SessionID,
		Platform:      s.User.Platform,
		UserID:        s.User.ID,
		Alias:         s.User.Alias,
		LiveURL:       s.LiveURL,
		OutputPath:    s.OutputPath,
		State:         s.state,
		Origin:        s.Origin,
		CreatedAt:     s.CreatedAt,
		StartedAt:     startedAtCopy,
		MediaTimeUs:   s.MediaTimeUs,
		FailureReason: s.FailureReason,
	}
}

func fragmentOutputPath(outputPath string) string {
	ext := filepath.Ext(outputPath)
	return strings.TrimSuffix(outputPath, ext) + ".frag" + ext
}

func (s *Session) finalizeRecording(fragmentPath string) error {
	args := []string{
		"ffmpeg",
		"-hide_banner",
		"-loglevel", "error",
		"-nostats",
		"-i", fragmentPath,
		"-c", "copy",
		"-movflags", "+faststart",
		s.OutputPath,
	}

	if runner, ok := s.runner.(CommandRunner); ok {
		return runner.RunCommand(args)
	}

	// Test runners without command support have no real fragment file.
	if _, err := os.Stat(fragmentPath); errors.Is(err, os.ErrNotExist) {
		return nil
	}

	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout = io.Discard
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("error al ejecutar ffmpeg de finalización: %w", err)
	}
	return nil
}

func (s *Session) monitorProgress(reader io.Reader) {
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "out_time_us=") {
			continue
		}
		valStr := strings.TrimPrefix(line, "out_time_us=")
		mediaTimeUs, err := strconv.ParseInt(valStr, 10, 64)
		if err != nil || mediaTimeUs <= 0 {
			continue
		}

		s.mu.Lock()
		if mediaTimeUs > s.MediaTimeUs {
			s.MediaTimeUs = mediaTimeUs
			s.LastProgress = time.Now()
		}

		firstProgress := false
		if s.state == domain.RecordingStateStarting {
			s.state = domain.RecordingStateRecording
			now := time.Now()
			s.StartedAt = &now
			firstProgress = true
		}
		info := s.infoLocked()
		s.mu.Unlock()

		if firstProgress && s.listener != nil {
			s.listener.OnRecordingStarted(info)
		}
	}
}

// Run executes the recording session and blocks until completion.
func (s *Session) Run() error {
	defer func() {
		if s.onFinish != nil {
			s.onFinish()
		}
		close(s.done)
	}()

	quality := s.Quality
	if quality == "" {
		quality = s.options.Quality
	}
	producerArgs := []string{
		"streamlink",
		"--stdout",
		s.LiveURL,
		quality,
	}

	fragmentPath := fragmentOutputPath(s.OutputPath)
	consumerArgs := []string{
		"ffmpeg",
		"-hide_banner",
		"-loglevel", "error",
		"-nostats",
		"-n",
		"-progress", "pipe:1",
		"-i", "pipe:0",
		"-c", "copy",
		"-movflags", "+frag_keyframe+empty_moov+default_base_moof",
		fragmentPath,
	}

	pipeline, err := s.runner.StartPipeline(producerArgs, consumerArgs)
	if err != nil {
		s.mu.Lock()
		s.state = domain.RecordingStateFailed
		s.FailureReason = err.Error()
		info := s.infoLocked()
		s.mu.Unlock()

		if s.listener != nil {
			s.listener.OnRecordingFailed(info, err.Error())
		}
		return err
	}

	s.mu.Lock()
	s.pipeline = pipeline
	s.mu.Unlock()

	// Progress reader goroutine
	progressDone := make(chan struct{})
	go func() {
		defer close(progressDone)
		if r := pipeline.ProgressReader(); r != nil {
			s.monitorProgress(r)
		}
	}()

	// Watchdog timer
	watchdogTicker := time.NewTicker(s.options.WatchdogInterval)
	defer watchdogTicker.Stop()

	watchdogDone := make(chan struct{})
	go func() {
		defer close(watchdogDone)
		for {
			select {
			case <-watchdogTicker.C:
				s.mu.RLock()
				curState := s.state
				now := time.Now()
				var elapsed time.Duration
				var limit time.Duration

				switch curState {
				case domain.RecordingStateStarting:
					elapsed = now.Sub(s.CreatedAt)
					limit = s.options.StartupTimeout
				case domain.RecordingStateRecording:
					elapsed = now.Sub(s.LastProgress)
					limit = s.options.InactivityTimeout
				}
				s.mu.RUnlock()

				if (curState == domain.RecordingStateStarting || curState == domain.RecordingStateRecording) && elapsed >= limit {
					s.mu.Lock()
					if curState == domain.RecordingStateStarting {
						s.FailureReason = "no se recibió progreso inicial"
					} else {
						s.FailureReason = "se interrumpió el progreso"
					}
					s.mu.Unlock()

					slog.Error("Grabación sin progreso; cerrando para permitir otro intento",
						"alias", s.User.Alias,
						"reason", s.FailureReason,
					)
					s.Stop()
					return
				}
			case <-s.done:
				return
			}
		}
	}()

	// Wait for exit of either producer or consumer to trigger orderly stop of both
	exitOrDone := make(chan struct{})
	go func() {
		defer close(exitOrDone)
		var prodDone <-chan struct{}
		if p := pipeline.Producer(); p != nil {
			prodDone = p.Done()
		}
		var consDone <-chan struct{}
		if c := pipeline.Consumer(); c != nil {
			consDone = c.Done()
		}
		if prodDone == nil && consDone == nil {
			return
		}
		select {
		case <-prodDone:
			s.Stop()
		case <-consDone:
			s.Stop()
		}
	}()

	// Wait for pipeline complete wait
	prodRes, consRes := pipeline.Wait()
	<-progressDone
	_ = pipeline.Close()

	s.mu.RLock()
	started := s.StartedAt != nil
	s.mu.RUnlock()

	if started {
		slog.Info("Procesando video",
			"origen:", fragmentPath,
			"final:", s.OutputPath,
		)
		if err := s.finalizeRecording(fragmentPath); err != nil {
			slog.Error("No se pudo finalizar el MP4 con faststart",
				"alias", s.User.Alias,
				"fragment", fragmentPath,
				"output", s.OutputPath,
				"error", err,
			)
			_ = os.Remove(s.OutputPath)
			if renameErr := os.Rename(fragmentPath, s.OutputPath); renameErr != nil {
				slog.Error("No se pudo conservar el MP4 fragmentado",
					"alias", s.User.Alias,
					"fragment", fragmentPath,
					"error", renameErr,
				)
			}
			s.mu.Lock()
			if s.FailureReason == "" {
				s.FailureReason = fmt.Sprintf("no se pudo finalizar el MP4: %v", err)
			}
			s.mu.Unlock()
		} else if removeErr := os.Remove(fragmentPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			slog.Warn("No se pudo eliminar el archivo fragmentado temporal",
				"path", fragmentPath,
				"error", removeErr,
			)
		}
	}

	s.mu.Lock()
	if s.FailureReason == "" {
		if s.StartedAt == nil {
			s.FailureReason = "no se confirmó la grabación"
		} else if consRes.ExitCode != 0 && consRes.ExitCode != 255 {
			s.FailureReason = fmt.Sprintf("FFmpeg terminó con código de error %d", consRes.ExitCode)
		}
	}

	if s.FailureReason != "" && s.StartedAt == nil {
		s.state = domain.RecordingStateFailed
	} else if s.state == domain.RecordingStateStopping || s.state == domain.RecordingStateRecording {
		s.state = domain.RecordingStateIdle
	}
	finalInfo := s.infoLocked()
	reason := s.FailureReason
	s.mu.Unlock()

	if s.listener != nil {
		if finalInfo.State == domain.RecordingStateFailed {
			s.listener.OnRecordingFailed(finalInfo, reason)
		} else {
			s.listener.OnRecordingStopped(finalInfo)
		}
	}

	if reason != "" && finalInfo.StartedAt == nil {
		return errors.New(reason)
	}
	_ = prodRes
	return nil
}
