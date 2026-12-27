package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"farms/internal/artpack"
	"farms/internal/rights"
)

var ErrArtChanged = errors.New("набір змінився або його відкликано, оновіть бібліотеку")

const artSelect = "SELECT digest,manifest,revision,status,permission,coverage FROM art_library WHERE brand_id=?"

func scanEdition(row interface{ Scan(...any) error }) (a artpack.Edition, err error) {
	var doc, grant, seen string
	if err = row.Scan(&a.Key, &doc, &a.Version, &a.Status, &grant, &seen); err != nil {
		return
	}
	if json.Unmarshal([]byte(doc), &a.Pack) != nil || a.Pack.Validate() != nil || a.Key != a.Pack.Key() || json.Unmarshal([]byte(grant), &a.Grant) != nil || json.Unmarshal([]byte(seen), &a.Coverage) != nil {
		return a, artpack.ErrPack
	}
	return
}

func (s *Store) ArtLibrary(ctx context.Context, brand string) ([]artpack.Edition, error) {
	rows, err := s.reader.QueryContext(ctx, artSelect+" ORDER BY character,edition DESC", brand)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []artpack.Edition{}
	for rows.Next() {
		a, err := scanEdition(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

func (s *Store) ArtEdition(ctx context.Context, brand, key string) (artpack.Edition, error) {
	return scanEdition(s.reader.QueryRowContext(ctx, artSelect+" AND digest=?", brand, key))
}

// ImportArt adds an edition that waits for the owner. The same edition is never added twice.
func (s *Store) ImportArt(ctx context.Context, brand string, p artpack.Pack, coverage map[string]int) error {
	if err := p.Validate(); err != nil {
		return err
	}
	doc, _ := json.Marshal(p)
	seen, _ := json.Marshal(coverage)
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `INSERT INTO art_library(brand_id,digest,character,edition,manifest,coverage)
 VALUES(?,?,?,?,?,?) ON CONFLICT(brand_id,digest) DO NOTHING`, brand, p.Key(), p.ID, p.Revision, string(doc), string(seen))
		if err != nil {
			return errors.New("ця ревізія вже має інший вміст, збільште номер ревізії")
		}
		return nil
	})
}

func (s *Store) DecideArt(ctx context.Context, brand, key string, version int, g rights.Grant, now time.Time) error {
	known, err := s.BrandPlatforms(ctx, brand)
	if err != nil {
		return err
	}
	if err = g.Check(known); err != nil {
		return err
	}
	status, from := "approved", "pending"
	if g.Kind == rights.Denied {
		status, from = "revoked", "approved"
		g = rights.Grant{Kind: rights.Denied}
	} else if !artpack.Description(g.Proof) || len([]rune(g.Proof)) < 5 || g.Attribution {
		return errors.New("додайте публічне позначення документа без адрес і ключів")
	}
	g.UpdatedAt = FormatTime(now)
	raw, _ := json.Marshal(g)
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `UPDATE art_library SET revision=revision+1,status=?,permission=? WHERE brand_id=? AND digest=? AND revision=? AND status=?`, status, string(raw), brand, key, version, from)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrArtChanged
		}
		if status == "revoked" {
			_, err = c.ExecContext(ctx, `UPDATE footage_rights SET kind='denied',updated_at=? WHERE brand_id=? AND rights_key IN
 (SELECT 'path:'||t.file_path FROM topic_shots t JOIN art_pictures a ON a.shot_id=t.id WHERE a.brand_id=? AND a.digest=?)`, g.UpdatedAt, brand, brand, key)
		}
		return err
	})
}

// The stored, brand-local choice never enters the public directory of built-ins.
func (s *Store) ArtHost(ctx context.Context, brand, setting string) (artpack.Edition, error) {
	if !strings.HasPrefix(setting, "art_") || len(setting) != 28 {
		return artpack.Edition{}, artpack.ErrPack
	}
	return scanEdition(s.reader.QueryRowContext(ctx, artSelect+" AND substr(digest,1,24)=?", brand, setting[4:]))
}

// Keep the first render's selection through retries and subsequent scene edits.
func (s *Store) PinArt(ctx context.Context, brand, variant string, edition artpack.Edition) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `INSERT INTO art_cast(variant_id,brand_id,digest)
 SELECT v.id,v.brand_id,l.digest FROM variants v JOIN art_library l ON l.brand_id=v.brand_id
 WHERE v.id=? AND v.brand_id=? AND l.digest=? AND l.status='approved'
 ON CONFLICT(variant_id) DO NOTHING`, variant, brand, edition.Key)
		if err != nil {
			return err
		}
		var k string
		if err = c.QueryRowContext(ctx, "SELECT digest FROM art_cast WHERE variant_id=? AND brand_id=?", variant, brand).Scan(&k); err != nil || k != edition.Key {
			return ErrArtChanged
		}
		return nil
	})
}

func (s *Store) PinnedArt(ctx context.Context, brand, variant string) (string, error) {
	var key string
	err := s.reader.QueryRowContext(ctx, "SELECT digest FROM art_cast WHERE variant_id=? AND brand_id=?", variant, brand).Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return key, err
}

type Picture struct {
	Tags   []string
	Key    string
	Name   string
	Scenes []int
}

func linkPicture(ctx context.Context, c *sql.Conn, sh TopicShot, p Picture, ts string) error {
	scenes, _ := json.Marshal(p.Scenes)
	res, err := c.ExecContext(ctx, `INSERT INTO art_pictures(shot_id,topic_id,brand_id,digest,asset,scenes)
 SELECT ?,t.id,t.brand_id,a.digest,?,? FROM topics t JOIN art_library a ON a.brand_id=t.brand_id
 WHERE t.id=? AND a.digest=? AND a.status='approved'`, sh.ID, p.Name, string(scenes), sh.TopicID, p.Key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrArtChanged
	}
	_, err = c.ExecContext(ctx, `INSERT INTO footage_rights(rights_key,brand_id,kind,proof,platforms,attribution,updated_at)
 SELECT ?,a.brand_id,json_extract(permission,'$.kind'),json_extract(permission,'$.proof'),coalesce(json_extract(permission,'$.platforms'),'[]'),0,?
 FROM art_pictures p JOIN art_library a USING(brand_id,digest) WHERE p.shot_id=?`, sh.RightsKey(), ts, sh.ID)
	return err
}

func (s *Store) Pictures(ctx context.Context, brand, topic string) (map[string]Picture, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT a.shot_id,a.digest,a.asset,a.scenes,l.status FROM art_pictures a
 JOIN art_library l USING(brand_id,digest) WHERE a.brand_id=? AND a.topic_id=?`, brand, topic)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]Picture{}
	for rows.Next() {
		var shot, scenes, status string
		var p Picture
		if err = rows.Scan(&shot, &p.Key, &p.Name, &scenes, &status); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(scenes), &p.Scenes) != nil {
			return nil, artpack.ErrPack
		}
		if status != "approved" {
			p.Key = ""
		}
		result[shot] = p
	}
	return result, rows.Err()
}

func (s *Store) checkArt(ctx context.Context, id string, platforms ...string) error {
	rows, err := s.reader.QueryContext(ctx, `SELECT DISTINCT v.brand_id, json_extract(a.value,'$.key') FROM variants v,
 json_each(CASE WHEN json_valid(v.render_manifest) THEN v.render_manifest ELSE '{}' END,'$.stage') st,
 json_each(st.value,'$.art') a WHERE v.id=? UNION SELECT brand_id,digest FROM art_cast WHERE variant_id=?`, id, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	var refs [][2]string
	for rows.Next() {
		var r [2]string
		if err = rows.Scan(&r[0], &r[1]); err != nil {
			return err
		}
		refs = append(refs, r)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, r := range refs {
		a, err := s.ArtEdition(ctx, r[0], r[1])
		if err != nil || a.Allowed(platforms...) != nil {
			return ErrArtChanged
		}
	}
	return nil
}
