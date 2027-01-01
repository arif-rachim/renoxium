package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// The WhatsApp agent's work queue lives in platform.db, so a restart loses
// nothing. Jobs of one conversation run one at a time in the order they were
// added; jobs of different conversations run in parallel. A failing job is
// retried with growing pauses and given up after whatsAppMaxAttempts.
// (App-defined scheduled scripts are a different thing: jobs.go.)

// WhatsAppJob is one unit of queued work.
type WhatsAppJob struct {
	ID             int64
	TenantID       string
	ConversationID int64
	Kind           string
	Payload        json.RawMessage
	Attempts       int // failed runs before this one
}

// WhatsAppJobHandler does one job. An error schedules a retry.
type WhatsAppJobHandler func(ctx context.Context, j WhatsAppJob) error

// WhatsAppWorkers and WhatsAppPoll are how many jobs run at once and how
// often the queue is checked (WA_AGENT_WORKERS replaces WhatsAppWorkers).
// A reply job spends almost all its time waiting on the model and on Meta,
// so many run at once on little CPU: with 4, a 2-second model answered
// about 2 customers a second over all tenants (docs/loadtest-2026-12-24.md).
// Variables, so tests can change them.
var (
	WhatsAppWorkers = 16
	WhatsAppPoll    = time.Second
)

// whatsAppPerTenant is how many jobs of one tenant may run at once, so one
// merchant's rush of customers leaves workers for everyone else.
func whatsAppPerTenant(workers int) int {
	return max(2, workers/4)
}

const (
	whatsAppMaxAttempts = 5
	whatsAppJobTimeout  = 90 * time.Second
	whatsAppJobLock     = 2 * time.Minute // a running job not finished by then is taken as crashed
	whatsAppDoneKept    = 7 * 24 * time.Hour
)

// whatsAppBackoff is the pause before retry number attempt (1, 2, ...).
var whatsAppBackoff = func(attempt int) time.Duration {
	return time.Duration(1<<attempt) * 10 * time.Second
}

// waQueue holds the registered handlers and wakes the loop when work is added.
type waQueue struct {
	mu       sync.Mutex
	handlers map[string]WhatsAppJobHandler
	wake     chan struct{}
	once     sync.Once
}

func (q *waQueue) init() {
	q.once.Do(func() {
		q.handlers = map[string]WhatsAppJobHandler{}
		q.wake = make(chan struct{}, 1)
	})
}

func (q *waQueue) poke() {
	q.init()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (p *Platform) ensureWhatsAppJobs() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS wa_jobs (id INTEGER PRIMARY KEY, tenant_id TEXT NOT NULL, conversation_id INTEGER NOT NULL,
		kind TEXT NOT NULL, payload TEXT NOT NULL DEFAULT '{}', status TEXT NOT NULL DEFAULT 'pending', attempts INTEGER NOT NULL DEFAULT 0,
		run_after INTEGER NOT NULL, locked_until INTEGER NOT NULL DEFAULT 0, last_error TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
		CREATE INDEX IF NOT EXISTS wa_jobs_due ON wa_jobs (status, run_after);
		CREATE INDEX IF NOT EXISTS wa_jobs_conversation ON wa_jobs (tenant_id, conversation_id, status)`)
	return err
}

// WhatsAppReplyDebounce is how long a reply job waits after the customer's
// message, so several quick messages get one answer.
var WhatsAppReplyDebounce = 3 * time.Second

// EnqueueWhatsAppJob adds a job for a tenant's conversation; payload is
// stored as JSON.
func (p *Platform) EnqueueWhatsAppJob(tenantID string, conversationID int64, kind string, payload any) error {
	if err := enqueueWhatsAppJob(p.db, tenantID, conversationID, kind, payload, time.Now()); err != nil {
		return err
	}
	p.waQueue.poke()
	return nil
}

func enqueueWhatsAppJob(db interface {
	Exec(string, ...any) (sql.Result, error)
}, tenantID string, conversationID int64, kind string, payload any, runAfter time.Time) error {
	if payload == nil {
		payload = map[string]any{}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO wa_jobs (tenant_id, conversation_id, kind, payload, run_after, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		tenantID, conversationID, kind, string(raw), runAfter.Unix(), time.Now().Unix())
	return err
}

// HandleWhatsAppJobs registers the handler of one job kind, replacing any
// earlier one.
func (p *Platform) HandleWhatsAppJobs(kind string, h WhatsAppJobHandler) {
	p.waQueue.init()
	p.waQueue.mu.Lock()
	defer p.waQueue.mu.Unlock()
	p.waQueue.handlers[kind] = h
}

func (p *Platform) whatsAppHandler(kind string) WhatsAppJobHandler {
	p.waQueue.init()
	p.waQueue.mu.Lock()
	defer p.waQueue.mu.Unlock()
	return p.waQueue.handlers[kind]
}

// RunWhatsAppJobs works the queue until ctx ends, with at most workers jobs
// at once, and returns after the running jobs finish.
func (p *Platform) RunWhatsAppJobs(ctx context.Context, workers int, poll time.Duration) {
	if workers <= 0 {
		workers = 1
	}
	if poll <= 0 {
		poll = time.Second
	}
	p.waQueue.init()
	perTenant := whatsAppPerTenant(workers)
	slots := make(chan struct{}, workers)
	var running sync.WaitGroup
	defer running.Wait()
	t := time.NewTicker(poll)
	defer t.Stop()
	var cleaned, pruned time.Time
	for {
		now := time.Now()
		if now.Sub(cleaned) >= time.Hour {
			cleaned = now
			if err := p.cleanWhatsAppJobs(now); err != nil {
				slog.Error("whatsapp jobs: clean up", "err", err)
			}
			p.retryWhatsAppSyncs(ctx, now)
		}
		if now.Sub(pruned) >= 24*time.Hour {
			pruned = now
			if _, err := p.pruneWhatsAppMessages(now); err != nil {
				slog.Error("whatsapp messages: retention", "err", err)
			}
		}
		// Jobs whose worker died (a crash or restart) go back in line.
		if _, err := p.db.Exec(`UPDATE wa_jobs SET status = 'pending' WHERE status = 'running' AND locked_until < ?`, now.Unix()); err != nil {
			slog.Error("whatsapp jobs: release stale", "err", err)
		}
	claim:
		for {
			select {
			case slots <- struct{}{}:
			default:
				break claim // every worker is busy
			}
			j, ok, err := p.claimWhatsAppJob(time.Now(), perTenant)
			if err != nil || !ok {
				<-slots
				if err != nil {
					slog.Error("whatsapp jobs: claim", "err", err)
				}
				break
			}
			running.Add(1)
			go func() {
				defer running.Done()
				p.runWhatsAppJob(ctx, j)
				<-slots
				p.waQueue.poke() // the conversation's next job may run now
			}()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-p.waQueue.wake:
		}
	}
}

// claimWhatsAppJob marks the oldest due job running whose conversation has
// no running job and no older pending job, and whose tenant has fewer than
// perTenant jobs running.
func (p *Platform) claimWhatsAppJob(now time.Time, perTenant int) (WhatsAppJob, bool, error) {
	var j WhatsAppJob
	var payload string
	err := p.db.QueryRow(`UPDATE wa_jobs SET status = 'running', locked_until = ? WHERE id = (
		SELECT j.id FROM wa_jobs j WHERE j.status = 'pending' AND j.run_after <= ?
		AND NOT EXISTS (SELECT 1 FROM wa_jobs r WHERE r.tenant_id = j.tenant_id AND r.conversation_id = j.conversation_id AND r.status = 'running')
		AND NOT EXISTS (SELECT 1 FROM wa_jobs o WHERE o.tenant_id = j.tenant_id AND o.conversation_id = j.conversation_id AND o.status = 'pending' AND o.id < j.id)
		AND (SELECT count(*) FROM wa_jobs t WHERE t.tenant_id = j.tenant_id AND t.status = 'running') < ?
		ORDER BY j.id LIMIT 1)
		RETURNING id, tenant_id, conversation_id, kind, payload, attempts`, now.Add(whatsAppJobLock).Unix(), now.Unix(), perTenant).
		Scan(&j.ID, &j.TenantID, &j.ConversationID, &j.Kind, &payload, &j.Attempts)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return j, false, nil
		}
		return j, false, err
	}
	j.Payload = json.RawMessage(payload)
	return j, true, nil
}

// runWhatsAppJob runs one claimed job and records the outcome.
func (p *Platform) runWhatsAppJob(ctx context.Context, j WhatsAppJob) {
	h := p.whatsAppHandler(j.Kind)
	if h == nil {
		slog.Error("whatsapp job of unknown kind", "kind", j.Kind, "id", j.ID)
		p.db.Exec(`UPDATE wa_jobs SET status = 'dead', last_error = 'no handler for this kind' WHERE tenant_id = ? AND id = ?`, j.TenantID, j.ID)
		return
	}
	err := func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("panic: %v", r)
			}
		}()
		jctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), whatsAppJobTimeout)
		defer cancel()
		return h(jctx, j)
	}()
	if err == nil {
		if _, err := p.db.Exec(`UPDATE wa_jobs SET status = 'done', locked_until = 0, last_error = '' WHERE tenant_id = ? AND id = ?`, j.TenantID, j.ID); err != nil {
			slog.Error("whatsapp jobs: finish", "id", j.ID, "err", err)
		}
		return
	}
	attempts := j.Attempts + 1
	status, runAfter := "pending", time.Now().Add(whatsAppBackoff(attempts)).Unix()
	if attempts >= whatsAppMaxAttempts {
		status = "dead"
	}
	slog.Warn("whatsapp job failed", "kind", j.Kind, "id", j.ID, "attempt", attempts, "status", status, "err", err)
	if _, dbErr := p.db.Exec(`UPDATE wa_jobs SET status = ?, attempts = ?, run_after = ?, locked_until = 0, last_error = ? WHERE tenant_id = ? AND id = ?`,
		status, attempts, runAfter, clipBytes(err.Error(), 1000), j.TenantID, j.ID); dbErr != nil {
		slog.Error("whatsapp jobs: record failure", "id", j.ID, "err", dbErr)
	}
}

// cleanWhatsAppJobs deletes finished jobs older than whatsAppDoneKept, but
// never the newest job. wa_jobs ids come from SQLite's rowid, which starts
// again at max(id)+1: emptied, the table would hand out ids already used,
// and a reply's send keys (job:<id>:...) would match an old job's stored
// messages, so the new job would count as answered and send nothing.
func (p *Platform) cleanWhatsAppJobs(now time.Time) error {
	_, err := p.db.Exec(`DELETE FROM wa_jobs WHERE status = 'done' AND created_at < ? AND id < (SELECT max(id) FROM wa_jobs)`,
		now.Add(-whatsAppDoneKept).Unix())
	return err
}
