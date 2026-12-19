package devices_test

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The upload crosses two real processes here: the adb_android adapter and the fake phone.
func TestProcessPublishRoutesThePhoneThroughItsProxy(t *testing.T) {
	setProxy := func(r *rig, host string, port int) {
		t.Helper()
		if _, err := r.svc.Store.UpdateDeviceWiFiProxy(context.Background(), r.dev.ID, "PROXY_US_1", host, port, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("applied before the upload", func(t *testing.T) {
		r := newRig(t, phone{})
		setProxy(r, "192.168.1.10", 18100)
		out, p, err := r.publish("draft", trickyASCII)
		if err != nil || out.State != "DRAFT_UPLOADED" {
			t.Fatalf("%+v %v", out, err)
		}
		if len(r.commits) != 1 || r.commits[0].Proxy != "192.168.1.10:18100" || p.Proxy != "192.168.1.10:18100" {
			t.Fatalf("the proxy must be active before the commit point: %+v", r.commits)
		}
	})
	t.Run("a phone without a key is left alone", func(t *testing.T) {
		r := newRig(t, phone{Proxy: "manual:1"})
		if out, p, err := r.publish("draft", trickyASCII); err != nil || out.State != "DRAFT_UPLOADED" || p.Proxy != "manual:1" {
			t.Fatalf("%+v %+v %v", out, p, err)
		}
	})
	for name, c := range map[string]struct {
		phone phone
		host  string
		port  int
		want  string
	}{
		"setting did not stick": {phone{LosesProxy: true}, "192.168.1.10", 18100, "не підтвердив"},
		"no gateway address":    {phone{}, "", 0, "wifi_proxy_host"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, c.phone)
			setProxy(r, c.host, c.port)
			out, p, err := r.publish("public", trickyASCII)
			if err == nil || out.State != "DEFERRED" || out.RetryAfter <= 0 || !strings.Contains(out.Reason, c.want) {
				t.Fatalf("want a later attempt because of %q, got %+v %v", c.want, out, err)
			}
			if len(r.commits) != 0 || p.Posted != "" || len(p.Files) != 0 {
				t.Fatalf("nothing may reach the phone without its proxy: %+v", p)
			}
			if dev, dErr := r.svc.Store.GetDevice(context.Background(), r.dev.ID); dErr != nil || dev.Status != "ONLINE" {
				t.Fatalf("the phone must be free again: %s %v", dev.Status, dErr)
			}
		})
	}
}
