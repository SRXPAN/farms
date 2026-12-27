package feeds

import (
	"errors"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// ResearchTransport checks each hop with allow in addition to the public-address dialer and redirect limit.
func ResearchTransport(base http.RoundTripper, allow func(host string) bool, agent string, api bool) http.RoundTripper {
	if base == nil {
		base = newSafeTransport()
	}
	return researchRoundTrip(func(r *http.Request) (*http.Response, error) {
		u := r.URL
		if u.Scheme != "https" || !allow(strings.ToLower(u.Host)) || u.User != nil || (!api && (u.RawQuery != "" || u.ForceQuery)) || (api && u.Path != "/w/api.php") {
			return nil, errors.New("адресу джерела відхилено")
		}
		if agent != "" {
			r.Header.Set("User-Agent", agent)
		}
		res, err := base.RoundTrip(r)
		if err != nil {
			return nil, err
		}
		if res.StatusCode >= 200 && res.StatusCode < 300 {
			typ, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
			if api && typ != "application/json" || !api && typ != "text/html" && typ != "application/xhtml+xml" {
				res.Body.Close()
				return nil, errors.New("непідтримуваний формат відповіді")
			}
		}
		return res, nil
	})
}

type researchRoundTrip func(*http.Request) (*http.Response, error)

func (f researchRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Different hosts of the same publisher do not count as independent coverage.
func DifferentSites(a, b string) bool { return articleSite(a) != articleSite(b) }

// Site is the registered domain of a host.
func Site(host string) string { return articleSite(host) }

var trackingParam = regexp.MustCompile(`^(?i)(utm_[a-z_]+|fbclid|gclid|yclid|igshid|mc_cid|mc_eid|cmpid|ref_src)$`)

// ResearchURL returns the canonical address: https, without tracking marks and the page anchor. Any other
// parameter may be an access key, so such an address is refused and never stored.
func ResearchURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err == nil && u.RawQuery != "" {
		marks := true
		for key := range u.Query() {
			marks = marks && trackingParam.MatchString(key)
		}
		if marks && !strings.Contains(u.RawQuery, ";") {
			u.RawQuery = ""
		}
	}
	if err != nil || u.Scheme != "https" || u.Port() != "" || u.RawQuery != "" || u.ForceQuery || u.User != nil || len(raw) > 1024 || !strings.Contains(u.Host, ".") || strings.ContainsAny(u.Path, "?@=;\\") {
		return nil, errors.New("потрібне публічне HTTPS-посилання без параметрів, ключів і паролів")
	}
	if strings.Contains(u.Host, ":") || strings.HasSuffix(u.Host, ".") {
		return nil, errors.New("вкажіть пряму адресу статті")
	}
	u.Fragment = ""
	u.RawFragment = ""
	u.Host = strings.ToLower(u.Host)
	return ValidateArticleURL(u.String(), []string{u.Host})
}
