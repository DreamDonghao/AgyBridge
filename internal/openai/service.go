package openai

import (
	"log"
	"net/http"
	"sync"
	"time"

	"agybridge/internal/acp"
	"agybridge/internal/config"
	"agybridge/internal/storage"
)

type Service struct {
	mu      sync.Mutex
	pool    acp.Pool
	active  int
	models  http.HandlerFunc
	store   *config.Store
	history *storage.History
	envKey  string
}

func New(store *config.Store, history *storage.History, key string) *Service {
	app := &Service{store: store, history: history, envKey: key}
	app.models = app.modelHandler()
	return app
}

func (app *Service) Active() int {
	app.mu.Lock()
	defer app.mu.Unlock()
	return app.active
}

func (app *Service) Key() string {
	if app.envKey != "" {
		return app.envKey
	}
	return app.store.Current().Key
}

func (app *Service) Save(next config.Config) error {
	app.mu.Lock()
	defer app.mu.Unlock()
	previous := app.store.Current()
	if err := app.store.Save(next); err != nil {
		return err
	}
	if previous.Settings.Proxy != next.Settings.Proxy {
		app.pool.Retire()
		app.models = app.modelHandler()
	}
	return nil
}

func (app *Service) Reset() {
	app.mu.Lock()
	defer app.mu.Unlock()
	app.pool.Reset()
	app.models = app.modelHandler()
}

func (app *Service) Models(refresh bool) http.HandlerFunc {
	app.mu.Lock()
	defer app.mu.Unlock()
	if refresh {
		app.models = app.modelHandler()
	}
	return app.models
}

type record struct {
	http.ResponseWriter
	storage.Entry
}

func (entry *record) WriteHeader(status int) {
	entry.Status = status
	entry.ResponseWriter.WriteHeader(status)
}

func (app *Service) ServeChat(writer http.ResponseWriter, request *http.Request) {
	start := time.Now()
	entry := &record{ResponseWriter: writer, Entry: storage.Entry{At: start.Unix(), Status: 200}}
	app.chat(entry, request)
	entry.Duration = time.Since(start).Milliseconds()
	if err := app.history.Add(entry.Entry); err != nil {
		log.Print("cannot persist request metrics")
	}
}
