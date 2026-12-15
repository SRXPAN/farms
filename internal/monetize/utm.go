package monetize

import (
	"errors"
	"net/url"
	"strings"
	"unicode"
)

const sourceKey = "utm_source"

// Slug turns a topic into a campaign label, keeping letters of any alphabet.
func Slug(text string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}), "-")
}

// OfferURL tags the brand offer. Existing parameters keep their order and encoding, because
// affiliate links may carry macros such as {clickid}.
func OfferURL(raw, platform, campaign, content string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("offer_url має бути адресою http(s) без логіна")
	}
	query := withoutKeys(u.RawQuery, sourceKey, "utm_campaign", "utm_content")
	for _, kv := range [][2]string{{sourceKey, platform}, {"utm_campaign", campaign}, {"utm_content", content}} {
		query = append(query, kv[0]+"="+url.QueryEscape(kv[1]))
	}
	u.RawQuery = strings.Join(query, "&")
	return u.String(), nil
}

// ForPlatform points a tagged link at the platform of one publication. Links without our tag,
// created before the rotation existed, stay unchanged.
func ForPlatform(tagged, platform string) string {
	u, err := url.Parse(tagged)
	if err != nil || platform == "" {
		return tagged
	}
	parts := strings.Split(u.RawQuery, "&")
	for i, part := range parts {
		if strings.HasPrefix(part, sourceKey+"=") {
			parts[i] = sourceKey + "=" + url.QueryEscape(platform)
			u.RawQuery = strings.Join(parts, "&")
			return u.String()
		}
	}
	return tagged
}

func withoutKeys(query string, keys ...string) []string {
	var keep []string
next:
	for _, part := range strings.Split(query, "&") {
		if part == "" {
			continue
		}
		for _, key := range keys {
			if name, _, _ := strings.Cut(part, "="); name == key {
				continue next
			}
		}
		keep = append(keep, part)
	}
	return keep
}
