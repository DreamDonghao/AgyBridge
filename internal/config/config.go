package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	"agybridge/internal/agy"
)

type Settings struct {
	Model       string
	Effort      string
	Timeout     int
	Concurrency int
	Aliases     map[string]string
	Proxy       agy.Proxy
}

var ModelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_:./-]{0,159}$`)

type Config struct {
	Settings        Settings
	Key, Salt, Hash string
}

type Store struct {
	mu   sync.RWMutex
	cfg  Config
	path string
}

func (app *Store) Current() Config {
	app.mu.RLock()
	defer app.mu.RUnlock()
	return app.cfg
}

func Secret() string {
	var data [32]byte
	rand.Read(data[:])
	return hex.EncodeToString(data[:])
}

func (app *Store) Save(next Config) error {
	app.mu.Lock()
	defer app.mu.Unlock()
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(app.path), "settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(tmp.Name(), app.path); err == nil {
		app.cfg = next
	}
	return err
}

func Open() (*Store, error) {
	dir := os.Getenv("AGYBRIDGE_DATA")
	if dir == "" {
		home, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(home, "agybridge")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	app := &Store{path: filepath.Join(dir, "config.json")}
	data, err := os.ReadFile(app.path)
	if errors.Is(err, os.ErrNotExist) {
		err = app.Save(Config{Key: "sk-" + Secret(), Settings: Settings{Timeout: 300, Concurrency: 4, Aliases: map[string]string{}}})
	} else if err == nil {
		err = json.Unmarshal(data, &app.cfg)
	}
	if err != nil {
		return nil, err
	}
	if app.cfg.Key == "" || !app.cfg.Settings.Valid() {
		return nil, errors.New("invalid bridge config")
	}
	return app, nil
}

func (app *Store) Directory() string { return filepath.Dir(app.path) }
func ValidEffort(value string) bool {
	switch value {
	case "", "none", "low", "medium", "high", "xhigh", "max":
		return true
	default:
		return false
	}
}

func (cfg Settings) Valid() bool {
	if !cfg.Proxy.Valid() {
		return false
	}
	if !ValidEffort(cfg.Effort) {
		return false
	}
	if cfg.Timeout < 5 || cfg.Timeout > 3600 || cfg.Concurrency < 1 || cfg.Concurrency > 64 || len(cfg.Aliases) > 128 {
		return false
	}
	if cfg.Model != "" && !ModelID.MatchString(cfg.Model) {
		return false
	}
	for name, target := range cfg.Aliases {
		if !ModelID.MatchString(name) || !ModelID.MatchString(target) || cfg.Aliases[target] != "" {
			return false
		}
	}
	return true
}
