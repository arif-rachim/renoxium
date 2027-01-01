package platform

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// WhatsApp numbers connected to the agent. Each row belongs to one tenant
// (a Renoxium account, users.id) and keeps that number's access token
// encrypted with seal. Renoxium's own number is tenant zero, seeded from the
// environment at start (WHATSAPP_AGENT_TENANT).

// WAAccount is one connected WhatsApp number. The token is never part of it:
// WhatsAppAccountToken reads it for one tenant at a time.
type WAAccount struct {
	ID            int64
	TenantID      string
	WABAID        string
	PhoneNumberID string
	DisplayNumber string
	AgentEnabled  bool
	Health        string // ok, flagged, restricted or broken (wahealth.go)
	HealthReason  string
	HealthAt      time.Time
	Coexistence   bool // the number stays in the WhatsApp Business app too
	BusinessID    string
	// TokenExpires is when Meta says the business token expires; zero when
	// it does not, or for numbers connected before Renoxium asked.
	TokenExpires time.Time
	ConnectedAt  time.Time
	// For coexistence: Meta's request IDs of the one-time contacts and
	// history syncs ("" until asked), and the last sync problem.
	SyncContactsID, SyncHistoryID, SyncError string
}

// FromWABA reports whether a webhook naming wabaID may be for this number:
// true when either side does not know its WhatsApp Business Account.
func (a WAAccount) FromWABA(wabaID string) bool {
	return wabaID == "" || a.WABAID == "" || wabaID == a.WABAID
}

func (p *Platform) ensureWhatsAppAccounts() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS wa_accounts (id INTEGER PRIMARY KEY, tenant_id TEXT NOT NULL, waba_id TEXT NOT NULL,
		phone_number_id TEXT NOT NULL UNIQUE, display_number TEXT NOT NULL DEFAULT '', token BLOB NOT NULL,
		agent_enabled INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
		CREATE INDEX IF NOT EXISTS wa_accounts_tenant ON wa_accounts (tenant_id)`)
	if err != nil {
		return err
	}
	for _, alter := range []string{`ALTER TABLE wa_accounts ADD COLUMN health TEXT NOT NULL DEFAULT 'ok'`,
		`ALTER TABLE wa_accounts ADD COLUMN health_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE wa_accounts ADD COLUMN health_at INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE wa_accounts ADD COLUMN coexistence INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE wa_accounts ADD COLUMN pin BLOB`,
		`ALTER TABLE wa_accounts ADD COLUMN business_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE wa_accounts ADD COLUMN token_expires_at INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE wa_accounts ADD COLUMN connected_at INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE wa_accounts ADD COLUMN sync_contacts_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE wa_accounts ADD COLUMN sync_history_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE wa_accounts ADD COLUMN sync_error TEXT NOT NULL DEFAULT ''`} {
		if _, err := p.db.Exec(alter); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return err
		}
	}
	return p.ensureWhatsAppSignups()
}

// waTokenScope is the seal scope of WhatsApp access tokens; the phone number
// ID is the name, so a token copied to another row does not open.
const waTokenScope = "wa-account"

// ErrNumberTaken is returned when a number is connected to another tenant.
var ErrNumberTaken = errors.New("this WhatsApp number is connected to another account")

// UpsertWhatsAppAccount stores a number, or updates the tenant's row that
// already has its phone number ID. agent_enabled is left as it was. A
// number of another tenant is never moved: ErrNumberTaken.
func (p *Platform) UpsertWhatsAppAccount(a WAAccount, token string) error {
	if a.TenantID == "" || a.PhoneNumberID == "" || token == "" {
		return errors.New("whatsapp account needs a tenant, a phone number ID and a token")
	}
	var owner string
	if err := p.db.QueryRow(`SELECT tenant_id FROM wa_accounts WHERE phone_number_id = ?`, a.PhoneNumberID).Scan(&owner); err == nil && owner != a.TenantID {
		return ErrNumberTaken
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	sealed, err := p.seal(waTokenScope, a.PhoneNumberID, []byte(token))
	if err != nil {
		return err
	}
	_, err = p.db.Exec(`INSERT INTO wa_accounts (tenant_id, waba_id, phone_number_id, display_number, token, created_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (phone_number_id) DO UPDATE SET waba_id = excluded.waba_id,
		display_number = excluded.display_number, token = excluded.token WHERE wa_accounts.tenant_id = excluded.tenant_id`,
		a.TenantID, a.WABAID, a.PhoneNumberID, a.DisplayNumber, sealed, time.Now().Unix())
	return err
}

const waAccountColumns = `id, tenant_id, waba_id, phone_number_id, display_number, agent_enabled, health, health_reason, health_at, coexistence,
	business_id, token_expires_at, connected_at, sync_contacts_id, sync_history_id, sync_error`

func scanWAAccount(row interface{ Scan(...any) error }) (WAAccount, error) {
	var a WAAccount
	var at, expires, connected int64
	err := row.Scan(&a.ID, &a.TenantID, &a.WABAID, &a.PhoneNumberID, &a.DisplayNumber, &a.AgentEnabled, &a.Health, &a.HealthReason, &at, &a.Coexistence,
		&a.BusinessID, &expires, &connected, &a.SyncContactsID, &a.SyncHistoryID, &a.SyncError)
	if at > 0 {
		a.HealthAt = time.Unix(at, 0).UTC()
	}
	if expires > 0 {
		a.TokenExpires = time.Unix(expires, 0).UTC()
	}
	if connected > 0 {
		a.ConnectedAt = time.Unix(connected, 0).UTC()
	}
	return a, err
}

// WhatsAppAccountByNumber finds the account of a phone number ID, as the
// webhook names it. ok is false when the number is not connected.
func (p *Platform) WhatsAppAccountByNumber(phoneNumberID string) (WAAccount, bool, error) {
	a, err := scanWAAccount(p.db.QueryRow(`SELECT `+waAccountColumns+` FROM wa_accounts WHERE phone_number_id = ?`, phoneNumberID))
	if errors.Is(err, sql.ErrNoRows) {
		return WAAccount{}, false, nil
	}
	return a, err == nil, err
}

// whatsAppAccount loads one tenant's account by its row ID.
func (p *Platform) whatsAppAccount(tenantID string, id int64) (WAAccount, error) {
	return scanWAAccount(p.db.QueryRow(`SELECT `+waAccountColumns+` FROM wa_accounts WHERE tenant_id = ? AND id = ?`, tenantID, id))
}

// WhatsAppAccountToken returns the access token of a tenant's number. A
// number of another tenant is an error, as is a missing one.
func (p *Platform) WhatsAppAccountToken(tenantID, phoneNumberID string) (string, error) {
	var sealed []byte
	err := p.db.QueryRow(`SELECT token FROM wa_accounts WHERE tenant_id = ? AND phone_number_id = ?`, tenantID, phoneNumberID).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("whatsapp number is not connected to this account")
	}
	if err != nil {
		return "", err
	}
	plain, err := p.open(waTokenScope, phoneNumberID, sealed)
	if err != nil {
		return "", errors.New("whatsapp token cannot be read")
	}
	return string(plain), nil
}

// SetWhatsAppAgentEnabled turns the agent on or off for a tenant's number.
// It returns sql.ErrNoRows when the tenant has no such account.
func (p *Platform) SetWhatsAppAgentEnabled(tenantID string, accountID int64, on bool) error {
	res, err := p.db.Exec(`UPDATE wa_accounts SET agent_enabled = ? WHERE tenant_id = ? AND id = ?`, on, tenantID, accountID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
