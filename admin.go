package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

//go:embed web/dist
var assets embed.FS

type settings struct {
	Model       string
	Effort      string
	Timeout     int
	Concurrency int
	Aliases     map[string]string
	Proxy       proxyConfig
}

var modelID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_:./-]{0,159}$`)

type config struct {
	Settings        settings
	Key, Salt, Hash string
}

type bridge struct {
	mu                               sync.Mutex
	cfg                              config
	path, bootstrap, session, envKey string
	expires, started, nextLogin      time.Time
	active                           int
	db                               *sql.DB
	models                           http.HandlerFunc
	account                          account
}

func secret() string {
	var data [32]byte
	rand.Read(data[:])
	return hex.EncodeToString(data[:])
}

func (app *bridge) save(next config) error {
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

func newBridge(key string) (*bridge, error) {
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
	app := &bridge{path: filepath.Join(dir, "config.json"), envKey: key, started: time.Now()}
	app.models = app.modelHandler()
	data, err := os.ReadFile(app.path)
	if errors.Is(err, os.ErrNotExist) {
		err = app.save(config{Key: "sk-" + secret(), Settings: settings{Timeout: 300, Concurrency: 4, Aliases: map[string]string{}}})
	} else if err == nil {
		err = json.Unmarshal(data, &app.cfg)
	}
	if err != nil {
		return nil, err
	}
	if app.cfg.Key == "" || !app.cfg.Settings.valid() {
		return nil, errors.New("invalid bridge config")
	}
	if app.cfg.Hash == "" {
		app.bootstrap = secret()[:24]
		log.Printf("首次设置管理员密码的一次性初始化码: %s", app.bootstrap)
	}
	app.db, err = openHistory(filepath.Join(dir, "history.db"))
	return app, err
}

func (cfg settings) valid() bool {
	if !cfg.Proxy.valid() {
		return false
	}
	switch cfg.Effort {
	case "", "none", "low", "medium", "high", "xhigh", "max":
	default:
		return false
	}
	if cfg.Timeout < 5 || cfg.Timeout > 3600 || cfg.Concurrency < 1 || cfg.Concurrency > 64 || len(cfg.Aliases) > 128 {
		return false
	}
	if cfg.Model != "" && !modelID.MatchString(cfg.Model) {
		return false
	}
	for name, target := range cfg.Aliases {
		if !modelID.MatchString(name) || !modelID.MatchString(target) || cfg.Aliases[target] != "" {
			return false
		}
	}
	return true
}

func (app *bridge) current() (settings, string, http.HandlerFunc) {
	app.mu.Lock()
	defer app.mu.Unlock()
	key := app.envKey
	if key == "" {
		key = app.cfg.Key
	}
	return app.cfg.Settings, key, app.models
}

func (app *bridge) handler() http.Handler {
	mux := http.NewServeMux()
	root, err := fs.Sub(assets, "web/dist")
	if err != nil {
		panic(err)
	}
	mux.Handle("/", http.FileServerFS(root))
	mux.HandleFunc("/admin/api/", app.admin)
	mux.Handle("/v1/", app.api())
	return http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		writer.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		writer.Header().Set("X-Content-Type-Options", "nosniff")
		writer.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(writer, req)
	})
}

func (app *bridge) admin(writer http.ResponseWriter, req *http.Request) {
	writer.Header().Set("Content-Type", "application/json")
	writer.Header().Set("Cache-Control", "no-store")
	origin := req.Header.Get("Origin")
	parsed, err := url.Parse(origin)
	if req.Header.Get("X-AgyBridge") != "1" || req.Header.Get("Sec-Fetch-Site") == "cross-site" ||
		(origin != "" && (err != nil || parsed.Host != req.Host)) {
		fail(writer, 403, "仅允许同源管理请求")
		return
	}
	req.Body = http.MaxBytesReader(writer, req.Body, 65536)
	path := strings.TrimPrefix(req.URL.Path, "/admin/api/")
	route := req.Method + " " + path
	send := func(value any) { json.NewEncoder(writer).Encode(value) }
	cookie, _ := req.Cookie("bridge_session")
	app.mu.Lock()
	auth := cookie != nil && time.Now().Before(app.expires) && subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(app.session)) == 1
	setup := app.cfg.Hash == ""
	if route == "GET session" {
		app.mu.Unlock()
		send(map[string]bool{"auth": auth, "setup": setup})
		return
	}
	if route == "POST login" {
		defer app.mu.Unlock()
		var in struct{ Password, Code string }
		if json.NewDecoder(req.Body).Decode(&in) != nil || len(in.Password) < 10 || len(in.Password) > 256 {
			fail(writer, 400, "密码长度应为 10–256 字节")
			return
		}
		if time.Now().Before(app.nextLogin) {
			fail(writer, 429, "请稍后再试")
			return
		}
		app.nextLogin = time.Now().Add(time.Second)
		next := app.cfg
		if setup {
			if subtle.ConstantTimeCompare([]byte(app.bootstrap), []byte(in.Code)) != 1 {
				fail(writer, 401, "初始化码错误")
				return
			}
			next.Salt = secret()
		}
		derived, err := pbkdf2.Key(sha256.New, in.Password, []byte(next.Salt), 600000, 32)
		if err != nil {
			fail(writer, 500, "密码处理失败")
			return
		}
		hash := hex.EncodeToString(derived)
		if setup {
			next.Hash = hash
			if app.save(next) != nil {
				fail(writer, 500, "无法保存密码")
				return
			}
			app.bootstrap = ""
		} else if subtle.ConstantTimeCompare([]byte(next.Hash), []byte(hash)) != 1 {
			fail(writer, 401, "密码错误")
			return
		}
		app.session = secret()
		app.expires = time.Now().Add(12 * time.Hour)
		http.SetCookie(writer, &http.Cookie{Name: "bridge_session", Value: app.session, Path: "/admin/api/", HttpOnly: true, Secure: req.TLS != nil || parsed.Scheme == "https", SameSite: http.SameSiteStrictMode, MaxAge: 43200})
		send(true)
		return
	}
	if !auth {
		app.mu.Unlock()
		fail(writer, 401, "请先登录管理页面")
		return
	}
	switch route {
	case "POST logout":
		app.session = ""
		app.expires = time.Time{}
		app.mu.Unlock()
		app.account.cancelLogin()
		send(true)
		return
	case "GET status":
		state := map[string]any{"settings": app.cfg.Settings, "external": app.envKey != "", "started": app.started, "active": app.active, "version": "0.2.0"}
		app.mu.Unlock()
		send(state)
		return
	case "POST keys/reset", "POST settings":
		defer app.mu.Unlock()
		next := app.cfg
		if path == "settings" {
			var cfg settings
			if json.NewDecoder(req.Body).Decode(&cfg) != nil || !cfg.valid() {
				fail(writer, 400, "配置无效，请检查代理地址、模型名称、别名、超时与并发")
				return
			}
			next.Settings = cfg
		} else {
			if app.envKey != "" {
				fail(writer, 409, "环境变量密钥不能在此修改")
				return
			}
			next.Key = "sk-" + secret()
		}
		proxyChanged := next.Settings.Proxy != app.cfg.Settings.Proxy
		if app.save(next) != nil {
			fail(writer, 500, "配置写入失败")
			return
		}
		if proxyChanged {
			app.models = app.modelHandler()
		}
		send(true)
		return
	}
	app.mu.Unlock()
	_, key, models := app.current()
	switch route {
	case "GET keys":
		send(key)
	case "GET logs":
		app.history(writer)
	case "POST test":
		app.serveChat(writer, req)
	case "POST proxy/test":
		testProxy(writer, req)
	case "GET models", "POST models":
		if req.Method == "POST" {
			models = app.refreshModels()
		}
		models(writer, req)
	default:
		app.accountAction(writer, req, route)
	}
}

func (app *bridge) refreshModels() http.HandlerFunc {
	app.mu.Lock()
	defer app.mu.Unlock()
	app.models = app.modelHandler()
	return app.models
}
