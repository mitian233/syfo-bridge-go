package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config holds persisted update preferences stored in config.json beside session.json.
type Config struct {
	AutoUpdate *bool `json:"autoUpdate,omitempty"`
}

// AutoUpdateStatus describes the persisted and effective auto-update setting.
type AutoUpdateStatus struct {
	AutoUpdate  bool   `json:"autoUpdate"`
	Effective   bool   `json:"effective"`
	EnvDisabled bool   `json:"envDisabled"`
	ConfigPath  string `json:"configPath,omitempty"`
}

// ConfigPathForSession derives the config.json path beside session.json.
func ConfigPathForSession(sessionPath string) string {
	if strings.TrimSpace(sessionPath) == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(sessionPath), "config.json")
}

// LoadConfig reads config.json. A missing file returns an empty Config and nil error.
func LoadConfig(path string) (Config, error) {
	if strings.TrimSpace(path) == "" {
		return Config{}, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, nil
		}
		return Config{}, fmt.Errorf("failed to read config %s: %w", path, err)
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return Config{}, fmt.Errorf("failed to parse config %s: %w", path, err)
	}
	return cfg, nil
}

// SaveConfig atomically writes config.json with private permissions.
func SaveConfig(path string, cfg Config) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("config path is empty")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("failed to create config directory %s: %w", dir, err)
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// GetAutoUpdateStatus returns the persisted and effective auto-update state.
func GetAutoUpdateStatus(configPath string) (AutoUpdateStatus, error) {
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return AutoUpdateStatus{}, err
	}
	configured := true
	if cfg.AutoUpdate != nil {
		configured = *cfg.AutoUpdate
	}
	envDisabled := Disabled()
	return AutoUpdateStatus{
		AutoUpdate:  configured,
		Effective:   configured && !envDisabled,
		EnvDisabled: envDisabled,
		ConfigPath:  configPath,
	}, nil
}

// SetAutoUpdate persists the autoUpdate preference in config.json.
func SetAutoUpdate(configPath string, enabled bool) (AutoUpdateStatus, error) {
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return AutoUpdateStatus{}, err
	}
	cfg.AutoUpdate = &enabled
	if err := SaveConfig(configPath, cfg); err != nil {
		return AutoUpdateStatus{}, err
	}
	envDisabled := Disabled()
	return AutoUpdateStatus{
		AutoUpdate:  enabled,
		Effective:   enabled && !envDisabled,
		EnvDisabled: envDisabled,
		ConfigPath:  configPath,
	}, nil
}

// IsAutoUpdateEnabled reports whether automatic/passive update checks are enabled.
func IsAutoUpdateEnabled(configPath string) bool {
	if Disabled() {
		return false
	}
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return true
	}
	if cfg.AutoUpdate != nil {
		return *cfg.AutoUpdate
	}
	return true
}
