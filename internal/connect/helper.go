package connect

import (
	"context"
	"encoding/json"
	"strings"

	"farms/internal/config"
)

// helperAddress is where the helper for YouTube listens unless its owner chose another port.
const helperAddress = "http://127.0.0.1:4416"

func (p Prober) ping(ctx context.Context, address string) (version string) {
	var pong struct {
		Version string `json:"version"`
	}
	got, ok := p.ask(ctx, "GET", strings.TrimRight(address, "/")+"/ping", nil, nil)
	if !ok || got.status != 200 || json.Unmarshal(got.body, &pong) != nil {
		return ""
	}
	return pong.Version
}

// Helper looks for the running helper for YouTube. It never asks an address outside of this computer.
func (p Prober) Helper(ctx context.Context, _ config.Config) ([]Option, Result, map[string]string) {
	version := p.ping(ctx, helperAddress)
	if version == "" {
		return nil, Result{Kind: Setting, Detail: "На цьому комп’ютері помічник не відповідає. Запустіть його і повторіть"}, nil
	}
	return []Option{{Value: helperAddress, Label: helperAddress, Note: "Версія " + version}}, Result{Kind: OK}, nil
}

// helper tells the real helper from any other program that listens at the address.
func (p Prober) helper(ctx context.Context, c config.Config) Result {
	address, err := c.PotProviderURL()
	if err != nil || address == "" {
		return Result{Kind: Setting, Detail: "Адреса помічника має вигляд " + helperAddress}
	}
	version := p.ping(ctx, address)
	if version == "" {
		return Result{Kind: Network, Detail: "Помічник на цьому комп’ютері не відповідає. Запустіть його. Без нього завантаження працює напряму"}
	}
	return Result{Kind: OK, Detail: "Помічник працює, версія " + version}
}
