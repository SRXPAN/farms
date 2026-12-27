package doctor

import (
	"fmt"

	"farms/internal/config"
	"farms/internal/research"
)

// checkResearch reads the settings of the topic research. It sends nothing.
func checkResearch(c config.Config) Check {
	out := Check{Name: "research", Status: StatusSKIP, Detail: "довірені сайти не задано (опціонально)"}
	total := 0
	for _, key := range []string{"RESEARCH_PRIMARY", "RESEARCH_NEWS", "RESEARCH_DOMAINS"} {
		raw, _ := c.LookupSecret(key)
		hosts, bad := research.ParseHosts(raw)
		total += len(hosts)
		if len(bad) > 0 {
			return Check{Name: out.Name, Status: StatusWARN, Detail: "сайти для дослідження: вкажіть лише адреси сайтів через кому, без шляхів і зон на зразок com.ua"}
		}
	}
	contact, set := c.LookupSecret("RESEARCH_CONTACT")
	switch {
	case set && research.SearchAgent(contact) == "":
		out.Status, out.Detail = StatusWARN, "контакт для пошуку MediaWiki має бути адресою пошти (значення приховано)"
	case total > 0 && set:
		out.Status, out.Detail = StatusOK, fmt.Sprintf("довірених сайтів: %d, пошук MediaWiki дозволено", total)
	case total > 0:
		out.Status, out.Detail = StatusOK, fmt.Sprintf("довірених сайтів: %d, пошук MediaWiki вимкнено", total)
	case set:
		out.Status, out.Detail = StatusWARN, "пошук MediaWiki веде до першоджерел, додайте довірені сайти"
	}
	return out
}
