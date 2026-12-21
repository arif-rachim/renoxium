package platform_test

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestIdleStagesCloseAndReopen(t *testing.T) {
	p := newPlatform(t)
	if _, err := p.CreateApp("usr_test", "al-noor"); err != nil {
		t.Fatal(err)
	}
	if res, err := p.ApplyChange(context.Background(), "al-noor", catalog(t)); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	if r := do(t, p, "GET", previewHost, "/", nil); r.status != 200 {
		t.Fatalf("preview: %d", r.status)
	}
	if p.OpenStages() == 0 {
		t.Fatal("no stage open after a request")
	}
	if n := p.EvictIdleStages(time.Hour); n != 0 {
		t.Fatalf("closed %d stages that were just used", n)
	}
	if n := p.EvictIdleStages(-time.Second); n == 0 || p.OpenStages() != 0 {
		t.Fatalf("closed %d, %d still open", n, p.OpenStages())
	}
	if r := do(t, p, "GET", previewHost, "/", nil); r.status != 200 || !strings.Contains(r.body, "Royal Oud") {
		t.Fatalf("preview after closing: %d", r.status)
	}
}

func TestCheckRestore(t *testing.T) {
	p := newPlatform(t)
	if _, err := p.CreateApp("usr_test", "al-noor"); err != nil {
		t.Fatal(err)
	}
	if res, err := p.ApplyChange(context.Background(), "al-noor", catalog(t)); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	if r, err := p.CheckRestore(); err != nil || r.Apps != 0 {
		t.Fatalf("before publish: %+v %v", r, err)
	}
	if _, err := p.Publish("al-noor", 0); err != nil {
		t.Fatal(err)
	}
	r, err := p.CheckRestore()
	if err != nil || r.Apps != 1 || r.Rows == 0 || len(r.Problems) != 0 {
		t.Fatalf("report: %+v %v", r, err)
	}
}
