package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

type account struct {
	mu    sync.Mutex
	flow  *loginFlow
	state string
}

type loginFlow struct {
	cancel    context.CancelFunc
	input     io.WriteCloser
	link      string
	buffer    string
	submitted bool
}

var googleLink = regexp.MustCompile(`https://accounts\.google\.com/[^\s\x1b<>"']+[\s\x1b<>"']`)

type loginOutput struct {
	account *account
	flow    *loginFlow
}

func (out loginOutput) Write(data []byte) (int, error) {
	out.account.mu.Lock()
	defer out.account.mu.Unlock()
	flow := out.flow
	if flow.link == "" && len(flow.buffer) < 65536 && !flow.submitted {
		flow.buffer += string(data)
		if link := googleLink.FindString(flow.buffer); link != "" {
			flow.link = link[:len(link)-1]
			flow.buffer = ""
			out.account.state = "waiting"
		}
	}
	return len(data), nil
}

func (account *account) cancelLogin() {
	account.mu.Lock()
	defer account.mu.Unlock()
	if account.flow != nil {
		account.flow.cancel()
		account.flow = nil
	}
	account.state = ""
}

func (app *bridge) startLogin() error {
	auth := &app.account
	auth.mu.Lock()
	defer auth.mu.Unlock()
	if auth.flow != nil {
		return errors.New("已有授权任务，请先取消")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	cfg, _, _ := app.current()
	cmd := cfg.Proxy.command(ctx, "login", "--no-browser")
	cmd.WaitDelay = 2 * time.Second
	input, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return err
	}
	flow := &loginFlow{cancel: cancel, input: input}
	output := loginOutput{auth, flow}
	cmd.Stdout, cmd.Stderr = output, output
	if err := cmd.Start(); err != nil {
		cancel()
		input.Close()
		return err
	}
	auth.flow, auth.state = flow, "starting"
	go func() {
		defer cancel()
		err := cmd.Wait()
		auth.mu.Lock()
		defer auth.mu.Unlock()
		if auth.flow != flow {
			return
		}
		auth.flow = nil
		auth.state = "failed"
		if err == nil {
			auth.state = "done"
			app.refreshModels()
		}
	}()
	return nil
}

func (auth *account) submit(code string) bool {
	if code == "" || len(code) > 4096 || strings.ContainsAny(code, "\r\n") {
		return false
	}
	auth.mu.Lock()
	flow := auth.flow
	if flow == nil || flow.link == "" || flow.submitted {
		auth.mu.Unlock()
		return false
	}
	flow.submitted = true
	flow.link = ""
	auth.state = "verifying"
	auth.mu.Unlock()
	_, err := io.WriteString(flow.input, code+"\n")
	flow.input.Close()
	return err == nil
}

func (app *bridge) accountAction(writer http.ResponseWriter, req *http.Request, route string) {
	cfg, _, _ := app.current()
	auth := &app.account
	ctx, cancel := context.WithTimeout(req.Context(), 30*time.Second)
	defer cancel()
	send := func(value any) { json.NewEncoder(writer).Encode(value) }
	switch route {
	case "GET agy/status":
		version, _ := cfg.Proxy.command(ctx, "--version").Output()
		err := cfg.Proxy.command(ctx, "login", "--status").Run()
		var exit *exec.ExitError
		if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
			fail(writer, 502, "无法检查 AGY 登录状态")
			return
		}
		send(map[string]any{"online": err == nil, "version": strings.TrimSpace(string(version))})
	case "POST agy/login":
		if err := app.startLogin(); err != nil {
			fail(writer, 409, "无法启动 AGY 授权，请检查 CLI 或取消已有任务")
			return
		}
		send(true)
	case "GET agy/login":
		auth.mu.Lock()
		state, link := auth.state, ""
		if auth.flow != nil {
			link = auth.flow.link
		}
		auth.mu.Unlock()
		send(map[string]string{"state": state, "url": link})
	case "POST agy/authorize":
		var data struct{ Code string }
		if json.NewDecoder(req.Body).Decode(&data) != nil || !auth.submit(strings.TrimSpace(data.Code)) {
			fail(writer, 400, "授权码无效或授权已过期")
			return
		}
		send(true)
	case "POST agy/cancel":
		auth.cancelLogin()
		send(true)
	case "POST agy/logout":
		auth.cancelLogin()
		if cfg.Proxy.command(ctx, "logout").Run() != nil {
			fail(writer, 502, "AGY 退出失败")
			return
		}
		app.refreshModels()
		send(true)
	case "GET agy/usage":
		output, err := cfg.Proxy.command(ctx, "usage", "--json").Output()
		var result struct{ Status, Response string }
		if err != nil || json.Unmarshal(output, &result) != nil || result.Status != "SUCCESS" {
			fail(writer, 502, "无法获取额度，请检查登录状态")
			return
		}
		items := [][]string{}
		for _, line := range strings.Split(result.Response, "\n") {
			parts := strings.Split(strings.TrimSuffix(line, "\r"), "\t")
			if len(parts) >= 3 && strings.HasSuffix(parts[2], "%") {
				items = append(items, parts)
			}
		}
		if len(items) == 0 {
			fail(writer, 502, "当前账号暂无可识别的额度数据")
			return
		}
		send(items)
	default:
		fail(writer, 404, "Unknown endpoint")
	}
}
