package runner

import (
	"io"
	"os"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Two programs start in the same moment. A long adapter took the output pipe of the other one along, and whoever read
// it waited for the adapter: the check of the computer called a working FFmpeg broken.
func TestAdapterTakesOnlyItsOwnPipes(t *testing.T) {
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), InheritHandle: 1}
	var r, w windows.Handle
	if err := windows.CreatePipe(&r, &w, &sa, 0); err != nil {
		t.Fatal(err)
	}
	foreign := os.NewFile(uintptr(r), "foreign")
	defer foreign.Close()
	p, err := spawnManaged([]string{"ping", "-n", "30", "127.0.0.1"}, "", os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.KillTree(); _, _ = p.Wait() }()
	_ = windows.CloseHandle(w) // the other program has ended
	ended := make(chan struct{})
	go func() { _, _ = io.ReadAll(foreign); close(ended) }()
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("чужий канал лишився відкритим в адаптера")
	}
	line := make([]byte, 4)
	if _, err := io.ReadFull(p.stdout, line); err != nil {
		t.Fatalf("власний канал адаптера не працює: %v", err)
	}
}
