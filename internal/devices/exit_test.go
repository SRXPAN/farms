package devices

import (
	"farms/internal/config"
	"farms/internal/db"
	"testing"
)

func TestGatewayExitCountry(t *testing.T) {
	for _, tc := range []struct {
		trace string
		ok    bool
	}{
		{"ip=8.8.8.8\nloc=GB\n", true}, {"loc=GB\nip=2001:4860:4860::8888", true},
		{"ip=8.8.8.8\nloc=DE", false}, {"ip=10.0.1.1\nloc=GB", false}, {"loc=GB", false},
	} {
		_, err := verifyRegion(tc.trace, "UK")
		if (err == nil) != tc.ok {
			t.Fatal(tc, err)
		}
	}
}
func TestGatewayHonorsEnrolledPorts(t *testing.T) {
	cfg := config.Config{Extras: map[string]string{"PROXY_A": "http://example.org:8080", "PROXY_B": "http://example.org:8081"}}
	ds := []db.AndroidDevice{{ID: "B", ProxyEnvKey: "PROXY_B"}, {ID: "A", ProxyEnvKey: "PROXY_A", WiFiProxyPort: 18100}}
	plan, err := BuildSingBoxConfig(t.TempDir(), cfg, ds)
	if err != nil || plan.Routes[0].ListenPort != 18101 || plan.Routes[1].ListenPort != 18100 {
		t.Fatal(plan.Routes, err)
	}
	ds[0].WiFiProxyPort = 18100
	if _, err = BuildSingBoxConfig(t.TempDir(), cfg, ds); err == nil {
		t.Fatal("conflicting port accepted")
	}
}
