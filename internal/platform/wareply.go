package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/arif-rachim/renoxium/internal/llm"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// The "reply" job answers a customer's message with the tenant's AI agent.
// The tenant and conversation come from the job (that is, from the number
// that received the message), never from the model. Every message the job
// sends has the key "job:<id>:<part>", so a retried job resends what it
// stored instead of asking the model again.

const whatsAppTextOnly = "Sorry, I can only read text messages for now."

const (
	// AgentMaxSteps caps the model calls of one reply (tool calls included).
	AgentMaxSteps = 3
	// DefaultAgentDailyCap is Config.AgentDailyCap when it is zero.
	DefaultAgentDailyCap = 500
)

var (
	// agentRetryWaits are the pauses before the second and third model call
	// after an error. Variables so tests can shorten them.
	agentRetryWaits = []time.Duration{2 * time.Second, 5 * time.Second}
	// agentRunBudget is the time one reply may take, model retries included.
	agentRunBudget = 75 * time.Second
	// agentFallbackTimeout bounds sending the fallback text.
	agentFallbackTimeout = 10 * time.Second
	// agentFallbackEvery: a conversation gets the fallback text at most once
	// in this period; later failures only flag it for the owner.
	agentFallbackEvery = 6 * time.Hour
	// After agentBreakerFailures model failures in a row (all tenants) the
	// model is not called for agentBreakerPause.
	agentBreakerFailures = 5
	agentBreakerPause    = 2 * time.Minute
	// autoAnswerEvery and textOnlyEvery space the automatic answer (agent
	// off) per contact and the text-only answer per conversation.
	autoAnswerEvery = 24 * time.Hour
	textOnlyEvery   = 24 * time.Hour
)

// WhatsAppAgentOff is what happens when a connected number's agent cannot
// answer (switched off, no model configured, no profile): the customer gets
// the automatic answer once a day, and for tenant zero the operator is told.
type WhatsAppAgentOff struct {
	AutoReply func() string                                       // the automatic answer's text
	Notify    func(ctx context.Context, phone, name, text string) // tells the operator; tenant zero only
}

// SetWhatsAppAgentOff installs the agent-off behaviour (the web layer owns
// the automatic answer's text and the operator's email).
func (p *Platform) SetWhatsAppAgentOff(h WhatsAppAgentOff) {
	p.waAgentOffMu.Lock()
	defer p.waAgentOffMu.Unlock()
	p.waAgentOff = h
}

func (p *Platform) agentOffHook() WhatsAppAgentOff {
	p.waAgentOffMu.Lock()
	defer p.waAgentOffMu.Unlock()
	return p.waAgentOff
}

// agentBreaker stops model calls for a while after repeated failures.
type agentBreaker struct {
	mu        sync.Mutex
	fails     int
	openUntil time.Time
}

func (b *agentBreaker) open() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return time.Now().Before(b.openUntil)
}

func (b *agentBreaker) result(err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err == nil {
		b.fails = 0
		return
	}
	b.fails++
	if b.fails >= agentBreakerFailures {
		b.fails = 0
		b.openUntil = time.Now().Add(agentBreakerPause)
		slog.Error("whatsapp agent model paused after repeated failures", "pause", agentBreakerPause, "err", err)
	}
}

var errBreakerOpen = errors.New("the model is paused after repeated failures")

// replyKind says how a customer's message is answered.
func replyKind(m WAMessage) string {
	switch m.Kind {
	case "text", "button", "interactive":
		return "text"
	case "reaction":
		return "none"
	case "image", "video", "document":
		if _, caption, ok := strings.Cut(m.Body, "] "); ok && strings.TrimSpace(caption) != "" {
			return "text"
		}
	}
	return "text_only"
}

// whatsAppReply handles a "reply" job, whose payload names the customer's
// message: {"message_id": N}.
func (p *Platform) whatsAppReply(ctx context.Context, j WhatsAppJob) error {
	var in struct {
		MessageID int64 `json:"message_id"`
	}
	if err := json.Unmarshal(j.Payload, &in); err != nil {
		return fmt.Errorf("reply job payload: %w", err)
	}
	conv, err := p.conversation(j.TenantID, j.ConversationID)
	if err != nil {
		return fmt.Errorf("reply job conversation: %w", err)
	}
	acc, err := p.whatsAppAccount(j.TenantID, conv.AccountID)
	if err != nil {
		return fmt.Errorf("reply job account: %w", err)
	}
	// A retried job resends what it stored; the model is not asked again.
	if done, err := p.resendJobRows(ctx, j); done || err != nil {
		return err
	}
	// A newer message from the customer has its own job, which answers both.
	if newer, err := p.newerInbound(p.db, j.TenantID, j.ConversationID, in.MessageID); err != nil || newer {
		return err
	}
	msg, err := p.waMessage(j.TenantID, j.ConversationID, in.MessageID)
	if err != nil {
		return fmt.Errorf("reply job message %d: %w", in.MessageID, err)
	}
	var blocked, optedOut bool
	if err := p.db.QueryRow(`SELECT blocked, opted_out FROM wa_contacts WHERE tenant_id = ? AND id = ?`, j.TenantID, conv.ContactID).
		Scan(&blocked, &optedOut); err != nil {
		return fmt.Errorf("reply job contact: %w", err)
	}
	if blocked {
		return nil
	}
	if msg.Kind == "text" {
		switch word := keyword(msg.Body); {
		case optOutWords[word]:
			if _, err := p.db.Exec(`UPDATE wa_contacts SET opted_out = 1 WHERE tenant_id = ? AND id = ?`, j.TenantID, conv.ContactID); err != nil {
				return err
			}
			if err := p.forgetContactNotes(j.TenantID, conv.ContactID); err != nil { // nothing kept about who left
				return err
			}
			if optedOut {
				return nil // told once already
			}
			return permanentOK(p.SendWhatsAppText(ctx, j.TenantID, j.ConversationID, "agent", whatsAppOptedOut, jobKey(j, "optout")))
		case optInWords[word] && optedOut:
			if _, err := p.db.Exec(`UPDATE wa_contacts SET opted_out = 0 WHERE tenant_id = ? AND id = ?`, j.TenantID, conv.ContactID); err != nil {
				return err
			}
			optedOut = false
		}
	}
	if optedOut {
		return nil
	}
	kind := replyKind(msg)
	if kind == "none" {
		return nil
	}
	if conv.Mode, err = p.humanIdleReturn(j.TenantID, j.ConversationID); err != nil || conv.Mode == "human" {
		return err
	}
	switch acc.Health {
	case HealthOK, "":
	case HealthFlagged:
		return p.answerAgentOff(ctx, j, conv, msg)
	default:
		slog.Warn("whatsapp number not healthy: message stored, nothing sent", "tenant", j.TenantID, "health", acc.Health)
		return nil
	}
	if !acc.AgentEnabled || p.cfg.Agent == nil {
		return p.answerAgentOff(ctx, j, conv, msg)
	}
	if kind == "text_only" {
		if !p.allowDurable(fmt.Sprintf("wa-textonly:%s:%d", j.TenantID, j.ConversationID), 1, textOnlyEvery) {
			return nil
		}
		return permanentOK(p.SendWhatsAppText(ctx, j.TenantID, j.ConversationID, "agent", whatsAppTextOnly, jobKey(j, "textonly")))
	}
	profile, err := p.AgentProfile(j.TenantID)
	if errors.Is(err, sql.ErrNoRows) {
		slog.Warn("whatsapp agent has no profile; sending the automatic answer", "tenant", j.TenantID)
		return p.answerAgentOff(ctx, j, conv, msg)
	}
	if err != nil {
		return err
	}
	return p.runAgent(ctx, j, in.MessageID, profile)
}

func jobKey(j WhatsAppJob, part string) string { return fmt.Sprintf("job:%d:%s", j.ID, part) }

// permanentOK drops a send error that a queue retry cannot fix.
func permanentOK(_ int64, err error) error {
	if errors.Is(err, ErrPermanent) {
		slog.Warn("whatsapp message not delivered", "err", err)
		return nil
	}
	return err
}

func (p *Platform) newerInbound(q interface {
	QueryRow(string, ...any) *sql.Row
}, tenantID string, conversationID, messageID int64) (bool, error) {
	var n int
	err := q.QueryRow(`SELECT count(*) FROM wa_messages WHERE tenant_id = ? AND conversation_id = ? AND direction = 'in' AND id > ?`,
		tenantID, conversationID, messageID).Scan(&n)
	return n > 0, err
}

// resendJobRows finishes a job that already stored messages: pending ones
// are sent with their stored text. done is true when such rows exist.
func (p *Platform) resendJobRows(ctx context.Context, j WhatsAppJob) (done bool, err error) {
	rows, err := p.db.Query(`SELECT send_key, author FROM wa_messages WHERE tenant_id = ? AND conversation_id = ? AND send_key LIKE ? ORDER BY id`,
		j.TenantID, j.ConversationID, fmt.Sprintf("job:%d:%%", j.ID))
	if err != nil {
		return false, err
	}
	var items []outItem
	author := "agent"
	for rows.Next() {
		var it outItem
		if err := rows.Scan(&it.Key, &author); err != nil {
			rows.Close()
			return false, err
		}
		items = append(items, it)
	}
	rows.Close()
	if len(items) == 0 {
		return false, rows.Err()
	}
	_, err = p.sendParts(ctx, j.TenantID, j.ConversationID, author, items, nil)
	return true, permanentOK(0, err)
}

// WhatsAppAgentOffAnswers reports whether a tenant's customers get the
// automatic answer while its agent is off. Only Renoxium's own number
// (tenant zero) does; other tenants' messages are stored and nothing is sent.
func (p *Platform) WhatsAppAgentOffAnswers(tenantID string) bool {
	return tenantID != "" && tenantID == p.cfg.WhatsAppAgentTenant && p.agentOffHook().AutoReply != nil
}

// answerAgentOff, for tenant zero only, sends the automatic answer once a
// day per contact and tells the operator. Other tenants: nothing is sent.
func (p *Platform) answerAgentOff(ctx context.Context, j WhatsAppJob, conv waConversation, msg WAMessage) error {
	if j.TenantID != p.cfg.WhatsAppAgentTenant {
		return nil
	}
	h := p.agentOffHook()
	if h.Notify != nil {
		var name string
		p.db.QueryRow(`SELECT name FROM wa_contacts WHERE tenant_id = ? AND id = ?`, j.TenantID, conv.ContactID).Scan(&name)
		h.Notify(ctx, conv.WAID, name, msg.Body)
	}
	if h.AutoReply == nil || !p.allowDurable(fmt.Sprintf("wa-auto:%s:%d", j.TenantID, conv.ContactID), 1, autoAnswerEvery) {
		return nil
	}
	text := strings.TrimSpace(h.AutoReply())
	if text == "" {
		return nil
	}
	return permanentOK(p.SendWhatsAppText(ctx, j.TenantID, j.ConversationID, "agent", text, jobKey(j, "auto")))
}

// agentTurn collects what one reply cost, for the audit row.
type agentTurn struct {
	p          *Platform
	ctx        context.Context
	job        WhatsAppJob
	profile    AgentProfile
	start      time.Time
	run        AgentRun
	tools      []string
	handedOver bool
	confirm    string // the line asking the customer to confirm a store action
}

func (t *agentTurn) record(outcome, errText string) {
	t.run.Outcome, t.run.Error, t.run.Tools = outcome, errText, strings.Join(t.tools, ",")
	t.run.LatencyMS = time.Since(t.start).Milliseconds()
	if err := t.p.RecordAgentRun(t.run); err != nil {
		slog.Error("record whatsapp agent run", "err", err)
	}
}

// fallback records the run, flags the conversation for the owner and sends
// the tenant's fallback text, at most once per agentFallbackEvery. It never
// asks the queue to retry.
func (t *agentTurn) fallback(outcome, errText string) error {
	t.record(outcome, errText)
	j := t.job
	reason := reasonFallback
	if outcome == "capped" {
		reason = reasonCapped
	}
	if err := t.p.flagForOwner(j.TenantID, j.ConversationID, reason); err != nil {
		slog.Error("flag whatsapp conversation", "err", err)
	}
	slog.Warn("whatsapp agent fell back", "tenant", j.TenantID, "conversation", j.ConversationID, "outcome", outcome, "err", errText)
	if !t.p.allowDurable(fmt.Sprintf("wa-fallback:%s:%d", j.TenantID, j.ConversationID), 1, agentFallbackEvery) {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.ctx), agentFallbackTimeout)
	defer cancel()
	if _, err := t.p.SendWhatsAppText(ctx, j.TenantID, j.ConversationID, "agent", t.profile.Fallback, jobKey(j, "fallback")); err != nil {
		slog.Error("whatsapp agent fallback not sent", "tenant", j.TenantID, "conversation", j.ConversationID, "err", err)
	}
	return nil
}

func (p *Platform) runAgent(ctx context.Context, j WhatsAppJob, messageID int64, profile AgentProfile) error {
	ctx, cancel := context.WithTimeout(ctx, agentRunBudget)
	defer cancel()
	t := &agentTurn{p: p, ctx: ctx, job: j, profile: profile, start: time.Now(),
		run: AgentRun{TenantID: j.TenantID, ConversationID: j.ConversationID, Model: p.cfg.Agent.Name()}}

	history, err := p.ConversationMessages(j.TenantID, j.ConversationID, AgentHistoryMax*2)
	if err != nil {
		return err
	}
	// One customer's limits and the loop detector: past them the message is
	// stored and nothing is sent, not even the fallback (it would feed spam).
	if reason, err := p.contactLimited(j, history); err != nil || reason != "" {
		if reason != "" {
			t.record("capped", reason)
		}
		return err
	}
	limit := p.cfg.AgentDailyCap
	if limit <= 0 {
		limit = DefaultAgentDailyCap
	}
	runs, err := p.AgentRunsToday(j.TenantID)
	if err != nil {
		return err
	}
	if runs >= limit {
		return t.fallback("capped", fmt.Sprintf("daily cap of %d agent replies reached", limit))
	}
	if all, err := p.agentRunsTodayAll(); err != nil {
		return err
	} else if all >= p.agentGlobalCap() {
		return t.fallback("capped", fmt.Sprintf("daily cap of %d agent replies over all accounts reached", p.agentGlobalCap()))
	}
	if ok, why := p.checkAgentAllowance(j.TenantID, j.ConversationID); !ok {
		t.record("quota", why)
		return nil
	}
	if p.waBreaker.open() {
		return t.fallback("fallback", errBreakerOpen.Error())
	}

	knowledge, err := p.Knowledge(j.TenantID)
	if err != nil {
		return err
	}
	if n := len(agentHistory(history)); n == 0 || agentHistory(history)[n-1].Role != "user" {
		return nil // nothing from the customer left to answer
	}
	accountID, err := p.conversationAccount(j.TenantID, j.ConversationID)
	if err != nil {
		return err
	}
	store, storeTools := p.agentStoreTools(j.TenantID, accountID)
	var lastCustomer string
	for _, m := range history {
		if m.Direction == "in" {
			lastCustomer = m.Body
		}
	}
	note := p.takePendingAction(ctx, j.TenantID, j.ConversationID, accountID, lastCustomer, t)
	req := buildAgentRequest(profile, knowledge, history, storeTools, note)
	if c, err := p.conversation(j.TenantID, j.ConversationID); err == nil {
		notes, err := p.contactNotes(j.TenantID, c.ContactID)
		if err != nil {
			return err
		}
		req.System += agentNotesRules + notesBlock(notes)
		req.Tools = append(req.Tools, rememberTool)
	}
	maxSteps := AgentMaxSteps
	if store != nil {
		maxSteps = AgentMaxStepsStore
	}

	outcome, text := "reply", ""
	for step := 0; ; step++ {
		if step == maxSteps {
			return t.fallback("step_limit", fmt.Sprintf("no final answer after %d model calls", maxSteps))
		}
		resp, err := p.completeWithRetry(ctx, req)
		if err != nil {
			return t.fallback("fallback", err.Error())
		}
		t.run.InputTokens += resp.InputTokens
		t.run.OutputTokens += resp.OutputTokens
		if resp.StopReason == "refusal" {
			return t.fallback("fallback", "the model declined to answer")
		}
		if len(resp.ToolCalls) == 0 {
			if text = strings.TrimSpace(resp.Text); text == "" {
				return t.fallback("fallback", "the model answered with no text")
			}
			break
		}
		req.Messages = append(req.Messages, llm.Message{Role: "assistant", Text: resp.Text, ToolCalls: resp.ToolCalls, Opaque: resp.Opaque})
		var results []llm.ToolResult
		for _, call := range resp.ToolCalls {
			t.tools = append(t.tools, call.Name)
			var res llm.ToolResult
			if store != nil && strings.HasPrefix(call.Name, storeToolPrefix) {
				res = p.runStoreTool(ctx, store, j.TenantID, j.ConversationID, call, t)
			} else {
				res = p.runAgentTool(j.TenantID, j.ConversationID, call)
			}
			if call.Name == handoverTool.Name && !res.IsError {
				outcome, t.handedOver = "handover", true
			}
			results = append(results, res)
		}
		req.Messages = append(req.Messages, llm.Message{Role: "user", ToolResults: results})
	}

	if t.confirm != "" {
		text += "\n\n" + t.confirm
	}
	var items []outItem
	for i, part := range splitReply(text, whatsapp.TextMax) {
		items = append(items, outItem{Key: jobKey(j, fmt.Sprint(i+1)), Text: part})
	}
	// Just before sending: if the customer wrote again or the owner took
	// over meanwhile, this answer is stale.
	stillWanted := func(tx *sql.Tx) (bool, error) {
		var mode string
		if err := tx.QueryRow(`SELECT mode FROM wa_conversations WHERE tenant_id = ? AND id = ?`, j.TenantID, j.ConversationID).Scan(&mode); err != nil {
			return false, err
		}
		if mode == "human" && !t.handedOver {
			return false, nil
		}
		newer, err := p.newerInbound(tx, j.TenantID, j.ConversationID, messageID)
		return !newer, err
	}
	_, err = p.sendParts(ctx, j.TenantID, j.ConversationID, "agent", items, stillWanted)
	if errors.Is(err, errSuperseded) {
		t.record("superseded", "")
		return nil
	}
	t.record(outcome, "")
	if err != nil {
		slog.Error("whatsapp agent reply not sent", "tenant", j.TenantID, "conversation", j.ConversationID, "err", err)
		return permanentOK(0, err) // a retry resends the stored text
	}
	slog.Info("whatsapp agent replied", "tenant", j.TenantID, "conversation", j.ConversationID, "outcome", outcome)
	return nil
}

// completeWithRetry calls the model, trying again after agentRetryWaits
// while the run's time budget allows. Errors the provider says are final
// (most 4xx) are not retried; a 429's retry-after is honoured.
func (p *Platform) completeWithRetry(ctx context.Context, req llm.Request) (llm.Response, error) {
	callTime := 30 * time.Second
	if t, ok := p.cfg.Agent.(llm.Timeouter); ok {
		callTime = t.Timeout()
	}
	for attempt := 0; ; attempt++ {
		if p.waBreaker.open() {
			return llm.Response{}, errBreakerOpen
		}
		resp, err := p.cfg.Agent.Complete(ctx, req)
		p.waBreaker.result(err)
		if err == nil {
			return resp, nil
		}
		var apiErr *llm.APIError
		if errors.As(err, &apiErr) && !apiErr.Retryable() {
			return llm.Response{}, err
		}
		if attempt >= len(agentRetryWaits) {
			return llm.Response{}, err
		}
		wait := agentRetryWaits[attempt]
		if apiErr != nil && apiErr.RetryAfter > 0 {
			wait = apiErr.RetryAfter
		}
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < wait+callTime {
			return llm.Response{}, err
		}
		slog.Warn("whatsapp agent model call failed", "attempt", attempt+1, "err", err)
		select {
		case <-ctx.Done():
			return llm.Response{}, errors.Join(err, ctx.Err())
		case <-time.After(wait):
		}
	}
}

// runAgentTool runs one tool call for the job's tenant and conversation.
func (p *Platform) runAgentTool(tenantID string, conversationID int64, call llm.ToolCall) llm.ToolResult {
	switch call.Name {
	case handoverTool.Name:
		if _, err := p.db.Exec(`UPDATE wa_conversations SET mode = 'human', mode_changed_at = ? WHERE tenant_id = ? AND id = ?`,
			time.Now().Unix(), tenantID, conversationID); err != nil {
			slog.Error("whatsapp handover", "err", err)
			return llm.ToolResult{CallID: call.ID, Content: "handover failed", IsError: true}
		}
		if err := p.flagForOwner(tenantID, conversationID, reasonHandover); err != nil {
			slog.Error("flag whatsapp conversation", "err", err)
		}
		reason, _ := call.Input["reason"].(string)
		slog.Info("whatsapp conversation handed over", "tenant", tenantID, "conversation", conversationID, "reason", clipRunes(reason, 200))
		return llm.ToolResult{CallID: call.ID, Content: "handed over"}
	case rememberTool.Name:
		return p.runRemember(tenantID, conversationID, call)
	default:
		return llm.ToolResult{CallID: call.ID, Content: "unknown tool", IsError: true}
	}
}

// splitReply cuts text into parts of at most max characters, at the last
// blank line, else the last line break, else the last space before the
// limit. Whitespace at a cut is dropped; no other text is lost.
func splitReply(text string, max int) []string {
	text = strings.TrimSpace(text)
	var parts []string
	for utf8.RuneCountInString(text) > max {
		window := string([]rune(text)[:max])
		cut := strings.LastIndex(window, "\n\n")
		if cut <= 0 {
			cut = strings.LastIndex(window, "\n")
		}
		if cut <= 0 {
			cut = strings.LastIndex(window, " ")
		}
		if cut <= 0 {
			cut = len(window)
		}
		parts = append(parts, strings.TrimRight(text[:cut], " \t\r\n"))
		text = strings.TrimLeft(text[cut:], " \t\r\n")
	}
	if text != "" {
		parts = append(parts, text)
	}
	return parts
}
