package cloudart

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"time"
)

// The provider: fal.ai, a queue of ready models. No server is rented, so there is none to be left running: a request
// either waits, works for a few seconds or is over. Official pages were compared in docs/editorial/07-colab.md.
const (
	Draw    = "fal-ai/flux-2/klein/4b"
	Edit    = "fal-ai/flux-2/klein/4b/edit"
	Model   = "FLUX.2 klein 4B"
	Licence = "Apache 2.0"

	queueHost  = "queue.fal.run"
	apiHost    = "api.fal.ai"
	uploadHost = "rest.fal.ai"

	startWithin = 10 * time.Minute // the provider itself drops a request that nobody has started by then
	keepFiles   = 24 * time.Hour   // our pictures and the results are deleted at the provider after this
	maxImage    = 12 << 20
)

// Trouble is an answer the owner can act on.
type Trouble struct {
	Kind string // key, money, busy, words, down
	Text string
}

func (t *Trouble) Error() string { return t.Text }

var (
	ErrNotSent = errors.New("запит не надіслано, немає зв’язку")
	ErrLost    = errors.New("запит надіслано, відповідь не прийшла")
	ErrGone    = errors.New("fal.ai не знає такого запиту")
)

func trouble(status int, body []byte) error {
	switch {
	case status == 401:
		return &Trouble{"key", "fal.ai не приймає ключ. Замініть його в «Підключеннях»"}
	case status == 402 || status == 403:
		return &Trouble{"money", "fal.ai не дозволяє роботу: перевірте баланс і дозволи ключа в кабінеті"}
	case status == 429:
		return &Trouble{"busy", "fal.ai зайнятий, програма спробує ще раз"}
	case status == 422 || status == 400:
		if bytes.Contains(body, []byte("content_policy")) || bytes.Contains(body, []byte("nsfw")) {
			return &Trouble{"words", "fal.ai відхилив опис або малюнок за своїми правилами"}
		}
		return &Trouble{"words", "fal.ai не прийняв запит. Змініть опис"}
	}
	return &Trouble{"down", fmt.Sprintf("fal.ai тимчасово не працює (код %d)", status)}
}

// Fal speaks the documented HTTP interface. The key goes only to the three hosts of the provider named above.
type Fal struct {
	// Now gives the present key and, for a check on this computer, a simulator in place of the provider.
	Now    func() (key string, address func(real string) string)
	Client *http.Client
}

func NewFal(now func() (string, func(string) string)) *Fal {
	return &Fal{Now: now, Client: &http.Client{Timeout: 60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// trusted checks an address the provider has returned before anything is sent there.
func trusted(raw string, hosts ...string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	for _, h := range hosts {
		if u.Host == h || strings.HasPrefix(h, ".") && strings.HasSuffix(u.Host, h) {
			return true
		}
	}
	return false
}

func (f *Fal) do(ctx context.Context, method, real string, header map[string]string, body []byte, limit int64) (status int, out []byte, err error) {
	key, address := f.Now()
	target := real
	if address != nil {
		target = address(real)
	}
	var wrote bool
	trace := &httptrace.ClientTrace{WroteHeaders: func() { wrote = true }}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), method, target, bytes.NewReader(body))
	if err != nil {
		return 0, nil, ErrNotSent
	}
	req.Header.Set("User-Agent", "Frankenstein-Farm/1.0")
	if trusted(real, queueHost, apiHost, uploadHost) {
		if key == "" {
			return 0, nil, &Trouble{"key", "Підключіть fal.ai в «Підключеннях»"}
		}
		req.Header.Set("Authorization", "Key "+key)
	}
	if body != nil && header["Content-Type"] == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := f.Client.Do(req)
	if err != nil {
		if wrote {
			return 0, nil, ErrLost
		}
		return 0, nil, ErrNotSent // the text of the error may hold an address
	}
	defer resp.Body.Close()
	out, err = io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(out)) > limit {
		return resp.StatusCode, nil, ErrLost
	}
	return resp.StatusCode, out, nil
}

func (f *Fal) json(ctx context.Context, method, real string, header map[string]string, in, out any) error {
	var body []byte
	if in != nil {
		body, _ = json.Marshal(in)
	}
	status, raw, err := f.do(ctx, method, real, header, body, 4<<20)
	if err != nil {
		return err
	}
	if status < 200 || status > 299 {
		return trouble(status, raw)
	}
	if json.Unmarshal(raw, out) != nil {
		return ErrLost
	}
	return nil
}

// Prices asks what a megapixel costs now, in millionths of a dollar. The question is free and also shows whether the key works.
func (f *Fal) Prices(ctx context.Context) (draw, edit int64, err error) {
	var got struct {
		Prices []struct {
			Endpoint string  `json:"endpoint_id"`
			Price    float64 `json:"unit_price"`
			Unit     string  `json:"unit"`
			Currency string  `json:"currency"`
		} `json:"prices"`
	}
	err = f.json(ctx, "GET", "https://"+apiHost+"/v1/models/pricing?"+url.Values{"endpoint_id": {Draw + "," + Edit}}.Encode(), nil, nil, &got)
	if err != nil {
		return 0, 0, err
	}
	for _, p := range got.Prices {
		if !strings.HasPrefix(strings.ToLower(p.Unit), "megapixel") || p.Currency != "USD" || p.Price <= 0 || p.Price > 10 {
			continue
		}
		switch micro := int64(p.Price*1e6 + 0.5); p.Endpoint {
		case Draw:
			draw = micro
		case Edit:
			edit = micro
		}
	}
	if draw == 0 || edit == 0 {
		return 0, 0, &Trouble{"down", "fal.ai не назвав ціну в доларах за мегапіксель, тому оцінити замовлення не можна"}
	}
	return draw, edit, nil
}

func lifecycle() string {
	return fmt.Sprintf(`{"expiration_duration_seconds": %d}`, int(keepFiles.Seconds()))
}

// Give puts one approved picture where the model can read it. The address is long, random and works for a day.
func (f *Fal) Give(ctx context.Context, png []byte, now time.Time) (Upload, error) {
	var got struct {
		Put  string `json:"upload_url"`
		File string `json:"file_url"`
	}
	err := f.json(ctx, "POST", "https://"+uploadHost+"/storage/upload/initiate?storage_type=fal-cdn-v3",
		map[string]string{"X-Fal-Object-Lifecycle-Preference": lifecycle()}, map[string]string{"file_name": "drawing.png", "content_type": "image/png"}, &got)
	if err != nil {
		return Upload{}, err
	}
	put, err := url.Parse(got.Put)
	if err != nil || put.Scheme != "https" || trusted(got.Put, queueHost, apiHost, uploadHost) || !trusted(got.File, "fal.media", ".fal.media") {
		return Upload{}, &Trouble{"down", "fal.ai повернув невідому адресу для файла"}
	}
	status, raw, err := f.do(ctx, "PUT", got.Put, map[string]string{"Content-Type": "image/png"}, png, 1<<20)
	if err != nil {
		return Upload{}, ErrNotSent // nothing was ordered, the picture is given again
	}
	if status < 200 || status > 299 {
		return Upload{}, trouble(max(status, 500), raw)
	}
	return Upload{got.File, now.Add(keepFiles - 4*time.Hour)}, nil
}

type ticket struct {
	ID     string `json:"request_id"`
	Status string `json:"status_url"`
	Result string `json:"response_url"`
	Cancel string `json:"cancel_url"`
}

func (t ticket) good() bool {
	return t.ID != "" && len(t.ID) <= 100 && trusted(t.Status, queueHost) && trusted(t.Result, queueHost) && trusted(t.Cancel, queueHost)
}

// Send orders one drawing. The provider has no key against a double order, so an unclear answer is ErrLost and the caller
// looks for the request by its seed instead of sending it again.
func (f *Fal) Send(ctx context.Context, prompt string, seed int64, images []string) (ticket, error) {
	model, in := Draw, map[string]any{"prompt": prompt, "seed": seed, "num_images": 1, "num_inference_steps": 4, "output_format": "png",
		"enable_safety_checker": true, "image_size": map[string]int{"width": Wide, "height": High}}
	if len(images) > 0 {
		model, in["image_urls"] = Edit, images
	}
	var got ticket
	err := f.json(ctx, "POST", "https://"+queueHost+"/"+model, map[string]string{"X-Fal-No-Retry": "1",
		"X-Fal-Request-Start-Timeout": fmt.Sprint(int(startWithin.Seconds())), "X-Fal-Object-Lifecycle-Preference": lifecycle()}, in, &got)
	var t *Trouble
	if errors.As(err, &t) && t.Kind == "down" {
		return got, ErrLost // a server error does not tell whether the request was taken
	}
	if err == nil && !got.good() {
		return got, ErrLost
	}
	return got, err
}

// Status tells whether the request is over. A failed and a cancelled request are over too, with a reason.
func (f *Fal) Status(ctx context.Context, address string) (over bool, reason string, err error) {
	if !trusted(address, queueHost) {
		return false, "", ErrGone
	}
	status, raw, err := f.do(ctx, "GET", address, nil, nil, 1<<20)
	if err != nil {
		return false, "", err
	}
	if status == 404 {
		return false, "", ErrGone
	}
	var got struct {
		Status string `json:"status"`
		Error  any    `json:"error"`
		Type   string `json:"error_type"`
	}
	if status > 299 || json.Unmarshal(raw, &got) != nil {
		return false, "", trouble(status, raw)
	}
	if got.Status != "COMPLETED" {
		return false, "", nil
	}
	if got.Error != nil || got.Type != "" {
		reason = "fal.ai не зміг намалювати"
		switch got.Type {
		case "client_cancelled":
			reason = "Зупинено"
		case "request_timeout", "startup_timeout":
			reason = "fal.ai не встиг почати малюнок"
		}
	}
	return true, reason, nil
}

type drawing struct {
	Images []struct {
		URL string `json:"url"`
	} `json:"images"`
	Unsafe []bool `json:"has_nsfw_concepts"`
}

// Result takes the ready picture. A second reading costs nothing.
func (f *Fal) Result(ctx context.Context, address string) ([]byte, error) {
	if !trusted(address, queueHost) {
		return nil, ErrGone
	}
	var got drawing
	if err := f.json(ctx, "GET", address, nil, nil, &got); err != nil {
		return nil, err
	}
	return f.take(ctx, got)
}

func (f *Fal) take(ctx context.Context, got drawing) ([]byte, error) {
	if len(got.Unsafe) > 0 && got.Unsafe[0] {
		return nil, &Trouble{"words", "fal.ai вважає малюнок небажаним і не віддає його"}
	}
	if len(got.Images) == 0 || !trusted(got.Images[0].URL, "fal.media", ".fal.media") {
		return nil, &Trouble{"words", "fal.ai повернув відповідь без малюнка"}
	}
	status, raw, err := f.do(ctx, "GET", got.Images[0].URL, nil, nil, maxImage)
	switch {
	case err != nil:
		return nil, err
	case status == 404 || status == 403 || status == 410:
		return nil, &Trouble{"words", "fal.ai вже видалив цей малюнок"}
	case status > 299:
		return nil, trouble(status, raw)
	}
	return raw, nil
}

// Cancel asks to stop. Only Status tells whether the request is over.
func (f *Fal) Cancel(ctx context.Context, address string) error {
	if !trusted(address, queueHost) {
		return ErrGone
	}
	status, raw, err := f.do(ctx, "PUT", address, nil, nil, 1<<20)
	if err != nil {
		return err
	}
	if status > 299 && status != 400 && status != 404 { // 400: already over, 404: the next Status tells
		return trouble(status, raw)
	}
	return nil
}

// Find looks for a request whose answer was lost. The seed is random, so it names the request. Nothing is ordered.
func (f *Fal) Find(ctx context.Context, model string, seed int64, since time.Time) (id string, picture []byte, err error) {
	cursor := ""
	for range 5 {
		q := url.Values{"endpoint_id": {model}, "start": {since.Add(-time.Minute).UTC().Format(time.RFC3339)}, "expand": {"payloads"}, "limit": {"100"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var got struct {
			Items []struct {
				ID     string `json:"request_id"`
				Status int    `json:"status_code"`
				In     struct {
					Seed int64 `json:"seed"`
				} `json:"json_input"`
				Out drawing `json:"json_output"`
			} `json:"items"`
			Cursor string `json:"next_cursor"`
			More   bool   `json:"has_more"`
		}
		if err = f.json(ctx, "GET", "https://"+apiHost+"/v1/models/requests/by-endpoint?"+q.Encode(), nil, nil, &got); err != nil {
			return "", nil, err
		}
		for _, it := range got.Items {
			if it.In.Seed != seed || it.ID == "" {
				continue
			}
			if it.Status > 299 {
				return it.ID, nil, trouble(max(it.Status, 422), nil)
			}
			picture, err = f.take(ctx, it.Out)
			return it.ID, picture, err
		}
		if cursor = got.Cursor; !got.More || cursor == "" {
			break
		}
	}
	return "", nil, ErrGone
}
