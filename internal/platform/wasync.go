package platform

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// A number that stays in the WhatsApp Business app (coexistence) can share
// the app's contacts and chat history once, within 24 hours of connecting:
// POST smb_app_data with sync_type smb_app_state_sync, then history. Each
// can be asked only once, so a request is claimed in the row before Meta
// is called, and Meta's request ID is kept for support. Meta then sends
// the data as smb_app_state_sync and history webhooks, stored here without
// waking the agent.

// SyncWindow is how long after connecting Meta allows the syncs.
const SyncWindow = 24 * time.Hour

// syncPending marks a sync request that is being sent.
const syncPending = "pending"

// SyncWhatsAppApp asks Meta for the contacts, then the history, of one of
// the tenant's coexistence numbers, skipping what was already asked. A
// failure is kept in sync_error for the owner's page; a later call (the
// owner's "Try again", or the hourly sweep) asks again.
func (p *Platform) SyncWhatsAppApp(ctx context.Context, tenantID string, accountID int64) error {
	o := p.cfg.WhatsAppOnboarding
	if o == nil {
		return ErrSignupOff
	}
	a, err := p.whatsAppAccount(tenantID, accountID)
	if err != nil {
		return err
	}
	if !a.Coexistence {
		return nil
	}
	if !a.ConnectedAt.IsZero() && time.Since(a.ConnectedAt) > SyncWindow {
		if a.SyncContactsID == "" || a.SyncHistoryID == "" {
			p.db.Exec(`UPDATE wa_accounts SET sync_error = ? WHERE tenant_id = ? AND id = ?`,
				"Meta allows the sync only in the first 24 hours. Disconnect and connect the number again to sync.", tenantID, accountID)
		}
		return nil
	}
	token, err := p.WhatsAppAccountToken(tenantID, a.PhoneNumberID)
	if err != nil {
		return err
	}
	for _, step := range []struct{ column, kind string }{{"sync_contacts_id", whatsapp.SyncContacts}, {"sync_history_id", whatsapp.SyncHistory}} {
		// Claim: only one caller sends each request.
		res, err := p.db.Exec(`UPDATE wa_accounts SET `+step.column+` = ? WHERE tenant_id = ? AND id = ? AND `+step.column+` = ''`, syncPending, tenantID, accountID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue // asked before (or being asked now)
		}
		id, err := o.SyncAppData(ctx, token, a.PhoneNumberID, step.kind)
		if err != nil {
			slog.Warn("whatsapp sync not asked", "tenant", tenantID, "account", accountID, "sync_type", step.kind, "err", err)
			p.db.Exec(`UPDATE wa_accounts SET `+step.column+` = '', sync_error = ? WHERE tenant_id = ? AND id = ?`,
				"Meta did not start the "+syncName(step.kind)+" sync. Renoxium tries again within the hour.", tenantID, accountID)
			return err
		}
		if id == "" {
			id = "asked"
		}
		if _, err := p.db.Exec(`UPDATE wa_accounts SET `+step.column+` = ?, sync_error = '' WHERE tenant_id = ? AND id = ?`, clipRunes(id, 200), tenantID, accountID); err != nil {
			return err
		}
		slog.Info("whatsapp sync asked", "tenant", tenantID, "account", accountID, "sync_type", step.kind, "request_id", id)
	}
	return nil
}

func syncName(kind string) string {
	if kind == whatsapp.SyncHistory {
		return "chat history"
	}
	return "contacts"
}

// retryWhatsAppSyncs asks again for the syncs of coexistence numbers
// connected in the last 24 hours whose request failed. A request left
// "pending" by a crash for over 10 minutes is asked again too.
func (p *Platform) retryWhatsAppSyncs(ctx context.Context, now time.Time) {
	if p.cfg.WhatsAppOnboarding == nil {
		return
	}
	rows, err := p.db.Query(`SELECT tenant_id, id FROM wa_accounts WHERE coexistence = 1 AND connected_at > ? AND connected_at < ?
		AND (sync_contacts_id IN ('', ?) OR sync_history_id IN ('', ?))`, now.Add(-SyncWindow).Unix(), now.Add(-10*time.Minute).Unix(), syncPending, syncPending)
	if err != nil {
		slog.Error("whatsapp sync retry", "err", err)
		return
	}
	type acc struct {
		tenant string
		id     int64
	}
	var todo []acc
	for rows.Next() {
		var a acc
		if rows.Scan(&a.tenant, &a.id) == nil {
			todo = append(todo, a)
		}
	}
	rows.Close()
	for _, a := range todo {
		p.db.Exec(`UPDATE wa_accounts SET sync_contacts_id = '' WHERE tenant_id = ? AND id = ? AND sync_contacts_id = ?`, a.tenant, a.id, syncPending)
		p.db.Exec(`UPDATE wa_accounts SET sync_history_id = '' WHERE tenant_id = ? AND id = ? AND sync_history_id = ?`, a.tenant, a.id, syncPending)
		p.SyncWhatsAppApp(ctx, a.tenant, a.id)
	}
}

// ApplyWhatsAppHistory stores one history webhook chunk: each message
// under its customer's conversation, inbound or from the business, with
// the time it was sent. Nothing is queued, the agent is not woken and the
// 24-hour window does not move. Messages seen before are skipped. It
// returns how many messages were new; an unknown number stores nothing.
func (p *Platform) ApplyWhatsAppHistory(h whatsapp.History) (int, error) {
	acc, found, err := p.WhatsAppAccountByNumber(h.PhoneNumberID)
	if err != nil || !found {
		return 0, err
	}
	if !acc.FromWABA(h.WABAID) {
		slog.Warn("whatsapp history for a number of another WhatsApp Business account, dropped", "phone_number_id", h.PhoneNumberID)
		return 0, nil
	}
	if h.ErrorCode != 0 {
		msg := "Meta did not share the chat history (error " + strconv.Itoa(h.ErrorCode) + ")."
		if h.ErrorCode == whatsapp.CodeHistoryDeclined {
			msg = "The business chose not to share its chat history from the WhatsApp Business app."
		}
		_, err := p.db.Exec(`UPDATE wa_accounts SET sync_error = ? WHERE tenant_id = ? AND id = ?`, msg, acc.TenantID, acc.ID)
		return 0, err
	}
	tx, err := p.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now, n := time.Now().Unix(), 0
	for _, th := range h.Threads {
		if th.Phone == "" || len(th.Messages) == 0 {
			continue // conversations are keyed by phone number
		}
		var contactID, conversationID int64
		if err := tx.QueryRow(`INSERT INTO wa_contacts (tenant_id, wa_id, created_at) VALUES (?, ?, ?)
			ON CONFLICT (tenant_id, wa_id) DO UPDATE SET wa_id = excluded.wa_id RETURNING id`, acc.TenantID, th.Phone, now).Scan(&contactID); err != nil {
			return 0, err
		}
		if err := tx.QueryRow(`INSERT INTO wa_conversations (tenant_id, account_id, contact_id) VALUES (?, ?, ?)
			ON CONFLICT (tenant_id, account_id, contact_id) DO UPDATE SET account_id = excluded.account_id RETURNING id`,
			acc.TenantID, acc.ID, contactID).Scan(&conversationID); err != nil {
			return 0, err
		}
		for _, m := range th.Messages {
			if m.ID == "" {
				continue
			}
			direction, author := "out", "owner"
			if m.From == th.Phone {
				direction, author = "in", "customer"
			}
			res, err := tx.Exec(`INSERT INTO wa_messages (tenant_id, conversation_id, direction, wa_message_id, kind, body, status, author, at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (wa_message_id) DO NOTHING`,
				acc.TenantID, conversationID, direction, m.ID, m.Type, clipBytes(m.Text, whatsappTextMax), clipRunes(m.Status, 20), author, m.Time.Unix())
			if err != nil {
				return 0, err
			}
			if k, _ := res.RowsAffected(); k > 0 {
				n++
			}
		}
	}
	return n, tx.Commit()
}

// ApplyWhatsAppContacts stores the names of the WhatsApp Business app's
// contacts (smb_app_state_sync). A removed contact keeps its conversations;
// only names of known or new phone numbers are written.
func (p *Platform) ApplyWhatsAppContacts(s whatsapp.StateSync) (int, error) {
	acc, found, err := p.WhatsAppAccountByNumber(s.PhoneNumberID)
	if err != nil || !found {
		return 0, err
	}
	if !acc.FromWABA(s.WABAID) {
		slog.Warn("whatsapp contacts for a number of another WhatsApp Business account, dropped", "phone_number_id", s.PhoneNumberID)
		return 0, nil
	}
	now, n := time.Now().Unix(), 0
	for _, c := range s.Contacts {
		name := strings.TrimSpace(c.Name)
		if c.Action != "add" || c.Phone == "" || name == "" {
			continue
		}
		if _, err := p.db.Exec(`INSERT INTO wa_contacts (tenant_id, wa_id, name, created_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (tenant_id, wa_id) DO UPDATE SET name = excluded.name`, acc.TenantID, c.Phone, clipRunes(name, 100), now); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
