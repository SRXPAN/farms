// Package programs finds the optional programs of this computer and checks the one an owner chose before it is used.
package programs

import (
	"bytes"
	"context"
	"debug/pe"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"

	"farms/internal/toolchain"
)

type program struct {
	file    string         // the usual name of the file
	name    *regexp.Regexp // names that may be started at all: a stranger is never run to learn what it is
	version []string
	answer  *regexp.Regexp // what the right program says, with its version
	folders []string       // where its installers put it, see find.go
}

var known = map[string]program{
	"ADB_PATH": {file: "adb.exe", name: regexp.MustCompile(`(?i)^adb\.exe$`), version: []string{"version"},
		answer: regexp.MustCompile(`Android Debug Bridge version ([\d.]+)`), folders: []string{"platform-tools*", "platform-tools*/platform-tools", "scrcpy*"}},
	"SCRCPY_PATH": {file: "scrcpy.exe", name: regexp.MustCompile(`(?i)^scrcpy\.exe$`), version: []string{"--version"},
		answer: regexp.MustCompile(`(?m)^scrcpy v?([\d.]+)`), folders: []string{"scrcpy*", "scrcpy*/scrcpy*"}},
	"SINGBOX_PATH": {file: "sing-box.exe", name: regexp.MustCompile(`(?i)^sing-box[\w.-]*\.exe$`), version: []string{"version"},
		answer: regexp.MustCompile(`sing-box version v?([\d.]+)`), folders: []string{"sing-box*", "sing-box*/sing-box*"}},
	"RESTIC_PATH": {file: "restic.exe", name: regexp.MustCompile(`(?i)^restic[\w.-]*\.exe$`), version: []string{"version"},
		answer: regexp.MustCompile(`(?m)^restic v?([\d.]+)`), folders: []string{"restic*", "restic*/restic*"}},
	"WHISPER_CPP_PATH": {file: "whisper-cli.exe", name: regexp.MustCompile(`(?i)^(whisper-cli|main)\.exe$`), version: []string{"--version"},
		answer: regexp.MustCompile(`whisper\.cpp version: v?([\d.]+)`), folders: []string{"whisper*", "whisper*/whisper*"}},
}

// Known reports whether the parameter is the path of a program.
func Known(key string) bool { _, ok := known[key]; return ok }

// Resolve turns the value of a parameter into a file, "" when there is none.
func Resolve(root, key, value string) string {
	return toolchain.Resolve(root).Program(strings.TrimSuffix(known[key].file, ".exe"), value)
}

// Check starts the chosen program once with a harmless question. It answers with the version or with the reason why the
// file cannot serve. No protection of Windows is ever switched off for it.
func Check(ctx context.Context, root, key, value string) (version string, err error) {
	p, ok := known[key]
	if !ok {
		return "", errors.New("невідома програма")
	}
	file := Resolve(root, key, value)
	if file == "" {
		return "", errors.New("такого файла немає. Виберіть " + p.file + " або залиште поле порожнім")
	}
	if !p.name.MatchString(filepath.Base(file)) {
		return "", errors.New("це інший файл. Потрібен " + p.file)
	}
	if runtime.GOOS == "windows" {
		if err := fits(file); err != nil {
			return "", err
		}
	}
	out, err := Run(ctx, root, file, p.version...)
	if err != nil {
		return "", errors.New(why(err))
	}
	got := p.answer.FindStringSubmatch(out)
	if got == nil {
		return "", errors.New("файл запустився, але це не " + strings.TrimSuffix(p.file, ".exe"))
	}
	return strings.Trim(got[1], "."), nil
}

// fits reads the header of the file: a damaged download or a build for another processor is refused without a start.
func fits(file string) error {
	image, err := pe.Open(file)
	if err != nil {
		if errors.Is(err, os.ErrPermission) || errors.Is(err, errVirus) {
			return errors.New(blocked)
		}
		return errors.New("файл пошкоджено або він не є програмою Windows. Завантажте його ще раз")
	}
	defer image.Close()
	switch {
	case image.Machine == pe.IMAGE_FILE_MACHINE_I386, image.Machine == pe.IMAGE_FILE_MACHINE_AMD64, runtime.GOARCH == "arm64" && image.Machine == pe.IMAGE_FILE_MACHINE_ARM64:
		return nil
	}
	return errors.New("цей файл для іншого процесора. Завантажте варіант для Windows x64")
}

// Run starts a program without a window and without the keys of the farm in its environment.
func Run(ctx context.Context, root, file string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, file, args...)
	cmd.Env = toolchain.Resolve(root).Env(nil)
	cmd.WaitDelay = time.Second
	Hide(cmd)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return out.String(), err
}

const (
	blocked            = "Windows або антивірус не дозволяє запустити файл. Не вимикайте захист: завантажте програму ще раз з офіційного сайту, і якщо не допоможе, спитайте того, хто налаштовував цей комп’ютер"
	errVirus           = syscall.Errno(225) // ERROR_VIRUS_INFECTED
	libraryAbsent      = 0xC0000135
	entryPointNotFound = 0xC0000139
)

func why(err error) string {
	var code syscall.Errno
	var exit *exec.ExitError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "програма не відповіла за 20 секунд"
	case errors.As(err, &exit):
		if c := uint32(exit.ExitCode()); c == libraryAbsent || c == entryPointNotFound {
			return "поруч із програмою бракує її файлів. Розпакуйте весь архів і виберіть файл у тій папці"
		}
		return "програма завершилася з помилкою. Завантажте її ще раз"
	case errors.As(err, &code):
		switch code {
		case 5, 225, 226, 1260, 4551: // denied, virus found or removed, group policy, application control
			return blocked
		case 193, 216:
			return "цей файл не для вашої Windows. Завантажте варіант для Windows x64"
		case 740:
			return "програма просить права адміністратора, а їй вони не потрібні. Завантажте її ще раз з офіційного сайту"
		}
	}
	return "програма не запустилася. Завантажте її ще раз"
}
