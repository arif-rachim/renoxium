package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/llm"
	"github.com/arif-rachim/renoxium/internal/sandbox"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// agentTest is a platform with a connected number, a profile, a fake Meta
// and a model, plus the job loop.
type agentTest struct {
	t    *testing.T
	p    *Platform
	acc  WAAccount
	mu   sync.Mutex
	sent []string
	n    int
}

func newAgentTest(t *testing.T, model llm.Model, cfg func(*Config)) *agentTest {
	t.Helper()
	oldWaits, oldDebounce := agentRetryWaits, WhatsAppReplyDebounce
	agentRetryWaits, WhatsAppReplyDebounce = []time.Duration{time.Millisecond, time.Millisecond}, 0
	t.Cleanup(func() { agentRetryWaits, WhatsAppReplyDebounce = oldWaits, oldDebounce })
	a := &agentTest{t: t}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Text struct{ Body string } `json:"text"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		a.mu.Lock()
		a.sent = append(a.sent, body.Text.Body)
		n := len(a.sent)
		a.mu.Unlock()
		fmt.Fprintf(w, `{"messages":[{"id":"wamid.out%d"}]}`, n)
	}))
	t.Cleanup(srv.Close)
	c := Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", WhatsAppBaseURL: srv.URL, Agent: model}
	if cfg != nil {
		cfg(&c)
	}
	p, err := New(c, sandbox.NewGoja()) // scripts run for the store tools tests
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	a.p = p
	if err := p.UpsertWhatsAppAccount(WAAccount{TenantID: "u1", PhoneNumberID: "111"}, "tok"); err != nil {
		t.Fatal(err)
	}
	a.acc, _, _ = p.WhatsAppAccountByNumber("111")
	p.SetWhatsAppAgentEnabled("u1", a.acc.ID, true)
	a.acc.AgentEnabled = true
	if err := p.SaveAgentProfile(AgentProfile{TenantID: "u1", BusinessName: "Cake Corner", Fallback: "A person will reply soon."}); err != nil {
		t.Fatal(err)
	}
	return a
}

func (a *agentTest) run() {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); a.p.RunWhatsAppJobs(ctx, 2, 5*time.Millisecond) }()
	a.t.Cleanup(func() { cancel(); <-done })
}

// write stores a customer message with its reply job; it returns the conversation.
func (a *agentTest) write(text string) int64 {
	a.t.Helper()
	a.n++
	_, conv, _, err := a.p.RecordInboundAndEnqueue(a.acc, whatsapp.Incoming{ID: fmt.Sprintf("wamid.in%d", a.n), PhoneNumberID: "111",
		From: "+971500000001", Type: "text", Text: text, Time: time.Now()}, "reply")
	if err != nil {
		a.t.Fatal(err)
	}
	return conv
}

func (a *agentTest) texts() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.sent...)
}

func (a *agentTest) idle() {
	a.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var n int
		a.p.db.QueryRow(`SELECT count(*) FROM wa_jobs WHERE status IN ('pending', 'running')`).Scan(&n)
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			a.t.Fatal("queue not idle")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (a *agentTest) outcomes() string {
	rows, _ := a.p.db.Query(`SELECT outcome FROM wa_agent_runs ORDER BY id`)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		rows.Scan(&s)
		out = append(out, s)
	}
	return strings.Join(out, ",")
}

func (a *agentTest) conv(id int64) (mode string, needsOwner int) {
	a.p.db.QueryRow(`SELECT mode, needs_owner FROM wa_conversations WHERE id = ?`, id).Scan(&mode, &needsOwner)
	return
}

func handoverCall() llm.Response {
	return llm.Response{StopReason: "tool_use", ToolCalls: []llm.ToolCall{{ID: "t1", Name: "handover_to_human", Input: map[string]any{"reason": "asked"}}}}
}

func TestWhatsAppAgentReply(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "We open at 9.", StopReason: "end_turn", InputTokens: 100, OutputTokens: 10}}}
	a := newAgentTest(t, stub, nil)
	a.run()
	a.write("When do you open?")
	a.idle()
	if got := a.texts(); len(got) != 1 || got[0] != "We open at 9." {
		t.Fatalf("sent %q", got)
	}
	var tokens int
	a.p.db.QueryRow(`SELECT input_tokens FROM wa_agent_runs`).Scan(&tokens)
	if a.outcomes() != "reply" || tokens != 100 {
		t.Fatalf("runs %q, tokens %d", a.outcomes(), tokens)
	}
}

func TestWhatsAppAgentHandover(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{handoverCall(), {Text: "A person will help you here.", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, nil)
	a.run()
	conv := a.write("I want to speak to a person")
	a.idle()
	if got := a.texts(); len(got) != 1 || got[0] != "A person will help you here." {
		t.Fatalf("sent %q", got)
	}
	if mode, flag := a.conv(conv); mode != "human" || flag != 1 || a.outcomes() != "handover" {
		t.Fatalf("mode %s, needs_owner %d, runs %q", mode, flag, a.outcomes())
	}
	// The second call carried the tool result after the assistant's call.
	calls := stub.Calls()
	if m := calls[1].Messages; len(m) != 3 || len(m[1].ToolCalls) != 1 || m[2].ToolResults[0].Content != "handed over" {
		t.Fatalf("second request %+v", m)
	}
	// In human mode the model is not asked.
	a.write("Hello?")
	a.idle()
	if len(stub.Calls()) != 2 || len(a.texts()) != 1 {
		t.Fatalf("human mode: %d model calls", len(stub.Calls()))
	}
}

func TestWhatsAppAgentBurst(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "Yes, we deliver.", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, nil)
	a.write("Hi")
	a.write("Do you deliver?")
	a.run()
	a.idle()
	calls := stub.Calls()
	if len(a.texts()) != 1 || len(calls) != 1 || calls[0].Messages[0].Text != "Hi\nDo you deliver?" {
		t.Fatalf("sent %q, %d calls", a.texts(), len(calls))
	}
}

func TestWhatsAppAgentStepLimit(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{StopReason: "tool_use", ToolCalls: []llm.ToolCall{{ID: "x", Name: "delete_all"}}}}}
	a := newAgentTest(t, stub, nil)
	a.run()
	conv := a.write("Hi")
	a.idle()
	if len(stub.Calls()) != AgentMaxSteps {
		t.Fatalf("%d model calls", len(stub.Calls()))
	}
	if got := a.texts(); len(got) != 1 || got[0] != "A person will reply soon." || a.outcomes() != "step_limit" {
		t.Fatalf("sent %q, runs %q", got, a.outcomes())
	}
	if res := stub.Calls()[1].Messages[2].ToolResults[0]; !res.IsError || res.Content != "unknown tool" {
		t.Fatalf("unknown tool result %+v", res)
	}
	if _, flag := a.conv(conv); flag != 1 {
		t.Fatal("not flagged for the owner")
	}
}

func TestWhatsAppAgentModelDown(t *testing.T) {
	stub := &llm.Stub{Err: errors.New("timeout")}
	a := newAgentTest(t, stub, nil)
	a.run()
	conv := a.write("Hi")
	a.idle()
	if len(stub.Calls()) != 3 {
		t.Fatalf("%d model calls, want 3", len(stub.Calls()))
	}
	// Two more messages: the fallback is not repeated within 6 hours.
	a.write("Hello?")
	a.idle()
	a.write("Anyone?")
	a.idle()
	if got := a.texts(); len(got) != 1 || got[0] != "A person will reply soon." {
		t.Fatalf("sent %q", got)
	}
	if _, flag := a.conv(conv); flag != 1 || a.outcomes() != "fallback,fallback,fallback" {
		t.Fatalf("needs_owner %d, runs %q", flag, a.outcomes())
	}
}

func TestWhatsAppAgentNoRetryOn4xx(t *testing.T) {
	stub := &llm.Stub{Err: &llm.APIError{Status: 404, Err: errors.New("model: claude-nope")}}
	a := newAgentTest(t, stub, nil)
	a.run()
	a.write("Hi")
	a.idle()
	if len(stub.Calls()) != 1 || len(a.texts()) != 1 {
		t.Fatalf("%d model calls, sent %q", len(stub.Calls()), a.texts())
	}
}

func TestWhatsAppAgentBreaker(t *testing.T) {
	oldN, oldPause := agentBreakerFailures, agentBreakerPause
	agentBreakerFailures, agentBreakerPause = 5, time.Hour
	t.Cleanup(func() { agentBreakerFailures, agentBreakerPause = oldN, oldPause })
	stub := &llm.Stub{Err: errors.New("overloaded")}
	a := newAgentTest(t, stub, nil)
	a.run()
	a.write("one")
	a.idle()
	a.write("two")
	a.idle()
	if n := len(stub.Calls()); n != 5 {
		t.Fatalf("%d model calls before the pause, want 5", n)
	}
	a.write("three")
	a.idle()
	if n := len(stub.Calls()); n != 5 {
		t.Fatalf("model called while paused: %d", n)
	}
}

func TestWhatsAppAgentDailyCap(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "ok", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, func(c *Config) { c.AgentDailyCap = 1 })
	a.p.RecordAgentRun(AgentRun{TenantID: "u1", ConversationID: 99, Model: "stub", Outcome: "reply"})
	a.run()
	a.write("Hi")
	a.idle()
	a.write("Hello?")
	a.idle()
	if len(stub.Calls()) != 0 {
		t.Fatalf("model called at the cap: %d", len(stub.Calls()))
	}
	if got := a.texts(); len(got) != 1 || got[0] != "A person will reply soon." {
		t.Fatalf("sent %q", got)
	}
}

// blockingModel answers only after release is closed.
type blockingModel struct {
	started chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (m *blockingModel) Complete(ctx context.Context, r llm.Request) (llm.Response, error) {
	if m.calls.Add(1) == 1 {
		close(m.started)
		<-m.release
		return llm.Response{Text: "stale answer", StopReason: "end_turn"}, nil
	}
	return llm.Response{Text: "fresh answer", StopReason: "end_turn"}, nil
}
func (m *blockingModel) Name() string { return "blocking" }

func TestWhatsAppAgentSuperseded(t *testing.T) {
	for _, change := range []string{"new message", "owner took over"} {
		t.Run(change, func(t *testing.T) {
			m := &blockingModel{started: make(chan struct{}), release: make(chan struct{})}
			a := newAgentTest(t, m, nil)
			a.run()
			conv := a.write("Hi")
			<-m.started
			if change == "new message" {
				a.write("Actually, do you deliver?")
			} else {
				a.p.db.Exec(`UPDATE wa_conversations SET mode = 'human' WHERE id = ?`, conv)
			}
			close(m.release)
			a.idle()
			want := []string{"fresh answer"}
			if change != "new message" {
				want = nil
			}
			if got := a.texts(); fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("sent %q, want %q", got, want)
			}
			if !strings.HasPrefix(a.outcomes(), "superseded") {
				t.Fatalf("runs %q", a.outcomes())
			}
		})
	}
}

// A retried job resends its stored reply without asking the model again.
func TestWhatsAppAgentRetryResends(t *testing.T) {
	stub := &llm.Stub{Replies: []llm.Response{{Text: "never", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, nil)
	conv := a.write("Hi")
	var jobID int64
	a.p.db.QueryRow(`SELECT id FROM wa_jobs`).Scan(&jobID)
	a.p.db.Exec(`INSERT INTO wa_messages (tenant_id, conversation_id, direction, kind, body, status, author, send_key, at)
		VALUES ('u1', ?, 'out', 'text', 'stored answer', 'pending', 'agent', ?, ?)`, conv, fmt.Sprintf("job:%d:1", jobID), time.Now().Unix())
	a.run()
	a.idle()
	if len(stub.Calls()) != 0 {
		t.Fatalf("model asked again: %d", len(stub.Calls()))
	}
	if got := a.texts(); len(got) != 1 || got[0] != "stored answer" {
		t.Fatalf("sent %q", got)
	}
}

func TestSplitReply(t *testing.T) {
	if got := splitReply("short", 4096); len(got) != 1 || got[0] != "short" {
		t.Fatalf("short: %q", got)
	}
	para := strings.Repeat("word ", 199) + "end." // 999 runes
	var b strings.Builder
	for i := 0; i < 9; i++ {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(para)
	}
	text := b.String() // 9 paragraphs, 9007 runes
	parts := splitReply(text, whatsapp.TextMax)
	if len(parts) != 3 {
		t.Fatalf("%d parts", len(parts))
	}
	for _, p := range parts {
		if n := len([]rune(p)); n > whatsapp.TextMax || n == 0 {
			t.Fatalf("part of %d runes", n)
		}
	}
	if strings.Join(parts, "\n\n") != text {
		t.Fatal("text lost at a cut")
	}
	// No break at all: a hard cut, nothing lost.
	long := strings.Repeat("é", 9000)
	if parts := splitReply(long, whatsapp.TextMax); len(parts) != 3 || strings.Join(parts, "") != long {
		t.Fatalf("hard cut: %d parts", len(parts))
	}
}

// A failed enqueue stores no message, so Meta's retry is handled in full.
func TestRecordInboundAtomic(t *testing.T) {
	a := newAgentTest(t, &llm.Stub{Replies: []llm.Response{{Text: "ok", StopReason: "end_turn"}}}, nil)
	a.p.db.Exec(`ALTER TABLE wa_jobs RENAME TO wa_jobs_gone`)
	m := whatsapp.Incoming{ID: "wamid.atomic", PhoneNumberID: "111", From: "+971500000001", Type: "text", Text: "Hi", Time: time.Now()}
	if _, _, _, err := a.p.RecordInboundAndEnqueue(a.acc, m, "reply"); err == nil {
		t.Fatal("enqueue failure not reported")
	}
	var n int
	a.p.db.QueryRow(`SELECT count(*) FROM wa_messages`).Scan(&n)
	if n != 0 {
		t.Fatal("message kept without its job")
	}
	a.p.db.Exec(`ALTER TABLE wa_jobs_gone RENAME TO wa_jobs`)
	if _, _, isNew, err := a.p.RecordInboundAndEnqueue(a.acc, m, "reply"); err != nil || !isNew {
		t.Fatalf("replay: %v %v", isNew, err)
	}
	a.run()
	a.idle()
	if len(a.texts()) != 1 {
		t.Fatalf("sent %q", a.texts())
	}
}

func TestWhatsAppQueuePanic(t *testing.T) {
	p := queuePlatform(t)
	var ok atomic.Int32
	p.HandleWhatsAppJobs("boom", func(ctx context.Context, j WhatsAppJob) error { panic("bad") })
	p.HandleWhatsAppJobs("fine", func(ctx context.Context, j WhatsAppJob) error { ok.Add(1); return nil })
	p.EnqueueWhatsAppJob("u1", 1, "boom", nil)
	p.EnqueueWhatsAppJob("u1", 2, "fine", nil)
	p.EnqueueWhatsAppJob("u1", 2, "fine", nil)
	runQueue(t, p, 1)
	waitFor(t, 2*time.Second, func() bool { return ok.Load() == 2 })
	var lastErr string
	p.db.QueryRow(`SELECT last_error FROM wa_jobs WHERE kind = 'boom'`).Scan(&lastErr)
	if !strings.Contains(lastErr, "panic: bad") {
		t.Fatalf("panic not recorded: %q", lastErr)
	}
}

func TestWhatsAppAccountNumberTaken(t *testing.T) {
	p := queuePlatform(t)
	if err := p.UpsertWhatsAppAccount(WAAccount{TenantID: "u1", PhoneNumberID: "111"}, "t1"); err != nil {
		t.Fatal(err)
	}
	if err := p.UpsertWhatsAppAccount(WAAccount{TenantID: "u2", PhoneNumberID: "111"}, "t2"); !errors.Is(err, ErrNumberTaken) {
		t.Fatalf("moved to another tenant: %v", err)
	}
	if tok, _ := p.WhatsAppAccountToken("u1", "111"); tok != "t1" {
		t.Fatalf("token changed: %q", tok)
	}
}

// One overloaded answer, then a reply: the retry inside the run answers.
func TestWhatsAppAgentRetryOnce(t *testing.T) {
	stub := &llm.Stub{Errs: []error{&llm.APIError{Status: 529, Err: errors.New("overloaded")}},
		Replies: []llm.Response{{Text: "Second try works.", StopReason: "end_turn"}}}
	a := newAgentTest(t, stub, nil)
	a.run()
	a.write("hello")
	a.idle()
	if got := a.texts(); fmt.Sprint(got) != "[Second try works.]" || len(stub.Calls()) != 2 {
		t.Fatalf("sent %q after %d calls", got, len(stub.Calls()))
	}
}
