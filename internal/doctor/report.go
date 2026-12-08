package doctor

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"
)

// HasFailures reports whether any diagnostic check ended in FAIL.
func HasFailures(checks []Check) bool {
	for _, c := range checks {
		if c.Status == StatusFAIL {
			return true
		}
	}
	return false
}

// WriteTable formats diagnostic checks as an aligned human-readable table.
func WriteTable(w io.Writer, checks []Check) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "СТАТУС\tКОМПОНЕНТ\tДЕТАЛІ"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(tw, "------\t---------\t------"); err != nil {
		return err
	}

	var okCount, warnCount, failCount, skipCount int
	for _, c := range checks {
		switch c.Status {
		case StatusOK:
			okCount++
		case StatusWARN:
			warnCount++
		case StatusFAIL:
			failCount++
		case StatusSKIP:
			skipCount++
		}
		icon := statusIcon(c.Status)
		if _, err := fmt.Fprintf(tw, "%s %s\t%s\t%s\n", icon, c.Status, c.Name, c.Detail); err != nil {
			return err
		}
	}
	if err := tw.Flush(); err != nil {
		return err
	}

	_, err := fmt.Fprintf(w, "\nПідсумок: OK=%d, WARN=%d, FAIL=%d, SKIP=%d\n", okCount, warnCount, failCount, skipCount)
	return err
}

// WriteJSON encodes checks and summary counts as formatted JSON.
func WriteJSON(w io.Writer, checks []Check) error {
	var okCount, warnCount, failCount, skipCount int
	for _, c := range checks {
		switch c.Status {
		case StatusOK:
			okCount++
		case StatusWARN:
			warnCount++
		case StatusFAIL:
			failCount++
		case StatusSKIP:
			skipCount++
		}
	}

	payload := struct {
		HasFailures bool           `json:"has_failures"`
		Summary     map[string]int `json:"summary"`
		Checks      []Check        `json:"checks"`
	}{
		HasFailures: failCount > 0,
		Summary: map[string]int{
			"ok":   okCount,
			"warn": warnCount,
			"fail": failCount,
			"skip": skipCount,
		},
		Checks: checks,
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(payload)
}

func statusIcon(s Status) string {
	switch s {
	case StatusOK:
		return "[+]"
	case StatusWARN:
		return "[!]"
	case StatusFAIL:
		return "[x]"
	case StatusSKIP:
		return "[-]"
	default:
		return "[?]"
	}
}
