package replication

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/monetize"
	"farms/internal/sanity"
)

var linkRe = regexp.MustCompile(`(?i)https?://|www\.`)

func (s *Service) planTarget(ctx context.Context, brand db.Brand, topic db.Topic, route db.GeoRoute) (db.VideoCTA, string, string, monetize.Preset, error) {
	policy, err := s.Store.PolicyFor(ctx, brand.ID, topic.ID)
	if err != nil {
		return db.VideoCTA{}, "", "", monetize.Preset{}, err
	}
	accounts, err := s.Store.ListAccounts(ctx, brand.ID)
	if err != nil {
		return db.VideoCTA{}, "", "", monetize.Preset{}, err
	}
	if route.Preset != "" {
		policy.Preset = route.Preset
	}
	if len(route.Accounts) > 0 {
		accounts = slices.DeleteFunc(accounts, func(a db.PlatformAccount) bool {
			return !slices.Contains(route.Accounts, a.ID) || route.Platform != "" && a.Platform != route.Platform
		})
	}
	mode, ctaText := "bio_link", strings.TrimSpace(brand.CTAText)
	platform := "youtube"
	for _, a := range accounts {
		if a.AccountStatus != string(models.AccountBanned) {
			if a.CTAMode != "" {
				mode = a.CTAMode
			}
			if a.CTATextOverride != nil && *a.CTATextOverride != "" {
				ctaText = strings.TrimSpace(*a.CTATextOverride)
			}
			break
		}
	}
	for _, a := range accounts {
		if a.AccountStatus == string(models.AccountActive) {
			platform = a.Platform
			break
		}
	}
	if route.Platform != "" {
		platform = route.Platform
	}
	cta := db.VideoCTA{Slot: policy.Slot, Offer: strings.TrimSpace(brand.OfferURL), Platform: platform, Campaign: monetize.Slug(topic.Query)}
	if cta.Offer != "" {
		if _, uErr := monetize.OfferURL(cta.Offer, cta.Platform, cta.Campaign, "check"); uErr != nil {
			cta.Offer = ""
		}
	}
	if ctaText != "" || cta.Offer != "" {
		cta.Rotate = policy.CTA == monetize.CTARatio
		cta.Applied = monetize.CarriesCTA(policy.CTA, policy.Slot)
	}
	var rule string
	switch {
	case !cta.Applied:
		rule = "none. This is an organic video: no offers, no links, nothing is promoted or sold, and the viewer is not asked to buy, click or visit anything."
	case ctaText == "":
		rule = "end with a short natural invitation to open the link in the profile. Never read a URL aloud."
	default:
		rule = fmt.Sprintf("end with a natural call to action: %q (mode: %s). Do not sell anywhere else.", ctaText, mode)
	}
	return cta, rule, ctaText, monetize.PresetFor(policy.Preset), nil
}

func (s *Service) translateStoryboard(
	ctx context.Context, gate *sanity.Gate, srcLang string, brand db.Brand, topic db.Topic,
	srcSB storyboard, ctaApplied bool, ctaRule, ctaText string, preset monetize.Preset, routed bool, job *string,
) (storyboard, string, error) {
	prompt, err := llm.LoadPrompt(filepath.Join(s.Root, "config", "prompts"), "replicate_translate")
	if err != nil {
		return storyboard{}, "", err
	}
	usedAngles, err := s.Store.ListTopicAngles(ctx, topic.ID)
	if err != nil {
		return storyboard{}, "", err
	}
	promptInput := storyboard{
		AngleTitle: srcSB.AngleTitle, HookSummary: srcSB.HookSummary, HookText: srcSB.HookText,
		CaptionText: srcSB.CaptionText, Hashtags: srcSB.Hashtags, Scenes: bare(srcSB.Scenes),
	}
	srcJSON, _ := json.Marshal(promptInput)
	persona := strings.TrimSpace(brand.PersonaPrompt)
	if persona == "" {
		persona = "—"
	}
	if routed {
		ctaRule += fmt.Sprintf("\n- Target duration %d seconds. Write %d-%d words total across %d-%d scenes. "+
			"Keep the %d provided scene slots and shot numbers. Expand or condense the narration naturally without adding facts.",
			preset.TargetSec, preset.MinWords, preset.MaxWords, preset.MinScenes, preset.MaxScenes, len(srcSB.Scenes))
	}
	var model string
	out, _, err := llm.CompleteJSON(ctx, s.LLM, llm.GenerateRequest{
		Brands:             []string{brand.ID},
		SourceID:           db.TopicSourceID(topic.ID),
		ModelUsed:          &model,
		Job:                job,
		Prompt:             prompt,
		MaxSelfCorrections: 2,
		Vars: map[string]string{
			"source_language": srcLang, "target_language": brand.Language,
			"target_brand": brand.Name, "target_niche": brand.Niche,
			"target_persona": persona, "cta_rule": ctaRule, "storyboard_json": string(srcJSON),
		},
	}, func(cand storyboard) (storyboard, error) {
		cand, err := validateTranslated(cand, srcSB, brand.Language, gate, usedAngles, ctaApplied, ctaText)
		if err != nil || !routed {
			return cand, err
		}
		words := 0
		for _, scene := range cand.Scenes {
			for _, word := range strings.Fields(scene.Narration) {
				if strings.IndexFunc(word, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0 {
					words++
				}
			}
		}
		if words < preset.AcceptMinWords || words > preset.AcceptMaxWords {
			return cand, fmt.Errorf("озвучка %d слів, потрібно %d..%d", words, preset.MinWords, preset.MaxWords)
		}
		return cand, nil
	})
	return out, model, err
}

func validateTranslated(
	cand, srcSB storyboard, lang string, gate *sanity.Gate, used []db.TopicAngle, ctaApplied bool, ctaText string,
) (storyboard, error) {
	if strings.TrimSpace(cand.AngleTitle) == "" {
		return cand, errors.New("відсутній angle_title")
	}
	for _, a := range used {
		if strings.EqualFold(strings.TrimSpace(a.AngleTitle), strings.TrimSpace(cand.AngleTitle)) {
			return cand, fmt.Errorf("angle_title %q уже використано у цільовій темі", cand.AngleTitle)
		}
	}
	if len(cand.Scenes) != len(srcSB.Scenes) {
		return cand, fmt.Errorf("очікується %d сцен, отримано %d", len(srcSB.Scenes), len(cand.Scenes))
	}
	allNarration := make([]string, len(cand.Scenes))
	for i := range cand.Scenes {
		if cand.Scenes[i].Shot != srcSB.Scenes[i].Shot {
			return cand, fmt.Errorf("сцена %d: очікувався shot=%d, отримано %d", i+1, srcSB.Scenes[i].Shot, cand.Scenes[i].Shot)
		}
		if strings.TrimSpace(cand.Scenes[i].Narration) == "" {
			return cand, fmt.Errorf("сцена %d без narration", i+1)
		}
		if clean, sErr := gate.SanitizeAndCheck(cand.Scenes[i].Narration, sanity.CheckOptions{Language: lang}); sErr == nil {
			cand.Scenes[i].Narration = clean
		} else if !errors.Is(sErr, sanity.ErrContentRejected) {
			return cand, sErr
		}
		allNarration[i] = cand.Scenes[i].Narration
	}
	if !ctaApplied {
		phrase := ctaText
		if utf8.RuneCountInString(phrase) < 8 || len(strings.Fields(phrase)) < 2 {
			phrase = ""
		}
		for _, txt := range allNarration {
			if linkRe.MatchString(txt) || (phrase != "" && strings.Contains(strings.ToLower(txt), strings.ToLower(phrase))) {
				return cand, errors.New("органічний ролик не може містити URL або CTA")
			}
		}
		for _, txt := range [2]string{cand.HookText, cand.CaptionText} {
			if linkRe.MatchString(txt) || (phrase != "" && strings.Contains(strings.ToLower(txt), strings.ToLower(phrase))) {
				return cand, errors.New("органічний ролик не може містити URL або CTA")
			}
		}
	} else if ctaText != "" && !strings.Contains(strings.ToLower(cand.CaptionText), strings.ToLower(ctaText)) {
		cand.CaptionText = strings.TrimSpace(cand.CaptionText) + " " + ctaText
	}
	if _, err := gate.SanitizeAndCheck(strings.Join(allNarration, " "), sanity.CheckOptions{Language: lang}); err != nil {
		return cand, err
	}
	var err error
	if cand.HookText, err = gate.SanitizeAndCheck(cand.HookText, sanity.CheckOptions{Language: lang}); err != nil {
		return cand, err
	}
	cand.CaptionText, err = gate.SanitizeAndCheck(cand.CaptionText, sanity.CheckOptions{Language: lang})
	return cand, err
}
