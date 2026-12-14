package openai

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"agybridge/internal/agy"
)

func invalid(writer http.ResponseWriter, param, message string) {
	writeError(writer, 400, message, param)
}

func Fail(writer http.ResponseWriter, status int, message string) {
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

func (app *Service) Handler() http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		key := app.Key()
		writer.Header().Set("Content-Type", "application/json")
		if request.Header.Get("Origin") != "" {
			Fail(writer, 403, "Browser origins are not allowed")
			return
		}
		if key != "" {
			scheme, token, _ := strings.Cut(request.Header.Get("Authorization"), " ")
			if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare([]byte(token), []byte(key)) != 1 {
				writer.Header().Set("WWW-Authenticate", "Bearer")
				Fail(writer, 401, "Missing or invalid API key")
				return
			}
		}
		var method string
		var serve http.HandlerFunc
		switch request.URL.Path {
		case "/v1/chat/completions":
			method, serve = "POST", app.ServeChat
		case "/v1/models":
			method, serve = "GET", app.Models(false)
		default:
			Fail(writer, 404, "Unknown endpoint")
			return
		}
		if request.Method != method {
			writer.Header().Set("Allow", method)
			Fail(writer, 405, "Method not allowed")
			return
		}
		serve(writer, request)
	})
}

func (app *Service) modelHandler() http.HandlerFunc {
	lock := make(chan struct{}, 1)
	var cached []agy.Model
	var expires time.Time
	return func(writer http.ResponseWriter, request *http.Request) {
		ctx, cancel := context.WithTimeout(request.Context(), 30*time.Second)
		defer cancel()
		select {
		case lock <- struct{}{}:
		case <-ctx.Done():
			Fail(writer, 504, "Timed out waiting for models")
			return
		}
		var err error
		if time.Now().After(expires) {
			cfg := app.store.Current().Settings
			cached, err = cfg.Proxy.ListModels(ctx)
			if err == nil {
				expires = time.Now().Add(5 * time.Minute)
			}
		}
		data := cached
		<-lock
		if ctx.Err() != nil {
			Fail(writer, 504, "AGY models timed out")
		} else if err != nil {
			Fail(writer, 502, "Cannot list models; check agy login and agy models")
		} else {
			cfg := app.store.Current().Settings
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
				data = append([]agy.Model(nil), data...)
				for _, alias := range aliases {
					data = append(data, agy.Model{ID: alias, Object: "model", OwnedBy: "agybridge"})
				}
			}
			json.NewEncoder(writer).Encode(map[string]any{"object": "list", "data": data})
		}
	}
}
