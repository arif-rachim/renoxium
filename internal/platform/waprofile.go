package platform

import (
	"database/sql"
	_ "embed"
	"errors"
	"strings"
	"time"
)

// Each tenant's WhatsApp agent answers from its own profile and knowledge
// entries, and every model call leaves an audit row (wa_agent_runs). All
// reads and writes are filtered by tenant_id.

// AgentProfile is how a tenant's agent presents itself.
type AgentProfile struct {
	TenantID     string
	BusinessName string
	Tone         string
	Rules        string // the business's own rules, in its words
	Languages    string
	Fallback     string // sent when the agent cannot answer
	UpdatedAt    time.Time
}

// KnowledgeEntry is one piece of what the agent may answer from.
type KnowledgeEntry struct {
	ID        int64
	Title     string
	Body      string
	UpdatedAt time.Time
}

// AgentRun is the audit row of one agent reply.
type AgentRun struct {
	TenantID       string
	ConversationID int64
	Model          string
	InputTokens    int
	OutputTokens   int
	Tools          string // comma-separated names of the tools called
	LatencyMS      int64
	Outcome        string // reply, handover, fallback, step_limit, capped, quota
	Error          string
	At             time.Time // zero: now
}

// KnowledgeMaxBytes caps the knowledge of one tenant (titles and bodies).
const KnowledgeMaxBytes = 30000

// ErrKnowledgeTooLarge is returned when saving would pass KnowledgeMaxBytes.
var ErrKnowledgeTooLarge = errors.New("the agent's knowledge is limited to 30,000 characters in all")

func (p *Platform) ensureWhatsAppAgentTables() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS wa_agent_profiles (tenant_id TEXT PRIMARY KEY, business_name TEXT NOT NULL,
		tone TEXT NOT NULL DEFAULT '', rules TEXT NOT NULL DEFAULT '', languages TEXT NOT NULL DEFAULT '', fallback TEXT NOT NULL,
		updated_at INTEGER NOT NULL);
		CREATE TABLE IF NOT EXISTS wa_knowledge (id INTEGER PRIMARY KEY, tenant_id TEXT NOT NULL, title TEXT NOT NULL, body TEXT NOT NULL,
		updated_at INTEGER NOT NULL);
		CREATE INDEX IF NOT EXISTS wa_knowledge_tenant ON wa_knowledge (tenant_id);
		CREATE TABLE IF NOT EXISTS wa_agent_runs (id INTEGER PRIMARY KEY, tenant_id TEXT NOT NULL, conversation_id INTEGER NOT NULL,
		model TEXT NOT NULL, input_tokens INTEGER NOT NULL, output_tokens INTEGER NOT NULL, tools TEXT NOT NULL DEFAULT '',
		latency_ms INTEGER NOT NULL, outcome TEXT NOT NULL, error TEXT NOT NULL DEFAULT '', at INTEGER NOT NULL);
		CREATE INDEX IF NOT EXISTS wa_agent_runs_tenant ON wa_agent_runs (tenant_id, at)`)
	return err
}

// AgentProfile returns a tenant's profile, or sql.ErrNoRows.
func (p *Platform) AgentProfile(tenantID string) (AgentProfile, error) {
	a := AgentProfile{TenantID: tenantID}
	var at int64
	err := p.db.QueryRow(`SELECT business_name, tone, rules, languages, fallback, updated_at FROM wa_agent_profiles WHERE tenant_id = ?`, tenantID).
		Scan(&a.BusinessName, &a.Tone, &a.Rules, &a.Languages, &a.Fallback, &at)
	a.UpdatedAt = time.Unix(at, 0).UTC()
	return a, err
}

// SaveAgentProfile creates or replaces a tenant's profile.
func (p *Platform) SaveAgentProfile(a AgentProfile) error {
	if a.TenantID == "" || strings.TrimSpace(a.BusinessName) == "" || strings.TrimSpace(a.Fallback) == "" {
		return errors.New("an agent profile needs a business name and a fallback message")
	}
	_, err := p.db.Exec(`INSERT INTO wa_agent_profiles (tenant_id, business_name, tone, rules, languages, fallback, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET business_name = excluded.business_name, tone = excluded.tone, rules = excluded.rules,
		languages = excluded.languages, fallback = excluded.fallback, updated_at = excluded.updated_at`,
		a.TenantID, a.BusinessName, a.Tone, a.Rules, a.Languages, a.Fallback, time.Now().Unix())
	return err
}

// Knowledge lists a tenant's entries in the order they were added.
func (p *Platform) Knowledge(tenantID string) ([]KnowledgeEntry, error) {
	rows, err := p.db.Query(`SELECT id, title, body, updated_at FROM wa_knowledge WHERE tenant_id = ? ORDER BY id`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KnowledgeEntry
	for rows.Next() {
		var e KnowledgeEntry
		var at int64
		if err := rows.Scan(&e.ID, &e.Title, &e.Body, &at); err != nil {
			return nil, err
		}
		e.UpdatedAt = time.Unix(at, 0).UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

// SaveKnowledge adds an entry (e.ID 0) or changes one of the tenant's
// entries, and returns its ID. It returns ErrKnowledgeTooLarge when the
// tenant's knowledge would pass KnowledgeMaxBytes, and sql.ErrNoRows when
// e.ID is not the tenant's.
func (p *Platform) SaveKnowledge(tenantID string, e KnowledgeEntry) (int64, error) {
	e.Title, e.Body = strings.TrimSpace(e.Title), strings.TrimSpace(e.Body)
	if tenantID == "" || e.Title == "" || e.Body == "" {
		return 0, errors.New("a knowledge entry needs a title and a text")
	}
	tx, err := p.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var others int
	if err := tx.QueryRow(`SELECT coalesce(sum(length(CAST(title AS BLOB)) + length(CAST(body AS BLOB))), 0) FROM wa_knowledge WHERE tenant_id = ? AND id != ?`,
		tenantID, e.ID).Scan(&others); err != nil {
		return 0, err
	}
	if others+len(e.Title)+len(e.Body) > KnowledgeMaxBytes {
		return 0, ErrKnowledgeTooLarge
	}
	now := time.Now().Unix()
	if e.ID == 0 {
		res, err := tx.Exec(`INSERT INTO wa_knowledge (tenant_id, title, body, updated_at) VALUES (?, ?, ?, ?)`, tenantID, e.Title, e.Body, now)
		if err != nil {
			return 0, err
		}
		e.ID, _ = res.LastInsertId()
	} else {
		res, err := tx.Exec(`UPDATE wa_knowledge SET title = ?, body = ?, updated_at = ? WHERE tenant_id = ? AND id = ?`, e.Title, e.Body, now, tenantID, e.ID)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return 0, sql.ErrNoRows
		}
	}
	return e.ID, tx.Commit()
}

// DeleteKnowledge removes one of the tenant's entries, or returns
// sql.ErrNoRows.
func (p *Platform) DeleteKnowledge(tenantID string, id int64) error {
	res, err := p.db.Exec(`DELETE FROM wa_knowledge WHERE tenant_id = ? AND id = ?`, tenantID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// RecordAgentRun stores the audit row of one agent reply.
func (p *Platform) RecordAgentRun(r AgentRun) error {
	if r.At.IsZero() {
		r.At = time.Now()
	}
	_, err := p.db.Exec(`INSERT INTO wa_agent_runs (tenant_id, conversation_id, model, input_tokens, output_tokens, tools, latency_ms, outcome, error, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.TenantID, r.ConversationID, r.Model, r.InputTokens, r.OutputTokens, r.Tools, r.LatencyMS,
		r.Outcome, clipBytes(r.Error, 1000), r.At.Unix())
	return err
}

// agentDay is the time zone of the daily cap's day.
var agentDay = func() *time.Location {
	if loc, err := time.LoadLocation(DefaultJobTimezone); err == nil {
		return loc
	}
	return time.UTC
}()

func startOfAgentDay(now time.Time) time.Time {
	y, m, d := now.In(agentDay).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, agentDay)
}

// AgentRunsToday counts a tenant's agent replies since midnight in Dubai.
func (p *Platform) AgentRunsToday(tenantID string) (int, error) {
	var n int
	err := p.db.QueryRow(`SELECT count(*) FROM wa_agent_runs WHERE tenant_id = ? AND at >= ?`, tenantID, startOfAgentDay(time.Now()).Unix()).Scan(&n)
	return n, err
}

//go:embed waseed/renoxium.md
var renoxiumSeed string

// The profile of Renoxium's own agent.
var renoxiumProfile = AgentProfile{BusinessName: "Renoxium FZC", Tone: "friendly, short, plain, confident", Languages: "English, Arabic, Indonesian",
	Rules:    renoxiumRules,
	Fallback: "Sorry, I can't answer that right now. Please try again in a moment, or see https://renoxium.com/support."}

// renoxiumRules make Renoxium's own agent a salesperson: it helps the
// person start, and never offers a call or a person.
const renoxiumRules = `Your goal is to help the person start using Renoxium. Most people writing are small business owners deciding whether to try it.
- Ask what their business does when you don't know yet, then explain in one or two sentences how Renoxium helps that kind of business, naming the template that fits.
- End most replies with one clear next step and its link: try a template at https://renoxium.com/templates, or connect ChatGPT or Claude at https://renoxium.com/connect and ask it to build the site.
- Point out what makes it easy: no technical skills, a shop costs nothing a month, and the site is built just by chatting with ChatGPT or Claude.
- When they hesitate, answer the doubt from the knowledge; never push, never invent a discount or a deadline.
- Never offer a call, a callback, a meeting or a person. Only pass the chat on when they ask for a person themselves.`

// seedSections splits the seed text into its "## " sections; text before
// the first one is a note for maintainers.
func seedSections(text string) []KnowledgeEntry {
	var out []KnowledgeEntry
	for i, part := range strings.Split("\n"+text, "\n## ") {
		if i == 0 {
			continue
		}
		title, body, _ := strings.Cut(part, "\n")
		if title, body = strings.TrimSpace(title), strings.TrimSpace(body); title != "" && body != "" {
			out = append(out, KnowledgeEntry{Title: title, Body: body})
		}
	}
	return out
}

// SeedRenoxiumAgent gives tenantID Renoxium's own profile and knowledge
// when it has no profile yet. It never changes existing rows, so the
// owner's edits survive restarts. seeded reports whether it wrote.
func (p *Platform) SeedRenoxiumAgent(tenantID string) (seeded bool, err error) {
	if _, err := p.AgentProfile(tenantID); err == nil {
		return false, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	for _, e := range seedSections(renoxiumSeed) {
		if _, err := p.SaveKnowledge(tenantID, e); err != nil {
			return false, err
		}
	}
	prof := renoxiumProfile
	prof.TenantID = tenantID
	return true, p.SaveAgentProfile(prof)
}

// ResetRenoxiumAgent replaces tenantID's profile and knowledge with the
// built-in ones (waseed/renoxium.md and renoxiumProfile), dropping the
// owner's edits. It is how a changed seed reaches a server that was
// already seeded; the agent's on/off switch and the chats are kept.
func (p *Platform) ResetRenoxiumAgent(tenantID string) error {
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM wa_knowledge WHERE tenant_id = ?`, tenantID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM wa_agent_profiles WHERE tenant_id = ?`, tenantID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_, err = p.SeedRenoxiumAgent(tenantID)
	return err
}
