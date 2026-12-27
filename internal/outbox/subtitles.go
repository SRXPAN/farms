package outbox

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Speech captions for editors and platforms that take SRT/VTT (OSS #14). Only the spoken lines
// (style Default) are kept: the on-screen hook title and karaoke effects stay in subs.ass.
var assTag = regexp.MustCompile(`\{[^}]*\}`)

type cue struct {
	start, end int // milliseconds
	text       string
}

// assTime parses H:MM:SS.CC.
func assTime(s string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 3 {
		return 0, false
	}
	h, e1 := strconv.Atoi(parts[0])
	m, e2 := strconv.Atoi(parts[1])
	sec, e3 := strconv.ParseFloat(parts[2], 64)
	if e1 != nil || e2 != nil || e3 != nil {
		return 0, false
	}
	return (h*3600+m*60)*1000 + int(sec*1000+0.5), true
}

// speechCues reads Dialogue lines of style Default in time order, without overlaps and inside the video.
// A length of 0 is unknown and bounds nothing.
func speechCues(ass string, seconds float64) []cue {
	limit := int(seconds * 1000)
	var out []cue
	for _, line := range strings.Split(ass, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Dialogue:") {
			continue
		}
		f := strings.SplitN(strings.TrimPrefix(line, "Dialogue:"), ",", 10)
		if len(f) != 10 || strings.TrimSpace(f[3]) != "Default" {
			continue
		}
		start, ok1 := assTime(f[1])
		end, ok2 := assTime(f[2])
		text := strings.Join(strings.Fields(strings.ReplaceAll(assTag.ReplaceAllString(f[9], ""), `\N`, " ")), " ")
		if limit > 0 {
			end = min(end, limit)
		}
		if !ok1 || !ok2 || end <= start || text == "" {
			continue
		}
		if n := len(out); n > 0 && start < out[n-1].end {
			if start <= out[n-1].start { // two lines at once stay one cue
				out[n-1].text, out[n-1].end = out[n-1].text+" "+text, max(end, out[n-1].end)
				continue
			}
			out[n-1].end = start // a cue never overlaps the next one
		}
		out = append(out, cue{start, end, text})
	}
	return out
}

func stamp(ms int, sep string) string {
	return fmt.Sprintf("%02d:%02d:%02d%s%03d", ms/3600000, ms/60000%60, ms/1000%60, sep, ms%1000)
}

// SRT renders speech cues of an ASS script; "" when there is no speech.
func SRT(ass string, seconds float64) string {
	var b strings.Builder
	for i, c := range speechCues(ass, seconds) {
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, stamp(c.start, ","), stamp(c.end, ","), c.text)
	}
	return b.String()
}

// VTT renders the same cues as WebVTT; "" when there is no speech.
func VTT(ass string, seconds float64) string {
	cues := speechCues(ass, seconds)
	if len(cues) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, c := range cues {
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", stamp(c.start, "."), stamp(c.end, "."), c.text)
	}
	return b.String()
}

// Line is one caption as the viewer reads it.
type Line struct {
	StartMs, EndMs int
	Text           string
}

// Lines lists the captions of the voice in time order.
func Lines(ass string) (out []Line) {
	for _, c := range speechCues(ass, 0) {
		out = append(out, Line{c.start, c.end, c.text})
	}
	return out
}

// Spoken joins the captions of the voice into one text.
func Spoken(ass string) string {
	var out []string
	for _, c := range Lines(ass) {
		out = append(out, c.Text)
	}
	return strings.Join(out, " ")
}
