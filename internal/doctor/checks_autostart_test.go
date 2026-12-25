package doctor

import (
	"context"
	"errors"
	"runtime"
	"testing"
)

func TestAutostartWarnsAboutTwoLaunchers(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	deps := func(run, task bool) Deps {
		return Deps{Run: func(_ context.Context, name string, _ ...string) (string, error) {
			switch {
			case name == "reg" && run:
				return `    Frankenstein    REG_SZ    "C:\Users\u\AppData\Local\Frankenstein\Frankenstein.exe" --minimized`, nil
			case name == "schtasks" && task:
				return "Farm Workbench", nil
			}
			return "", errors.New("not found")
		}}
	}
	for _, tc := range []struct {
		run, task bool
		want      Status
	}{{true, true, StatusWARN}, {true, false, StatusOK}, {false, true, StatusOK}, {false, false, StatusSKIP}} {
		if got := checkAutostart(context.Background(), deps(tc.run, tc.task)); got.Status != tc.want {
			t.Errorf("run=%v task=%v: %s %s", tc.run, tc.task, got.Status, got.Detail)
		}
	}
}
