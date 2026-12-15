package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type Settings struct {
	DefaultHost     string `json:"default_host"`
	DefaultPort     int    `json:"default_port"`
	ScrollbackLimit int    `json:"scrollback_limit"`
	LogSessions     bool   `json:"log_sessions"`
	LogDir          string `json:"log_dir"`
	LogRetainDays   int    `json:"log_retain_days"`
	FontFamily      string `json:"font_family"`
	FontSize        int    `json:"font_size"`
	StartupScript   string `json:"startup_script"`
	BellSound       string `json:"bell_sound"`
	AutoEnterGame   bool   `json:"auto_enter_game"`
	// DisableGMCP is inverted so that settings saved before it existed keep GMCP on.
	DisableGMCP bool `json:"disable_gmcp"`
	// HealthBars is "off" (or empty), "me" or "group".
	HealthBars string `json:"health_bars"`
}

func DefaultSettings() Settings {
	return Settings{
		DefaultHost:     "dcastle.org",
		DefaultPort:     6969,
		ScrollbackLimit: 5000,
		LogSessions:     false,
		LogDir:          ExeRelPath("logs"),
		LogRetainDays:   30,
		FontFamily:      "Cascadia Code, Cascadia Mono, Consolas, monospace",
		FontSize:        14,
		BellSound:       "bell",
		AutoEnterGame:   true,
	}
}

// ExeRelPath returns a path to sub relative to the running executable's directory.
// Falls back to ~/golem-<sub> if the exe path cannot be determined.
func ExeRelPath(sub string) string {
	exe, err := os.Executable()
	if err == nil {
		return filepath.Join(filepath.Dir(exe), sub)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "golem-"+sub)
}

func settingsPath() string {
	return ExeRelPath("settings.json")
}

func LoadSettings() Settings {
	s := DefaultSettings()
	data, err := os.ReadFile(settingsPath())
	if err != nil {
		return s
	}
	json.Unmarshal(data, &s) //nolint:errcheck
	return s
}

func SaveSettings(s Settings) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(settingsPath(), data)
}
