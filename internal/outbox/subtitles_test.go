package outbox

import (
	"strings"
	"testing"
)

const sampleASS = `[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 1,0:00:00.00,0:00:03.50,Hook,,0,0,0,,The city changes
Dialogue: 0,0:00:00.20,0:00:01.95,Default,,0,0,0,,{\kf40}Every {\kf35}street {\kf50}tells
Dialogue: 0,0:00:01.90,0:00:03.10,Default,,0,0,0,,{\kf60}a {\kf30}story.
Dialogue: 0,0:01:02.00,0:01:04.25,Default,,0,0,0,,{\kf90}Bye\Nnow
`

// The text, the first and last cue times match the ASS speech; the hook title is not speech and
// cues never overlap.
func TestSpeechCaptionsFromASS(t *testing.T) {
	srt := SRT(sampleASS, 0)
	want := "1\n00:00:00,200 --> 00:00:01,900\nEvery street tells\n\n" +
		"2\n00:00:01,900 --> 00:00:03,100\na story.\n\n" +
		"3\n00:01:02,000 --> 00:01:04,250\nBye now\n\n"
	if srt != want {
		t.Fatalf("srt:\n%s", srt)
	}
	vtt := VTT(sampleASS, 0)
	if !strings.HasPrefix(vtt, "WEBVTT\n\n00:00:00.200 --> 00:00:01.900\nEvery street tells") || strings.Contains(vtt, "city") {
		t.Fatalf("vtt:\n%s", vtt)
	}
	if SRT("[Events]\n", 0) != "" || VTT("", 0) != "" {
		t.Fatal("no speech gives no file")
	}
	cut := SRT(sampleASS, 63)
	if !strings.Contains(cut, "00:01:02,000 --> 00:01:03,000") || strings.Contains(SRT(sampleASS, 40), "Bye") || strings.ContainsAny(cut, `{}\`) {
		t.Fatalf("a cue must end with the video:\n%s", cut)
	}
	twice := "Dialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,One\nDialogue: 0,0:00:01.00,0:00:03.00,Default,,0,0,0,,two\n"
	if got := SRT(twice, 0); got != "1\n00:00:01,000 --> 00:00:03,000\nOne two\n\n" {
		t.Fatalf("two lines at once: %q", got)
	}
}
