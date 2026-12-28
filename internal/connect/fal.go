package connect

import (
	"context"
	"net/url"

	"farms/internal/config"
)

// fal asks the price of a megapixel: the question is free, orders nothing and is answered only to a valid key.
func (p Prober) fal(ctx context.Context, c config.Config) Result {
	address := "https://api.fal.ai/v1/models/pricing?endpoint_id=fal-ai%2Fflux-2%2Fklein%2F4b"
	base, err := c.FalAPI()
	if err != nil {
		return Result{Kind: Setting, Detail: err.Error()}
	}
	if base != "" {
		u, _ := url.Parse(address)
		address = base + "/" + u.Host + u.RequestURI()
	}
	got, ok := p.ask(ctx, "GET", address, map[string]string{"Authorization": "Key " + c.Value("FAL_API_KEY")}, nil)
	if !ok {
		return offline("fal.ai")
	}
	if got.status != 200 {
		return byStatus("fal.ai", got.status)
	}
	return Result{Kind: OK, Detail: "fal.ai приймає ключ. Баланс видно лише в кабінеті fal.ai"}
}
