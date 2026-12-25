package pipeline

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/monetize"
)

// videoPlan is the monetization decision for one video, taken before the LLM writes a word.
// The rotation slot is consumed together with the saved script, see db.VideoCTA.
type videoPlan struct {
	db.BrandPolicy
	cta        db.VideoCTA
	mode, text string // how and with which words the brand sells
	warning    string
}

var linkRe = regexp.MustCompile(`(?i)https?://|www\.`)

// planVideo takes the next CTA slot of the brand. Brands without an offer only make organic videos
// and never use the rotation.
func (e *Engine) planVideo(ctx context.Context, brand db.Brand, topicID, campaign string) (videoPlan, error) {
	var p videoPlan
	if err := e.checkLanguage(brand.Language, brand.VoiceID, topicID != ""); err != nil {
		return p, err
	}
	var err error
	if p.BrandPolicy, err = e.Store.PolicyFor(ctx, brand.ID, topicID); err != nil {
		return p, err
	}
	accounts, err := e.Store.ListAccounts(ctx, brand.ID)
	if err != nil {
		return p, err
	}
	// Growth and warmup channels carry no advertising (0025): without a selling channel the video stays organic.
	if sells, err := e.Store.BrandSells(ctx, brand.ID); err != nil || !sells {
		return p, err
	}
	p.mode, p.text = resolveBrandCTA(brand, accounts)
	c := db.VideoCTA{Slot: p.Slot, Offer: strings.TrimSpace(brand.OfferURL), Platform: "youtube", Campaign: campaign}
	for _, a := range accounts {
		if a.AccountStatus == string(models.AccountActive) {
			c.Platform = a.Platform
			break
		}
	}
	if c.Offer != "" {
		if _, err := monetize.OfferURL(c.Offer, c.Platform, c.Campaign, "check"); err != nil {
			c.Offer, p.warning = "", fmt.Sprintf("бренд %s: %v, ролик без посилання", brand.ID, err)
		}
	}
	if p.text == "" && c.Offer == "" {
		return p, nil
	}
	c.Rotate = p.CTA == monetize.CTARatio
	c.Applied = monetize.CarriesCTA(p.CTA, p.Slot)
	p.cta = c
	return p, nil
}

// rule is the CTA instruction for the script and caption prompts.
func (p videoPlan) rule() string {
	switch {
	case !p.cta.Applied:
		return "none. This is an organic video: no offers, no links, nothing is promoted or sold, and the viewer is not asked to buy, click or visit anything."
	case p.cta.Platform == "youtube" && p.text == "":
		return "end with a short natural invitation pointing viewers to the link in the channel bio/profile header, never mention URLs or ask to click a link in the description. Never read a URL aloud."
	case p.cta.Platform == "youtube":
		return fmt.Sprintf("end with a natural call to action pointing viewers to the link in the channel bio/profile header, never mention URLs in the description: %q (mode: %s). Do not sell anywhere else.", p.text, p.mode)
	case p.text == "":
		return "end with a short natural invitation to open the link in the profile. Never read a URL aloud."
	}
	return fmt.Sprintf("end with a natural call to action: %q (mode: %s). Do not sell anywhere else.", p.text, p.mode)
}

// caption guarantees the exact CTA in paid captions, whatever the model made of it.
func (p videoPlan) caption(text string) string {
	if !p.cta.Applied || p.text == "" || containsFold(text, p.text) {
		return text
	}
	return strings.TrimSpace(text) + " " + p.text
}

// check keeps organic videos free of links and of the brand CTA. Very short CTA texts may be
// ordinary words, so they are left to the prompt.
func (p videoPlan) check(texts ...string) error {
	if p.cta.Applied {
		return nil
	}
	phrase := p.text
	if utf8.RuneCountInString(phrase) < 8 || len(strings.Fields(phrase)) < 2 {
		phrase = ""
	}
	for _, t := range texts {
		if linkRe.MatchString(t) || phrase != "" && containsFold(t, phrase) {
			return errors.New("це органічний ролик, приберіть заклик до дії та посилання")
		}
	}
	return nil
}

func containsFold(text, part string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(part))
}

func resolveBrandCTA(brand db.Brand, accounts []db.PlatformAccount) (mode, text string) {
	mode, text = "bio_link", brand.CTAText
	for _, a := range accounts {
		if a.AccountStatus != string(models.AccountBanned) {
			if a.CTAMode != "" {
				mode = a.CTAMode
			}
			if a.CTATextOverride != nil && *a.CTATextOverride != "" {
				text = *a.CTATextOverride
			}
			break
		}
	}
	return mode, strings.TrimSpace(text)
}
