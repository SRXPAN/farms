// Package recipes loads declarative JSON processing recipes and computes brand re-fanout assignments.
package recipes

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"farms/internal/models"
)

// ErrUnsupportedSource indicates no active recipe supports the classified source_type.
var ErrUnsupportedSource = errors.New(string(models.CoreErrUnsupportedSource))

// Step defines one pipeline stage and adapter name inside a Recipe.
type Step struct {
	Stage   models.Stage `json:"stage"`
	Adapter string       `json:"adapter"`
}

// Recipe describes a declarative processing workflow selected by source_type.
type Recipe struct {
	RecipeID             string `json:"recipe_id"`
	SourceType           string `json:"source_type"`
	UsesSourceVideo      bool   `json:"uses_source_video"`
	MaxBrandsPerClip     int    `json:"max_brands_per_clip"`
	MinSourceDurationSec int    `json:"min_source_duration_sec"`
	ClipMinDurationSec   int    `json:"clip_min_duration_sec"`
	ClipMaxDurationSec   int    `json:"clip_max_duration_sec"`
	MinWordsPerClip      int    `json:"min_words_per_clip"`
	TargetAspect         string `json:"target_aspect"`
	Steps                []Step `json:"steps"`
}

// Catalog holds validated recipes loaded from config/recipes/*.json.
type Catalog struct {
	byID         map[string]Recipe
	bySourceType map[string]Recipe
}

// ClipSlot represents a cut or extracted source clip available for brand assignment.
type ClipSlot struct {
	ClipID string
}

// VariantPair represents an existing or planned (clip_id, brand_id) assignment.
type VariantPair struct {
	ClipID  string
	BrandID string
}

// FanoutPlan captures missing assignments for active brands and how many new clips must be extracted.
type FanoutPlan struct {
	Assignments           []VariantPair
	AdditionalClipsNeeded int
}

// LoadDir reads and validates all *.json recipe definitions in dir.
func LoadDir(dir string) (*Catalog, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, fmt.Errorf("пошук рецептів у %s: %w", dir, err)
	}
	sort.Strings(matches)
	if len(matches) == 0 {
		return nil, fmt.Errorf("у %s не знайдено жодного JSON-рецепта", dir)
	}

	cat := &Catalog{
		byID:         make(map[string]Recipe, len(matches)),
		bySourceType: make(map[string]Recipe, len(matches)),
	}
	for _, path := range matches {
		r, err := loadFile(path)
		if err != nil {
			return nil, err
		}
		if _, exists := cat.byID[r.RecipeID]; exists {
			return nil, fmt.Errorf("дубльований recipe_id %q (%s)", r.RecipeID, path)
		}
		if _, exists := cat.bySourceType[r.SourceType]; exists {
			return nil, fmt.Errorf("дубльований source_type %q (%s)", r.SourceType, path)
		}
		cat.byID[r.RecipeID] = r
		cat.bySourceType[r.SourceType] = r
	}
	return cat, nil
}

func loadFile(path string) (Recipe, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Recipe{}, fmt.Errorf("читання рецепта %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	var r Recipe
	if err := dec.Decode(&r); err != nil {
		return Recipe{}, fmt.Errorf("розбір рецепта %s: %w", path, err)
	}
	if err := Validate(r); err != nil {
		return Recipe{}, fmt.Errorf("невалідний рецепт %s: %w", path, err)
	}
	return r, nil
}

// Validate checks recipe identifiers, limits, and pipeline steps.
func Validate(r Recipe) error {
	if !models.IsValidSafeID(r.RecipeID) {
		return fmt.Errorf("recipe_id %q має відповідати ^[a-z0-9_-]{1,64}$", r.RecipeID)
	}
	if strings.TrimSpace(r.SourceType) == "" {
		return errors.New("source_type обов'язковий")
	}
	if r.MaxBrandsPerClip < 1 {
		return fmt.Errorf("max_brands_per_clip має бути >= 1, отримано %d", r.MaxBrandsPerClip)
	}
	if len(r.Steps) == 0 {
		return errors.New("рецепт має містити хоча б один крок")
	}
	for i, st := range r.Steps {
		if !slices.Contains(models.AllStages, st.Stage) {
			return fmt.Errorf("крок[%d]: невідома стадія %q", i, st.Stage)
		}
		if strings.TrimSpace(st.Adapter) == "" {
			return fmt.Errorf("крок[%d]: порожній adapter", i)
		}
	}
	return nil
}

// MatchSourceType returns the recipe configured for sourceType or ErrUnsupportedSource.
func (c *Catalog) MatchSourceType(sourceType string) (Recipe, error) {
	if c == nil {
		return Recipe{}, fmt.Errorf("%w: %s", ErrUnsupportedSource, sourceType)
	}
	r, ok := c.bySourceType[strings.TrimSpace(sourceType)]
	if !ok {
		return Recipe{}, fmt.Errorf("%w: %s", ErrUnsupportedSource, sourceType)
	}
	return r, nil
}

// Get returns a recipe by recipe_id.
func (c *Catalog) Get(recipeID string) (Recipe, bool) {
	if c == nil {
		return Recipe{}, false
	}
	r, ok := c.byID[recipeID]
	return r, ok
}

// PlanFanout computes missing (clip_id, brand_id) pairs for active brands (Re-fanout safe)
// respecting recipe.UsesSourceVideo and recipe.MaxBrandsPerClip.
func PlanFanout(recipe Recipe, clips []ClipSlot, existing []VariantPair, activeBrandIDs []string) FanoutPlan {
	var plan FanoutPlan
	limit := recipe.MaxBrandsPerClip
	if limit < 1 {
		limit = 1
	}

	seenBrands := make(map[string]bool, len(activeBrandIDs))
	var brands []string
	for _, b := range activeBrandIDs {
		b = strings.TrimSpace(b)
		if b == "" || seenBrands[b] {
			continue
		}
		seenBrands[b] = true
		brands = append(brands, b)
	}

	pairExists := make(map[string]bool, len(existing))
	brandCovered := make(map[string]bool, len(existing))
	clipUsage := make(map[string]int, len(clips))
	for _, ex := range existing {
		pairExists[ex.ClipID+"\x00"+ex.BrandID] = true
		brandCovered[ex.BrandID] = true
		clipUsage[ex.ClipID]++
	}

	for _, brandID := range brands {
		if brandCovered[brandID] {
			continue
		}
		if !recipe.UsesSourceVideo {
			if len(clips) == 0 {
				plan.AdditionalClipsNeeded = 1
				continue
			}
			plan.Assignments = append(plan.Assignments, VariantPair{ClipID: clips[0].ClipID, BrandID: brandID})
			brandCovered[brandID] = true
			continue
		}

		assigned := false
		for _, c := range clips {
			key := c.ClipID + "\x00" + brandID
			if pairExists[key] || clipUsage[c.ClipID] >= limit {
				continue
			}
			plan.Assignments = append(plan.Assignments, VariantPair{ClipID: c.ClipID, BrandID: brandID})
			pairExists[key] = true
			clipUsage[c.ClipID]++
			brandCovered[brandID] = true
			assigned = true
			break
		}
		if !assigned {
			plan.AdditionalClipsNeeded++
		}
	}
	return plan
}
