package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"database/sql"

	"farms/internal/rights"
)

// ShotLook is what Vision saw besides the tags. Nil means nobody looked yet.
type ShotLook struct {
	Found   []string `json:"found,omitempty"`   // foreign things: webcam, hud, captions, logo
	Crop    *bool    `json:"crop,omitempty"`    // the subject survives a vertical crop
	Related *bool    `json:"related,omitempty"` // about the topic or a wanted picture
}

func (l ShotLook) encoded() string {
	raw, err := json.Marshal(l)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

// RightsKey names what a permission is about: one donor video, or one uploaded file.
func (sh TopicShot) RightsKey() string {
	if sh.SourceURL == "" || strings.HasPrefix(sh.SourceURL, "local:") {
		return "path:" + sh.FilePath
	}
	return footageKey(sh.SourceURL)
}

// Permit joins the terms of the page with the decision of the brand.
func (sh TopicShot) Permit(grants map[string]rights.Grant) rights.Permit {
	if g, ok := grants[sh.RightsKey()]; ok {
		return rights.Decide(sh.License, sh.SourceURL, &g)
	}
	return rights.Decide(sh.License, sh.SourceURL, nil)
}

// FootageGrants returns the decisions of one brand by rights key.
func (s *Store) FootageGrants(ctx context.Context, brandID string) (map[string]rights.Grant, error) {
	rows, err := s.reader.QueryContext(ctx, "SELECT rights_key,kind,proof,platforms,attribution,updated_at FROM footage_rights WHERE brand_id=?", brandID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]rights.Grant{}
	for rows.Next() {
		var key, platforms string
		var g rights.Grant
		if err := rows.Scan(&key, &g.Kind, &g.Proof, &platforms, &g.Attribution, &g.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(platforms), &g.Platforms); err != nil {
			return nil, err
		}
		out[key] = g
	}
	return out, rows.Err()
}

// SetFootageGrant records the decision about the source of one shot. nil returns to the terms of the page.
func (s *Store) SetFootageGrant(ctx context.Context, shotID string, g *rights.Grant, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		sh, err := scanShot(c.QueryRowContext(ctx, shotSelect+" WHERE id=?", shotID))
		if err != nil {
			return err
		}
		var brand string
		if err := c.QueryRowContext(ctx, "SELECT brand_id FROM topics WHERE id=?", sh.TopicID).Scan(&brand); err != nil {
			return err
		}
		if g == nil {
			_, err = c.ExecContext(ctx, "DELETE FROM footage_rights WHERE brand_id=? AND rights_key=?", brand, sh.RightsKey())
			return err
		}
		platforms, err := json.Marshal(append([]string{}, g.Platforms...))
		if err != nil {
			return err
		}
		_, err = c.ExecContext(ctx, `INSERT INTO footage_rights(rights_key,brand_id,kind,proof,platforms,attribution,updated_at) VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(brand_id,rights_key) DO UPDATE SET kind=excluded.kind,proof=excluded.proof,platforms=excluded.platforms,
 attribution=excluded.attribution,updated_at=excluded.updated_at`,
			sh.RightsKey(), brand, g.Kind, cleanProof(g.Proof), string(platforms), g.Attribution, FormatTime(now))
		return err
	})
}

// cleanProof keeps the words of the owner and drops signatures from links.
func cleanProof(raw string) string {
	words := strings.Fields(raw)
	for i, w := range words {
		if strings.Contains(w, "://") {
			words[i] = SanitizeSourceURL(w)
		}
	}
	return strings.Join(words, " ")
}

// BrandPlatforms lists where the videos of a brand may go.
func (s *Store) BrandPlatforms(ctx context.Context, brandID string) ([]string, error) {
	rows, err := s.reader.QueryContext(ctx, "SELECT DISTINCT platform FROM platform_accounts WHERE brand_id=? ORDER BY platform", brandID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// usedFootage lists the shots of the finished montage, or of the storyboard before it. directed is true for
// a video whose scenes were matched one by one: such a video never shows footage with unknown rights.
func (s *Store) usedFootage(ctx context.Context, variantID string) (brand string, directed bool, shots []TopicShot, err error) {
	var manifest, script string
	if err = s.reader.QueryRowContext(ctx, "SELECT brand_id,coalesce(render_manifest,'{}'),coalesce(script_json,'{}') FROM variants WHERE id=? AND recipe_id=?",
		variantID, TopicRecipeID).Scan(&brand, &manifest, &script); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
		return
	}
	var m struct {
		Cuts []struct {
			Shot string `json:"shot_id"`
		} `json:"cuts"`
	}
	var sb struct {
		ShotIDs []string `json:"shot_ids"`
		Scenes  []struct {
			Pick *struct{} `json:"pick"`
		} `json:"scenes"`
	}
	_, _ = json.Unmarshal([]byte(manifest), &m), json.Unmarshal([]byte(script), &sb)
	directed = len(sb.Scenes) > 0 && sb.Scenes[0].Pick != nil
	ids := slices.Clone(sb.ShotIDs)
	if len(m.Cuts) > 0 {
		ids = nil
		for _, c := range m.Cuts {
			ids = append(ids, c.Shot)
		}
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		sh, getErr := scanShot(s.reader.QueryRowContext(ctx, shotSelect+" WHERE id=?", id))
		if errors.Is(getErr, sql.ErrNoRows) {
			continue // the history of an old video outlives its shots
		}
		if getErr != nil {
			return brand, directed, nil, getErr
		}
		shots = append(shots, sh)
	}
	return brand, directed, shots, nil
}

// CheckFootage repeats the check of the rights right before a render, an export or an upload.
func (s *Store) CheckFootage(ctx context.Context, variantID string, platforms ...string) error {
	if err := s.checkArt(ctx, variantID, platforms...); err != nil {
		return err
	}
	brand, directed, shots, err := s.usedFootage(ctx, variantID)
	if err != nil || len(shots) == 0 {
		return err
	}
	grants, err := s.FootageGrants(ctx, brand)
	if err != nil {
		return err
	}
	for _, sh := range shots {
		p := sh.Permit(grants)
		if why := p.Covers(platforms...); why != "" && (directed || p.Confirmed) {
			return fmt.Errorf("кадр «%s» не можна використати: %s. Підтвердьте права в студії «Кадри» або замініть кадр", shotName(sh), why)
		}
	}
	return nil
}

func shotName(sh TopicShot) string {
	if name := []rune(sh.SourceTitle); len(name) > 60 {
		return string(name[:59]) + "…"
	} else if len(name) > 0 {
		return string(name)
	}
	return sh.ID
}

// FootageCredits lists the credits the licences of a video ask for, each source once.
func (s *Store) FootageCredits(ctx context.Context, variantID string) ([]string, error) {
	brand, directed, shots, err := s.usedFootage(ctx, variantID)
	if err != nil || !directed || len(shots) == 0 {
		return nil, err
	}
	grants, err := s.FootageGrants(ctx, brand)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, sh := range shots {
		if line := sh.Permit(grants).Credit(sh.Author, sh.SourceTitle); line != "" && !slices.Contains(out, line) {
			out = append(out, line)
		}
	}
	return out, nil
}

// FileSHA256 is the fingerprint stored with a shot. An unreadable file has none.
func FileSHA256(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}
