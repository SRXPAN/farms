package runner

import "strings"

// utf8Env forces UTF-8 stdio for every adapter. On Windows a piped Python process otherwise reads
// stdin and writes stdout in the ANSI code page (cp1251), which garbles Ukrainian step_label/
// error_reason in the live log and corrupts Cyrillic payloads such as hook_text.
var utf8Env = [][2]string{{"PYTHONUTF8", "1"}, {"PYTHONIOENCODING", "utf-8"}}

// withUTF8 returns env with the UTF-8 variables set, overriding any inherited value.
func withUTF8(env []string) []string {
	out := make([]string, 0, len(env)+len(utf8Env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		forced := false
		for _, f := range utf8Env {
			if strings.EqualFold(k, f[0]) {
				forced = true
				break
			}
		}
		if !forced {
			out = append(out, kv)
		}
	}
	for _, f := range utf8Env {
		out = append(out, f[0]+"="+f[1])
	}
	return out
}
