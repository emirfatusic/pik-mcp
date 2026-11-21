package tui

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// mcpConfig is the persisted MCP server settings of the MCP tab.
type mcpConfig struct {
	// Transport is "stdio" or "http".
	Transport string `json:"transport"`
	// Address is the --http listen address, e.g. ":8080".
	Address string `json:"address"`
	// Token is the static bearer token; empty means auto-generate (or none).
	Token string `json:"token"`
	// OAuth enables OAuth 2.0 (PKCE + dynamic client registration).
	OAuth bool `json:"oauth"`
	// Tunnel exposes --http through a cloudflared quick tunnel.
	Tunnel bool `json:"tunnel"`
	// EnableWrites exposes seller write/mutation MCP tools (--enable-writes).
	EnableWrites bool `json:"enable_writes,omitempty"`
	// ImagePreview selects TUI photo rendering mode:
	// "auto" | "halfblock" | "kitty" | "sixel" | "off".
	ImagePreview ImageProtocol `json:"image_preview,omitempty"`
}

func defaultConfig() mcpConfig {
	return mcpConfig{
		Transport:    "stdio",
		Address:      ":8080",
		ImagePreview: ProtoAuto,
	}
}

// configPath returns the TUI settings file under the XDG config dir — the
// same directory that holds the MCP OAuth state.
func configPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "olx-ba", "tui.json"), nil
}

func loadConfig() (mcpConfig, error) {
	p, err := configPath()
	if err != nil {
		return defaultConfig(), err
	}
	return loadConfigFrom(p)
}

// loadConfigFrom reads settings from path. A missing or malformed file
// yields the defaults.
func loadConfigFrom(path string) (mcpConfig, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return defaultConfig(), nil
	}
	if err != nil {
		return defaultConfig(), err
	}
	var c mcpConfig
	if err := json.Unmarshal(b, &c); err != nil {
		return defaultConfig(), err
	}
	return sanitize(c), nil
}

func saveConfig(c mcpConfig) error {
	p, err := configPath()
	if err != nil {
		return err
	}
	return saveConfigTo(p, c)
}

func saveConfigTo(path string, c mcpConfig) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(sanitize(c), "", "  ")
	if err != nil {
		return err
	}
	// The token is a secret; the file is user-readable only.
	return os.WriteFile(path, b, 0o600)
}

func sanitize(c mcpConfig) mcpConfig {
	if c.Transport != "http" {
		c.Transport = "stdio"
	}
	if c.Address == "" {
		c.Address = ":8080"
	}
	if !validImageProtocol(c.ImagePreview) {
		c.ImagePreview = ProtoAuto
	}
	return c
}

// loadImagePreviewProtocol reads the configured image_preview mode from tui.json,
// falling back to ProtoAuto if missing or unreadable.
func loadImagePreviewProtocol() ImageProtocol {
	cfg, _ := loadConfig()
	if !validImageProtocol(cfg.ImagePreview) {
		return ProtoAuto
	}
	return cfg.ImagePreview
}

// args maps the settings to `pik mcp` CLI arguments.
func (c mcpConfig) args() []string {
	if c.Transport != "http" {
		args := []string{"mcp"}
		if c.EnableWrites {
			args = append(args, "--enable-writes")
		}
		return args
	}
	args := []string{"mcp", "--http", c.Address}
	if c.Token != "" {
		args = append(args, "--token", c.Token)
	}
	if c.OAuth {
		args = append(args, "--oauth")
	}
	if c.Tunnel {
		args = append(args, "--tunnel")
	}
	if c.EnableWrites {
		args = append(args, "--enable-writes")
	}
	return args
}
