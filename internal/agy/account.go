package agy

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
)

func (proxy Proxy) Status(ctx context.Context) (bool, string, error) {
	version, _ := proxy.Command(ctx, "--version").Output()
	err := proxy.Command(ctx, "login", "--status").Run()
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return false, "", err
	}
	return err == nil, strings.TrimSpace(string(version)), nil
}

func (proxy Proxy) Logout(ctx context.Context) error { return proxy.Command(ctx, "logout").Run() }

func (proxy Proxy) Usage(ctx context.Context) ([][]string, error) {
	output, err := proxy.Command(ctx, "usage", "--json").Output()
	if err != nil {
		return nil, err
	}
	var result struct{ Status, Response string }
	if json.Unmarshal(output, &result) != nil || result.Status != "SUCCESS" {
		return nil, errors.New("invalid AGY usage response")
	}
	items := [][]string{}
	for _, line := range strings.Split(result.Response, "\n") {
		parts := strings.Split(strings.TrimSuffix(line, "\r"), "\t")
		if len(parts) >= 3 && strings.HasSuffix(parts[2], "%") {
			items = append(items, parts)
		}
	}
	return items, nil
}
