package agy

import (
	"context"
	"errors"
	"strings"
)

type Model struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

func (proxy Proxy) ListModels(ctx context.Context) ([]Model, error) {
	output, err := proxy.Command(ctx, "models").Output()
	if err != nil {
		return nil, err
	}
	var models []Model
	seen := make(map[string]bool)
	for _, line := range strings.Split(string(output), "\n") {
		id, _, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if ok && id != "" && !seen[id] && !strings.Contains(id, " ") {
			models = append(models, Model{ID: id, Object: "model", OwnedBy: "agy"})
			seen[id] = true
		}
	}
	if len(models) == 0 {
		return nil, errors.New("no models returned")
	}
	return models, nil
}
