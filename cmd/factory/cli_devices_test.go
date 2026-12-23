package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestDeviceSetupCommands(t *testing.T) {
	t.Setenv("PROXY_US_1", "http://test.invalid:8123")
	for _, args := range [][]string{
		{"provision", "--id", "device", "--region", "US"},
		{"provision", "--id", "device", "--proxy-key", "PROXY_US_1"},
		{"warmup"},
		{"warmup", "--id", "device", "unexpected"},
	} {
		var stdout, stderr bytes.Buffer
		if code := runDevices(args, &stdout, &stderr, nil); code != 2 || !strings.Contains(stderr.String(), "-id") {
			t.Errorf("args %v: code %d, stderr %q", args, code, stderr.String())
		}
	}
	for _, args := range [][]string{
		{"provision", "--id", "missing", "--region", "US", "--proxy-key", "PROXY_US_1"},
		{"warmup", "--id", "missing"},
	} {
		var stdout, stderr bytes.Buffer
		args = append(args, "--root", t.TempDir())
		if code := runDevices(args, &stdout, &stderr, nil); code != 1 || !strings.Contains(stderr.String(), "пристрій не знайдено") {
			t.Errorf("args %v: code %d, stderr %q", args, code, stderr.String())
		}
	}
}
