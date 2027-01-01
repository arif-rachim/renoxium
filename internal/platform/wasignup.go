package platform

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// A merchant connects their own WhatsApp number with Meta's Embedded
// Signup (docs/whatsapp-embedded-signup.md). Each try is a row in
// wa_signups (wasignups.go): the browser hands over the short-lived code
// at once and the number's IDs when Meta's window reports them, and the
// server finishes the onboarding step by step, checking every ID with the
// merchant's token before using it.

// DefaultAgentFallback is the fallback message a new merchant's agent
// starts with.
const DefaultAgentFallback = "Thanks for your message. We will get back to you soon."

// ErrSignupOff is returned when connecting numbers is not configured.
var ErrSignupOff = errors.New("connecting WhatsApp numbers is not set up on this server")

// ErrOwnNumber is returned when Renoxium's own number would be changed
// from the merchant pages.
var ErrOwnNumber = errors.New("Renoxium's own number is managed by the server settings")

// ErrWABATaken is returned when a WhatsApp Business Account is connected
// to another tenant.
var ErrWABATaken = errors.New("this WhatsApp Business account is connected to another Renoxium account")

var metaID = regexp.MustCompile(`^[0-9]{5,25}$`)

// WhatsAppSignupOn reports whether merchants can connect numbers.
func (p *Platform) WhatsAppSignupOn() bool { return p.cfg.WhatsAppOnboarding != nil }

// waPINScope seals the two-step verification PIN set at registration.
const waPINScope = "wa-pin"

func randomPIN() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// WhatsAppPIN returns the two-step verification PIN Renoxium set (or the
// owner typed) for one of the tenant's numbers. "" when there is none,
// such as for a number that stays in the WhatsApp Business app.
func (p *Platform) WhatsAppPIN(tenantID string, accountID int64) (string, error) {
	var phone string
	var sealed []byte
	if err := p.db.QueryRow(`SELECT phone_number_id, pin FROM wa_accounts WHERE tenant_id = ? AND id = ?`, tenantID, accountID).Scan(&phone, &sealed); err != nil {
		return "", err
	}
	if len(sealed) == 0 {
		return "", nil
	}
	plain, err := p.open(waPINScope, phone, sealed)
	if err != nil {
		return "", errors.New("the PIN cannot be read")
	}
	return string(plain), nil
}

// IsOwnWhatsAppNumber reports whether a number is Renoxium's own, which
// the merchant pages never disconnect.
func (p *Platform) IsOwnWhatsAppNumber(phoneNumberID string) bool { return p.ownNumber(phoneNumberID) }

// ownNumber reports whether a phone number ID is Renoxium's own (it sends
// sign-in codes, or it is tenant zero's), which only the server settings
// change.
func (p *Platform) ownNumber(phoneNumberID string) bool {
	if phoneNumberID == "" {
		return false
	}
	if phoneNumberID == p.cfg.WhatsAppSignInNumberID {
		return true
	}
	if p.cfg.WhatsAppAgentTenant == "" {
		return false
	}
	var n int
	p.db.QueryRow(`SELECT count(*) FROM wa_accounts WHERE tenant_id = ? AND phone_number_id = ?`, p.cfg.WhatsAppAgentTenant, phoneNumberID).Scan(&n)
	return n > 0
}

// DisconnectWhatsApp removes a tenant's number: Renoxium's app is
// unsubscribed from its WhatsApp Business Account (a Meta error is logged
// and ignored: the number may already be removed on Meta's side), waiting
// jobs end as dead with "disconnected", and the row with its token is
// deleted. Conversations stay for the owner to read. sql.ErrNoRows when the
// tenant has no such account.
func (p *Platform) DisconnectWhatsApp(ctx context.Context, tenantID string, accountID int64) error {
	a, err := p.whatsAppAccount(tenantID, accountID)
	if err != nil {
		return err
	}
	if p.ownNumber(a.PhoneNumberID) {
		return ErrOwnNumber
	}
	if o := p.cfg.WhatsAppOnboarding; o != nil && a.WABAID != "" {
		token, err := p.WhatsAppAccountToken(tenantID, a.PhoneNumberID)
		if err == nil {
			err = o.UnsubscribeApp(ctx, token, a.WABAID)
		}
		if err != nil {
			slog.Warn("whatsapp disconnect: unsubscribe failed, removing the number anyway", "tenant", tenantID, "account", a.ID, "err", err)
		}
	}
	return p.removeWhatsAppAccount(a, "disconnected")
}

// removeWhatsAppAccount deletes an account row and ends its waiting jobs.
func (p *Platform) removeWhatsAppAccount(a WAAccount, reason string) error {
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE wa_jobs SET status = 'dead', last_error = ?, locked_until = ? WHERE tenant_id = ? AND status = 'pending'
		AND conversation_id IN (SELECT id FROM wa_conversations WHERE tenant_id = ? AND account_id = ?)`,
		reason, time.Now().Unix(), a.TenantID, a.TenantID, a.ID); err != nil {
		return err
	}
	// The owner's pages show the number as disconnected, and why, until it
	// is connected again. Its PIN is kept for that.
	var pin []byte
	if err := tx.QueryRow(`SELECT pin FROM wa_accounts WHERE tenant_id = ? AND id = ?`, a.TenantID, a.ID).Scan(&pin); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO wa_disconnects (tenant_id, phone_number_id, display_number, reason, at, pin) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (tenant_id, phone_number_id) DO UPDATE SET display_number = excluded.display_number, reason = excluded.reason, at = excluded.at,
		pin = coalesce(excluded.pin, wa_disconnects.pin)`,
		a.TenantID, a.PhoneNumberID, a.DisplayNumber, reason, time.Now().Unix(), pin); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM wa_accounts WHERE tenant_id = ? AND id = ?`, a.TenantID, a.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	slog.Info("whatsapp number removed", "tenant", a.TenantID, "account", a.ID, "reason", reason)
	return nil
}

// applyPartnerRemoved handles account_update PARTNER_REMOVED: the merchant
// disconnected Renoxium in the WhatsApp Business app, so their numbers are
// removed (Renoxium's own numbers only get flagged for the operator).
func (p *Platform) applyPartnerRemoved(wabaID string) error {
	accs, err := p.WhatsAppAccounts("")
	if err != nil {
		return err
	}
	for _, a := range accs {
		if a.WABAID != wabaID {
			continue
		}
		if p.ownNumber(a.PhoneNumberID) {
			if err := p.SetWhatsAppAccountHealth(a.PhoneNumberID, HealthRestricted, "partner_removed"); err != nil {
				return err
			}
			continue
		}
		if err := p.removeWhatsAppAccount(a, "partner removed"); err != nil {
			return err
		}
		if p.cfg.OwnerNotify != nil {
			p.cfg.OwnerNotify(context.Background(), a.TenantID, "WhatsApp: your number was disconnected",
				"Your WhatsApp number "+a.DisplayNumber+" was disconnected from Renoxium in the WhatsApp Business app. "+
					"The agent no longer answers on it. Connect it again at "+strings.TrimRight(p.cfg.SiteURL, "/")+"/account/whatsapp")
		}
	}
	return nil
}

// ApplyWhatsAppEcho stores a message the merchant sent from the WhatsApp
// Business app (coexistence) as an owner message, and hands the
// conversation to the owner like a reply from /account/whatsapp would:
// human mode, the agent's waiting replies cancelled. ok is false for an
// unknown number or an echo seen before. Echoes do not touch the 24-hour
// window: only customer messages open it.
func (p *Platform) ApplyWhatsAppEcho(e whatsapp.Echo) (ok bool, err error) {
	if e.ID == "" || e.To == "" {
		return false, nil
	}
	acc, found, err := p.WhatsAppAccountByNumber(e.PhoneNumberID)
	if err != nil || !found {
		return false, err
	}
	if !acc.FromWABA(e.WABAID) {
		slog.Warn("whatsapp echo for a number of another WhatsApp Business account, dropped", "phone_number_id", e.PhoneNumberID)
		return false, nil
	}
	tx, err := p.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var seen int
	if err := tx.QueryRow(`SELECT count(*) FROM wa_messages WHERE wa_message_id = ?`, e.ID).Scan(&seen); err != nil || seen > 0 {
		return false, err
	}
	now := time.Now().Unix()
	var contactID, conversationID int64
	if err := tx.QueryRow(`INSERT INTO wa_contacts (tenant_id, wa_id, created_at) VALUES (?, ?, ?)
		ON CONFLICT (tenant_id, wa_id) DO UPDATE SET wa_id = excluded.wa_id RETURNING id`, acc.TenantID, e.To, now).Scan(&contactID); err != nil {
		return false, err
	}
	if err := tx.QueryRow(`INSERT INTO wa_conversations (tenant_id, account_id, contact_id) VALUES (?, ?, ?)
		ON CONFLICT (tenant_id, account_id, contact_id) DO UPDATE SET account_id = excluded.account_id RETURNING id`,
		acc.TenantID, acc.ID, contactID).Scan(&conversationID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(`INSERT INTO wa_messages (tenant_id, conversation_id, direction, wa_message_id, kind, body, status, author, at)
		VALUES (?, ?, 'out', ?, ?, ?, 'sent', 'owner', ?)`, acc.TenantID, conversationID, e.ID, e.Type, clipBytes(e.Text, whatsappTextMax), e.Time.Unix()); err != nil {
		return false, err
	}
	if _, err := tx.Exec(`UPDATE wa_conversations SET mode = 'human', mode_changed_at = CASE WHEN mode = 'human' THEN mode_changed_at ELSE ? END,
		last_owner_at = ?, needs_owner = 0 WHERE tenant_id = ? AND id = ?`, now, now, acc.TenantID, conversationID); err != nil {
		return false, err
	}
	if err := cancelReplyJobs(tx, acc.TenantID, conversationID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
