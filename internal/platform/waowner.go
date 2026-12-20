package platform

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// What the business's owner does with their WhatsApp conversations: read
// them, take one over from the agent, answer it themselves, and be told by
// email when one needs them. Every function takes the tenant (the signed-in
// account) and filters by it.

// DefaultHumanIdle is Config.HumanIdle when it is zero.
const DefaultHumanIdle = 12 * time.Hour

// ownerNotifyEvery: a conversation emails its owner at most once in this period.
var ownerNotifyEvery = time.Hour

// ErrWindowClosed is returned for a message that was not sent because more
// than 24 hours have passed since the customer's last message: WhatsApp then
// allows only template messages. The message is stored as blocked.
var ErrWindowClosed = fmt.Errorf("%w: the 24-hour window has closed", ErrPermanent)

// WAConversationRow is one conversation in the owner's list.
type WAConversationRow struct {
	ID            int64
	Name, Number  string // the customer's WhatsApp name and number
	Mode          string // agent or human
	NeedsOwner    bool
	LastText      string // the last message, clipped
	LastAuthor    string // customer, agent or owner
	LastAt        time.Time
	LastInboundAt time.Time
	AccountID     int64
	Blocked       bool // the owner blocked the contact: the agent ignores them
	OptedOut      bool // the customer asked the assistant to stop
}

// TenantHasWhatsApp reports whether the account has a connected number.
func (p *Platform) TenantHasWhatsApp(tenantID string) bool {
	var n int
	p.db.QueryRow(`SELECT count(*) FROM wa_accounts WHERE tenant_id = ?`, tenantID).Scan(&n)
	return n > 0
}

// TenantHasWhatsAppData reports whether the account has a connected number
// or conversations kept from a number it disconnected.
func (p *Platform) TenantHasWhatsAppData(tenantID string) bool {
	var n int
	p.db.QueryRow(`SELECT (SELECT count(*) FROM wa_accounts WHERE tenant_id = ?) + (SELECT count(*) FROM wa_conversations WHERE tenant_id = ?)`,
		tenantID, tenantID).Scan(&n)
	return n > 0
}

// WhatsAppAccounts lists a tenant's connected numbers; "" lists every
// tenant's (for the operator).
func (p *Platform) WhatsAppAccounts(tenantID string) ([]WAAccount, error) {
	rows, err := p.db.Query(`SELECT `+waAccountColumns+` FROM wa_accounts WHERE tenant_id = ? OR ? = '' ORDER BY id`, tenantID, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WAAccount
	for rows.Next() {
		a, err := scanWAAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

const conversationRowSelect = `SELECT c.id, k.name, k.wa_id, c.mode, c.needs_owner, c.last_inbound_at, c.account_id, k.blocked, k.opted_out,
	coalesce(m.body, ''), coalesce(m.author, ''), coalesce(m.at, 0)
	FROM wa_conversations c JOIN wa_contacts k ON k.id = c.contact_id AND k.tenant_id = c.tenant_id
	LEFT JOIN wa_messages m ON m.id = (SELECT id FROM wa_messages WHERE tenant_id = c.tenant_id AND conversation_id = c.id ORDER BY at DESC, id DESC LIMIT 1)`

func scanConversationRow(sc interface{ Scan(...any) error }) (WAConversationRow, error) {
	var r WAConversationRow
	var inbound, at int64
	if err := sc.Scan(&r.ID, &r.Name, &r.Number, &r.Mode, &r.NeedsOwner, &inbound, &r.AccountID, &r.Blocked, &r.OptedOut, &r.LastText, &r.LastAuthor, &at); err != nil {
		return r, err
	}
	r.LastText = clipRunes(strings.Join(strings.Fields(r.LastText), " "), 80)
	r.LastAt = time.Unix(at, 0).UTC()
	if inbound > 0 {
		r.LastInboundAt = time.Unix(inbound, 0).UTC()
	}
	return r, nil
}

// Conversations lists a tenant's conversations, newest activity first.
func (p *Platform) Conversations(tenantID string, limit int) ([]WAConversationRow, error) {
	rows, err := p.db.Query(conversationRowSelect+` WHERE c.tenant_id = ? ORDER BY coalesce(m.at, 0) DESC, c.id DESC LIMIT ?`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WAConversationRow
	for rows.Next() {
		r, err := scanConversationRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Conversation loads one of a tenant's conversations; sql.ErrNoRows when it
// is not theirs.
func (p *Platform) Conversation(tenantID string, id int64) (WAConversationRow, error) {
	return scanConversationRow(p.db.QueryRow(conversationRowSelect+` WHERE c.tenant_id = ? AND c.id = ?`, tenantID, id))
}

// MarkConversationSeen clears a conversation's "needs you" flag.
func (p *Platform) MarkConversationSeen(tenantID string, id int64) error {
	_, err := p.db.Exec(`UPDATE wa_conversations SET needs_owner = 0 WHERE tenant_id = ? AND id = ?`, tenantID, id)
	return err
}

// SetConversationMode hands a conversation to the agent ("agent") or to the
// owner ("human"). Taking over also cancels the agent's reply jobs that have
// not started; one already running stops at its pre-send check.
func (p *Platform) SetConversationMode(tenantID string, id int64, mode string) error {
	if mode != "agent" && mode != "human" {
		return fmt.Errorf("conversation mode %q: want agent or human", mode)
	}
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE wa_conversations SET mode = ?, mode_changed_at = ? WHERE tenant_id = ? AND id = ?`, mode, time.Now().Unix(), tenantID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	if mode == "human" {
		if err := cancelReplyJobs(tx, tenantID, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func cancelReplyJobs(tx *sql.Tx, tenantID string, conversationID int64) error {
	_, err := tx.Exec(`UPDATE wa_jobs SET status = 'done', last_error = 'taken over' WHERE tenant_id = ? AND conversation_id = ?
		AND kind = 'reply' AND status = 'pending'`, tenantID, conversationID)
	return err
}

// OwnerReply sends the owner's own answer: the conversation switches to the
// owner (human mode), the agent's waiting replies are cancelled, and the
// text goes out with author owner. ErrWindowClosed when the customer's last
// message is more than 24 hours old.
func (p *Platform) OwnerReply(ctx context.Context, tenantID string, id int64, text string) error {
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	res, err := tx.Exec(`UPDATE wa_conversations SET mode = 'human', mode_changed_at = CASE WHEN mode = 'human' THEN mode_changed_at ELSE ? END,
		last_owner_at = ?, needs_owner = 0 WHERE tenant_id = ? AND id = ?`, now, now, tenantID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	if err := cancelReplyJobs(tx, tenantID, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_, err = p.SendWhatsAppText(ctx, tenantID, id, "owner", text, SendKey("owner"))
	return err
}

// SetContactBlocked blocks or unblocks the customer of one of the tenant's
// conversations. A blocked contact's messages are stored and never
// answered, and they flag nothing for the owner.
func (p *Platform) SetContactBlocked(tenantID string, conversationID int64, blocked bool) error {
	res, err := p.db.Exec(`UPDATE wa_contacts SET blocked = ? WHERE tenant_id = ? AND id = (SELECT contact_id FROM wa_conversations
		WHERE tenant_id = ? AND id = ?)`, blocked, tenantID, tenantID, conversationID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	if blocked {
		tx, err := p.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := cancelReplyJobs(tx, tenantID, conversationID); err != nil {
			return err
		}
		return tx.Commit()
	}
	return nil
}

// Opt-out: a customer who writes one of optOutWords (alone) gets
// whatsAppOptedOut once and no more agent answers, until they write one of
// optInWords. The owner can still answer by hand.
const whatsAppOptedOut = "OK, our assistant will not message you again. A person can still answer you here."

var (
	optOutWords = map[string]bool{"stop": true, "unsubscribe": true, "berhenti": true, "stop please": true, "توقف": true, "الغاء": true}
	optInWords  = map[string]bool{"start": true, "mulai": true, "ابدأ": true}
)

// keyword is a message reduced for matching opt-out words: lower case,
// punctuation dropped, spaces collapsed.
func keyword(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsPunct(r) || unicode.IsSymbol(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, text)
	return strings.Join(strings.Fields(text), " ")
}

// humanIdleReturn gives a conversation back to the agent when the owner took
// it over but has done nothing in it for HumanIdle. It reports the mode now.
func (p *Platform) humanIdleReturn(tenantID string, id int64) (string, error) {
	idle := p.cfg.HumanIdle
	if idle <= 0 {
		idle = DefaultHumanIdle
	}
	var mode string
	var changed, owner int64
	if err := p.db.QueryRow(`SELECT mode, mode_changed_at, last_owner_at FROM wa_conversations WHERE tenant_id = ? AND id = ?`, tenantID, id).
		Scan(&mode, &changed, &owner); err != nil {
		return "", err
	}
	if mode != "human" || time.Since(time.Unix(max(changed, owner), 0)) < idle {
		return mode, nil
	}
	if _, err := p.db.Exec(`UPDATE wa_conversations SET mode = 'agent', mode_changed_at = ? WHERE tenant_id = ? AND id = ? AND mode = 'human'`,
		time.Now().Unix(), tenantID, id); err != nil {
		return "", err
	}
	slog.Info("whatsapp conversation back to the agent", "tenant", tenantID, "conversation", id, "idle", idle)
	return "agent", nil
}

// Reasons a conversation needs its owner, as the email says them.
const (
	reasonHandover  = "asked for a person"
	reasonFallback  = "the agent could not answer"
	reasonCapped    = "daily limit reached"
	reasonUndeliver = "a reply could not be delivered"
)

// flagForOwner marks a conversation as waiting for the business's team and,
// when it was not waiting already, emails the owner (once an hour at most).
func (p *Platform) flagForOwner(tenantID string, conversationID int64, reason string) error {
	res, err := p.db.Exec(`UPDATE wa_conversations SET needs_owner = 1 WHERE tenant_id = ? AND id = ? AND needs_owner = 0`, tenantID, conversationID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		p.notifyWhatsAppOwner(tenantID, conversationID, reason)
	}
	return nil
}

func (p *Platform) notifyWhatsAppOwner(tenantID string, conversationID int64, reason string) {
	if p.cfg.OwnerNotify == nil || !p.allowDurable(fmt.Sprintf("wa-notify:%s:%d", tenantID, conversationID), 1, ownerNotifyEvery) {
		return
	}
	c, err := p.Conversation(tenantID, conversationID)
	if err != nil {
		slog.Error("whatsapp owner notice", "err", err)
		return
	}
	var last string
	p.db.QueryRow(`SELECT body FROM wa_messages WHERE tenant_id = ? AND conversation_id = ? AND direction = 'in' ORDER BY at DESC, id DESC LIMIT 1`,
		tenantID, conversationID).Scan(&last)
	who := c.Name
	if who == "" {
		who = c.Number
	}
	subject := "WhatsApp: " + clipRunes(who, 60) + " needs you"
	text := fmt.Sprintf("A WhatsApp conversation needs you: %s.\n\nCustomer: %s\nTheir last message: %s\n\nOpen the conversation: %s/account/whatsapp/%d\n",
		reason, strings.TrimSpace(c.Name+" "+c.Number), clipRunes(last, 300), p.cfg.SiteURL, conversationID)
	p.cfg.OwnerNotify(context.Background(), tenantID, subject, text)
}

// windowOpen reports whether a free-form message may go to the customer now.
func windowOpen(lastInbound int64) bool {
	return time.Since(time.Unix(lastInbound, 0)) < whatsapp.ReplyWindow
}

// isWindowError reports a Meta error that means the 24-hour window closed.
func isWindowError(err error) bool {
	var we *whatsapp.Error
	return errors.As(err, &we) && we.Code == 131047
}
