package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	DefaultBaseURL        = "http://127.0.0.1:8080"
	DefaultRequestTimeout = 60.0
	EnvAPIKey             = "DRUIDO_API_KEY"
	EnvBaseURL            = "DRUIDO_BASE_URL"
	EnvConfigPath         = "DRUIDO_CONFIG"
)

// FileConfig is the on-disk YAML representation stored at ~/.config/druido/config.yaml.
type FileConfig struct {
	APIKey         string   `yaml:"api_key,omitempty"`
	BaseURL        string   `yaml:"base_url,omitempty"`
	RequestTimeout *float64 `yaml:"request_timeout,omitempty"`
}

// Overrides carries values explicitly supplied via CLI flags.
type Overrides struct {
	ConfigPath        string
	APIKey            string
	BaseURL           string
	RequestTimeout    float64
	HasRequestTimeout bool
}

// Resolved holds effective configuration plus where each setting came from.
type Resolved struct {
	ConfigPath           string
	APIKey               string
	APIKeySource         string
	BaseURL              string
	BaseURLSource        string
	RequestTimeout       float64
	RequestTimeoutSource string
}

// DefaultPath returns $XDG_CONFIG_HOME/druido/config.yaml or ~/.config/druido/config.yaml.
func DefaultPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv(EnvConfigPath)); p != "" {
		return p, nil
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "druido", "config.yaml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".config", "druido", "config.yaml"), nil
}

// Load reads the YAML config file. Missing files return an empty FileConfig and nil error.
func Load(path string) (FileConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return FileConfig{}, nil
		}
		return FileConfig{}, fmt.Errorf("read config %s: %w", path, err)
	}
	var cfg FileConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return FileConfig{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	return cfg, nil
}

// Save writes cfg to path with strict permissions (0700 dir, 0600 file).
func Save(path string, cfg FileConfig) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config directory %s: %w", dir, err)
	}
	data, err := yaml.Marshal(&cfg)
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace config %s: %w", path, err)
	}
	return nil
}

// Resolve merges CLI flags > environment variables > config file > defaults.
func Resolve(ov Overrides) (Resolved, error) {
	path := strings.TrimSpace(ov.ConfigPath)
	if path == "" {
		var err error
		path, err = DefaultPath()
		if err != nil {
			return Resolved{}, err
		}
	}

	fileCfg, err := Load(path)
	if err != nil {
		return Resolved{}, err
	}

	res := Resolved{
		ConfigPath:           path,
		BaseURL:              DefaultBaseURL,
		BaseURLSource:        "default",
		RequestTimeout:       DefaultRequestTimeout,
		RequestTimeoutSource: "default",
		APIKeySource:         "unset",
	}

	// API key: flag > env > config file.
	switch {
	case strings.TrimSpace(ov.APIKey) != "":
		res.APIKey = strings.TrimSpace(ov.APIKey)
		res.APIKeySource = "flag"
	case strings.TrimSpace(os.Getenv(EnvAPIKey)) != "":
		res.APIKey = strings.TrimSpace(os.Getenv(EnvAPIKey))
		res.APIKeySource = "env"
	case strings.TrimSpace(fileCfg.APIKey) != "":
		res.APIKey = strings.TrimSpace(fileCfg.APIKey)
		res.APIKeySource = "config"
	}

	// Base URL: flag > env > config file > default.
	switch {
	case strings.TrimSpace(ov.BaseURL) != "":
		res.BaseURL = strings.TrimSpace(ov.BaseURL)
		res.BaseURLSource = "flag"
	case strings.TrimSpace(os.Getenv(EnvBaseURL)) != "":
		res.BaseURL = strings.TrimSpace(os.Getenv(EnvBaseURL))
		res.BaseURLSource = "env"
	case strings.TrimSpace(fileCfg.BaseURL) != "":
		res.BaseURL = strings.TrimSpace(fileCfg.BaseURL)
		res.BaseURLSource = "config"
	}
	res.BaseURL = strings.TrimRight(res.BaseURL, "/")

	// Request timeout: flag > config file > default.
	if ov.HasRequestTimeout {
		res.RequestTimeout = ov.RequestTimeout
		res.RequestTimeoutSource = "flag"
	} else if fileCfg.RequestTimeout != nil {
		res.RequestTimeout = *fileCfg.RequestTimeout
		res.RequestTimeoutSource = "config"
	}

	return res, nil
}

// MaskAPIKey returns a redacted form suitable for terminal display.
func MaskAPIKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return "(not set)"
	}
	if len(key) <= 8 {
		return "****"
	}
	return key[:4] + "****" + key[len(key)-4:]
}
