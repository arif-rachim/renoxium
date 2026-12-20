package llm

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestStub(t *testing.T) {
	boom := errors.New("boom")
	s := &Stub{Replies: []Response{{Text: "one"}, {Text: "two"}}, Errs: []error{boom, nil}}
	ctx := context.Background()
	if _, err := s.Complete(ctx, Request{}); !errors.Is(err, boom) {
		t.Fatalf("first call: %v", err)
	}
	for _, want := range []string{"one", "two", "two"} {
		if r, err := s.Complete(ctx, Request{}); err != nil || r.Text != want {
			t.Fatalf("got %q %v, want %q", r.Text, err, want)
		}
	}
	if len(s.Calls()) != 4 {
		t.Fatalf("%d calls", len(s.Calls()))
	}

	// Block waits until closed, or until the context ends.
	b := &Stub{Replies: []Response{{Text: "late"}}, Block: make(chan struct{})}
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := b.Complete(short, Request{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked call: %v", err)
	}
	close(b.Block)
	if r, err := b.Complete(ctx, Request{}); err != nil || r.Text != "late" {
		t.Fatalf("released: %q %v", r.Text, err)
	}

	// Delay makes the call slow.
	d := &Stub{Delay: 30 * time.Millisecond}
	start := time.Now()
	d.Complete(ctx, Request{})
	if time.Since(start) < 30*time.Millisecond {
		t.Fatal("no delay")
	}
}
