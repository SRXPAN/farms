// Package testkit answers like fal.ai on this computer. Every request that would be paid for is counted, none is sent.
package testkit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"time"
)

const Key = "fal_control_value_7c1d"

type request struct {
	id, model, state string
	in               map[string]any
	polls            int
	sent             time.Time
}

// Fal is the simulator. Its switches change the next answers.
type Fal struct {
	*httptest.Server
	mu       sync.Mutex
	list     []*request
	files    map[string][]byte
	Price    float64
	Lose     int    // take that many requests and break the connection before the answer
	Refuse   int    // answer the next submit with this code, nothing is taken
	Hold     bool   // requests stay in the queue
	Fail     string // a part of a prompt that fails with a server error
	Hidden   bool   // the history does not show the requests
	Down     bool   // every answer is 503
	Uploads  int    // pictures given
	Cancels  int    // asked to stop
	Draw     func(prompt string, seed int64) []byte
	Headers  []http.Header // of every submit
	Strange  string        // an address returned instead of the picture
	Prompts  []string
	Pictures []int // how many pictures came with every submit
}

func New() *Fal {
	f := &Fal{files: map[string][]byte{}, Price: 0.01, Draw: Plain}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

// Set changes a switch while the worker runs.
func (f *Fal) Set(change func(*Fal)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

// Taken is how many requests the provider would work on and charge for.
func (f *Fal) Taken() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.list)
}

// Active is how many requests are not over yet.
func (f *Fal) Active() (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.list {
		if r.state == "" {
			n++
		}
	}
	return n
}

// Address is what the client asks instead of a real one.
func (f *Fal) Address(real string) string {
	u, _ := url.Parse(real)
	return f.URL + "/" + u.Host + u.RequestURI()
}

func Plain(_ string, seed int64) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 768, 912))
	ink := color.RGBA{uint8(seed), uint8(seed >> 8), uint8(seed >> 16), 255}
	for i := range 768 * 912 {
		img.Set(i%768, i/768, color.RGBA{24, 214, 60, 255})
	}
	for y := 200; y < 700; y++ {
		for x := 250; x < 520; x++ {
			img.Set(x, y, ink)
		}
	}
	var out bytes.Buffer
	_ = png.Encode(&out, img)
	return out.Bytes()
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *Fal) output(r *request) map[string]any {
	seed, _ := r.in["seed"].(float64)
	name := "/files/" + r.id + ".png"
	if _, ok := f.files[name]; !ok {
		f.files[name] = f.Draw(fmt.Sprint(r.in["prompt"]), int64(seed))
	}
	link := "https://v3b.fal.media" + name
	if f.Strange != "" {
		link = f.Strange
	}
	return map[string]any{"images": []any{map[string]any{"url": link}}, "seed": int64(seed), "has_nsfw_concepts": []bool{false}}
}

func (f *Fal) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	host, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	body, _ := io.ReadAll(r.Body)
	media := strings.HasSuffix(host, "fal.media")
	if auth := r.Header.Get("Authorization"); media && auth != "" || !media && auth != "Key "+Key {
		reply(w, 401, map[string]any{"error": map[string]string{"type": "authorization_error"}})
		return
	}
	if f.Down {
		reply(w, 503, map[string]string{"detail": "down"})
		return
	}
	switch {
	case media && r.Method == "PUT":
		f.files["/"+path] = body
		f.Uploads++
		w.WriteHeader(200)
	case media:
		if raw, ok := f.files["/"+path]; ok {
			_, _ = w.Write(raw)
			return
		}
		w.WriteHeader(404)
	case host == "rest.fal.ai":
		link := fmt.Sprintf("https://v3b.fal.media/files/in/%d.png", len(f.files))
		reply(w, 200, map[string]string{"upload_url": link, "file_url": link})
	case host == "api.fal.ai" && strings.HasSuffix(path, "/pricing"):
		rows := []any{}
		for _, id := range strings.Split(r.URL.Query().Get("endpoint_id"), ",") {
			rows = append(rows, map[string]any{"endpoint_id": id, "unit_price": f.Price, "unit": "megapixels", "currency": "USD"})
		}
		reply(w, 200, map[string]any{"prices": rows})
	case host == "api.fal.ai" && strings.HasSuffix(path, "/requests/by-endpoint"):
		rows := []any{}
		for _, q := range f.list {
			if !f.Hidden && !f.Hold && q.model == r.URL.Query().Get("endpoint_id") {
				rows = append(rows, map[string]any{"request_id": q.id, "status_code": 200, "json_input": q.in, "json_output": f.output(q)})
				q.state = "done"
			}
		}
		reply(w, 200, map[string]any{"items": rows})
	case host == "queue.fal.run" && r.Method == "POST":
		f.submit(w, r, path, body)
	case host == "queue.fal.run":
		f.queue(w, r, path)
	default:
		w.WriteHeader(404)
	}
}

func (f *Fal) submit(w http.ResponseWriter, r *http.Request, model string, body []byte) {
	if f.Refuse > 0 {
		code := f.Refuse
		f.Refuse = 0
		reply(w, code, map[string]string{"detail": "refused"})
		return
	}
	q := &request{id: fmt.Sprintf("req-%04d", len(f.list)+1), model: model, sent: time.Now()}
	_ = json.Unmarshal(body, &q.in)
	f.list, f.Headers, f.Prompts = append(f.list, q), append(f.Headers, r.Header.Clone()), append(f.Prompts, fmt.Sprint(q.in["prompt"]))
	images, _ := q.in["image_urls"].([]any)
	f.Pictures = append(f.Pictures, len(images))
	if f.Lose > 0 {
		f.Lose--
		if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
			_ = c.Close()
		}
		return
	}
	base := "https://queue.fal.run/fal-ai/flux-2/requests/" + q.id
	reply(w, 200, map[string]any{"request_id": q.id, "status_url": base + "/status", "response_url": base, "cancel_url": base + "/cancel", "queue_position": 0})
}

func (f *Fal) queue(w http.ResponseWriter, r *http.Request, path string) {
	_, rest, _ := strings.Cut(path, "/requests/")
	id, what, _ := strings.Cut(rest, "/")
	for _, q := range f.list {
		if q.id != id {
			continue
		}
		switch what {
		case "cancel":
			f.Cancels++
			if q.state != "" {
				reply(w, 400, map[string]string{"status": "ALREADY_COMPLETED"})
				return
			}
			q.state = "client_cancelled"
			reply(w, 202, map[string]string{"status": "CANCELLATION_REQUESTED"})
		case "status":
			q.polls++
			if q.state == "" && !f.Hold && q.polls > 1 {
				if q.state = "done"; f.Fail != "" && strings.Contains(fmt.Sprint(q.in["prompt"]), f.Fail) {
					q.state = "runner_server_error"
				}
			}
			switch q.state {
			case "":
				reply(w, 202, map[string]any{"status": "IN_PROGRESS"})
			case "done":
				reply(w, 200, map[string]any{"status": "COMPLETED"})
			default:
				reply(w, 200, map[string]any{"status": "COMPLETED", "error": "stopped", "error_type": q.state})
			}
		default:
			reply(w, 200, f.output(q))
		}
		return
	}
	reply(w, 404, map[string]string{"detail": "unknown"})
}
