package components

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"farms/internal/toolchain"
)

// Dist names the package that brings an imported module when their names differ.
var dist = map[string]string{"cv2": "opencv_python", "PIL": "pillow", "piper": "piper_tts", "yaml": "pyyaml"}

// Modules an adapter may miss: the code asks for them inside of a try or only for an optional part.
var optionalModules = map[string]string{"rembg": "вирізання фону, docs/specs/distribution.md"}

// The names of the standard library of Python 3.11: sys.stdlib_module_names without the private ones.
const stdlib = ` __future__ abc aifc antigravity argparse array ast asynchat asyncio asyncore atexit audioop base64 bdb binascii bisect builtins bz2 cProfile calendar cgi cgitb chunk cmath cmd code codecs codeop collections colorsys compileall concurrent configparser contextlib contextvars copy copyreg crypt csv ctypes curses dataclasses datetime dbm decimal difflib dis distutils doctest email encodings ensurepip enum errno faulthandler fcntl filecmp fileinput fnmatch fractions ftplib functools gc genericpath getopt getpass gettext glob graphlib grp gzip hashlib heapq hmac html http idlelib imaplib imghdr imp importlib inspect io ipaddress itertools json keyword lib2to3 linecache locale logging lzma mailbox mailcap marshal math mimetypes mmap modulefinder msilib msvcrt multiprocessing netrc nis nntplib nt ntpath nturl2path numbers opcode operator optparse os ossaudiodev pathlib pdb pickle pickletools pipes pkgutil platform plistlib poplib posix posixpath pprint profile pstats pty pwd py_compile pyclbr pydoc pydoc_data pyexpat queue quopri random re readline reprlib resource rlcompleter runpy sched secrets select selectors shelve shlex shutil signal site smtpd smtplib sndhdr socket socketserver spwd sqlite3 sre_compile sre_constants sre_parse ssl stat statistics string stringprep struct subprocess sunau symtable sys sysconfig syslog tabnanny tarfile telnetlib tempfile termios textwrap this threading time timeit tkinter token tokenize tomllib trace traceback tracemalloc tty turtle turtledemo types typing unicodedata unittest urllib uu uuid venv warnings wave weakref webbrowser winreg winsound wsgiref xdrlib xml xmlrpc zipapp zipfile zipimport zlib zoneinfo `

var importLine = regexp.MustCompile(`(?m)^[ \t]*(?:from[ \t]+([A-Za-z_]\w*)[\w.]*[ \t]+import|import[ \t]+([A-Za-z_][\w., \t]*))`)

// CheckRelease finds a part the package would miss on a buyer's PC. program is the folder Setup is made of. It returns
// every problem at once and needs neither the network nor an installation.
func CheckRelease(program string) []error {
	c, err := Load(program)
	if err != nil {
		return []error{err}
	}
	return checkRelease(program, c)
}

func checkRelease(program string, c Catalog) []error {
	var bad []error
	fail := func(format string, args ...any) { bad = append(bad, fmt.Errorf(format, args...)) }
	for _, id := range []string{"python", "ffmpeg"} {
		if x, ok := c.Find(id); !ok || !x.Required {
			fail("у переліку немає обов’язкового компонента %s", id)
		}
	}
	voices, envs := 0, map[string]bool{}
	for _, x := range c.Components {
		if x.Language != "" {
			voices++
		}
		if x.Kind != KindPythonEnv {
			continue
		}
		adapter := path.Dir(x.Target)
		envs[adapter] = true
		if len(x.Check) == 0 {
			fail("%s: немає пробного запуску", x.ID)
		}
		for _, name := range []string{"adapter.json", "main.py", "uv.lock"} {
			if _, err := os.Stat(filepath.Join(program, filepath.FromSlash(adapter), name)); err != nil {
				fail("%s: у пакеті немає %s/%s", x.ID, adapter, name)
			}
		}
		for _, err := range checkEnv(program, x) {
			fail("%s: %w", x.ID, err)
		}
	}
	if voices == 0 {
		fail("у переліку немає жодного голосу")
	}
	for _, adapter := range BaseAdapters {
		if !envs[adapter] {
			fail("для %s немає середовища Python", adapter)
		}
	}
	return append(bad, checkVoices(program, c)...)
}

// BaseAdapters make a video from the clips of the author without the network (docs/specs/distribution.md).
var BaseAdapters = []string{"adapters/ingestion/footage_scout", "adapters/mutator/tts", "adapters/renderer/ffmpeg_stable_ts"}

// checkEnv compares the packages of one environment with uv.lock and with what the code of the adapter imports.
func checkEnv(program string, c Component) []error {
	dir := filepath.Join(program, filepath.FromSlash(path.Dir(c.Target)))
	lock, err := os.ReadFile(filepath.Join(dir, "uv.lock"))
	if err != nil {
		return []error{err}
	}
	var bad []error
	if HashLock(lock) != c.LockSHA256 {
		bad = append(bad, errors.New("uv.lock змінено після складання переліку. Повторіть go run ./cmd/release pin і sign"))
	}
	wheels, err := Wheels(lock)
	if err != nil {
		return append(bad, err)
	}
	have := map[string]bool{}
	packages := " "
	for _, f := range c.Files {
		have[f.SHA256] = true
		packages += strings.ToLower(strings.SplitN(wheelName(f), "-", 2)[0]) + " "
	}
	for _, w := range wheels {
		if !have[w.SHA256] {
			bad = append(bad, fmt.Errorf("у переліку немає пакета %s", wheelName(w)))
		}
	}
	if len(c.Files) > len(wheels) {
		bad = append(bad, errors.New("у переліку є зайвий пакет"))
	}
	modules, err := imports(dir)
	if err != nil {
		return append(bad, err)
	}
	for _, m := range modules {
		name := m
		if other, ok := dist[m]; ok {
			name = other
		}
		if _, optional := optionalModules[m]; !optional && !strings.Contains(packages, " "+strings.ToLower(name)) {
			bad = append(bad, fmt.Errorf("код імпортує %s, а такого пакета в переліку немає", m))
		}
	}
	return bad
}

// imports lists the foreign modules of an adapter: neither its own files nor the standard library.
func imports(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.py"))
	if err != nil {
		return nil, err
	}
	own := map[string]bool{}
	for _, f := range files {
		own[strings.TrimSuffix(filepath.Base(f), ".py")] = true
	}
	var out []string
	for _, f := range files {
		if strings.HasPrefix(filepath.Base(f), "test_") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		for _, m := range importLine.FindAllStringSubmatch(string(raw), -1) {
			for _, name := range strings.Split(m[1]+m[2], ",") {
				name, _, _ = strings.Cut(strings.TrimSpace(name), " ")
				name, _, _ = strings.Cut(name, ".")
				if name == "" || own[name] || strings.Contains(stdlib, " "+name+" ") || slices.Contains(out, name) {
					continue
				}
				out = append(out, name)
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

// checkVoices holds the list to the weights this version was tested with.
func checkVoices(program string, c Catalog) []error {
	raw, err := os.ReadFile(filepath.Join(program, "config", "models_manifest.json"))
	if err != nil {
		return []error{err}
	}
	var known toolchain.ModelManifest
	if err := json.Unmarshal(raw, &known); err != nil {
		return []error{err}
	}
	var bad []error
	for _, x := range c.Components {
		for _, f := range x.Files {
			if x.Language == "" || !strings.HasSuffix(f.Name, ".onnx") && !strings.HasSuffix(f.Name, ".bin") {
				continue
			}
			i := slices.IndexFunc(known.Models, func(m toolchain.ModelEntry) bool { return m.Path == x.Target+"/"+f.Name })
			switch {
			case i < 0:
				bad = append(bad, fmt.Errorf("%s: голосу %s немає в models_manifest.json", x.ID, f.Name))
			case !strings.EqualFold(known.Models[i].SHA256, f.SHA256):
				bad = append(bad, fmt.Errorf("%s: SHA-256 голосу %s не той, що перевірено", x.ID, f.Name))
			case strings.Contains(strings.ToLower(known.Models[i].License), "research"):
				bad = append(bad, fmt.Errorf("%s: голос %s дозволено лише для досліджень", x.ID, f.Name))
			}
		}
	}
	return bad
}
