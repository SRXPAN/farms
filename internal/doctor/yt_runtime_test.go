package doctor

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestYtRuntimeLocalDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		js        string
		node, ejs bool
		want      Status
	}{
		{"node-24.19.0", true, true, StatusOK}, {"node-21.1.1", true, true, StatusWARN},
		{"none", false, true, StatusWARN}, {"deno-2.3.0", false, true, StatusOK},
		{"deno-2.2.9", false, true, StatusWARN}, {"node-24.0.1", true, false, StatusWARN},
	} {
		d := Deps{
			LookPath: func(n string) (string, error) {
				if n == "node" && !tc.node {
					return "", errors.New("missing")
				}
				return n, nil
			},
			Run: func(_ context.Context, n string, args ...string) (string, error) {
				cmd := strings.Join(args, " ")
				if n != "yt-dlp" || strings.Contains(cmd, "http") || strings.Contains(cmd, "--js-runtimes node") != tc.node || !strings.Contains(cmd, "--ignore-config") {
					t.Fatal(n, args)
				}
				out := "private configuration\n[debug] JS runtimes: " + tc.js + "\n"
				if tc.ejs {
					out += "[debug] Optional libraries: yt_dlp_ejs-0.9.0"
				}
				return out, nil
			},
		}
		if c := checkYtRuntime(context.Background(), d); c.Status != tc.want || c.Required || strings.Contains(c.Detail, "private") {
			t.Fatal(tc, c)
		}
	}
}
