package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"
)

func invalid(writer http.ResponseWriter, param, message string) {
	writeError(writer, 400, message, param)
}

func fail(writer http.ResponseWriter, status int, message string) {
	writeError(writer, status, message, nil)
}

func writeError(writer http.ResponseWriter, status int, message string, param any) {
	if entry, ok := writer.(*record); ok {
		entry.Error = message
	}
	kind := "invalid_request_error"
	if status >= 500 {
		kind = "server_error"
	}
	code := map[int]string{
		400: "invalid_request", 401: "invalid_api_key", 403: "forbidden",
		404: "not_found", 405: "method_not_allowed", 413: "request_too_large", 409: "conflict", 429: "rate_limit_exceeded",
		415: "unsupported_media_type", 500: "internal_error", 502: "upstream_error", 504: "timeout",
	}[status]
	writer.WriteHeader(status)
	json.NewEncoder(writer).Encode(map[string]any{"error": map[string]any{
		"type": kind, "code": code, "message": message, "param": param,
	}})
}

func (app *bridge) api() http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, key, models := app.current()
		writer.Header().Set("Content-Type", "application/json")
		if request.Header.Get("Origin") != "" {
			fail(writer, 403, "Browser origins are not allowed")
			return
		}
		if key != "" {
			scheme, token, _ := strings.Cut(request.Header.Get("Authorization"), " ")
			if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare([]byte(token), []byte(key)) != 1 {
				writer.Header().Set("WWW-Authenticate", "Bearer")
				fail(writer, 401, "Missing or invalid API key")
				return
			}
		}
		var method string
		var serve http.HandlerFunc
		switch request.URL.Path {
		case "/v1/chat/completions":
			method, serve = "POST", app.serveChat
		case "/v1/models":
			method, serve = "GET", models
		default:
			fail(writer, 404, "Unknown endpoint")
			return
		}
		if request.Method != method {
			writer.Header().Set("Allow", method)
			fail(writer, 405, "Method not allowed")
			return
		}
		serve(writer, request)
	})
}

type model struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

func (proxy proxyConfig) listModels(ctx context.Context) ([]model, error) {
	output, err := proxy.command(ctx, "models").Output()
	if err != nil {
		return nil, err
	}
	var models []model
	seen := make(map[string]bool)
	for _, line := range strings.Split(string(output), "\n") {
		id, _, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok && id != "" && !seen[id] && !strings.Contains(id, " ") {
			models = append(models, model{ID: id, Object: "model", OwnedBy: "agy"})
			seen[id] = true
		}
	}
	if len(models) == 0 {
		return nil, errors.New("no models returned")
	}
	return models, nil
}

func (app *bridge) modelHandler() http.HandlerFunc {
	lock := make(chan struct{}, 1)
	var cached []model
	var expires time.Time
	return func(writer http.ResponseWriter, request *http.Request) {
		ctx, cancel := context.WithTimeout(request.Context(), 30*time.Second)
		defer cancel()
		select {
		case lock <- struct{}{}:
		case <-ctx.Done():
			fail(writer, 504, "Timed out waiting for models")
			return
		}
		var err error
		if time.Now().After(expires) {
			cfg, _, _ := app.current()
			cached, err = cfg.Proxy.listModels(ctx)
			if err == nil {
				expires = time.Now().Add(5 * time.Minute)
			}
		}
		data := cached
		<-lock
		if ctx.Err() != nil {
			fail(writer, 504, "AGY models timed out")
		} else if err != nil {
			fail(writer, 502, "Cannot list models; check agy login and agy models")
		} else {
			cfg, _, _ := app.current()
			if len(cfg.Aliases) > 0 {
				index := make(map[string]bool)
				for _, item := range data {
					index[item.ID] = true
				}
				var aliases []string
				for alias := range cfg.Aliases {
					if !index[alias] {
						aliases = append(aliases, alias)
					}
				}
				sort.Strings(aliases)
				data = append([]model(nil), data...)
				for _, alias := range aliases {
					data = append(data, model{ID: alias, Object: "model", OwnedBy: "agybridge"})
				}
			}
			json.NewEncoder(writer).Encode(map[string]any{"object": "list", "data": data})
		}
	}
}
