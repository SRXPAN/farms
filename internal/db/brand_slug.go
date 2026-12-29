package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Official Ukrainian transliteration. The letters of the second table sound different at the start of a word.
var (
	latinLetters = map[rune]string{'а': "a", 'б': "b", 'в': "v", 'г': "h", 'ґ': "g", 'д': "d", 'е': "e", 'є': "ie", 'ж': "zh",
		'з': "z", 'и': "y", 'і': "i", 'ї': "i", 'й': "i", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r",
		'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch", 'ь': "", 'ю': "iu", 'я': "ia",
		'ё': "io", 'ъ': "", 'ы': "y", 'э': "e",
		'ą': "a", 'ć': "c", 'ę': "e", 'ł': "l", 'ń': "n", 'ó': "o", 'ś': "s", 'ź': "z", 'ż': "z", 'ä': "a", 'ö': "o", 'ü': "u", 'ß': "ss",
		'à': "a", 'â': "a", 'á': "a", 'ã': "a", 'ç': "c", 'é': "e", 'è': "e", 'ê': "e", 'ë': "e", 'í': "i", 'î': "i", 'ï': "i",
		'ñ': "n", 'ô': "o", 'õ': "o", 'ú': "u", 'û': "u", 'ù': "u"}
	firstLetters = map[rune]string{'є': "ye", 'ї': "yi", 'й': "y", 'ю': "yu", 'я': "ya"}
)

// maxSlug leaves room for "brand_" and a number inside the 64 characters of a safe ID.
const maxSlug = 48

// SlugFromName makes a safe Latin code of a human name: «Київ у кадрі» becomes kyiv_u_kadri.
func SlugFromName(name string) string {
	var b strings.Builder
	word := false // inside a word
	gap := false
	put := func(s string) {
		if gap && b.Len() > 0 {
			b.WriteByte('_')
		}
		gap = false
		b.WriteString(s)
	}
	text := strings.ReplaceAll(strings.ToLower(name), "зг", "zgh")
	for _, r := range text {
		latin, known := latinLetters[r]
		if first, ok := firstLetters[r]; ok && !word {
			latin = first
		}
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			put(string(r))
			word = true
		case known:
			if latin != "" {
				put(latin)
			}
			word = true
		case r == '\'' || r == '’' || r == 'ʼ' || unicode.Is(unicode.Mn, r):
			// An apostrophe does not split a word.
		default:
			gap, word = true, false
		}
	}
	slug := b.String()
	if len(slug) > maxSlug {
		slug = strings.TrimRight(slug[:maxSlug], "_")
	}
	if slug == "" {
		return "brand"
	}
	return slug
}

// MaxBrandName is how much of a name still fits the menus, the captions of files and the messages.
const MaxBrandName = 80

// CheckBrandName refuses a name nobody could read on a screen.
func CheckBrandName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxBrandName {
		return fmt.Errorf("напишіть назву бренду, до %d символів", MaxBrandName)
	}
	if !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool {
		return !unicode.IsPrint(r) && r != 0x200c && r != 0x200d // the two joiners belong to Persian, Hindi and emoji
	}) {
		return errors.New("у назві бренду є невидимі символи, напишіть її одним рядком звичайного тексту")
	}
	return nil
}

// CreateNamedBrand adds a brand that has no code of its own: it is made of the name, with _2, _3…
// when another brand already took it.
func (s *Store) CreateNamedBrand(ctx context.Context, b Brand, now time.Time) (Brand, error) {
	base := SlugFromName(b.Name)
	for n, tries := 1, 0; tries < 20; n++ {
		slug := base
		if n > 1 {
			slug = fmt.Sprintf("%s_%d", base, n)
		}
		taken, err := s.slugTaken(ctx, slug)
		if err != nil {
			return Brand{}, err
		}
		if taken {
			continue
		}
		b.Slug, b.ID = slug, ""
		created, err := s.CreateBrand(ctx, b, now)
		// Another form may take the code between the look and the insert.
		if err != nil && strings.Contains(strings.ToLower(err.Error()), "unique") {
			tries++
			continue
		}
		return created, err
	}
	return Brand{}, fmt.Errorf("не вдалося підібрати код для бренду %q", b.Name)
}

func (s *Store) slugTaken(ctx context.Context, slug string) (bool, error) {
	var n int
	err := s.reader.QueryRowContext(ctx, "SELECT 1 FROM brands WHERE slug=? OR id=? LIMIT 1", slug, "brand_"+slug).Scan(&n)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}
