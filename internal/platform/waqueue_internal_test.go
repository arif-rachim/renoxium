package platform

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// runQueue starts the WhatsApp job loop and stops it when the test ends.
func runQueue(t *testing.T, p *Platform, workers int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.RunWhatsAppJobs(ctx, workers, 10*time.Millisecond)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

func queuePlatform(t *testing.T) *Platform {
	t.Helper()
	p, err := New(Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func waitFor(t *testing.T, within time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestWhatsAppQueueOrder(t *testing.T) {
	p := queuePlatform(t)
	var mu sync.Mutex
	var order []string
	var running, maxRunning atomic.Int32
	p.HandleWhatsAppJobs("step", func(ctx context.Context, j WhatsAppJob) error {
		n := running.Add(1)
		defer running.Add(-1)
		for {
			m := maxRunning.Load()
			if n <= m || maxRunning.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
		mu.Lock()
		order = append(order, string(j.Payload))
		mu.Unlock()
		return nil
	})
	for _, name := range []string{"A1", "A2", "A3"} {
		if err := p.EnqueueWhatsAppJob("u1", 1, "step", name); err != nil {
			t.Fatal(err)
		}
	}
	runQueue(t, p, 4)
	waitFor(t, 3*time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return len(order) == 3 })
	if order[0] != `"A1"` || order[1] != `"A2"` || order[2] != `"A3"` {
		t.Fatalf("order %v", order)
	}
	if m := maxRunning.Load(); m != 1 {
		t.Fatalf("%d jobs of one conversation ran at once", m)
	}
}

func TestWhatsAppQueueParallel(t *testing.T) {
	p := queuePlatform(t)
	var finished atomic.Int32
	p.HandleWhatsAppJobs("slow", func(ctx context.Context, j WhatsAppJob) error {
		time.Sleep(200 * time.Millisecond)
		finished.Add(1)
		return nil
	})
	p.EnqueueWhatsAppJob("u1", 1, "slow", nil)
	p.EnqueueWhatsAppJob("u1", 2, "slow", nil)
	start := time.Now()
	runQueue(t, p, 4)
	waitFor(t, 2*time.Second, func() bool { return finished.Load() == 2 })
	if d := time.Since(start); d >= 350*time.Millisecond {
		t.Fatalf("two conversations took %v: not parallel", d)
	}
}

func TestWhatsAppQueueRetry(t *testing.T) {
	old := whatsAppBackoff
	whatsAppBackoff = func(int) time.Duration { return 0 }
	t.Cleanup(func() { whatsAppBackoff = old })
	p := queuePlatform(t)
	var calls atomic.Int32
	p.HandleWhatsAppJobs("broken", func(ctx context.Context, j WhatsAppJob) error {
		calls.Add(1)
		return errors.New("meta is down")
	})
	p.EnqueueWhatsAppJob("u1", 1, "broken", nil)
	runQueue(t, p, 2)
	status := func() (s string, attempts int, lastErr string) {
		p.db.QueryRow(`SELECT status, attempts, last_error FROM wa_jobs`).Scan(&s, &attempts, &lastErr)
		return
	}
	waitFor(t, 3*time.Second, func() bool { s, _, _ := status(); return s == "dead" })
	if s, attempts, lastErr := status(); attempts != 5 || lastErr != "meta is down" || calls.Load() != 5 {
		t.Fatalf("%s after %d attempts (%d calls): %q", s, attempts, calls.Load(), lastErr)
	}
}

func TestWhatsAppQueueStaleLock(t *testing.T) {
	p := queuePlatform(t)
	// A job left running by a crashed process goes back in line.
	p.EnqueueWhatsAppJob("u1", 1, "once", nil)
	p.db.Exec(`UPDATE wa_jobs SET status = 'running', locked_until = ?`, time.Now().Add(-time.Minute).Unix())
	var ran atomic.Int32
	p.HandleWhatsAppJobs("once", func(ctx context.Context, j WhatsAppJob) error { ran.Add(1); return nil })
	runQueue(t, p, 1)
	waitFor(t, 2*time.Second, func() bool { return ran.Load() == 1 })
}

// One tenant's rush of conversations takes at most a quarter of the workers
// (at least 2), so another tenant's customer is answered meanwhile.
func TestWhatsAppQueuePerTenant(t *testing.T) {
	p := queuePlatform(t)
	var mu sync.Mutex
	running := map[string]int{}
	maxRunning := map[string]int{}
	var otherDone atomic.Bool
	release := make(chan struct{})
	p.HandleWhatsAppJobs("step", func(ctx context.Context, j WhatsAppJob) error {
		mu.Lock()
		running[j.TenantID]++
		maxRunning[j.TenantID] = max(maxRunning[j.TenantID], running[j.TenantID])
		mu.Unlock()
		defer func() { mu.Lock(); running[j.TenantID]--; mu.Unlock() }()
		if j.TenantID == "busy" {
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil
		}
		otherDone.Store(true)
		return nil
	})
	for c := int64(1); c <= 20; c++ {
		if err := p.EnqueueWhatsAppJob("busy", c, "step", nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.EnqueueWhatsAppJob("quiet", 1, "step", nil); err != nil {
		t.Fatal(err)
	}
	runQueue(t, p, 8)
	waitFor(t, 3*time.Second, otherDone.Load)
	close(release)
	mu.Lock()
	defer mu.Unlock()
	if m := maxRunning["busy"]; m != whatsAppPerTenant(8) {
		t.Fatalf("busy tenant ran %d jobs at once, want %d", m, whatsAppPerTenant(8))
	}
}

// Cleaning up old jobs keeps the newest one, so a new job never reuses an
// id: its send keys would match an old reply and nothing would be sent.
func TestWhatsAppJobIDsNotReused(t *testing.T) {
	p := queuePlatform(t)
	for i := 0; i < 3; i++ {
		if err := p.EnqueueWhatsAppJob("u1", 1, "step", nil); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-whatsAppDoneKept - time.Hour).Unix()
	if _, err := p.db.Exec(`UPDATE wa_jobs SET status = 'done', created_at = ?`, old); err != nil {
		t.Fatal(err)
	}
	var top int64
	p.db.QueryRow(`SELECT max(id) FROM wa_jobs`).Scan(&top)
	if err := p.cleanWhatsAppJobs(time.Now()); err != nil {
		t.Fatal(err)
	}
	var left int
	p.db.QueryRow(`SELECT count(*) FROM wa_jobs`).Scan(&left)
	if left != 1 {
		t.Fatalf("%d jobs left, want the newest only", left)
	}
	if err := p.EnqueueWhatsAppJob("u1", 1, "step", nil); err != nil {
		t.Fatal(err)
	}
	var id int64
	p.db.QueryRow(`SELECT max(id) FROM wa_jobs WHERE status = 'pending'`).Scan(&id)
	if id <= top {
		t.Fatalf("new job got id %d, already used (top was %d)", id, top)
	}
}
