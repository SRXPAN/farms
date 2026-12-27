package pipeline

import (
	"encoding/json"

	"farms/internal/qc"
)

// donorFrame is how the renderer has put a donor clip into the vertical frame.
type donorFrame struct {
	Layout  string `json:"layout"`           // whole | crop | panel, or blur_fill when it could not be judged
	Used    []int  `json:"used,omitempty"`   // the shown part of the source in thousandths
	Placed  []int  `json:"placed,omitempty"` // x, y, w, h of the whole source on the screen
	Useful  int    `json:"useful_pct"`       // share of the screen the clip takes
	Webcam  bool   `json:"webcam,omitempty"` // a small face stays in one corner
	Problem string `json:"problem,omitempty"`
}

// readDonor takes the measured frame and subtitles of a finished clip. An older adapter reports neither.
func readDonor(data map[string]any) (*donorFrame, *captionReport) {
	var out struct {
		Frame    *donorFrame    `json:"frame"`
		Captions *captionReport `json:"captions"`
	}
	raw, _ := json.Marshal(data)
	if json.Unmarshal(raw, &out) != nil {
		return nil, nil
	}
	return out.Frame, out.Captions
}

// hint reports whether a person has to look before the video is approved.
func (f *donorFrame) hint() (qc.Check, bool) {
	if f == nil {
		return qc.Check{}, false
	}
	c := qc.Check{Name: "donor_frame"}
	switch {
	case f.Webcam:
		c.Detail = "у кутку схоже на вебкамеру іншого автора, перегляньте ролик"
	case f.Layout == "blur_fill":
		c.Detail = "кадр не оцінено, довкола відео розмите тло"
	default:
		return c, false
	}
	return c, true
}
