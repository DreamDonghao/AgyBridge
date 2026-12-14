package agy

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Account struct {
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
	account *Account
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

func (account *Account) CancelLogin() {
	account.mu.Lock()
	defer account.mu.Unlock()
	if account.flow != nil {
		account.flow.cancel()
		account.flow = nil
	}
	account.state = ""
}

func (auth *Account) StartLogin(proxy Proxy, onSuccess func()) error {
	auth.mu.Lock()
	defer auth.mu.Unlock()
	if auth.flow != nil {
		return errors.New("已有授权任务，请先取消")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	cmd := proxy.Command(ctx, "login", "--no-browser")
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
			onSuccess()
		}
	}()
	return nil
}

func (auth *Account) Submit(code string) bool {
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

func (auth *Account) Status() (string, string) {
	auth.mu.Lock()
	defer auth.mu.Unlock()
	if auth.flow != nil {
		return auth.state, auth.flow.link
	}
	return auth.state, ""
}
