package mcpserver

import (
	"strings"
	"testing"
	"time"
)

func TestCallLimitPerAccount(t *testing.T) {
	l := &callLimiter{hits: map[string][]time.Time{}}
	now := time.Now()
	for i := 0; i < CallsPerWindow; i++ {
		if ok, _ := l.allow("usr_a", now.Add(time.Duration(i)*time.Millisecond)); !ok {
			t.Fatalf("call %d refused", i+1)
		}
	}
	ok, wait := l.allow("usr_a", now.Add(time.Second))
	if ok || wait <= 0 || wait > CallWindow {
		t.Fatalf("call over the limit: ok %v wait %v", ok, wait)
	}
	if ok, _ := l.allow("usr_b", now.Add(time.Second)); !ok {
		t.Fatal("another account was limited")
	}
	if ok, _ := l.allow("usr_a", now.Add(CallWindow+time.Second)); !ok {
		t.Fatal("still limited after the window")
	}
	if msg := callLimitError(wait).Error(); !strings.Contains(msg, "at most 300 every 10 minutes") || !strings.Contains(msg, "Nothing was changed") {
		t.Errorf("message: %s", msg)
	}
}
