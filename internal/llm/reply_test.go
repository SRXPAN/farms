package llm

import (
	"context"
	"testing"
)

func TestDraftNeverFallsBack(t *testing.T) {
	for _, code := range []int{200, 400} {
		cloud, local := &recorded{}, &recorded{}
		cs := llmServer(t, cloud, 200, "")
		defer cs.Close()
		ls := llmServer(t, local, code, `{"reply":"thank you"}`)
		defer ls.Close()
		called, released := false, false
		c := NewClient(hybridConfig(cs.URL, ls.URL), nil, nil).WithGPULock(func(context.Context) (func(), error) { called = true; return func() { released = true }, nil })
		reply, e := c.DraftReply(context.Background(), "hello")
		if (code == 200 && (e != nil || reply != "thank you")) || (code == 400 && e == nil) || !called || !released || len(cloud.reqs) > 0 || len(local.reqs) == 0 {
			t.Fatal(e, reply, called, released)
		}
	}
}
