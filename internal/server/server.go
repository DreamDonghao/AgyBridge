package server

import (
	"net/http"
	"path/filepath"

	"agybridge/internal/admin"
	"agybridge/internal/config"
	"agybridge/internal/openai"
	"agybridge/internal/storage"
	"agybridge/web"
)

type Server struct {
	http.Handler
	admin   *admin.Handler
	service *openai.Service
	history *storage.History
}

func New(key string) (*Server, error) {
	store, err := config.Open()
	if err != nil {
		return nil, err
	}
	history, err := storage.Open(filepath.Join(store.Directory(), "history.db"))
	if err != nil {
		return nil, err
	}
	service := openai.New(store, history, key)
	panel := admin.New(store, service, history, key != "")
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServerFS(web.Files()))
	mux.Handle("/admin/api/", panel)
	mux.Handle("/v1/", service.Handler())
	return &Server{Handler: headers(mux), admin: panel, service: service, history: history}, nil
}

func (app *Server) Close() error {
	app.admin.Close()
	app.service.Reset()
	return app.history.Close()
}

func headers(mux http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		writer.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		writer.Header().Set("X-Content-Type-Options", "nosniff")
		writer.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(writer, req)
	})
}
