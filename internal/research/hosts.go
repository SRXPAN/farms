package research

import (
	"net/mail"
	"slices"
	"strings"

	"farms/internal/feeds"
)

// ParseHosts reads the owner's list of trusted sites. A whole public zone (com.ua) or a path is refused:
// it would trust strangers.
func ParseHosts(raw string) (hosts, bad []string) {
	for _, item := range strings.FieldsFunc(strings.ToLower(raw), func(r rune) bool { return strings.ContainsRune(", ;\t\r\n", r) }) {
		host := strings.TrimSuffix(strings.TrimPrefix(item, "https://"), "/")
		_, err := feeds.ResearchURL("https://" + host)
		if err != nil || strings.Contains(host, "/") || feeds.Site("x."+host) == "x."+host {
			bad = append(bad, item)
		} else if !slices.Contains(hosts, host) {
			hosts = append(hosts, host)
		}
	}
	return hosts, bad
}

// SearchAgent is the client name the rules of Wikimedia ask for. Without a contact the search is off.
func SearchAgent(contact string) string {
	contact = strings.TrimSpace(contact)
	if addr, err := mail.ParseAddress(contact); err == nil && addr.Address == contact {
		return "FrankensteinFactory/1.0 (mailto:" + addr.Address + ")"
	}
	return ""
}
