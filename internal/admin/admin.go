package admin

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"agybridge/internal/agy"
	"agybridge/internal/config"
	"agybridge/internal/openai"
	"agybridge/internal/storage"
)

type Handler struct {
	mu                          sync.Mutex
	store                       *config.Store
	service                     *openai.Service
	history                     *storage.History
	external                    bool
	bootstrap, session          string
	expires, started, nextLogin time.Time
	account                     agy.Account
}

func New(store *config.Store, service *openai.Service, history *storage.History, external bool) *Handler {
	app := &Handler{store: store, service: service, history: history, external: external, started: time.Now()}
	if store.Current().Hash == "" {
		app.bootstrap = config.Secret()[:24]
		log.Printf("首次设置管理员密码的一次性初始化码: %s", app.bootstrap)
	}
	return app
}

func (app *Handler) Close() { app.account.CancelLogin() }
func (app *Handler) ServeHTTP(writer http.ResponseWriter, req *http.Request) {
	writer.Header().Set("Content-Type", "application/json")
	writer.Header().Set("Cache-Control", "no-store")
	origin := req.Header.Get("Origin")
	parsed, err := url.Parse(origin)
	if req.Header.Get("X-AgyBridge") != "1" || req.Header.Get("Sec-Fetch-Site") == "cross-site" ||
		(origin != "" && (err != nil || parsed.Host != req.Host)) {
		openai.Fail(writer, 403, "仅允许同源管理请求")
		return
	}
	path := strings.TrimPrefix(req.URL.Path, "/admin/api/")
	route := req.Method + " " + path
	if route != "POST test" {
		req.Body = http.MaxBytesReader(writer, req.Body, 65536)
	}
	send := func(value any) { json.NewEncoder(writer).Encode(value) }
	cookie, _ := req.Cookie("bridge_session")
	app.mu.Lock()
	auth := cookie != nil && time.Now().Before(app.expires) && subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(app.session)) == 1
	setup := app.store.Current().Hash == ""
	if route == "GET session" {
		app.mu.Unlock()
		send(map[string]bool{"auth": auth, "setup": setup})
		return
	}
	if route == "POST login" {
		defer app.mu.Unlock()
		var in struct{ Password, Code string }
		if json.NewDecoder(req.Body).Decode(&in) != nil || len(in.Password) < 10 || len(in.Password) > 256 {
			openai.Fail(writer, 400, "密码长度应为 10–256 字节")
			return
		}
		if time.Now().Before(app.nextLogin) {
			openai.Fail(writer, 429, "请稍后再试")
			return
		}
		app.nextLogin = time.Now().Add(time.Second)
		next := app.store.Current()
		if setup {
			if subtle.ConstantTimeCompare([]byte(app.bootstrap), []byte(in.Code)) != 1 {
				openai.Fail(writer, 401, "初始化码错误")
				return
			}
			next.Salt = config.Secret()
		}
		derived, err := pbkdf2.Key(sha256.New, in.Password, []byte(next.Salt), 600000, 32)
		if err != nil {
			openai.Fail(writer, 500, "密码处理失败")
			return
		}
		hash := hex.EncodeToString(derived)
		if setup {
			next.Hash = hash
			if app.service.Save(next) != nil {
				openai.Fail(writer, 500, "无法保存密码")
				return
			}
			app.bootstrap = ""
		} else if subtle.ConstantTimeCompare([]byte(next.Hash), []byte(hash)) != 1 {
			openai.Fail(writer, 401, "密码错误")
			return
		}
		app.session = config.Secret()
		app.expires = time.Now().Add(12 * time.Hour)
		http.SetCookie(writer, &http.Cookie{Name: "bridge_session", Value: app.session, Path: "/admin/api/", HttpOnly: true, Secure: req.TLS != nil || parsed.Scheme == "https", SameSite: http.SameSiteStrictMode, MaxAge: 43200})
		send(true)
		return
	}
	if !auth {
		app.mu.Unlock()
		openai.Fail(writer, 401, "请先登录管理页面")
		return
	}
	switch route {
	case "POST logout":
		app.session = ""
		app.expires = time.Time{}
		app.mu.Unlock()
		app.account.CancelLogin()
		send(true)
		return
	case "GET status":
		state := map[string]any{"settings": app.store.Current().Settings, "external": app.external, "started": app.started, "active": app.service.Active(), "version": "0.2.0"}
		app.mu.Unlock()
		send(state)
		return
	case "POST keys/reset", "POST settings":
		defer app.mu.Unlock()
		next := app.store.Current()
		if path == "settings" {
			var cfg config.Settings
			if json.NewDecoder(req.Body).Decode(&cfg) != nil || !cfg.Valid() {
				openai.Fail(writer, 400, "配置无效，请检查代理地址、模型名称、别名、超时与并发")
				return
			}
			next.Settings = cfg
		} else {
			if app.external {
				openai.Fail(writer, 409, "环境变量密钥不能在此修改")
				return
			}
			next.Key = "sk-" + config.Secret()
		}
		if app.service.Save(next) != nil {
			openai.Fail(writer, 500, "配置写入失败")
			return
		}

		send(true)
		return
	}
	app.mu.Unlock()

	switch route {
	case "GET keys":
		send(app.service.Key())
	case "GET logs":
		data, err := app.history.Summary()
		if err != nil {
			openai.Fail(writer, 500, "无法读取请求记录")
			return
		}
		send(data)
	case "POST test":
		app.service.ServeChat(writer, req)
	case "POST proxy/test":
		testProxy(writer, req)
	case "GET models", "POST models":
		app.service.Models(req.Method == "POST")(writer, req)
	default:
		app.accountAction(writer, req, route)
	}
}
