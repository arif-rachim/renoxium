package platform

import (
	"fmt"
	"log/slog"
	"time"
)

// Deleting WhatsApp data: a whole tenant when its account is deleted, one
// contact when a customer asks, and messages older than the retention
// period once a day.

// DefaultWhatsAppRetention is Config.WhatsAppRetention when it is zero.
const DefaultWhatsAppRetention = 365 * 24 * time.Hour

// waTenantTables are the tables whose rows belong to a tenant.
var waTenantTables = []string{"wa_messages", "wa_jobs", "wa_agent_runs", "wa_conversations", "wa_contacts", "wa_contact_notes", "wa_knowledge", "wa_agent_profiles", "wa_accounts"}

// DeleteWhatsAppTenant removes every WhatsApp row of a tenant: numbers
// (with their tokens), contacts, conversations, messages, jobs, the agent's
// profile, knowledge and audit rows.
func (p *Platform) DeleteWhatsAppTenant(tenantID string) error {
	if tenantID == "" {
		return fmt.Errorf("delete whatsapp data: no tenant")
	}
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range waTenantTables {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE tenant_id = ?`, tenantID); err != nil {
			return fmt.Errorf("delete whatsapp data from %s: %w", table, err)
		}
	}
	return tx.Commit()
}

// DeleteWhatsAppContact removes the customer of one of the tenant's
// conversations with all their conversations, messages, jobs and audit
// rows. sql.ErrNoRows when the conversation is not the tenant's.
func (p *Platform) DeleteWhatsAppContact(tenantID string, conversationID int64) error {
	c, err := p.conversation(tenantID, conversationID)
	if err != nil {
		return err
	}
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	convs := `(SELECT id FROM wa_conversations WHERE tenant_id = ? AND contact_id = ?)`
	for _, table := range []string{"wa_messages", "wa_jobs", "wa_agent_runs"} {
		if _, err := tx.Exec(`DELETE FROM `+table+` WHERE tenant_id = ? AND conversation_id IN `+convs, tenantID, tenantID, c.ContactID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM wa_conversations WHERE tenant_id = ? AND contact_id = ?`, tenantID, c.ContactID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM wa_contact_notes WHERE tenant_id = ? AND contact_id = ?`, tenantID, c.ContactID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM wa_contacts WHERE tenant_id = ? AND id = ?`, tenantID, c.ContactID); err != nil {
		return err
	}
	return tx.Commit()
}

// pruneWhatsAppMessages deletes messages older than the retention period.
func (p *Platform) pruneWhatsAppMessages(now time.Time) (int64, error) {
	keep := p.cfg.WhatsAppRetention
	if keep <= 0 {
		keep = DefaultWhatsAppRetention
	}
	res, err := p.db.Exec(`DELETE FROM wa_messages WHERE at < ?`, now.Add(-keep).Unix())
	if err != nil {
		return 0, err
	}
	// Notes nobody touched for as long are dropped with the messages.
	if _, err := p.db.Exec(`DELETE FROM wa_contact_notes WHERE updated_at < ?`, now.Add(-keep).Unix()); err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		slog.Info("whatsapp messages past the retention period deleted", "count", n, "retention", keep)
	}
	return n, nil
}
