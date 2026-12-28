package components

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A uv.lock read as far as a release needs it: which wheels make up the environment of one adapter on Windows.

type lockDep struct {
	name   string
	extras []string
	marker string
}

type lockPackage struct {
	name, version string
	deps          []lockDep
	extras        map[string][]lockDep
	wheels        []File
	virtual       bool // the adapter itself
}

var (
	lockString = regexp.MustCompile(`^(\w+) = "([^"]*)"`)
	lockWheel  = regexp.MustCompile(`\{ url = "([^"]+\.whl)", hash = "sha256:([0-9a-f]{64})", size = (\d+)`)
	lockItem   = regexp.MustCompile(`\{ name = "([^"]+)"([^}]*)\}`)
	lockExtra  = regexp.MustCompile(`extra = \[([^\]]*)\]`)
	lockMarker = regexp.MustCompile(`marker = "([^"]*)"`)
	lockList   = regexp.MustCompile(`^([\w-]+) = \[`)
)

// HashLock is the SHA-256 of a uv.lock without regard to its line ends.
func HashLock(raw []byte) string {
	sum := sha256.Sum256(Canonical(raw))
	return hex.EncodeToString(sum[:])
}

func parseLock(raw string) map[string]*lockPackage {
	out := map[string]*lockPackage{}
	for _, block := range strings.Split(string(Canonical([]byte(raw))), "[[package]]\n")[1:] {
		p := &lockPackage{extras: map[string][]lockDep{}}
		section, list := "", ""
		for line := range strings.Lines(block) {
			line = strings.TrimRight(line, "\n")
			if strings.HasPrefix(line, "[") {
				section, list = strings.Trim(line, "[]"), ""
				continue
			}
			if m := lockList.FindStringSubmatch(line); m != nil {
				list = m[1]
			}
			if section == "" {
				if m := lockString.FindStringSubmatch(line); m != nil {
					switch m[1] {
					case "name":
						p.name = m[2]
					case "version":
						p.version = m[2]
					}
				}
				if strings.HasPrefix(line, "source = ") {
					p.virtual = strings.Contains(line, "virtual") || strings.Contains(line, "editable")
				}
			}
			switch {
			case section == "" && list == "wheels":
				if m := lockWheel.FindStringSubmatch(line); m != nil {
					size, _ := strconv.ParseInt(m[3], 10, 64)
					p.wheels = append(p.wheels, File{URL: m[1], SHA256: m[2], Size: size})
				}
			case section == "" && list == "dependencies":
				p.deps = append(p.deps, lockDeps(line)...)
			case section == "package.optional-dependencies" && list != "":
				p.extras[list] = append(p.extras[list], lockDeps(line)...)
			}
		}
		out[p.name] = p
	}
	return out
}

func lockDeps(line string) []lockDep {
	var out []lockDep
	for _, m := range lockItem.FindAllStringSubmatch(line, -1) {
		d := lockDep{name: m[1]}
		if x := lockExtra.FindStringSubmatch(m[2]); x != nil {
			for _, name := range strings.Split(x[1], ",") {
				d.extras = append(d.extras, strings.Trim(name, ` "`))
			}
		}
		if x := lockMarker.FindStringSubmatch(m[2]); x != nil {
			d.marker = x[1]
		}
		out = append(out, d)
	}
	return out
}

// Wheels returns the packages an adapter needs on Windows without its optional groups, one wheel for each.
func Wheels(lock []byte) ([]File, error) {
	all := parseLock(string(lock))
	var queue []lockDep
	for _, p := range all {
		if p.virtual {
			queue = append(queue, p.deps...)
		}
	}
	if len(queue) == 0 {
		return nil, fmt.Errorf("uv.lock не називає залежностей адаптера")
	}
	seen, out := map[string]bool{}, []File{}
	for len(queue) > 0 {
		d := queue[0]
		queue = queue[1:]
		switch d.marker {
		case "", "sys_platform == 'win32'":
		default:
			return nil, fmt.Errorf("невідома умова %q для %s", d.marker, d.name)
		}
		p := all[d.name]
		if p == nil {
			return nil, fmt.Errorf("у uv.lock немає пакета %s", d.name)
		}
		for _, extra := range d.extras {
			queue = append(queue, p.extras[extra]...)
		}
		if seen[p.name] {
			continue
		}
		seen[p.name] = true
		queue = append(queue, p.deps...)
		best, score := File{}, 0
		for _, w := range p.wheels {
			if s := wheelScore(wheelName(w)); s > score {
				best, score = w, s
			}
		}
		if score == 0 {
			return nil, fmt.Errorf("для %s %s немає готового пакета Windows x64: його довелося б збирати на ПК покупця", p.name, p.version)
		}
		out = append(out, best)
	}
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(wheelName(a), wheelName(b)) })
	return out, nil
}

func wheelName(f File) string { return f.URL[strings.LastIndex(f.URL, "/")+1:] }

// wheelScore prefers the most exact build for CPython 3.11 on Windows x64. Zero does not run there.
func wheelScore(name string) int {
	parts := strings.Split(strings.TrimSuffix(name, ".whl"), "-")
	if len(parts) < 5 {
		return 0
	}
	py, abi, platform := parts[len(parts)-3], parts[len(parts)-2], parts[len(parts)-1]
	minor := func() bool {
		n, err := strconv.Atoi(strings.TrimPrefix(py, "cp3"))
		return err == nil && n <= 11
	}
	switch {
	case platform == "win_amd64" && py == "cp311" && (abi == "cp311" || abi == "none"):
		return 5
	case platform == "win_amd64" && abi == "abi3" && minor():
		return 4
	case platform == "win_amd64" && strings.Contains(py, "py3") && abi == "none":
		return 3
	case platform == "any" && abi == "none" && (strings.Contains(py, "py3") || py == "cp311"):
		return 1
	}
	return 0
}
