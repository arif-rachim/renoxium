package platform_test

import (
	"context"
	"sync"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

// bgRecorder notes, per script run, whether it was marked as background.
type bgRecorder struct {
	sandbox.Sandbox
	mu   sync.Mutex
	runs []bool
}

func (r *bgRecorder) Run(ctx context.Context, src string, req sandbox.Request, host sandbox.Host) (sandbox.Response, error) {
	r.mu.Lock()
	r.runs = append(r.runs, sandbox.IsBackground(ctx))
	r.mu.Unlock()
	return r.Sandbox.Run(ctx, src, req, host)
}

func (r *bgRecorder) take() []bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	runs := r.runs
	r.runs = nil
	return runs
}

// The pages apply_change renders to check them run as background work, so
// owners building at once cannot take the workers kept for visitors; a
// visitor's own request is not background.
func TestApplyChangeChecksRunInBackground(t *testing.T) {
	rec := &bgRecorder{Sandbox: sandbox.NewGoja()}
	p := newPlatformWith(t, rec)
	ctx := context.Background()
	if _, err := p.CreateApp("usr_1", "shop"); err != nil {
		t.Fatal(err)
	}
	res, err := p.ApplyChange(ctx, "shop", &appdef.App{Scripts: map[string]string{"home": `function handle(req) { return { text: "hi" } }`},
		Routes: []appdef.Route{{Method: "GET", Path: "/", Script: "home"}}})
	if err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	runs := rec.take()
	if len(runs) == 0 {
		t.Fatal("the checks ran no script")
	}
	for i, bg := range runs {
		if !bg {
			t.Errorf("check run %d was not background", i)
		}
	}
	if _, err := p.Publish("shop", 0); err != nil {
		t.Fatal(err)
	}
	rec.take()
	if r := do(t, p, "GET", "shop.renoxium.test", "/", nil); r.status != 200 {
		t.Fatalf("visitor GET: %d %s", r.status, r.body)
	}
	visitor := rec.take()
	if len(visitor) == 0 {
		t.Fatal("the visitor's request ran no script")
	}
	for _, bg := range visitor {
		if bg {
			t.Error("a visitor's request ran as background")
		}
	}
}
