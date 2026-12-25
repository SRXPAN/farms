package doctor

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
)

func TestAutostartModesAndConflicts(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	interactiveXML := `<Task><Triggers><LogonTrigger/></Triggers><Principals><Principal><LogonType>InteractiveToken</LogonType></Principal></Principals></Task>`
	s4uXML := `<Task><Triggers><BootTrigger/></Triggers><Principals><Principal><LogonType>S4U</LogonType></Principal></Principals></Task>`

	makeDeps := func(run bool, taskXML string, svc bool) Deps {
		return Deps{Run: func(_ context.Context, name string, _ ...string) (string, error) {
			switch {
			case name == "reg" && run:
				return `    Frankenstein    REG_SZ    "C:\Users\u\AppData\Local\Frankenstein\Frankenstein.exe" --minimized`, nil
			case name == "schtasks" && taskXML != "":
				return taskXML, nil
			case name == "sc" && svc:
				return "SERVICE_NAME: FarmWorkbench\nSTATE : 4 RUNNING", nil
			}
			return "", errors.New("not found")
		}}
	}

	cases := []struct {
		name         string
		run          bool
		taskXML      string
		svc          bool
		wantStatus   Status
		wantMode     string
		wantHeadless bool
		wantWarn     bool
	}{
		{"none", false, "", false, StatusSKIP, "none", false, false},
		{"frankenstein_tray", true, "", false, StatusOK, "frankenstein", false, false},
		{"at_logon_task", false, interactiveXML, false, StatusOK, "at_logon", false, false},
		{"headless_s4u_task", false, s4uXML, false, StatusOK, "headless_s4u", true, false},
		{"windows_service", false, "", true, StatusOK, "service", true, false},
		{"dual_frankenstein_and_at_logon", true, interactiveXML, false, StatusWARN, "at_logon", false, true},
		{"dual_frankenstein_and_service", true, "", true, StatusWARN, "service", true, true},
		{"dual_s4u_and_service", false, s4uXML, true, StatusWARN, "service", true, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := makeDeps(tc.run, tc.taskXML, tc.svc)
			info := AutostartMode(context.Background(), d)
			if info.Mode != tc.wantMode {
				t.Fatalf("mode=%q, want %q (%+v)", info.Mode, tc.wantMode, info)
			}
			if info.Headless != tc.wantHeadless {
				t.Fatalf("headless=%v, want %v (%+v)", info.Headless, tc.wantHeadless, info)
			}
			if (info.Warning != "") != tc.wantWarn {
				t.Fatalf("warning=%q, wantWarn=%v", info.Warning, tc.wantWarn)
			}
			got := checkAutostart(context.Background(), d)
			if got.Status != tc.wantStatus {
				t.Fatalf("check status=%s, want %s (detail=%s)", got.Status, tc.wantStatus, got.Detail)
			}
			if tc.wantWarn && !strings.Contains(got.Detail, "кілька автозапусків") {
				t.Fatalf("expected dual-autostart warning in detail, got %q", got.Detail)
			}
		})
	}
}
