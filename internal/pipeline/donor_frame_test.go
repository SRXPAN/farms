package pipeline

import "testing"

func TestDonorFrameWaitsForAPersonOnlyWithAReason(t *testing.T) {
	read := func(frame map[string]any) *donorFrame {
		f, c := readDonor(map[string]any{"video_path": "x", "frame": frame, "captions": map[string]any{"count": 3}})
		if c == nil || c.Count != 3 {
			t.Fatal(c)
		}
		return f
	}
	for name, c := range map[string]struct {
		frame map[string]any
		look  bool
	}{
		"whole picture on a drawn background": {map[string]any{"layout": "panel", "placed": []int{0, 542, 1080, 608}, "useful_pct": 32}, false},
		"camera of another author":            {map[string]any{"layout": "panel", "webcam": true}, true},
		"blur instead of a scene":             {map[string]any{"layout": "blur_fill", "problem": "x"}, true},
	} {
		if hint, look := read(c.frame).hint(); look != c.look || look && hint.Detail == "" {
			t.Errorf("%s: %v %+v", name, look, hint)
		}
	}
	f, c := readDonor(map[string]any{"video_path": "x"}) // an adapter from before this check
	if _, look := f.hint(); look || c != nil {
		t.Fatal("nothing is known, so nothing is claimed")
	}
}
