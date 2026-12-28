package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"farms/internal/vault"
)

// Where a value came from.
const (
	SourceProcess = "process" // a variable of the Windows process; it wins over everything, even when empty
	SourceVault   = "vault"   // the protected storage
	SourceFile    = "file"    // .env
)

var (
	// ErrFixedByProcess means that a saved value would have no effect.
	ErrFixedByProcess = errors.New("значення задає змінна середовища Windows, програма не може його змінити")
	paramName         = regexp.MustCompile("^[A-Z][A-Z0-9_]{1,99}$")
)

// readValues merges .env with the vault. A key typed into .env by hand is newer than the protected one, so it wins;
// OpenSecrets reports it until it is moved.
func readValues(envPath string) (map[string]string, map[string]string, error, error) {
	raw, err := readEnv(envPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil, fmt.Errorf("%w: %s", ErrEnvMissing, envPath)
		}
		return nil, nil, nil, fmt.Errorf("не вдалося відкрити %s: %w", envPath, err)
	}
	values, err := ParseDotenv(bytes.NewReader(raw))
	if err != nil {
		return nil, nil, nil, err
	}
	sources := map[string]string{}
	for key, value := range values {
		if strings.TrimSpace(value) != "" {
			sources[key] = SourceFile
		}
	}
	kept, vaultErr := vault.Read(envPath)
	for key, value := range kept {
		if sources[key] == "" {
			values[key], sources[key] = value, SourceVault
		}
	}
	return values, sources, vaultErr, nil
}

func readEnv(path string) ([]byte, error) { return vault.ReadFile(path) }

// Source names the place a value comes from, "" for a value nobody has set.
func (c Config) Source(key string) string {
	if value, ok := os.LookupEnv(key); ok {
		if strings.TrimSpace(value) == "" && c.sources[key] == "" {
			return ""
		}
		return SourceProcess
	}
	return c.sources[key]
}

// VaultError explains why the protected keys are closed, nil when they are open or absent.
func (c Config) VaultError() error { return c.vaultErr }

// OpenSecrets lists the secrets that lie in .env as plain text.
func (c Config) OpenSecrets() []string { return c.secretsFrom(SourceFile) }

// ProtectedSecrets lists the secrets that come from the vault.
func (c Config) ProtectedSecrets() []string { return c.secretsFrom(SourceVault) }

func (c Config) secretsFrom(place string) []string {
	var out []string
	for key, source := range c.sources {
		if source == place && IsSecret(key) {
			out = append(out, key)
		}
	}
	slices.Sort(out)
	return out
}

// FixedByProcess reports whether a variable of the process decides the value, so nothing saved can change it.
func FixedByProcess(key string) bool {
	_, ok := os.LookupEnv(key)
	return ok
}

// With returns the configuration as it would be after saving the changes. Nothing is written. An empty value erases.
// The result is a candidate for a check: it does not follow the file.
func (c Config) With(changes map[string]string) (Config, error) {
	values, sources, vaultErr, err := readValues(c.path)
	if err != nil {
		return Config{}, err
	}
	for key, value := range changes {
		values[key] = value
		sources[key] = ""
	}
	return build("", values, sources, vaultErr), nil
}

// Save stores the changes: secrets in the vault, the rest in .env. An empty value erases. The .env.bak of older
// versions loses its copies of the secrets. Where Windows cannot protect a key, .env keeps it as before.
func Save(envPath string, changes map[string]string) error {
	for key, value := range changes {
		if !paramName.MatchString(key) || strings.ContainsAny(value, "\r\n\x00") {
			return errors.New("некоректне значення для " + key)
		}
		if FixedByProcess(key) {
			return fmt.Errorf("%s: %w", key, ErrFixedByProcess)
		}
	}
	unlock, err := vault.Lock(envPath)
	if err != nil {
		return err
	}
	defer unlock()
	secret, open := map[string]string{}, map[string]string{}
	for key, value := range changes {
		if vault.Supported && IsSecret(key) {
			secret[key], open[key] = value, ""
		} else {
			open[key] = value
		}
	}
	if len(secret) == 0 {
		return editEnv(envPath, open)
	}
	kept, err := vault.ReadOwn(envPath)
	if err != nil {
		return err
	}
	before := maps.Clone(kept)
	for key, value := range secret {
		if value == "" {
			delete(kept, key)
		} else {
			kept[key] = value
		}
	}
	if err := vault.Write(envPath, kept); err != nil {
		return err
	}
	if err := confirm(envPath, kept); err == nil {
		err = editEnv(envPath, open)
		if err == nil {
			return cleanBackup(envPath, slices.Collect(maps.Keys(secret)))
		}
	}
	return errors.Join(errors.New("не вдалося зберегти ключ, діє попередній"), vault.Write(envPath, before))
}

func confirm(envPath string, want map[string]string) error {
	got, err := vault.ReadOwn(envPath)
	if err != nil {
		return err
	}
	if !maps.Equal(got, want) {
		return errors.New("збережені ключі не збіглися з введеними")
	}
	return nil
}

// Protect moves every secret of .env into the vault. The old copies are erased only after the vault was read back,
// and a failure returns both files to what they were. It returns the names of the moved keys.
func Protect(envPath string) ([]string, error) {
	if !vault.Supported {
		return nil, vault.ErrUnsupported
	}
	unlock, err := vault.Lock(envPath)
	if err != nil {
		return nil, err
	}
	defer unlock()
	raw, err := readEnv(envPath)
	if err != nil {
		return nil, err
	}
	values, err := ParseDotenv(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	before, err := vault.ReadOwn(envPath)
	if err != nil {
		return nil, err
	}
	existed := vault.Exists(envPath)
	kept, blank := maps.Clone(before), map[string]string{}
	for key, value := range values {
		if value = strings.TrimSpace(value); IsSecret(key) && value != "" {
			kept[key], blank[key] = value, ""
		}
	}
	if len(blank) == 0 {
		return nil, cleanBackup(envPath, nil)
	}
	undo := func(cause error) ([]string, error) {
		failed := vault.WriteAtomic(envPath, raw, nil)
		if existed {
			failed = errors.Join(failed, vault.Write(envPath, before))
		} else {
			failed = errors.Join(failed, vault.Remove(envPath))
		}
		if failed != nil {
			return nil, errors.Join(cause, failed)
		}
		return nil, fmt.Errorf("ключі не перенесено, усе лишилося як було: %w", cause)
	}
	if err := vault.Write(envPath, kept); err != nil {
		return undo(err)
	}
	if err := confirm(envPath, kept); err != nil {
		return undo(err)
	}
	if err := editEnv(envPath, blank, blankComments); err != nil {
		return undo(err)
	}
	after, _, vaultErr, err := readValues(envPath)
	if err = errors.Join(vaultErr, err); err != nil {
		return undo(err)
	}
	for key, value := range values {
		if strings.TrimSpace(after[key]) != strings.TrimSpace(value) {
			return undo(errors.New("після перенесення змінилося значення " + key))
		}
	}
	return slices.Sorted(maps.Keys(blank)), cleanBackup(envPath, nil)
}

// Unprotect is the way back: the keys return to .env as plain text and the vault is deleted after a comparison.
func Unprotect(envPath string) ([]string, error) {
	unlock, err := vault.Lock(envPath)
	if err != nil {
		return nil, err
	}
	defer unlock()
	kept, err := vault.ReadOwn(envPath)
	if err != nil {
		return nil, err
	}
	raw, err := readEnv(envPath)
	if err != nil {
		return nil, err
	}
	values, err := ParseDotenv(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	for key := range kept {
		if strings.TrimSpace(values[key]) != "" {
			delete(kept, key) // typed by hand later, already in force
		}
	}
	err = editEnv(envPath, kept)
	if err == nil {
		var back []byte
		if back, err = readEnv(envPath); err == nil {
			values, err = ParseDotenv(bytes.NewReader(back))
		}
	}
	for key, value := range kept {
		if err == nil && values[key] != value {
			err = errors.New("значення " + key + " не збіглося")
		}
	}
	if err != nil {
		return nil, errors.Join(fmt.Errorf("ключі лишилися захищеними: %w", err), vault.WriteAtomic(envPath, raw, nil))
	}
	return slices.Sorted(maps.Keys(kept)), vault.Remove(envPath)
}
