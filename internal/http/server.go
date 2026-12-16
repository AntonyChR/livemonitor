// Package webhttp serves the embedded browser UI and its JSON HTTP API.
package webhttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"live-recorder/internal/api"
	"live-recorder/internal/app"
	"live-recorder/internal/config"
	"live-recorder/internal/domain"
)

const maxRequestBodyBytes = 1 << 20

// Server exposes the application service over HTTP and serves the embedded
// web UI assets.
type Server struct {
	service app.Service
	assets  fs.FS
	logger  *slog.Logger
}

// NewServer creates an HTTP server. When assets is nil, the embedded web UI
// files are used.
func NewServer(service app.Service, assets fs.FS, logger *slog.Logger) *Server {
	if assets == nil {
		assets = defaultAssets()
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		service: service,
		assets:  assets,
		logger:  logger,
	}
}

// Handler returns the HTTP routes for the API and the static web UI.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", s.handleUpdateSettings)
	mux.HandleFunc("GET /api/platforms", s.handlePlatforms)
	mux.HandleFunc("POST /api/users", s.handleAddUser)
	mux.HandleFunc("POST /api/users/auto", s.handleSetAutoRecord)
	mux.HandleFunc("POST /api/users/quality", s.handleSetQuality)
	mux.HandleFunc("POST /api/users/record/start", s.handleStartRecording)
	mux.HandleFunc("POST /api/users/record/stop", s.handleStopRecording)
	mux.HandleFunc("POST /api/users/live-url", s.handleLiveURL)
	mux.Handle("GET /", s.staticHandler())

	return mux
}

// Run starts the HTTP server and blocks until the context is canceled or the
// listener fails.
func Run(ctx context.Context, service app.Service, addr string, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	webServer := NewServer(service, nil, logger)
	httpServer := &http.Server{
		Addr:              addr,
		Handler:           webServer.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("Servidor web iniciado", "url", "http://"+addr)
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func (s *Server) staticHandler() http.Handler {
	fileServer := http.FileServer(http.FS(s.assets))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" ||
			strings.HasSuffix(r.URL.Path, "/index.html") ||
			strings.HasSuffix(r.URL.Path, ".js") ||
			strings.HasSuffix(r.URL.Path, ".css") {
			w.Header().Set("Cache-Control", "no-cache")
		}
		fileServer.ServeHTTP(w, r)
	})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.service.GetGlobalStatus(r.Context()))
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.service.GetSettings())
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var settings config.Settings
	if err := decodeJSON(w, r, &settings); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.service.UpdateSettings(settings); err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, s.service.GetSettings())
}

func (s *Server) handlePlatforms(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.service.Platforms())
}

func (s *Server) handleAddUser(w http.ResponseWriter, r *http.Request) {
	var user domain.UserConfig
	if err := decodeJSON(w, r, &user); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.service.AddUser(r.Context(), user); err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetAutoRecord(w http.ResponseWriter, r *http.Request) {
	var req api.SetAutoRecordRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.service.SetAutoRecord(r.Context(), req.Key, req.Enabled); err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetQuality(w http.ResponseWriter, r *http.Request) {
	var req api.SetQualityRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.service.SetQuality(r.Context(), req.Key, req.Quality); err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleStartRecording(w http.ResponseWriter, r *http.Request) {
	var req api.UserKeyRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	sessionID, err := s.service.StartRecording(r.Context(), req.Key)
	if err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, api.StartRecordingResponse{SessionID: sessionID})
}

func (s *Server) handleStopRecording(w http.ResponseWriter, r *http.Request) {
	var req api.UserKeyRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.service.StopRecording(r.Context(), req.Key); err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLiveURL(w http.ResponseWriter, r *http.Request) {
	var req api.UserKeyRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	liveURL, err := s.service.GetLiveURL(r.Context(), req.Key)
	if err != nil {
		writeError(w, statusForError(err), err)
		return
	}
	writeJSON(w, http.StatusOK, api.LiveURLResponse{LiveURL: liveURL})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		return fmt.Errorf("JSON inválido: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, api.ErrorResponse{Error: err.Error()})
}

func statusForError(err error) int {
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "no encontrado"):
		return http.StatusNotFound
	case strings.Contains(message, "ya existe"):
		return http.StatusConflict
	case strings.Contains(message, "inválid"),
		strings.Contains(message, "obligatori"),
		strings.Contains(message, "no puede"),
		strings.Contains(message, "no está"),
		strings.Contains(message, "debe"):
		return http.StatusBadRequest
	default:
		return http.StatusInternalServerError
	}
}
