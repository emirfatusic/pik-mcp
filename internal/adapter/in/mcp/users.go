package mcp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

const (
	ownerUserID            = "owner"
	credentialKeyFileName  = "credential.key"
	encryptedCredsPrefixV1 = "v1:"
)

type savedLoginCreds struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type storedUserAuth struct {
	Token          string    `json:"token"`
	Username       string    `json:"username,omitempty"`
	Email          string    `json:"email,omitempty"`
	SavedAt        time.Time `json:"saved_at"`
	EncryptedCreds string    `json:"encrypted_creds,omitempty"`
}

// userAuthStore persists per-user PIK bearer tokens (and optionally AES-256-GCM
// encrypted login credentials when the user opts in to automatic re-login) for
// multi-user MCP OAuth under <dataDir>/users/<userID>/auth.json (0600).
type userAuthStore struct {
	mu      sync.RWMutex
	dataDir string
	key     []byte
}

func newUserAuthStore(dataDir string) *userAuthStore {
	return newUserAuthStoreWithKey(dataDir, nil)
}

func newUserAuthStoreWithKey(dataDir string, key []byte) *userAuthStore {
	var keyCopy []byte
	if len(key) == 32 {
		keyCopy = append([]byte(nil), key...)
	}
	return &userAuthStore{dataDir: dataDir, key: keyCopy}
}

func (s *userAuthStore) HasCredentialKey() bool {
	return len(s.key) == 32
}

// loadOrGenerateCredentialKey returns a 32-byte AES-256 key. If configured is
// non-empty it is decoded (64-char hex or 32-byte base64) or SHA-256 hashed to
// 32 bytes. Otherwise it loads <dataDir>/credential.key, generating and saving
// a new random 32-byte hex key (0600) on first run.
func loadOrGenerateCredentialKey(dataDir, configured string) ([]byte, error) {
	if trimmed := strings.TrimSpace(configured); trimmed != "" {
		return parseCredentialKey(trimmed), nil
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create credential key dir: %w", err)
	}
	path := filepath.Join(dataDir, credentialKeyFileName)
	if raw, err := os.ReadFile(path); err == nil {
		key, decErr := hex.DecodeString(strings.TrimSpace(string(raw)))
		if decErr != nil || len(key) != 32 {
			return nil, fmt.Errorf("invalid credential key file %s: expected 64 hex characters", path)
		}
		return key, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read credential key %s: %w", path, err)
	}

	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate credential key: %w", err)
	}
	encoded := hex.EncodeToString(key) + "\n"

	// Create exclusively so concurrent startups do not clobber each other.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		raw, rErr := os.ReadFile(path)
		if rErr != nil {
			return nil, fmt.Errorf("read credential key %s: %w", path, rErr)
		}
		existing, decErr := hex.DecodeString(strings.TrimSpace(string(raw)))
		if decErr != nil || len(existing) != 32 {
			return nil, fmt.Errorf("invalid credential key file %s: expected 64 hex characters", path)
		}
		return existing, nil
	}
	if err != nil {
		return nil, fmt.Errorf("create credential key %s: %w", path, err)
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("chmod credential key %s: %w", path, err)
	}
	if _, err := f.WriteString(encoded); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("write credential key %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("close credential key %s: %w", path, err)
	}
	return key, nil
}

func parseCredentialKey(raw string) []byte {
	if len(raw) == 64 {
		if b, err := hex.DecodeString(raw); err == nil && len(b) == 32 {
			return b
		}
	}
	if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b
	}
	if b, err := base64.RawStdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b
	}
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

func credsAAD(userID string) []byte {
	return []byte("pik-mcp-user-creds:" + userID)
}

func (s *userAuthStore) encryptCreds(userID string, creds savedLoginCreds) (string, error) {
	if len(s.key) != 32 {
		return "", errors.New("credential encryption key is not configured")
	}
	plain, err := json.Marshal(creds)
	if err != nil {
		return "", fmt.Errorf("encode credentials: %w", err)
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return "", fmt.Errorf("init cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("init gcm: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, plain, credsAAD(userID))
	return encryptedCredsPrefixV1 + base64.StdEncoding.EncodeToString(sealed), nil
}

func (s *userAuthStore) decryptCreds(userID, encoded string) (savedLoginCreds, error) {
	if len(s.key) != 32 {
		return savedLoginCreds{}, errors.New("credential encryption key is not configured")
	}
	if !strings.HasPrefix(encoded, encryptedCredsPrefixV1) {
		return savedLoginCreds{}, errors.New("unsupported encrypted credentials format")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, encryptedCredsPrefixV1))
	if err != nil {
		return savedLoginCreds{}, fmt.Errorf("decode encrypted credentials: %w", err)
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return savedLoginCreds{}, fmt.Errorf("init cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return savedLoginCreds{}, fmt.Errorf("init gcm: %w", err)
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return savedLoginCreds{}, errors.New("truncated encrypted credentials")
	}
	plain, err := gcm.Open(nil, raw[:nonceSize], raw[nonceSize:], credsAAD(userID))
	if err != nil {
		return savedLoginCreds{}, fmt.Errorf("decrypt credentials: %w", err)
	}
	var creds savedLoginCreds
	if err := json.Unmarshal(plain, &creds); err != nil {
		return savedLoginCreds{}, fmt.Errorf("parse decrypted credentials: %w", err)
	}
	if strings.TrimSpace(creds.Login) == "" || creds.Password == "" {
		return savedLoginCreds{}, errors.New("incomplete saved credentials")
	}
	return creds, nil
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

// deriveMultiUserID returns a stable, filesystem-safe user ID for a PIK account.
func deriveMultiUserID(profile domain.UserProfile, fallbackUsername string) string {
	if profile.ID > 0 {
		return fmt.Sprintf("pik-%d", profile.ID)
	}
	raw := strings.ToLower(strings.TrimSpace(profile.Username))
	if raw == "" {
		raw = strings.ToLower(strings.TrimSpace(fallbackUsername))
	}
	sum := sha256.Sum256([]byte(raw))
	return "pik-u-" + hex.EncodeToString(sum[:8])
}

func (s *userAuthStore) authPath(userID string) (string, error) {
	id, err := validateMultiUserID(userID)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.dataDir, "users", id, "auth.json"), nil
}

// Save atomically persists a user's PIK bearer token (0600) without saved
// login credentials (clearing any previously saved encrypted credentials).
func (s *userAuthStore) Save(userID, token, username, email string) error {
	return s.saveRecord(userID, storedUserAuth{
		Token:    token,
		Username: strings.TrimSpace(username),
		Email:    strings.ToLower(strings.TrimSpace(email)),
		SavedAt:  time.Now().UTC(),
	})
}

// SaveWithCredentials atomically persists a user's PIK bearer token along with
// AES-256-GCM encrypted login credentials for automatic re-login on token expiry.
func (s *userAuthStore) SaveWithCredentials(userID, token, username, email, login, password string) error {
	id, err := validateMultiUserID(userID)
	if err != nil {
		return err
	}
	login = strings.TrimSpace(login)
	if login == "" || password == "" {
		return errors.New("login and password are required to save credentials")
	}
	enc, err := s.encryptCreds(id, savedLoginCreds{
		Login:    login,
		Password: password,
	})
	if err != nil {
		return err
	}
	return s.saveRecord(id, storedUserAuth{
		Token:          token,
		Username:       strings.TrimSpace(username),
		Email:          strings.ToLower(strings.TrimSpace(email)),
		SavedAt:        time.Now().UTC(),
		EncryptedCreds: enc,
	})
}

// UpdateToken atomically replaces a user's stored PIK bearer token while
// preserving any saved encrypted credentials.
func (s *userAuthStore) UpdateToken(userID, token, username, email string) error {
	path, err := s.authPath(userID)
	if err != nil {
		return err
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return errors.New("empty PIK token")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var existing storedUserAuth
	if raw, rErr := os.ReadFile(path); rErr == nil {
		_ = json.Unmarshal(raw, &existing)
	}
	next := storedUserAuth{
		Token:          token,
		Username:       strings.TrimSpace(username),
		Email:          strings.ToLower(strings.TrimSpace(email)),
		SavedAt:        time.Now().UTC(),
		EncryptedCreds: existing.EncryptedCreds,
	}
	if next.Username == "" {
		next.Username = existing.Username
	}
	if next.Email == "" {
		next.Email = existing.Email
	}
	return writeUserAuthFile(path, next)
}

// ClearCredentials removes saved encrypted credentials for a user while
// preserving the rest of their auth record.
func (s *userAuthStore) ClearCredentials(userID string) error {
	path, err := s.authPath(userID)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read user auth: %w", err)
	}
	var existing storedUserAuth
	if err := json.Unmarshal(raw, &existing); err != nil {
		return fmt.Errorf("parse user auth: %w", err)
	}
	if existing.EncryptedCreds == "" {
		return nil
	}
	existing.EncryptedCreds = ""
	return writeUserAuthFile(path, existing)
}

func (s *userAuthStore) saveRecord(userID string, rec storedUserAuth) error {
	path, err := s.authPath(userID)
	if err != nil {
		return err
	}
	rec.Token = strings.TrimSpace(rec.Token)
	if rec.Token == "" {
		return errors.New("empty PIK token")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return writeUserAuthFile(path, rec)
}

func writeUserAuthFile(path string, rec storedUserAuth) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create user auth dir: %w", err)
	}

	raw, err := json.MarshalIndent(rec, "", "  ")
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

// Load reads a user's stored PIK bearer token from disk.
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
	if dir := strings.TrimSpace(os.Getenv("PIK_CONFIG_DIR")); dir != "" {
		return dir, nil
	}
	if dir := strings.TrimSpace(os.Getenv("PIK_MCP_CONFIG_DIR")); dir != "" {
		return dir, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve config directory: %w", err)
	}
	return filepath.Join(base, "pik"), nil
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

func userAutoRefreshStatePath(userID string) (string, error) {
	id, err := validateMultiUserID(userID)
	if err != nil {
		return "", err
	}
	dir, err := mcpConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "users", id, "autorefresh-state.json"), nil
}
