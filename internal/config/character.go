package config

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type Character struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Host          string   `json:"host"`
	Port          int      `json:"port"`
	SSL           bool     `json:"ssl"`
	Username      string `json:"username"`
	Password      string `json:"password"`
	StartupScript string `json:"startup_script"`
	LogSessions   bool     `json:"log_sessions"`
	LogDir        string   `json:"log_dir"`
	LogRetainDays int      `json:"log_retain_days"`
	LastLogin     int64    `json:"last_login"` // Unix nano; 0 = never logged in
	// DisableGMCP is inverted so that characters saved before it existed keep GMCP on.
	DisableGMCP bool `json:"disable_gmcp"`
}

func charactersPath() string {
	return ExeRelPath("characters.json")
}

func LoadCharacters() []Character {
	data, err := os.ReadFile(charactersPath())
	if err != nil {
		return nil
	}
	var chars []Character
	if err := json.Unmarshal(data, &chars); err != nil {
		return nil
	}
	return chars
}

func saveCharacters(chars []Character) error {
	data, err := json.MarshalIndent(chars, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(charactersPath(), data)
}

// SaveCharacter upserts a character by ID. If ID is empty, a new one is assigned.
func SaveCharacter(c Character) error {
	if c.ID == "" {
		c.ID = fmt.Sprintf("%d", time.Now().UnixNano())
	}
	chars := LoadCharacters()
	for i, existing := range chars {
		if existing.ID == c.ID {
			chars[i] = c
			return saveCharacters(chars)
		}
	}
	return saveCharacters(append(chars, c))
}

func DeleteCharacter(id string) error {
	chars := LoadCharacters()
	out := chars[:0]
	for _, c := range chars {
		if c.ID != id {
			out = append(out, c)
		}
	}
	return saveCharacters(out)
}

func FindCharacter(id string) (Character, bool) {
	for _, c := range LoadCharacters() {
		if c.ID == id {
			return c, true
		}
	}
	return Character{}, false
}
