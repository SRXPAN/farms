// Command release prepares the version files of a Setup: the signed list of components, the list of files and the
// licences. It runs on the PC of the developer and never enters the package (docs/DESKTOP_BUILD.md).
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"farms/internal/components"
)

const usage = `release <команда>
  keygen   -key файл                    створює ключ підпису й показує відкриту половину для internal/components
  pin                                   складає config/components.json: завантажує кожен файл і записує розмір та SHA-256
  sign     -key файл                    підписує config/components.json
  pack     -dir тека -version версія    збирає файли версії для Setup і записує їх список у package.json
  kit      -dir тека -shell файл -version версія -from версія -key файл -out тека
                                        складає підписане оновлення для встановлених програм
  licenses -out файл                    збирає тексти ліцензій ядра й оболонки
  check    [-dir тека]                  шукає відсутню залежність до випуску Setup`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	root := fs.String("root", ".", "корінь репозиторію")
	key := fs.String("key", os.Getenv("FRANKENSTEIN_RELEASE_KEY"), "файл із ключем підпису")
	dir := fs.String("dir", "", "тека пакета")
	version := fs.String("version", "", "версія")
	out := fs.String("out", "", "файл або тека результату")
	shell := fs.String("shell", "", "зібраний Frankenstein.exe")
	from := fs.String("from", "0.2.0", "найстаріша версія, яка оновлюється до цієї напряму")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	switch args[0] {
	case "keygen":
		return keygen(*key)
	case "pin":
		return pin(*root)
	case "sign":
		return sign(*root, *key)
	case "pack":
		return pack(*root, *dir, *version)
	case "kit":
		return kit(*root, *dir, *shell, *version, *from, *key, *out)
	case "licenses":
		return licenses(*root, *out)
	case "check":
		if *dir == "" {
			*dir = *root
		}
		if bad := components.CheckRelease(*dir); len(bad) > 0 {
			return errors.Join(bad...)
		}
		fmt.Println("Перелік підписано, усі залежності на місці")
		return nil
	}
	return errors.New(usage)
}

func keygen(name string) error {
	if name == "" {
		return errors.New("вкажіть -key: файл поза репозиторієм")
	}
	if _, err := os.Stat(name); err == nil {
		return fmt.Errorf("%s уже існує. Заміна ключа робить недійсними всі попередні переліки", name)
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(name, []byte(base64.StdEncoding.EncodeToString(private.Seed())), 0o600); err != nil {
		return err
	}
	fmt.Println(base64.StdEncoding.EncodeToString(public))
	return nil
}

func sign(root, name string) error {
	key, err := readKey(name)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(components.CatalogPath)))
	if err != nil {
		return err
	}
	if _, err := components.Parse(raw); err != nil {
		return err
	}
	sig := mark(key, raw)
	if !components.VerifySignature(raw, sig, components.PublicKey()) {
		return errors.New("ключ не відповідає відкритій половині в internal/components/catalog.go")
	}
	return os.WriteFile(filepath.Join(root, filepath.FromSlash(components.SignaturePath)), sig, 0o644)
}
