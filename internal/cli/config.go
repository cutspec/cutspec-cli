package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const DefaultAPIURL = "https://api.cutspec.dev"

// Config holds persisted CLI settings stored under ~/.config/cutspec/config.json.
type Config struct {
	APIURL string `json:"api_url,omitempty"`
	APIKey string `json:"api_key,omitempty"`
}

// ConfigPath returns the path to the CutSpec CLI config file.
func ConfigPath() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("CUTSPEC_CONFIG")); custom != "" {
		return custom, nil
	}
	base, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(base) == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", herr
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "cutspec", "config.json"), nil
}

// LoadConfig reads the persisted config file and applies environment variable overrides.
func LoadConfig() (Config, error) {
	cfg := Config{APIURL: DefaultAPIURL}
	p, err := ConfigPath()
	if err == nil {
		raw, rerr := os.ReadFile(p)
		if rerr == nil {
			_ = json.Unmarshal(raw, &cfg)
		} else if !errors.Is(rerr, os.ErrNotExist) {
			return cfg, rerr
		}
	}
	if v := strings.TrimSpace(os.Getenv("CUTSPEC_API_URL")); v != "" {
		cfg.APIURL = v
	}
	if v := strings.TrimSpace(os.Getenv("CUTSPEC_API_KEY")); v != "" {
		cfg.APIKey = v
	}
	if strings.TrimSpace(cfg.APIURL) == "" {
		cfg.APIURL = DefaultAPIURL
	}
	cfg.APIURL = strings.TrimRight(cfg.APIURL, "/")
	return cfg, nil
}

// SaveConfig writes the CLI config file with owner-only permissions (0600).
func SaveConfig(cfg Config) error {
	p, err := ConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if strings.TrimSpace(cfg.APIURL) == "" {
		cfg.APIURL = DefaultAPIURL
	}
	cfg.APIURL = strings.TrimRight(cfg.APIURL, "/")
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(p, data, 0o600)
}

// ClearConfig removes the persisted CLI config file.
func ClearConfig() error {
	p, err := ConfigPath()
	if err != nil {
		return err
	}
	err = os.Remove(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// MaskKey masks an API key for safe display.
func MaskKey(key string) string {
	key = strings.TrimSpace(key)
	if len(key) <= 12 {
		if key == "" {
			return "(not set)"
		}
		return "****"
	}
	return key[:10] + "..." + key[len(key)-4:]
}
