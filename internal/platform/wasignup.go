package platform

import (
	"context"
	"crypto/rand"
	"database/sql"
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
// Signup (docs/whatsapp-embedded-signup.md). The browser hands the server
// a short-lived code and the number's IDs; ConnectWhatsApp finishes the
// onboarding with Meta and stores the number for the merchant's account.

// DefaultAgentFallback is the fallback message a new merchant's agent
// starts with.
const DefaultAgentFallback = "Thanks for your message. We will get back to you soon."

// WhatsAppConnect is what the signup popup returned.
type WhatsAppConnect struct {
	Code          string
	WABAID        string
	PhoneNumberID string
	// Coexistence is true when the number stays in the WhatsApp Business
	// app (event FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING): no registration.
	Coexistence  bool
	BusinessName string
}

// ErrSignupOff is returned when connecting numbers is not configured.
var ErrSignupOff = errors.New("connecting WhatsApp numbers is not set up on this server")

// ErrOwnNumber is returned when Renoxium's own number would be changed
// from the merchant pages.
var ErrOwnNumber = errors.New("Renoxium's own number is managed by the server settings")

var metaID = regexp.MustCompile(`^[0-9]{5,25}$`)

// WhatsAppSignupOn reports whether merchants can connect numbers.
func (p *Platform) WhatsAppSignupOn() bool { return p.cfg.WhatsAppOnboarding != nil }

// ConnectWhatsApp exchanges the code, subscribes Renoxium's app to the
// merchant's WhatsApp Business Account, registers a new number, and stores
// it for tenantID with the agent off. A number of another tenant is refused
// before Meta is called (ErrNumberTaken).
func (p *Platform) ConnectWhatsApp(ctx context.Context, tenantID string, in WhatsAppConnect) (WAAccount, error) {
	o := p.cfg.WhatsAppOnboarding
	if o == nil {
		return WAAccount{}, ErrSignupOff
	}
	if tenantID == "" || in.Code == "" || !metaID.MatchString(in.WABAID) || !metaID.MatchString(in.PhoneNumberID) {
		return WAAccount{}, errors.New("the signup did not return a number; try again")
	}
	if p.ownNumber(in.PhoneNumberID) {
		return WAAccount{}, ErrOwnNumber
	}
	var owner string
	if err := p.db.QueryRow(`SELECT tenant_id FROM wa_accounts WHERE phone_number_id = ?`, in.PhoneNumberID).Scan(&owner); err == nil && owner != tenantID {
		return WAAccount{}, ErrNumberTaken
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return WAAccount{}, err
	}
	token, err := o.ExchangeCode(ctx, in.Code)
	if err != nil {
		return WAAccount{}, fmt.Errorf("Meta did not accept the signup (it is valid for 5 minutes): %w", err)
	}
	if err := o.SubscribeApp(ctx, token, in.WABAID); err != nil {
		return WAAccount{}, fmt.Errorf("Meta refused to connect Renoxium to your WhatsApp account: %w", err)
	}
	pin := ""
	if !in.Coexistence {
		if pin, err = randomPIN(); err != nil {
			return WAAccount{}, err
		}
		if err := o.RegisterNumber(ctx, token, in.PhoneNumberID, pin); err != nil {
			return WAAccount{}, fmt.Errorf("Meta refused to register the number: %w", err)
		}
	}
	info, err := o.Number(ctx, token, in.PhoneNumberID)
	if err != nil {
		slog.Warn("whatsapp connect: number details not read", "tenant", tenantID, "err", err)
	}
	acc := WAAccount{TenantID: tenantID, WABAID: in.WABAID, PhoneNumberID: in.PhoneNumberID,
		DisplayNumber: info.DisplayPhoneNumber, Coexistence: in.Coexistence}
	if err := p.UpsertWhatsAppAccount(acc, token); err != nil {
		return WAAccount{}, err
	}
	var sealedPIN []byte
	if pin != "" {
		if sealedPIN, err = p.seal(waPINScope, in.PhoneNumberID, []byte(pin)); err != nil {
			return WAAccount{}, err
		}
	}
	if _, err := p.db.Exec(`UPDATE wa_accounts SET coexistence = ?, pin = coalesce(?, pin), health = 'ok', health_reason = '', health_at = 0
		WHERE tenant_id = ? AND phone_number_id = ?`, in.Coexistence, sealedPIN, tenantID, in.PhoneNumberID); err != nil {
		return WAAccount{}, err
	}
	if _, err := p.AgentProfile(tenantID); errors.Is(err, sql.ErrNoRows) {
		name := strings.TrimSpace(in.BusinessName)
		if name == "" {
			name = info.VerifiedName
		}
		if name == "" {
			name = "Our business"
		}
		if err := p.SaveAgentProfile(AgentProfile{TenantID: tenantID, BusinessName: clipRunes(name, 200), Fallback: DefaultAgentFallback}); err != nil {
			return WAAccount{}, err
		}
	} else if err != nil {
		return WAAccount{}, err
	}
	a, ok, err := p.WhatsAppAccountByNumber(in.PhoneNumberID)
	if err != nil || !ok {
		return WAAccount{}, fmt.Errorf("whatsapp connect: number not stored: %v", err)
	}
	slog.Info("whatsapp number connected", "tenant", tenantID, "account", a.ID, "coexistence", in.Coexistence)
	return a, nil
}

// waPINScope seals the two-step verification PIN set at registration.
const waPINScope = "wa-pin"

func randomPIN() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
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
