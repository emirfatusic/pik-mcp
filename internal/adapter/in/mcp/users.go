package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

const ownerUserID = "owner"

type storedUserAuth struct {
	Token    string    `json:"token"`
	Username string    `json:"username,omitempty"`
	Email    string    `json:"email,omitempty"`
	SavedAt  time.Time `json:"saved_at"`
}

// userAuthStore persists per-user OLX.ba bearer tokens for multi-user MCP OAuth
// under <dataDir>/users/<userID>/auth.json (0600). Passwords are never stored.
type userAuthStore struct {
	mu      sync.RWMutex
	dataDir string
}

func newUserAuthStore(dataDir string) *userAuthStore {
	return &userAuthStore{dataDir: dataDir}
}

func validateMultiUserID(userID string) (string, error) {
	trimmed := strings.TrimSpace(userID)
	if trimmed == "" || trimmed == ownerUserID {
		return "", fmt.Errorf("invalid multi-user ID %q", userID)
	}
	if len(trimmed) > 64 || strings.Contains(trimmed, "..") {
		return "", fmt.Errorf("invalid multi-user ID %q", userID)
	}
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		isAlphaNum := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')
		if i == 0 && !isAlphaNum {
			return "", fmt.Errorf("invalid multi-user ID %q", userID)
		}
		if !isAlphaNum && ch != '-' && ch != '_' && ch != '.' {
			return "", fmt.Errorf("invalid multi-user ID %q", userID)
		}
	}
	return trimmed, nil
}

// deriveMultiUserID returns a stable, filesystem-safe user ID for an OLX.ba account.
func deriveMultiUserID(profile domain.UserProfile, fallbackUsername string) string {
	if profile.ID > 0 {
		return fmt.Sprintf("olx-%d", profile.ID)
	}
	raw := strings.ToLower(strings.TrimSpace(profile.Username))
	if raw == "" {
		raw = strings.ToLower(strings.TrimSpace(fallbackUsername))
	}
	sum := sha256.Sum256([]byte(raw))
	return "olx-u-" + hex.EncodeToString(sum[:8])
}

func (s *userAuthStore) authPath(userID string) (string, error) {
	id, err := validateMultiUserID(userID)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.dataDir, "users", id, "auth.json"), nil
}

// Save atomically persists a user's OLX.ba bearer token (0600).
func (s *userAuthStore) Save(userID, token, username, email string) error {
	path, err := s.authPath(userID)
	if err != nil {
		return err
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("empty OLX token")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create user auth dir: %w", err)
	}

	raw, err := json.MarshalIndent(storedUserAuth{
		Token:    token,
		Username: strings.TrimSpace(username),
		Email:    strings.ToLower(strings.TrimSpace(email)),
		SavedAt:  time.Now().UTC(),
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode user auth: %w", err)
	}
	raw = append(raw, '\n')

	tmp, err := os.CreateTemp(dir, ".auth-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp user auth file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("chmod temp user auth file: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("write temp user auth file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("close temp user auth file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return fmt.Errorf("replace user auth file: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("chmod user auth file: %w", err)
	}
	return nil
}

// Load reads a user's stored OLX.ba bearer token from disk.
func (s *userAuthStore) Load(userID string) (storedUserAuth, bool, error) {
	path, err := s.authPath(userID)
	if err != nil {
		return storedUserAuth{}, false, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return storedUserAuth{}, false, nil
	}
	if err != nil {
		return storedUserAuth{}, false, fmt.Errorf("read user auth: %w", err)
	}
	var a storedUserAuth
	if err := json.Unmarshal(raw, &a); err != nil {
		return storedUserAuth{}, false, fmt.Errorf("parse user auth: %w", err)
	}
	a.Token = strings.TrimSpace(a.Token)
	if a.Token == "" {
		return storedUserAuth{}, false, nil
	}
	return a, true, nil
}

func mcpConfigDir() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("OLX_CONFIG_DIR")); dir != "" {
		return dir, nil
	}
	if dir := strings.TrimSpace(os.Getenv("OLX_MCP_CONFIG_DIR")); dir != "" {
		return dir, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve config directory: %w", err)
	}
	return filepath.Join(base, "olx-ba"), nil
}

func userWatchPath(userID string) (string, error) {
	id, err := validateMultiUserID(userID)
	if err != nil {
		return "", err
	}
	dir, err := mcpConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "users", id, "watches.json"), nil
}
