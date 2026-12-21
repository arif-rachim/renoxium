package platform

import (
	"testing"
	"time"
)

func TestAppLocksAreSeparatePerApp(t *testing.T) {
	var l appLocks
	unlockA := l.lock("a")
	done := make(chan struct{})
	go func() { l.lock("b", "c")(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a change to b waited for a")
	}
	got := make(chan struct{})
	go func() { l.lock("c", "a")(); close(got) }()
	select {
	case <-got:
		t.Fatal("a second change to a did not wait")
	case <-time.After(50 * time.Millisecond):
	}
	unlockA()
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("the waiting change to a never ran")
	}
	if len(l.m) != 0 {
		t.Fatalf("%d lock entries left", len(l.m))
	}
}
