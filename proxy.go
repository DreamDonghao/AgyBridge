package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type proxyConfig struct {
	Mode string
	URL  string
}

func (proxy proxyConfig) valid() bool {
	switch proxy.Mode {
	case "", "direct":
		return proxy.URL == ""
	case "custom":
		addr, err := url.Parse(proxy.URL)
		if err != nil || addr.Hostname() == "" || addr.User != nil || addr.Path != "" && addr.Path != "/" ||
			addr.RawQuery != "" || addr.ForceQuery || strings.Contains(proxy.URL, "#") {
			return false
		}
		port, err := strconv.Atoi(addr.Port())
		return err == nil && port > 0 && port <= 65535 &&
			(addr.Scheme == "http" || addr.Scheme == "https" || addr.Scheme == "socks5")
	default:
		return false
	}
}

func (proxy proxyConfig) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "agy", args...)
	if proxy.Mode == "" {
		return cmd
	}
	env := os.Environ()
	cmd.Env = make([]string, 0, len(env)+8)
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(name) {
		case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "GRPC_PROXY", "NO_GRPC_PROXY":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	if proxy.Mode == "custom" {
		for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
			cmd.Env = append(cmd.Env, name+"="+proxy.URL, strings.ToLower(name)+"="+proxy.URL)
		}
		const local = "localhost,127.0.0.1,::1"
		cmd.Env = append(cmd.Env, "NO_PROXY="+local, "no_proxy="+local)
	}
	return cmd
}

func testProxy(writer http.ResponseWriter, req *http.Request) {
	var proxy proxyConfig
	if json.NewDecoder(req.Body).Decode(&proxy) != nil || !proxy.valid() {
		fail(writer, 400, "请提供含协议和端口的代理地址，不要包含账号或密码")
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 30*time.Second)
	defer cancel()
	start := time.Now()
	models, err := proxy.listModels(ctx)
	if ctx.Err() != nil {
		fail(writer, 504, "AGY 查询超时，请检查代理地址和网络")
	} else if err != nil {
		fail(writer, 502, "AGY 无法获取模型列表，请检查代理、网络和账号登录状态")
	} else {
		json.NewEncoder(writer).Encode(map[string]int64{"count": int64(len(models)), "ms": time.Since(start).Milliseconds()})
	}
}
