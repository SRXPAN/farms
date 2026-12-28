package cloudart

import (
	"context"
	"slices"
)

// close moves the order on when the provider works on nothing of it.
func (e *Engine) close(ctx context.Context, o Order) error {
	calls, err := e.Store.CloudCalls(ctx, o.ID)
	if err != nil {
		return err
	}
	made := 0
	for _, c := range calls {
		if !c.State.Over() {
			return nil
		}
		if c.State == Made && c.Part == TrialPart {
			made++
		}
	}
	switch o.State {
	case Stop:
		e.Say("info", "Хмарні малюнки: роботу зупинено, fal.ai підтвердив, що активних запитів немає")
		return e.Store.CloudMove(ctx, o.ID, Stop, Stopped, o.Note, e.Now())
	case Trial:
		note := ""
		if made == 0 {
			note = "Жодного пробного малюнка не отримано. Подивіться причини й погодьте нові спроби"
		}
		return e.Store.CloudMove(ctx, o.ID, Trial, Pick, note, e.Now())
	case Batch:
		return e.Store.CloudMove(ctx, o.ID, Batch, Check, "", e.Now())
	}
	return nil
}

// Latest returns the drawing of every part that the set should use: the newest one that is not known to be bad.
func Latest(calls []Call) []Call {
	best := map[string]Call{}
	order := []string{}
	for _, c := range calls {
		if c.Part == TrialPart || c.State != Made {
			continue
		}
		old, ok := best[c.Part]
		if !ok {
			order = append(order, c.Part)
		}
		if !ok || old.Fit == "bad" || c.Fit != "bad" {
			best[c.Part] = c
		}
	}
	out := []Call{}
	for _, p := range order {
		out = append(out, best[p])
	}
	return out
}

// check cuts the layers on this computer and orders a bad drawing once more, only inside the agreed limits.
func (e *Engine) check(ctx context.Context, o Order, calls []Call) error {
	use := Latest(calls)
	neck, fits, err := e.Cut(ctx, o, o.Base, use)
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		return e.Store.CloudMove(ctx, o.ID, Check, Review, err.Error(), e.Now())
	}
	for i := range use {
		c := &use[i]
		f, ok := fits[c.Part]
		if c.Fit == "drop" {
			continue
		}
		c.Fit, c.Reason, c.Poses = "ok", "", f.Poses
		if !ok || !f.OK {
			c.Fit, c.Reason = "bad", f.Why
		}
	}
	if err = e.Store.CloudFits(ctx, o.ID, neck, use, e.Now()); err != nil {
		return err
	}
	n, micro := Used(calls)
	tries := map[string]int{}
	for _, c := range calls {
		tries[c.Part] = max(tries[c.Part], c.Attempt)
	}
	_, reserve := o.Cost(1)
	// A drawing the provider could not make counts as a bad one. A lost or a stopped one waits for the owner.
	for _, c := range calls {
		if c.State == Failed && c.Attempt == tries[c.Part] && !slices.ContainsFunc(use, func(u Call) bool { return u.Part == c.Part }) {
			use = append(use, Call{Part: c.Part, Fit: "bad"})
		}
	}
	var again []Call
	for _, c := range use {
		p, ok := o.PartOf(c.Part)
		if ok && c.Fit == "bad" && tries[c.Part] < Again && n < o.MaxCalls && micro+reserve <= o.MaxMicro && o.Until.After(e.Now()) {
			again = append(again, Plan(o, p, tries[c.Part]+1))
			n, micro = n+1, micro+reserve
		}
	}
	if len(again) == 0 {
		return e.Store.CloudMove(ctx, o.ID, Check, Review, "", e.Now())
	}
	if err = e.Store.CloudPlan(ctx, o.ID, again); err != nil {
		return err
	}
	return e.Store.CloudMove(ctx, o.ID, Check, Batch, "", e.Now())
}
