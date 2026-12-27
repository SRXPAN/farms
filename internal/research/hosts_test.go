package research

import (
	"strings"
	"testing"
)

func TestTrustedSites(t *testing.T) {
	hosts, bad := ParseHosts("City.example.org, https://news.example.com/ ;www.gov.example\ncity.example.org")
	if strings.Join(hosts, " ") != "city.example.org news.example.com www.gov.example" || len(bad) != 0 {
		t.Fatal(hosts, bad)
	}
	for _, raw := range []string{"com.ua", "org", "127.0.0.1", "city.example.org/news", "localhost", "user:pass@city.example.org", "city.example.org:8080", "http://city.example.org"} {
		if hosts, bad := ParseHosts(raw); len(hosts) != 0 || len(bad) != 1 {
			t.Error(raw, hosts)
		}
	}
	if !listed([]string{"www.city.example.org"}, "city.example.org") || !listed([]string{"example.org"}, "a.example.org") || listed([]string{"example.org"}, "badexample.org") {
		t.Fatal("the list matches a foreign site")
	}
	if SearchAgent("owner@example.com") == "" || SearchAgent("owner") != "" || SearchAgent("Owner <o@example.com>") != "" || SearchAgent("") != "" {
		t.Fatal("contact")
	}
}
