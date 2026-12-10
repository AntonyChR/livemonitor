package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"live-recorder/internal/domain"
)

// usersFile is the TOML representation of the user list.
type usersFile struct {
	Users []domain.UserConfig `toml:"users"`
}

// ReadUsers parses the content of a TOML users file.
//
// Canonical format:
//
//	[[users]]
//	id = "123123"
//	alias = "guagua"
//	should_record = true
//	platform = "douyin"
//
// Users without a platform get defaultPlatform assigned.
func ReadUsers(text string, defaultPlatform string) ([]domain.UserConfig, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	if strings.TrimSpace(defaultPlatform) == "" {
		defaultPlatform = LegacyDefaultPlatform
	}

	var file usersFile
	if err := toml.Unmarshal([]byte(text), &file); err != nil {
		return nil, fmt.Errorf("archivo de usuarios TOML inválido: %w", err)
	}

	users := make([]domain.UserConfig, len(file.Users))
	copy(users, file.Users)

	seen := make(map[domain.UserKey]struct{}, len(users))
	for i := range users {
		users[i].Platform = strings.TrimSpace(users[i].Platform)
		users[i].ID = strings.TrimSpace(users[i].ID)
		users[i].Alias = strings.TrimSpace(users[i].Alias)
		if users[i].Platform == "" {
			users[i].Platform = defaultPlatform
		}
		if err := ValidateUser(users[i]); err != nil {
			return nil, fmt.Errorf("usuario %d: %w", i+1, err)
		}
		key := users[i].Key()
		if _, exists := seen[key]; exists {
			return nil, fmt.Errorf("ID duplicado %s en la plataforma %s", users[i].ID, users[i].Platform)
		}
		seen[key] = struct{}{}
	}

	return users, nil
}

// ReadUsersFromFile reads and parses a TOML users file, assigning
// defaultPlatform to users that omit it.
func ReadUsersFromFile(filePath string, defaultPlatform string) ([]domain.UserConfig, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	return ReadUsers(string(data), defaultPlatform)
}

// SaveUsersAtomic writes the user configs to a TOML file atomically.
func SaveUsersAtomic(filePath string, users []domain.UserConfig) error {
	normalized := make([]domain.UserConfig, len(users))
	copy(normalized, users)
	for i := range normalized {
		normalized[i].Platform = strings.TrimSpace(normalized[i].Platform)
		normalized[i].ID = strings.TrimSpace(normalized[i].ID)
		normalized[i].Alias = strings.TrimSpace(normalized[i].Alias)
		if normalized[i].Platform == "" {
			normalized[i].Platform = LegacyDefaultPlatform
		}
		if err := ValidateUser(normalized[i]); err != nil {
			return fmt.Errorf("usuario %d: %w", i+1, err)
		}
	}

	var data []byte
	if len(normalized) == 0 {
		data = []byte("users = []\n")
	} else {
		encoded, err := toml.Marshal(usersFile{Users: normalized})
		if err != nil {
			return fmt.Errorf("error al serializar usuarios: %w", err)
		}
		data = append(encoded, '\n')
	}

	dir := filepath.Dir(filePath)
	tempFile, err := os.CreateTemp(dir, "users_*.toml.tmp")
	if err != nil {
		return fmt.Errorf("error al crear archivo temporal para guardar usuarios: %w", err)
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath)

	if _, err := tempFile.Write(data); err != nil {
		tempFile.Close()
		return err
	}
	if err := tempFile.Sync(); err != nil {
		tempFile.Close()
		return err
	}
	if err := tempFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, filePath); err != nil {
		return fmt.Errorf("error al reemplazar archivo de usuarios: %w", err)
	}
	return nil
}

// ValidateUser checks the platform-independent shape of a user. Platform
// specific rules (for example numeric IDs) belong to the platform client.
func ValidateUser(user domain.UserConfig) error {
	if strings.TrimSpace(user.Platform) == "" {
		return fmt.Errorf("la plataforma de usuario es obligatoria")
	}
	if strings.TrimSpace(user.ID) == "" {
		return fmt.Errorf("el ID de usuario es obligatorio")
	}
	if strings.TrimSpace(user.Alias) == "" {
		return fmt.Errorf("el alias no puede estar vacío")
	}
	return nil
}
