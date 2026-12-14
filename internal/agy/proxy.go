package agy

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type Proxy struct {
	Mode string
	URL  string
}

func (proxy Proxy) Valid() bool {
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

func (proxy Proxy) Command(ctx context.Context, args ...string) *exec.Cmd {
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
