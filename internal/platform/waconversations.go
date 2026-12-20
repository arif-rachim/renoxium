package platform

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// Contacts, conversations and messages of the WhatsApp agent. Every row
// carries tenant_id and every query filters by it, so one tenant never reads
// another's customers. A conversation is one customer on one connected number.

// WAMessage is one message of a conversation.
type WAMessage struct {
	ID             int64
	TenantID       string
	ConversationID int64
	Direction      string // "in" or "out"
	WAMessageID    string // Meta's wamid; empty for a message that never went out
	Kind           string // text, image, ... as Meta names it
	Body           string
	Status         string // out: sent, delivered, read, failed or blocked
	Author         string // customer, agent or owner
	Error          string
	At             time.Time
}

// waConversation is what sending needs to know about a conversation.
type waConversation struct {
	ID        int64
	TenantID  string
	AccountID int64
	ContactID int64
	Mode      string // agent or human
	WAID      string // the customer's number in E.164 form
}

func (p *Platform) ensureWhatsAppConversations() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS wa_contacts (id INTEGER PRIMARY KEY, tenant_id TEXT NOT NULL, wa_id TEXT NOT NULL,
		name TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, UNIQUE (tenant_id, wa_id));
		CREATE TABLE IF NOT EXISTS wa_conversations (id INTEGER PRIMARY KEY, tenant_id TEXT NOT NULL, account_id INTEGER NOT NULL,
		contact_id INTEGER NOT NULL, mode TEXT NOT NULL DEFAULT 'agent', mode_changed_at INTEGER NOT NULL DEFAULT 0,
		last_inbound_at INTEGER NOT NULL DEFAULT 0, last_owner_at INTEGER NOT NULL DEFAULT 0, needs_owner INTEGER NOT NULL DEFAULT 0,
		UNIQUE (tenant_id, account_id, contact_id));
		CREATE TABLE IF NOT EXISTS wa_messages (id INTEGER PRIMARY KEY, tenant_id TEXT NOT NULL, conversation_id INTEGER NOT NULL,
		direction TEXT NOT NULL, wa_message_id TEXT UNIQUE, kind TEXT NOT NULL, body TEXT NOT NULL, status TEXT NOT NULL DEFAULT '',
		author TEXT NOT NULL, error TEXT NOT NULL DEFAULT '', at INTEGER NOT NULL);
		CREATE INDEX IF NOT EXISTS wa_messages_conversation ON wa_messages (tenant_id, conversation_id, at)`)
	if err != nil {
		return err
	}
	// send_key makes a send idempotent: a retried job finds its own row (wasend.go).
	// blocked and opted_out stop the agent for one contact (waowner.go).
	for _, alter := range []string{`ALTER TABLE wa_messages ADD COLUMN send_key TEXT`,
		`ALTER TABLE wa_contacts ADD COLUMN blocked INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE wa_contacts ADD COLUMN opted_out INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE wa_contacts ADD COLUMN paused_until INTEGER NOT NULL DEFAULT 0`} {
		if _, err := p.db.Exec(alter); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return err
		}
	}
	_, err = p.db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS wa_messages_send_key ON wa_messages (send_key)`)
	return err
}

// clipBytes cuts s to at most n bytes without splitting a character.
func clipBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n]
}

// RecordInbound stores a message a customer sent to acc's number. isNew is
// false when Meta delivered the same message before; nothing changes then.
func (p *Platform) RecordInbound(acc WAAccount, m whatsapp.Incoming) (msgID, conversationID int64, isNew bool, err error) {
	return p.recordInbound(acc, m, "")
}

// RecordInboundAndEnqueue stores a message like RecordInbound and, when it
// is new, queues a job of kind for it ({"message_id": N}) in the same
// transaction: either both are stored or neither, so a failed enqueue never
// leaves a message that Meta's retry would see as already handled. Reply
// jobs wait WhatsAppReplyDebounce, so a burst of messages is answered once.
func (p *Platform) RecordInboundAndEnqueue(acc WAAccount, m whatsapp.Incoming, kind string) (msgID, conversationID int64, isNew bool, err error) {
	msgID, conversationID, isNew, err = p.recordInbound(acc, m, kind)
	if err == nil && isNew {
		p.waQueue.poke()
	}
	return msgID, conversationID, isNew, err
}

func (p *Platform) recordInbound(acc WAAccount, m whatsapp.Incoming, kind string) (msgID, conversationID int64, isNew bool, err error) {
	if m.ID == "" {
		return 0, 0, false, errors.New("whatsapp message has no id")
	}
	tx, err := p.db.Begin()
	if err != nil {
		return 0, 0, false, err
	}
	defer tx.Rollback()
	var seen int
	if err := tx.QueryRow(`SELECT count(*) FROM wa_messages WHERE wa_message_id = ?`, m.ID).Scan(&seen); err != nil {
		return 0, 0, false, err
	}
	if seen > 0 {
		return 0, 0, false, nil
	}
	now := time.Now()
	var contactID int64
	if err := tx.QueryRow(`INSERT INTO wa_contacts (tenant_id, wa_id, name, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (tenant_id, wa_id) DO UPDATE SET name = CASE WHEN excluded.name != '' THEN excluded.name ELSE wa_contacts.name END
		RETURNING id`, acc.TenantID, m.From, clipRunes(m.Name, 100), now.Unix()).Scan(&contactID); err != nil {
		return 0, 0, false, err
	}
	at := m.Time.Unix()
	if err := tx.QueryRow(`INSERT INTO wa_conversations (tenant_id, account_id, contact_id, last_inbound_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (tenant_id, account_id, contact_id) DO UPDATE SET last_inbound_at = max(wa_conversations.last_inbound_at, excluded.last_inbound_at)
		RETURNING id`, acc.TenantID, acc.ID, contactID, at).Scan(&conversationID); err != nil {
		return 0, 0, false, err
	}
	res, err := tx.Exec(`INSERT INTO wa_messages (tenant_id, conversation_id, direction, wa_message_id, kind, body, author, at)
		VALUES (?, ?, 'in', ?, ?, ?, 'customer', ?) ON CONFLICT (wa_message_id) DO NOTHING`,
		acc.TenantID, conversationID, m.ID, m.Type, clipBytes(m.Text, whatsappTextMax), at)
	if err != nil {
		return 0, 0, false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, 0, false, nil
	}
	msgID, _ = res.LastInsertId()
	if kind != "" {
		runAfter := now
		if kind == "reply" {
			runAfter = now.Add(WhatsAppReplyDebounce)
		}
		if err := enqueueWhatsAppJob(tx, acc.TenantID, conversationID, kind, map[string]int64{"message_id": msgID}, runAfter); err != nil {
			return 0, 0, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, false, err
	}
	return msgID, conversationID, true, nil
}

// RecordOutbound stores a message sent (or refused) in a conversation.
// status is sent, blocked or failed; waMessageID is empty when Meta did not
// take the message.
func (p *Platform) RecordOutbound(tenantID string, conversationID int64, author, body, waMessageID, status string) (int64, error) {
	return p.recordOutbound(tenantID, conversationID, author, body, waMessageID, status, "")
}

func (p *Platform) recordOutbound(tenantID string, conversationID int64, author, body, waMessageID, status, errText string) (int64, error) {
	var wamid any
	if waMessageID != "" {
		wamid = waMessageID
	}
	res, err := p.db.Exec(`INSERT INTO wa_messages (tenant_id, conversation_id, direction, wa_message_id, kind, body, status, author, error, at)
		VALUES (?, ?, 'out', ?, 'text', ?, ?, ?, ?, ?)`,
		tenantID, conversationID, wamid, clipBytes(body, whatsappTextMax), status, author, clipBytes(errText, 1000), time.Now().Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateMessageStatus records a delivery update for a sent message. Meta may
// deliver updates out of order, so a status only moves forward (sent,
// delivered, read); failed always wins.
// Unknown message IDs (such as sign-in codes) change nothing.
func (p *Platform) UpdateMessageStatus(waMessageID, status, errText string) error {
	switch status {
	case "sent", "delivered", "read", "failed":
	default:
		return nil
	}
	_, err := p.db.Exec(`UPDATE wa_messages SET status = ?, error = CASE WHEN ? = 'failed' THEN ? ELSE error END
		WHERE wa_message_id = ? AND direction = 'out' AND (? = 'failed' OR
		(CASE status WHEN 'sent' THEN 1 WHEN 'delivered' THEN 2 WHEN 'read' THEN 3 WHEN 'failed' THEN 4 ELSE 0 END) <
		(CASE ? WHEN 'sent' THEN 1 WHEN 'delivered' THEN 2 WHEN 'read' THEN 3 ELSE 0 END))`,
		status, status, clipBytes(errText, 1000), waMessageID, status, status)
	if err != nil || status != "failed" {
		return err
	}
	// A reply that did not reach the customer needs the business's team.
	var tenantID string
	var conversationID int64
	err = p.db.QueryRow(`SELECT tenant_id, conversation_id FROM wa_messages WHERE wa_message_id = ? AND direction = 'out' AND author IN ('agent', 'owner')`,
		waMessageID).Scan(&tenantID, &conversationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return p.flagForOwner(tenantID, conversationID, reasonUndeliver)
}

// ConversationMessages returns a tenant's conversation's last limit
// messages, oldest first.
func (p *Platform) ConversationMessages(tenantID string, conversationID int64, limit int) ([]WAMessage, error) {
	rows, err := p.db.Query(`SELECT id, tenant_id, conversation_id, direction, coalesce(wa_message_id, ''), kind, body, status, author, error, at
		FROM wa_messages WHERE tenant_id = ? AND conversation_id = ? ORDER BY at DESC, id DESC LIMIT ?`, tenantID, conversationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WAMessage
	for rows.Next() {
		var m WAMessage
		var at int64
		if err := rows.Scan(&m.ID, &m.TenantID, &m.ConversationID, &m.Direction, &m.WAMessageID, &m.Kind, &m.Body, &m.Status, &m.Author, &m.Error, &at); err != nil {
			return nil, err
		}
		m.At = time.Unix(at, 0).UTC()
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// conversation loads a tenant's conversation with its customer's number.
func (p *Platform) conversation(tenantID string, id int64) (waConversation, error) {
	var c waConversation
	err := p.db.QueryRow(`SELECT c.id, c.tenant_id, c.account_id, c.contact_id, c.mode, k.wa_id FROM wa_conversations c
		JOIN wa_contacts k ON k.id = c.contact_id AND k.tenant_id = c.tenant_id WHERE c.tenant_id = ? AND c.id = ?`, tenantID, id).
		Scan(&c.ID, &c.TenantID, &c.AccountID, &c.ContactID, &c.Mode, &c.WAID)
	return c, err
}

// waMessage loads one message of a tenant's conversation.
func (p *Platform) waMessage(tenantID string, conversationID, id int64) (WAMessage, error) {
	var m WAMessage
	var at int64
	err := p.db.QueryRow(`SELECT id, tenant_id, conversation_id, direction, coalesce(wa_message_id, ''), kind, body, status, author, error, at
		FROM wa_messages WHERE tenant_id = ? AND conversation_id = ? AND id = ?`, tenantID, conversationID, id).
		Scan(&m.ID, &m.TenantID, &m.ConversationID, &m.Direction, &m.WAMessageID, &m.Kind, &m.Body, &m.Status, &m.Author, &m.Error, &at)
	m.At = time.Unix(at, 0).UTC()
	if errors.Is(err, sql.ErrNoRows) {
		return m, sql.ErrNoRows
	}
	return m, err
}
