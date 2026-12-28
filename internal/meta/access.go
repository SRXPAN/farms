package meta

import (
	"errors"
	"strings"

	"farms/internal/config"
)

// ByInstagram is the value of IG_LOGIN for a key issued by Instagram itself. Such a key works only on its own host.
// Without the parameter the key belongs to a Facebook page, as on farms connected before it appeared.
const ByInstagram = "instagram"

// Access tells which key, account and host one platform uses.
type Access struct {
	TokenKey, UserKey string // the names of the parameters
	Token, User, Base string
	Renewable         bool // the service prolongs the key by itself, without the secret of the application
}

// Hosts of the three services. Version v24.0 is served until February 2028.
const (
	FacebookBase  = "https://graph.facebook.com/v24.0/"
	InstagramBase = "https://graph.instagram.com/v24.0/"
	ThreadsBase   = "https://graph.threads.net/v1.0/"
)

// For reads the access of a platform. Fields may be empty when it is not connected.
func For(cfg config.Config, platform string) (Access, error) {
	var a Access
	switch platform {
	case "instagram":
		a = Access{TokenKey: "META_ACCESS_TOKEN", UserKey: "IG_USER_ID", Base: FacebookBase}
		if cfg.Value("IG_LOGIN") == ByInstagram {
			a.Base, a.Renewable = InstagramBase, true
		}
	case "threads":
		a = Access{TokenKey: "THREADS_ACCESS_TOKEN", UserKey: "THREADS_USER_ID", Base: ThreadsBase, Renewable: true}
		if cfg.Value(a.TokenKey) == "" && cfg.Value("META_ACCESS_TOKEN") != "" {
			a.TokenKey, a.Renewable = "META_ACCESS_TOKEN", false // one key for both platforms, as it was before
		}
	default:
		return a, errors.New("expected instagram or threads")
	}
	a.Token, _ = cfg.LookupSecret(a.TokenKey)
	a.User, _ = cfg.LookupSecret(a.UserKey)
	return a, nil
}

func (a Access) valid() error {
	if a.Token == "" || a.User == "" {
		return ErrDisabled
	}
	if !numeric.MatchString(a.User) || strings.ContainsAny(a.Token, " \r\n\t") {
		return errors.New("invalid Meta configuration")
	}
	return nil
}

// Refusals the owner can act on. The text of the service is never repeated: it may hold the key.
var (
	ErrKey    = errors.New("ключ Meta більше не діє. Створіть новий у кабінеті й замініть його в підключенні")
	ErrDenied = errors.New("ключ Meta не має дозволу на цю дію. Додайте дозвіл публікувати в кабінеті")
	ErrLimit  = errors.New("вичерпано ліміт Meta, програма повторить пізніше")
)

// Fault sorts the documented codes of the Graph API. It returns nil for the others.
func Fault(code int) error {
	switch {
	case code == 190:
		return ErrKey
	case code == 10 || code >= 200 && code <= 299:
		return ErrDenied
	case code == 4 || code == 17 || code == 32 || code == 613 || code == 9:
		return ErrLimit
	}
	return nil
}
