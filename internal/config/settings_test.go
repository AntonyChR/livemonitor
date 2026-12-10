package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSettings_MissingUsesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	settings, exists, err := LoadSettings(path)
	if err != nil {
		t.Fatalf("LoadSettings failed: %v", err)
	}
	if exists {
		t.Error("a missing settings file should report exists=false")
	}
	defaults := DefaultSettings()
	if settings.OutputDirectory != defaults.OutputDirectory || settings.Quality != defaults.Quality {
		t.Errorf("unexpected defaults: %+v", settings)
	}
	if settings.DefaultPlatform != LegacyDefaultPlatform {
		t.Errorf("default platform = %q, want %q", settings.DefaultPlatform, LegacyDefaultPlatform)
	}
	if settings.DefaultUserListFile != filepath.Join(mustHome(t), "users.toml") {
		t.Errorf("default user list = %q", settings.DefaultUserListFile)
	}
	if settings.MinimizeToTray {
		t.Error("minimize to tray should default to false")
	}
	if settings.RecordingRetryCount != 3 || settings.RecordingRetryDelaySeconds != 5 {
		t.Errorf("retry defaults = %d/%d, want 3/5",
			settings.RecordingRetryCount, settings.RecordingRetryDelaySeconds)
	}
}

func TestSaveAndLoadSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "settings.json")
	settings := DefaultSettings()
	settings.OutputDirectory = "/tmp/videos"
	settings.Quality = "best"
	settings.DefaultPlatform = "twitch"
	settings.DefaultUserListFile = "/tmp/users.toml"
	settings.MinimizeToTray = true
	settings.RecordingRetryCount = 7
	settings.RecordingRetryDelaySeconds = 12

	if err := SaveSettings(path, settings); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{`"output_directory"`, `"quality"`, `"default_platform"`, `"user_list_file"`, `"minimize_to_tray"`, `"recording_retry_count"`, `"recording_retry_delay_seconds"`, "/tmp/videos", "best", "twitch", "/tmp/users.toml", "true"} {
		if !strings.Contains(text, want) {
			t.Errorf("settings JSON does not contain %q:\n%s", want, text)
		}
	}

	loaded, exists, err := LoadSettings(path)
	if err != nil {
		t.Fatalf("LoadSettings failed: %v", err)
	}
	if !exists {
		t.Error("settings file should report exists=true")
	}
	if loaded.OutputDirectory != settings.OutputDirectory ||
		loaded.Quality != settings.Quality ||
		loaded.DefaultPlatform != settings.DefaultPlatform ||
		loaded.DefaultUserListFile != settings.DefaultUserListFile ||
		loaded.MinimizeToTray != settings.MinimizeToTray ||
		loaded.RecordingRetryCount != settings.RecordingRetryCount ||
		loaded.RecordingRetryDelaySeconds != settings.RecordingRetryDelaySeconds {
		t.Errorf("loaded settings = %+v", loaded)
	}
}

func TestLoadSettings_InvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{not json"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadSettings(path); err == nil {
		t.Error("invalid JSON was accepted")
	}
}

func TestExpandHome(t *testing.T) {
	home := mustHome(t)
	cases := map[string]string{
		"~/users.toml":  filepath.Join(home, "users.toml"),
		"~":             home,
		"/tmp/list.txt": "/tmp/list.txt",
		"relative.txt":  "relative.txt",
	}
	for input, want := range cases {
		if got := ExpandHome(input); got != want {
			t.Errorf("ExpandHome(%q) = %q, want %q", input, got, want)
		}
	}
}

func mustHome(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	return home
}
