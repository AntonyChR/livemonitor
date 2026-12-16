package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"live-recorder/internal/domain"
)

func TestReadUsers(t *testing.T) {
	t.Run("decodifica TOML y asigna la plataforma por defecto", func(t *testing.T) {
		text := `
[[users]]
id = "123"
alias = "Ana"
should_record = true

[[users]]
id = "456"
alias = "Beto"
should_record = false
platform = "tiktok"
`
		users, err := ReadUsers(text, "douyin")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(users) != 2 {
			t.Fatalf("expected 2 users, got %d", len(users))
		}
		if users[0].Platform != "douyin" || users[0].ID != "123" || users[0].Alias != "Ana" || !users[0].ShouldRecord {
			t.Errorf("unexpected user 0: %+v", users[0])
		}
		if users[1].Platform != "tiktok" || users[1].ID != "456" || users[1].Alias != "Beto" || users[1].ShouldRecord {
			t.Errorf("unexpected user 1: %+v", users[1])
		}
	})

	t.Run("permite alias con espacios y archivo vacío", func(t *testing.T) {
		users, err := ReadUsers(`
[[users]]
id = "123"
alias = "Ana María"
platform = "douyin"
`, "douyin")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(users) != 1 || users[0].Alias != "Ana María" {
			t.Fatalf("unexpected users: %+v", users)
		}

		empty, err := ReadUsers("  \n", "douyin")
		if err != nil || len(empty) != 0 {
			t.Fatalf("empty file should decode to zero users, got %+v (err: %v)", empty, err)
		}
	})

	t.Run("rechaza TOML inválido y usuarios incompletos", func(t *testing.T) {
		if _, err := ReadUsers("[[users]\nid = ", "douyin"); err == nil {
			t.Fatal("invalid TOML was accepted")
		}

		invalidCases := []string{
			`[[users]]
id = "123"
platform = "douyin"`,
			`[[users]]
alias = "Ana"
platform = "douyin"`,
		}
		for _, text := range invalidCases {
			if _, err := ReadUsers(text, "douyin"); err == nil {
				t.Fatalf("expected error for incomplete user %q", text)
			}
		}

		// A user without an explicit platform is still valid and uses the default.
		users, err := ReadUsers(`[[users]]
id = "123"
alias = "Ana"
`, "douyin")
		if err != nil || len(users) != 1 || users[0].Platform != "douyin" {
			t.Fatalf("default platform was not applied: %+v (err: %v)", users, err)
		}
	})

	t.Run("rechaza identificadores duplicados por plataforma", func(t *testing.T) {
		duplicate := `
[[users]]
id = "123"
alias = "Ana"
platform = "douyin"

[[users]]
id = "123"
alias = "Otra"
platform = "douyin"
`
		_, err := ReadUsers(duplicate, "douyin")
		if err == nil {
			t.Fatal("expected error for duplicate platform-scoped ID")
		}
		if !strings.Contains(err.Error(), "ID duplicado") {
			t.Errorf("expected error to contain 'ID duplicado', got: %v", err)
		}

		sameIDDifferentPlatform := `
[[users]]
id = "123"
alias = "Ana"
platform = "douyin"

[[users]]
id = "123"
alias = "Beto"
platform = "tiktok"
`
		users, err := ReadUsers(sameIDDifferentPlatform, "douyin")
		if err != nil {
			t.Fatalf("same ID on different platforms should be valid: %v", err)
		}
		if len(users) != 2 {
			t.Fatalf("expected 2 users, got %d", len(users))
		}
	})
}

func TestParseInterval(t *testing.T) {
	val, err := ParseInterval("")
	if err != nil || val != 120 {
		t.Errorf("expected 120, got %d (err: %v)", val, err)
	}

	val, err = ParseInterval("30")
	if err != nil || val != 30 {
		t.Errorf("expected 30, got %d (err: %v)", val, err)
	}

	invalid := []string{"0", "-1", "1.5", "abc", "900719925474099299999999999999999999999999999"}
	for _, v := range invalid {
		_, err := ParseInterval(v)
		if err == nil {
			t.Errorf("expected error for invalid interval %q", v)
		}
	}
}

func TestCreateOutputPath(t *testing.T) {
	user := domain.UserConfig{ID: "123", Alias: "../../Ana", ShouldRecord: true}
	first := CreateOutputPath("/tmp/videos", user, "best")
	if filepath.Dir(first) != "/tmp/videos" {
		t.Errorf("expected dir /tmp/videos, got %s", filepath.Dir(first))
	}
	if !strings.Contains(first, "_123_") {
		t.Errorf("expected output to contain user ID '_123_', got %s", first)
	}
	if !strings.HasPrefix(filepath.Base(first), "douyin_") {
		t.Errorf("expected output to start with the platform, got %s", filepath.Base(first))
	}
	second := CreateOutputPath("/tmp/videos", user, "best")
	if first == second {
		t.Errorf("expected unique output paths, but got identical: %s", first)
	}
}

func TestSaveUsersAtomic(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "users.toml")

	users := []domain.UserConfig{
		{Platform: "douyin", ID: "111", Alias: "Alice", ShouldRecord: true},
		{Platform: "twitch", ID: "222", Alias: "Bob Smith", ShouldRecord: false},
	}
	if err := SaveUsersAtomic(filePath, users); err != nil {
		t.Fatalf("SaveUsersAtomic failed: %v", err)
	}

	readBack, err := ReadUsersFromFile(filePath, "douyin")
	if err != nil {
		t.Fatalf("ReadUsersFromFile failed: %v", err)
	}
	if len(readBack) != 2 {
		t.Fatalf("expected 2 users, got %d", len(readBack))
	}
	if readBack[0] != users[0] || readBack[1] != users[1] {
		t.Errorf("read users do not match saved users")
	}

	content, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("failed to read file: %v", err)
	}
	if !strings.Contains(string(content), "[[users]]") {
		t.Errorf("expected TOML users table, got:\n%s", string(content))
	}

	emptyPath := filepath.Join(dir, "empty.toml")
	if err := SaveUsersAtomic(emptyPath, nil); err != nil {
		t.Fatalf("saving an empty user list failed: %v", err)
	}
	emptyContent, err := os.ReadFile(emptyPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(emptyContent)) != "users = []" {
		t.Errorf("unexpected empty TOML: %q", string(emptyContent))
	}
}
