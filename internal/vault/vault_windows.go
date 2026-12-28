//go:build windows

package vault

import (
	"crypto/sha1" // the documented derivation of a service SID, not a protection
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Supported reports whether this system can protect the keys.
const Supported = true

// Service is the background service of scripts/install_autostart.ps1.
const Service = "FarmWorkbench"

// Keeps other programs that use DPAPI without thinking from opening the file by accident. It is not a secret.
var purpose = []byte("frankenstein-farm-keys-v1")

func blob(data []byte) *windows.DataBlob {
	if len(data) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
}

func take(out *windows.DataBlob) []byte {
	view := unsafe.Slice(out.Data, out.Size)
	data := append([]byte(nil), view...)
	clear(view)
	_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return data
}

func seal(plain []byte, scope string) ([]byte, error) {
	flags := uint32(windows.CRYPTPROTECT_UI_FORBIDDEN)
	if scope == "service" {
		flags |= windows.CRYPTPROTECT_LOCAL_MACHINE
	}
	var out windows.DataBlob
	if err := windows.CryptProtectData(blob(plain), nil, blob(purpose), 0, nil, flags, &out); err != nil {
		return nil, fmt.Errorf("Windows не захистила ключі: %w", err)
	}
	return take(&out), nil
}

func unseal(data []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(blob(data), nil, blob(purpose), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	return take(&out), nil
}

func account() string {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return ""
	}
	return user.User.Sid.String()
}

// serviceSID is the account "NT SERVICE\<name>". Windows derives it from the name, the service need not exist yet.
func serviceSID(name string) string {
	h := sha1.New()
	for _, unit := range utf16.Encode([]rune(strings.ToUpper(name))) {
		_ = binary.Write(h, binary.LittleEndian, unit)
	}
	sum := h.Sum(nil)
	sid := "S-1-5-80"
	for i := 0; i < len(sum); i += 4 {
		sid += fmt.Sprintf("-%d", binary.LittleEndian.Uint32(sum[i:]))
	}
	return sid
}

// protect leaves the file to its owner and the system. The service may only read its copy.
func protect(path, scope string) error {
	owner := account()
	if owner == "" {
		return errors.New("не вдалося визначити користувача Windows")
	}
	list := "D:P(A;;FA;;;" + owner + ")(A;;FA;;;SY)"
	if scope == "service" {
		list += "(A;;FR;;;" + serviceSID(Service) + ")"
	}
	sd, err := windows.SecurityDescriptorFromString(list)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

// Restrict leaves a file that has to hold a secret for a moment to its owner and the system.
func Restrict(path string) error { return protect(path, "user") }

// ReadFile lets another part of the program replace the file while it is being read.
func ReadFile(path string) ([]byte, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(h), path)
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 4<<20))
}

// Lock serialises changes of the parameters between the window, the command line and the service.
func Lock(envPath string) (func(), error) {
	f, err := os.OpenFile(envPath+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	h := windows.Handle(f.Fd())
	for until := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var at windows.Overlapped
		if err = windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &at); err == nil {
			break
		}
		if time.Now().After(until) {
			_ = f.Close()
			return nil, errors.New("налаштування зараз змінює інше вікно, спробуйте ще раз")
		}
	}
	return func() {
		var at windows.Overlapped
		_ = windows.UnlockFileEx(h, 0, 1, 0, &at)
		_ = f.Close()
	}, nil
}
