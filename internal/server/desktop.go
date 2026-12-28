package server

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"farms/internal/programs"
	"farms/internal/toolchain"
)

// desktop opens windows of the system. Its zero value works with the real ones.
type desktop struct {
	show   func(file string)
	choose func(ctx context.Context, ask pickAsk) (string, error)
	open   sync.Mutex // one window at a time
}

// reveal selects a file in Explorer.
func (d *desktop) reveal(file string) {
	if d.show != nil {
		d.show(file)
	} else if runtime.GOOS == "windows" {
		_ = exec.Command("explorer.exe", "/select,", filepath.Clean(file)).Start()
	}
}

// picker is constant: what the owner typed reaches it only through the environment.
const picker = `$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = New-Object Text.UTF8Encoding $false
Add-Type -AssemblyName System.Windows.Forms
[Windows.Forms.Application]::EnableVisualStyles()
$owner = New-Object Windows.Forms.Form -Property @{ TopMost = $true; ShowInTaskbar = $false; Opacity = 0; FormBorderStyle = 'None'; StartPosition = 'CenterScreen'; Width = 1; Height = 1 }
$owner.Show(); $owner.Activate()
if ($env:PICK_KIND -eq 'folder') {
  $d = New-Object Windows.Forms.FolderBrowserDialog -Property @{ Description = $env:PICK_TITLE; SelectedPath = $env:PICK_FOLDER }
} else {
  $d = New-Object Windows.Forms.OpenFileDialog -Property @{ Title = $env:PICK_TITLE; Filter = $env:PICK_FILTER; InitialDirectory = $env:PICK_FOLDER; CheckFileExists = $true }
}
if ($d.ShowDialog($owner) -eq [Windows.Forms.DialogResult]::OK) { if ($env:PICK_KIND -eq 'folder') { [Console]::Out.Write($d.SelectedPath) } else { [Console]::Out.Write($d.FileName) } }
$owner.Close()`

// pick returns the chosen file or folder, "" when the person closed the window.
func (d *desktop) pick(ctx context.Context, ask pickAsk) (string, error) {
	if !d.open.TryLock() {
		return "", errors.New("вікно вибору вже відкрите")
	}
	defer d.open.Unlock()
	if d.choose != nil {
		return d.choose(ctx, ask)
	}
	if !programs.Desktop() {
		return "", errors.New("програма працює без екрана, тому впишіть шлях у поле")
	}
	folder := ask.Start
	for folder != "" { // the nearest folder that exists
		if st, err := os.Stat(folder); err == nil && st.IsDir() {
			break
		}
		if up := filepath.Dir(folder); up != folder {
			folder = up
		} else {
			folder = ""
		}
	}
	filter := "Усі файли|*.*"
	if ask.Kind == "exe" {
		filter = "Програми|*.exe"
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-STA", "-Command", picker)
	cmd.Env = append(toolchain.FilterAllowedEnv(os.Environ()), "PICK_KIND="+ask.Kind, "PICK_TITLE="+ask.Title, "PICK_FILTER="+filter, "PICK_FOLDER="+folder)
	programs.Hide(cmd)
	out, err := cmd.Output()
	if err != nil {
		return "", errors.New("вікно вибору не відкрилося, впишіть шлях у поле")
	}
	return strings.TrimSpace(string(out)), nil
}
