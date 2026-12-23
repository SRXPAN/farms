package doctor

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Read only supported runtime IDs. Never expose the verbose diagnostic log
// (it may contain local paths, environment or proxy configuration).
var jsVersion = regexp.MustCompile(`\b(node|deno)-(\d+)\.(\d+)\.\d+\b`)
var jsBundle = regexp.MustCompile(`\byt_dlp_ejs-\d+\.\d+\.\d+\b`)

func checkYtRuntime(ctx context.Context, d Deps) Check {
	c := Check{Name: "yt-dlp:js", Status: StatusWARN}
	if _, err := d.LookPath("yt-dlp"); err != nil {
		c.Status, c.Detail = StatusSKIP, "Спочатку встановіть yt-dlp"
		return c
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// This local listing initializes yt-dlp's JS providers and exits without
	// extracting a URL, opening a connection or reading user configuration.
	args := []string{"--ignore-config", "--no-cache-dir", "--verbose", "--simulate", "--list-impersonate-targets"}
	if _, err := d.LookPath("node"); err == nil {
		args = append(args, "--js-runtimes", "node")
	}
	out, err := d.Run(ctx, "yt-dlp", args...)
	if err != nil {
		c.Detail = "Не вдалося перевірити JS, оновіть yt-dlp"
		return c
	}
	var available []string
	for _, line := range strings.Split(out, "\n") {
		_, raw, found := strings.Cut(line, "JS runtimes:")
		if !found {
			continue
		}
		for _, m := range jsVersion.FindAllStringSubmatch(raw, -1) {
			major, _ := strconv.Atoi(m[2])
			minor, _ := strconv.Atoi(m[3])
			if (m[1] == "node" && major >= 22) || (m[1] == "deno" && (major > 2 || major == 2 && minor >= 3)) {
				available = append(available, m[0])
			}
		}
	}
	if len(available) == 0 {
		c.Detail = "yt-dlp не бачить Node ≥22 або Deno ≥2.3 у PATH"
		return c
	}
	bundle := jsBundle.FindString(out)
	if bundle == "" {
		c.Detail = "yt-dlp не підтвердив наявність EJS, перевірте комплект"
		return c
	}
	c.Status, c.Detail = StatusOK, strings.Join(available, ", ")+" · "+bundle
	return c
}
