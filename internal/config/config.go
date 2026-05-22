package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const maxHistory = 5

type Connection struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	SSL  bool   `json:"ssl"`
}

func (c Connection) Label() string {
	scheme := "telnet"
	if c.SSL {
		scheme = "ssl"
	}
	return scheme + "://" + c.Host + ":" + itoa(c.Port)
}

func historyPath() string {
	return ExeRelPath("connections.json")
}

func LoadHistory() []Connection {
	data, err := os.ReadFile(historyPath())
	if err != nil {
		return nil
	}
	var conns []Connection
	json.Unmarshal(data, &conns) //nolint:errcheck
	return conns
}

// AddToHistory prepends c to history, deduplicates by host+port+ssl, caps at maxHistory.
func AddToHistory(history []Connection, c Connection) []Connection {
	out := []Connection{c}
	for _, h := range history {
		if h.Host == c.Host && h.Port == c.Port && h.SSL == c.SSL {
			continue
		}
		out = append(out, h)
		if len(out) >= maxHistory {
			break
		}
	}
	return out
}

func SaveHistory(history []Connection) {
	path := historyPath()
	os.MkdirAll(filepath.Dir(path), 0o755) //nolint:errcheck
	data, err := json.MarshalIndent(history, "", "  ")
	if err != nil {
		return
	}
	writeFileAtomic(path, data) //nolint:errcheck
}

// writeFileAtomic writes data to path via a temp file + rename so a crash
// mid-write cannot leave a partial/corrupt file behind.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err = tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	buf := make([]byte, 0, 10)
	for n > 0 {
		buf = append([]byte{byte('0' + n%10)}, buf...)
		n /= 10
	}
	return string(buf)
}
