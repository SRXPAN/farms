package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"farms/internal/cloudart"
)

// cloudWish is what the owner wants to draw. The numbers come back with the consent, so nobody agrees with another price.
type cloudWish struct {
	Stage   string   `json:"stage"`
	Count   int      `json:"count"`
	Parts   []string `json:"parts"`
	Outfits []string `json:"outfits"`
	Calls   int      `json:"calls"`
	Micro   int64    `json:"micro"`
	Rights  bool     `json:"rights"`
}

// estimate checks the wish, asks the provider for today's price and prepares the requests without sending them.
func (s *Server) estimate(ctx context.Context, id string, wish cloudWish) (cloudart.Order, cloudart.Quote, []cloudart.Call, error) {
	fail := func(err error) (cloudart.Order, cloudart.Quote, []cloudart.Call, error) {
		return cloudart.Order{}, cloudart.Quote{}, nil, err
	}
	o, err := s.opts.Store.CloudOrder(ctx, id)
	if err != nil {
		return fail(errors.New("замовлення не знайдено"))
	}
	calls, err := s.opts.Store.CloudCalls(ctx, id)
	if err != nil {
		return fail(err)
	}
	allowed := []cloudart.State{cloudart.Pick, cloudart.Review, cloudart.Done, cloudart.Stopped}
	var want []cloudart.Part
	switch wish.Stage {
	case "trial":
		allowed = []cloudart.State{cloudart.Draft, cloudart.Pick, cloudart.Stopped}
		if o.Base != "" && slices.ContainsFunc(calls, func(c cloudart.Call) bool { return c.Part != cloudart.TrialPart && c.Spent }) {
			return fail(errors.New("набір уже малюється з вибраного персонажа. Для іншого створіть нове замовлення"))
		}
		if wish.Count < 1 || wish.Count > cloudart.MaxTrials {
			return fail(errors.New("за раз можна намалювати від 1 до 6 варіантів"))
		}
		for range wish.Count {
			want = append(want, cloudart.Part{Name: cloudart.TrialPart})
		}
	case "batch":
		if o.Base == "" {
			return fail(errors.New("спершу виберіть персонажа"))
		}
		if len(wish.Outfits) > 3 {
			return fail(errors.New("за раз можна додати до трьох видів одягу"))
		}
		for i, v := range wish.Outfits {
			clean, ok := cloudart.Outfit(v)
			if !ok {
				return fail(errors.New("одяг опишіть коротко: 3–30 букв, наприклад «червоний шарф»"))
			}
			if i < len(o.Outfits) && o.Outfits[i] != clean && slices.ContainsFunc(calls, func(c cloudart.Call) bool { return c.Part == "outfit_"+string(rune('1'+i)) }) {
				return fail(errors.New("одяг, який уже малювали, не перейменовують"))
			}
			wish.Outfits[i] = clean
		}
		if len(wish.Outfits) >= len(o.Outfits) {
			o.Outfits = wish.Outfits
		}
		seen := map[string]bool{}
		for _, name := range wish.Parts {
			p, ok := o.PartOf(name)
			if !ok || seen[name] {
				return fail(errors.New("невідомий малюнок у списку"))
			}
			seen[name] = true
			want = append(want, p)
		}
		if len(want) == 0 {
			return fail(errors.New("виберіть, що намалювати"))
		}
	default:
		return fail(errors.New("перевірте параметри запиту"))
	}
	if !slices.Contains(allowed, o.State) {
		return fail(cloudart.ErrChanged)
	}
	if o.PriceDraw, o.PriceEdit, err = cloudart.NewFal(s.falNow).Prices(ctx); err != nil {
		return fail(err)
	}
	quote := o.Trials(len(want))
	if wish.Stage == "batch" {
		quote = o.Set(len(want))
	}
	last := map[string]int{}
	for _, c := range calls {
		last[c.Part] = max(last[c.Part], c.Attempt)
	}
	planned := []cloudart.Call{}
	for _, p := range want {
		last[p.Name]++
		planned = append(planned, cloudart.Plan(o, p, last[p.Name]))
	}
	return o, quote, planned, nil
}

func (s *Server) cloudQuote(w http.ResponseWriter, r *http.Request) {
	var wish cloudWish
	if decodeJSON(r, &wish) != nil {
		invalid(w)
		return
	}
	_, quote, _, err := s.estimate(r.Context(), r.PathValue("id"), wish)
	if err != nil {
		cloudFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, quote)
}

// cloudAgree is the only way to spend. The numbers must be the ones that were shown.
func (s *Server) cloudAgree(w http.ResponseWriter, r *http.Request) {
	var wish cloudWish
	if decodeJSON(r, &wish) != nil {
		invalid(w)
		return
	}
	ctx, id := r.Context(), r.PathValue("id")
	o, quote, planned, err := s.estimate(ctx, id, wish)
	if err != nil {
		cloudFail(w, err)
		return
	}
	if wish.Calls != quote.Calls || wish.Micro != quote.Most {
		writeErr(w, http.StatusConflict, errors.New("оцінка змінилася. Перегляньте нові числа й погодьте їх"))
		return
	}
	if wish.Stage == "trial" && len(o.Refs) > 0 && !wish.Rights {
		writeErr(w, http.StatusBadRequest, errors.New("підтвердьте, що маєте права на зображення"))
		return
	}
	say := cloudart.Consent{Stage: quote.Stage, Calls: quote.Calls, Micro: quote.Most, Minutes: quote.Minutes}
	if err = s.opts.Store.CloudAgree(ctx, o, o.State, say, planned, time.Now()); err != nil {
		cloudFail(w, err)
		return
	}
	s.feed.add("info", "Хмарні малюнки: погоджено "+o.Name)
	s.cloud.Kick()
	s.cloudReply(w, r, id)
}

// cloudAction changes an order without spending anything.
func (s *Server) cloudAction(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Call string `json:"call"`
		Drop bool   `json:"drop"`
		Neck int    `json:"neck"`
	}
	if decodeJSON(r, &in) != nil {
		invalid(w)
		return
	}
	ctx, id, now, store := r.Context(), r.PathValue("id"), time.Now(), s.opts.Store
	var err error
	switch r.PathValue("action") {
	case "pick":
		err = store.CloudPick(ctx, id, in.Call, now)
	case "drop":
		err = store.CloudDrop(ctx, id, in.Call, in.Drop, now)
	case "neck":
		if in.Neck != 0 && (in.Neck < 120 || in.Neck > 700) {
			err = errors.New("лінія має бути між головою й тілом")
			break
		}
		err = store.CloudNeck(ctx, id, in.Neck, now)
	case "stop":
		if err = store.CloudMove(ctx, id, cloudart.Trial, cloudart.Stop, "", now); errors.Is(err, cloudart.ErrChanged) {
			err = store.CloudMove(ctx, id, cloudart.Batch, cloudart.Stop, "", now)
		}
	case "library":
		s.cloudLibrary(w, r, id)
		return
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		cloudFail(w, err)
		return
	}
	s.cloud.Kick()
	s.cloudReply(w, r, id)
}

// cloudLibrary puts the set into the library, where it waits for the decision about the rights like any other pack.
func (s *Server) cloudLibrary(w http.ResponseWriter, r *http.Request, id string) {
	ctx, store := r.Context(), s.opts.Store
	o, err := store.CloudOrder(ctx, id)
	if err != nil || o.State != cloudart.Review {
		cloudFail(w, cloudart.ErrChanged)
		return
	}
	calls, err := store.CloudCalls(ctx, id)
	if err != nil {
		cloudFail(w, err)
		return
	}
	revision, err := store.NextEdition(ctx, o.Brand, o.Character)
	if err != nil {
		cloudFail(w, err)
		return
	}
	p, files, err := cloudart.Assemble(s.opts.Root, o, calls, revision, time.Now())
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	if err = p.Save(s.opts.Root, files); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("перевірте місце на диску й цілісність набору"))
		return
	}
	if err = store.ImportArt(ctx, o.Brand, p, p.Coverage(files)); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	if err = store.CloudFinish(ctx, id, p.Key(), time.Now()); err != nil {
		cloudFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"key": p.Key()})
}
