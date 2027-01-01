package platform

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// One Embedded Signup try is a row in wa_signups, bound to the tenant and
// the user who started it. The browser sends the code from FB.login as
// soon as it has it (Meta: valid 5 minutes) and the IDs from Meta's
// session event when they come, in either order; each call moves the try
// forward as far as it can:
//
//	code -> verify (debug_token: this app, this WABA) -> number (in the
//	WABA; the owner picks when there are several) -> subscribe ->
//	register (new numbers; PIN) -> store -> sync (coexistence)
//
// Steps done are kept, so a failed step runs again from where it stopped
// ("Try again"). A code that Meta refuses is never tried again: the owner
// starts a new signup. The IDs from the browser are only hints: every one
// is checked with the merchant's token.

// Signup modes: the button the owner chose.
const (
	SignupCloudAPI    = "cloud_api"   // a new number, registered for Cloud API
	SignupCoexistence = "coexistence" // a number that stays in the WhatsApp Business app
)

// Signup statuses.
const (
	SignupWaiting    = "waiting"    // waiting for Meta's window (code or IDs)
	SignupProcessing = "processing" // the server is talking to Meta
	SignupPick       = "pick"       // the owner picks one of several numbers
	SignupNeedPIN    = "need_pin"   // the number already has a PIN; the owner types it
	SignupConnected  = "connected"
	SignupFailed     = "failed"
	SignupCancelled  = "cancelled"
)

// WASignup is one signup try as the owner's page shows it. The token and
// PIN are never part of it.
type WASignup struct {
	ID, TenantID, UserID string
	Mode, Status, Step   string
	Error                string // what went wrong, in plain words
	Retryable            bool   // "Try again" continues from Step
	Event                string // Meta's last session event
	SessionID, ErrorCode string // from Meta's ERROR event, for Meta support
	WABAID               string
	PhoneNumberID        string
	BusinessID           string
	DisplayNumber        string
	Choices              []whatsapp.SignupNumber // numbers to pick from (status pick)
	AccountID            int64                   // the stored number, once connected
	CreatedAt, UpdatedAt time.Time
}

// Done reports whether the try has ended, connected or not.
func (s WASignup) Done() bool {
	return s.Status == SignupConnected || s.Status == SignupCancelled || (s.Status == SignupFailed && !s.Retryable)
}

// SignupEvent is a WA_EMBEDDED_SIGNUP message from Meta's window, as the
// browser passes it on.
type SignupEvent struct {
	Event                         string // FINISH, FINISH_ONLY_WABA, FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING, CANCEL, ERROR
	WABAID, PhoneNumberID         string
	BusinessID                    string
	SessionID, ErrorCode, Message string // ERROR
	CurrentStep                   string // CANCEL
}

// ErrSignupNotFound is returned for a try that is not this user's.
var ErrSignupNotFound = errors.New("this signup was not found; start again")

var signupLocks sync.Map // try ID -> *sync.Mutex: one step at a time per try

func lockSignup(id string) func() {
	m, _ := signupLocks.LoadOrStore(id, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// waSignupScope seals a try's business token and PIN until the number is
// stored; the try ID is the name.
const waSignupScope = "wa-signup"

func (p *Platform) ensureWhatsAppSignups() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS wa_signups (id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, user_id TEXT NOT NULL,
		mode TEXT NOT NULL, status TEXT NOT NULL, step TEXT NOT NULL DEFAULT 'code', error TEXT NOT NULL DEFAULT '', retryable INTEGER NOT NULL DEFAULT 0,
		event TEXT NOT NULL DEFAULT '', session_id TEXT NOT NULL DEFAULT '', error_code TEXT NOT NULL DEFAULT '',
		hint_waba TEXT NOT NULL DEFAULT '', hint_phone TEXT NOT NULL DEFAULT '', hint_business TEXT NOT NULL DEFAULT '',
		waba_id TEXT NOT NULL DEFAULT '', phone_number_id TEXT NOT NULL DEFAULT '', business_id TEXT NOT NULL DEFAULT '',
		display_number TEXT NOT NULL DEFAULT '', verified_name TEXT NOT NULL DEFAULT '', coexistence INTEGER,
		choices TEXT NOT NULL DEFAULT '', token BLOB, token_expires_at INTEGER NOT NULL DEFAULT 0, pin BLOB, user_pin INTEGER NOT NULL DEFAULT 0,
		subscribed INTEGER NOT NULL DEFAULT 0, registered INTEGER NOT NULL DEFAULT 0, account_id INTEGER NOT NULL DEFAULT 0,
		business_name TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
		CREATE INDEX IF NOT EXISTS wa_signups_tenant ON wa_signups (tenant_id, created_at);
		CREATE TABLE IF NOT EXISTS wa_disconnects (tenant_id TEXT NOT NULL, phone_number_id TEXT NOT NULL, display_number TEXT NOT NULL DEFAULT '',
		reason TEXT NOT NULL, at INTEGER NOT NULL, PRIMARY KEY (tenant_id, phone_number_id))`)
	if err != nil {
		return err
	}
	// The PIN of a disconnected number, so connecting it again registers
	// it with the PIN it still has at Meta.
	if _, err := p.db.Exec(`ALTER TABLE wa_disconnects ADD COLUMN pin BLOB`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		return err
	}
	return nil
}

const signupColumns = `id, tenant_id, user_id, mode, status, step, error, retryable, event, session_id, error_code,
	waba_id, phone_number_id, business_id, display_number, choices, account_id, created_at, updated_at`

func scanSignup(row interface{ Scan(...any) error }) (WASignup, error) {
	var s WASignup
	var choices string
	var created, updated int64
	err := row.Scan(&s.ID, &s.TenantID, &s.UserID, &s.Mode, &s.Status, &s.Step, &s.Error, &s.Retryable, &s.Event, &s.SessionID, &s.ErrorCode,
		&s.WABAID, &s.PhoneNumberID, &s.BusinessID, &s.DisplayNumber, &choices, &s.AccountID, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrSignupNotFound
	}
	if choices != "" {
		json.Unmarshal([]byte(choices), &s.Choices)
	}
	s.CreatedAt, s.UpdatedAt = time.Unix(created, 0).UTC(), time.Unix(updated, 0).UTC()
	return s, err
}

// StartWhatsAppSignup opens a try for the tenant, before the owner's click
// opens Meta's window.
func (p *Platform) StartWhatsAppSignup(tenantID, userID, mode, businessName string) (WASignup, error) {
	if p.cfg.WhatsAppOnboarding == nil {
		return WASignup{}, ErrSignupOff
	}
	if mode != SignupCloudAPI && mode != SignupCoexistence {
		return WASignup{}, errors.New("choose a new number or a WhatsApp Business app number")
	}
	if tenantID == "" || userID == "" {
		return WASignup{}, errors.New("sign in again")
	}
	p.cleanWhatsAppSignups(tenantID, time.Now())
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return WASignup{}, err
	}
	id, now := hex.EncodeToString(b[:]), time.Now().Unix()
	if _, err := p.db.Exec(`INSERT INTO wa_signups (id, tenant_id, user_id, mode, status, business_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, tenantID, userID, mode, SignupWaiting, clipRunes(strings.TrimSpace(businessName), 200), now, now); err != nil {
		return WASignup{}, err
	}
	return p.WhatsAppSignup(tenantID, userID, id)
}

// cleanWhatsAppSignups forgets a tenant's old tries: tokens and PINs of
// unfinished tries after a day, whole rows after 30 days.
func (p *Platform) cleanWhatsAppSignups(tenantID string, now time.Time) {
	p.db.Exec(`UPDATE wa_signups SET token = NULL, pin = NULL WHERE tenant_id = ? AND created_at < ?`, tenantID, now.Add(-24*time.Hour).Unix())
	p.db.Exec(`DELETE FROM wa_signups WHERE tenant_id = ? AND created_at < ?`, tenantID, now.Add(-30*24*time.Hour).Unix())
}

// WhatsAppSignup reads one of the user's tries.
func (p *Platform) WhatsAppSignup(tenantID, userID, id string) (WASignup, error) {
	return scanSignup(p.db.QueryRow(`SELECT `+signupColumns+` FROM wa_signups WHERE id = ? AND tenant_id = ? AND user_id = ?`, id, tenantID, userID))
}

// LatestWhatsAppSignup is the tenant's newest try that has not connected,
// from the last day, for the owner's status line. ok is false when there
// is none.
func (p *Platform) LatestWhatsAppSignup(tenantID string) (WASignup, bool, error) {
	s, err := scanSignup(p.db.QueryRow(`SELECT `+signupColumns+` FROM wa_signups WHERE tenant_id = ? AND created_at > ? ORDER BY created_at DESC, rowid DESC LIMIT 1`,
		tenantID, time.Now().Add(-24*time.Hour).Unix()))
	if errors.Is(err, ErrSignupNotFound) || (err == nil && s.Status == SignupConnected) {
		return WASignup{}, false, nil
	}
	return s, err == nil, err
}

// WhatsAppDisconnect is a number of the tenant that was disconnected and
// not connected again.
type WhatsAppDisconnect struct {
	PhoneNumberID, DisplayNumber, Reason string
	At                                   time.Time
}

// WhatsAppDisconnects lists the tenant's disconnected numbers, newest first.
func (p *Platform) WhatsAppDisconnects(tenantID string) ([]WhatsAppDisconnect, error) {
	rows, err := p.db.Query(`SELECT phone_number_id, display_number, reason, at FROM wa_disconnects WHERE tenant_id = ? ORDER BY at DESC LIMIT 10`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WhatsAppDisconnect
	for rows.Next() {
		var d WhatsAppDisconnect
		var at int64
		if err := rows.Scan(&d.PhoneNumberID, &d.DisplayNumber, &d.Reason, &at); err != nil {
			return nil, err
		}
		d.At = time.Unix(at, 0).UTC()
		out = append(out, d)
	}
	return out, rows.Err()
}

// SignupCode takes the code from FB.login and exchanges it at once. A code
// that arrives twice is ignored; one that Meta refuses ends the try.
func (p *Platform) SignupCode(ctx context.Context, tenantID, userID, id, code string) (WASignup, error) {
	o := p.cfg.WhatsAppOnboarding
	if o == nil {
		return WASignup{}, ErrSignupOff
	}
	defer lockSignup(id)()
	s, err := p.WhatsAppSignup(tenantID, userID, id)
	if err != nil {
		return s, err
	}
	code = strings.TrimSpace(code)
	if s.Done() || s.Step != "code" || code == "" || len(code) > 2048 {
		return s, nil
	}
	p.setSignup(id, SignupProcessing, "code", "", false)
	token, err := o.ExchangeCode(ctx, code)
	if err != nil {
		// Never retried: a code works once and expires after 5 minutes.
		slog.Warn("whatsapp signup: code not exchanged", "tenant", tenantID, "signup", id, "err", err)
		p.failSignup(id, "code", "Meta did not accept the connection: it may have expired or been used already. Start again.", false)
		return p.WhatsAppSignup(tenantID, userID, id)
	}
	sealed, err := p.seal(waSignupScope, id, []byte(token))
	if err != nil {
		return s, err
	}
	if _, err := p.db.Exec(`UPDATE wa_signups SET token = ?, step = 'verify', updated_at = ? WHERE id = ? AND tenant_id = ?`, sealed, time.Now().Unix(), id, tenantID); err != nil {
		return s, err
	}
	return p.advanceSignup(ctx, tenantID, userID, id)
}

// SignupSession takes Meta's session event. FINISH events give the IDs
// (checked later with the token); CANCEL and ERROR end a try that has no
// code yet, keeping Meta's session ID and error code for support.
func (p *Platform) SignupSession(ctx context.Context, tenantID, userID, id string, ev SignupEvent) (WASignup, error) {
	if p.cfg.WhatsAppOnboarding == nil {
		return WASignup{}, ErrSignupOff
	}
	defer lockSignup(id)()
	s, err := p.WhatsAppSignup(tenantID, userID, id)
	if err != nil || s.Done() {
		return s, err
	}
	now := time.Now().Unix()
	clip := func(v string) string { return clipRunes(strings.TrimSpace(v), 100) }
	switch ev.Event {
	case "FINISH", "FINISH_ONLY_WABA", "FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING":
		for _, v := range []string{ev.WABAID, ev.PhoneNumberID, ev.BusinessID} {
			if v != "" && !metaID.MatchString(v) {
				p.failSignup(id, s.Step, "Meta's window returned an ID Renoxium does not understand. Start again.", false)
				return p.WhatsAppSignup(tenantID, userID, id)
			}
		}
		if _, err := p.db.Exec(`UPDATE wa_signups SET event = ?, hint_waba = ?, hint_phone = ?, hint_business = ?, updated_at = ? WHERE id = ? AND tenant_id = ?`,
			ev.Event, ev.WABAID, ev.PhoneNumberID, ev.BusinessID, now, id, tenantID); err != nil {
			return s, err
		}
		return p.advanceSignup(ctx, tenantID, userID, id)
	case "CANCEL":
		if s.Step != "code" { // the code came: the signup went through
			return s, nil
		}
		msg := "You closed Meta's window before the end. Start again when you are ready."
		if step := clip(ev.CurrentStep); step != "" {
			msg = "You closed Meta's window at the step " + step + ". Start again when you are ready."
		}
		_, err = p.db.Exec(`UPDATE wa_signups SET event = ?, status = ?, error = ?, retryable = 0, updated_at = ? WHERE id = ? AND tenant_id = ?`,
			ev.Event, SignupCancelled, msg, now, id, tenantID)
	case "ERROR":
		msg := clip(ev.Message)
		if msg == "" {
			msg = "unknown error"
		}
		_, err = p.db.Exec(`UPDATE wa_signups SET event = ?, session_id = ?, error_code = ?, status = ?, error = ?, retryable = 0, token = NULL, updated_at = ?
			WHERE id = ? AND tenant_id = ?`, ev.Event, clip(ev.SessionID), clip(ev.ErrorCode), SignupFailed, "Meta reported a problem: "+msg, now, id, tenantID)
	default:
		return s, nil
	}
	if err != nil {
		return s, err
	}
	return p.WhatsAppSignup(tenantID, userID, id)
}

// SignupPickNumber sets the number the owner picked from the WABA's
// numbers (status pick).
func (p *Platform) SignupPickNumber(ctx context.Context, tenantID, userID, id, phoneNumberID string) (WASignup, error) {
	defer lockSignup(id)()
	s, err := p.WhatsAppSignup(tenantID, userID, id)
	if err != nil || s.Status != SignupPick {
		return s, err
	}
	for _, c := range s.Choices {
		if c.ID == phoneNumberID {
			if _, err := p.db.Exec(`UPDATE wa_signups SET hint_phone = ?, status = ?, updated_at = ? WHERE id = ? AND tenant_id = ?`,
				phoneNumberID, SignupProcessing, time.Now().Unix(), id, tenantID); err != nil {
				return s, err
			}
			return p.advanceSignup(ctx, tenantID, userID, id)
		}
	}
	return s, errors.New("pick one of the numbers shown")
}

// SignupPIN takes the PIN the owner typed for a number that already had
// one (status need_pin) and registers the number with it.
func (p *Platform) SignupPIN(ctx context.Context, tenantID, userID, id, pin string) (WASignup, error) {
	defer lockSignup(id)()
	s, err := p.WhatsAppSignup(tenantID, userID, id)
	if err != nil || s.Status != SignupNeedPIN {
		return s, err
	}
	pin = strings.TrimSpace(pin)
	if len(pin) != 6 || strings.Trim(pin, "0123456789") != "" {
		return s, errors.New("the PIN is 6 digits")
	}
	sealed, err := p.seal(waSignupScope, id, []byte(pin))
	if err != nil {
		return s, err
	}
	if _, err := p.db.Exec(`UPDATE wa_signups SET pin = ?, user_pin = 1, status = ?, updated_at = ? WHERE id = ? AND tenant_id = ?`,
		sealed, SignupProcessing, time.Now().Unix(), id, tenantID); err != nil {
		return s, err
	}
	return p.advanceSignup(ctx, tenantID, userID, id)
}

// SignupRetry runs a failed try again from the step that failed.
func (p *Platform) SignupRetry(ctx context.Context, tenantID, userID, id string) (WASignup, error) {
	defer lockSignup(id)()
	s, err := p.WhatsAppSignup(tenantID, userID, id)
	if err != nil || s.Status != SignupFailed || !s.Retryable {
		return s, err
	}
	return p.advanceSignup(ctx, tenantID, userID, id)
}

func (p *Platform) setSignup(id, status, step, msg string, retryable bool) {
	p.db.Exec(`UPDATE wa_signups SET status = ?, step = ?, error = ?, retryable = ?, updated_at = ? WHERE id = ?`, status, step, msg, retryable, time.Now().Unix(), id)
}

// failSignup ends a try (retryable false: the token is forgotten too) or
// stops it at step for "Try again".
func (p *Platform) failSignup(id, step, msg string, retryable bool) {
	p.setSignup(id, SignupFailed, step, msg, retryable)
	if !retryable {
		p.db.Exec(`UPDATE wa_signups SET token = NULL, pin = NULL WHERE id = ?`, id)
	}
}

// metaFailure words a Meta error for the owner; an invalid token (190)
// cannot be retried.
func metaFailure(what string, err error) (string, bool) {
	if whatsapp.ErrorCode(err) == 190 {
		return "Meta no longer accepts this connection. Start again.", false
	}
	return what + " Try again in a minute.", true
}

// signupRow is a try with what advanceSignup needs.
type signupRow struct {
	WASignup
	hintWABA, hintPhone, hintBusiness, verifiedName, businessName string
	coexistence                                                   sql.NullBool
	token, pin                                                    []byte
	userPIN, subscribed, registered                               bool
	tokenExpires                                                  int64
}

func (p *Platform) loadSignupRow(tenantID, userID, id string) (signupRow, error) {
	var r signupRow
	var choices string
	var created, updated int64
	err := p.db.QueryRow(`SELECT id, tenant_id, user_id, mode, status, step, error, retryable, event, waba_id, phone_number_id, business_id,
		display_number, choices, hint_waba, hint_phone, hint_business, verified_name, business_name, coexistence, token, pin, user_pin, subscribed, registered,
		token_expires_at, created_at, updated_at FROM wa_signups WHERE id = ? AND tenant_id = ? AND user_id = ?`, id, tenantID, userID).Scan(
		&r.ID, &r.TenantID, &r.UserID, &r.Mode, &r.Status, &r.Step, &r.Error, &r.Retryable, &r.Event, &r.WABAID, &r.PhoneNumberID, &r.BusinessID,
		&r.DisplayNumber, &choices, &r.hintWABA, &r.hintPhone, &r.hintBusiness, &r.verifiedName, &r.businessName, &r.coexistence, &r.token, &r.pin,
		&r.userPIN, &r.subscribed, &r.registered, &r.tokenExpires, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrSignupNotFound
	}
	return r, err
}

// advanceSignup runs the try's next steps until it connects, fails or has
// to wait for the browser or the owner. The caller holds the try's lock.
func (p *Platform) advanceSignup(ctx context.Context, tenantID, userID, id string) (WASignup, error) {
	o := p.cfg.WhatsAppOnboarding
	if o == nil {
		return WASignup{}, ErrSignupOff
	}
	r, err := p.loadSignupRow(tenantID, userID, id)
	if err != nil {
		return WASignup{}, err
	}
	done := func() (WASignup, error) { return p.WhatsAppSignup(tenantID, userID, id) }
	if r.Done() || len(r.token) == 0 {
		if !r.Done() && r.Step != "code" {
			p.failSignup(id, r.Step, "This signup is too old. Start again.", false)
		}
		return done()
	}
	plain, err := p.open(waSignupScope, id, r.token)
	if err != nil {
		p.failSignup(id, r.Step, "This signup cannot be finished. Start again.", false)
		return done()
	}
	token := string(plain)
	now := func() int64 { return time.Now().Unix() }
	p.setSignup(id, SignupProcessing, r.Step, "", false)

	// verify: the token is this app's, and may use the WABA.
	if r.WABAID == "" {
		info, err := o.DebugToken(ctx, token)
		if err != nil {
			msg, retry := metaFailure("Meta did not answer while checking the connection.", err)
			p.failSignup(id, "verify", msg, retry)
			return done()
		}
		if !info.Valid || info.AppID != o.AppID {
			slog.Warn("whatsapp signup: token is not this app's", "tenant", tenantID, "signup", id, "valid", info.Valid)
			p.failSignup(id, "verify", "Meta's answer does not belong to Renoxium. Start again.", false)
			return done()
		}
		waba := r.hintWABA
		switch {
		case waba != "" && !info.HasWABA(waba):
			slog.Warn("whatsapp signup: WABA not granted to the token", "tenant", tenantID, "signup", id)
			p.failSignup(id, "verify", "The WhatsApp account from Meta's window was not shared with Renoxium. Start again.", false)
			return done()
		case waba != "":
		case len(info.WABAIDs) == 1:
			waba = info.WABAIDs[0]
		case len(info.WABAIDs) == 0:
			p.failSignup(id, "verify", "No WhatsApp Business account was shared with Renoxium. Start again and choose one in Meta's window.", false)
			return done()
		case r.Event == "":
			// Several accounts: Meta's window says which one; wait for it.
			p.setSignup(id, SignupWaiting, "verify", "", false)
			return done()
		default:
			p.failSignup(id, "verify", "Several WhatsApp Business accounts were shared and Meta's window did not say which one. Start again and choose one.", false)
			return done()
		}
		var other string
		if err := p.db.QueryRow(`SELECT tenant_id FROM wa_accounts WHERE waba_id = ? AND tenant_id != ? LIMIT 1`, waba, tenantID).Scan(&other); err == nil {
			p.failSignup(id, "verify", ErrWABATaken.Error()+".", false)
			return done()
		} else if !errors.Is(err, sql.ErrNoRows) {
			return WASignup{}, err
		}
		r.WABAID, r.tokenExpires = waba, info.ExpiresAt
		if _, err := p.db.Exec(`UPDATE wa_signups SET waba_id = ?, token_expires_at = ?, step = 'number', updated_at = ? WHERE id = ? AND tenant_id = ?`,
			waba, info.ExpiresAt, now(), id, tenantID); err != nil {
			return WASignup{}, err
		}
		r.Step = "number"
	}

	// number: it is in the WABA, it is free, and whether it stays in the
	// WhatsApp Business app.
	if r.PhoneNumberID == "" || !r.coexistence.Valid {
		nums, err := o.PhoneNumbers(ctx, token, r.WABAID)
		if err != nil {
			msg, retry := metaFailure("Meta did not list the numbers of your WhatsApp account.", err)
			p.failSignup(id, "number", msg, retry)
			return done()
		}
		var num *whatsapp.SignupNumber
		want := r.PhoneNumberID
		if want == "" {
			want = r.hintPhone
		}
		for i := range nums {
			if want != "" && nums[i].ID == want {
				num = &nums[i]
			}
		}
		switch {
		case want != "" && num == nil:
			slog.Warn("whatsapp signup: number not in the WABA", "tenant", tenantID, "signup", id)
			p.failSignup(id, "number", "The number from Meta's window is not in the WhatsApp account that was shared. Start again.", false)
			return done()
		case num != nil:
		case len(nums) == 1:
			num = &nums[0]
		case len(nums) == 0:
			p.failSignup(id, "number", "Your WhatsApp account has no number yet. Start again and add one in Meta's window.", false)
			return done()
		case r.Event == "":
			p.setSignup(id, SignupWaiting, "number", "", false)
			return done()
		default:
			raw, _ := json.Marshal(nums)
			if _, err := p.db.Exec(`UPDATE wa_signups SET choices = ?, status = ?, step = 'number', updated_at = ? WHERE id = ? AND tenant_id = ?`,
				string(raw), SignupPick, now(), id, tenantID); err != nil {
				return WASignup{}, err
			}
			return done()
		}
		if p.ownNumber(num.ID) {
			p.failSignup(id, "number", "This is Renoxium's own number; it cannot be connected here.", false)
			return done()
		}
		var owner string
		if err := p.db.QueryRow(`SELECT tenant_id FROM wa_accounts WHERE phone_number_id = ? AND tenant_id != ?`, num.ID, tenantID).Scan(&owner); err == nil {
			p.failSignup(id, "number", "This WhatsApp number is already connected to another Renoxium account.", false)
			return done()
		} else if !errors.Is(err, sql.ErrNoRows) {
			return WASignup{}, err
		}
		// Whether the number stays in the WhatsApp Business app: Meta's
		// own answer first, then the event of Meta's window, then the
		// button (a new-number signup cannot end in the app).
		var coex sql.NullBool
		switch {
		case num.IsOnBizApp != nil:
			coex = sql.NullBool{Bool: *num.IsOnBizApp, Valid: true}
		case r.Event == "FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING":
			coex = sql.NullBool{Bool: true, Valid: true}
		case r.Event == "FINISH" || r.Mode == SignupCloudAPI:
			coex = sql.NullBool{Bool: false, Valid: true}
		}
		r.PhoneNumberID, r.DisplayNumber, r.verifiedName, r.coexistence = num.ID, num.DisplayPhoneNumber, num.VerifiedName, coex
		if _, err := p.db.Exec(`UPDATE wa_signups SET phone_number_id = ?, display_number = ?, verified_name = ?, coexistence = ?, choices = '', step = 'subscribe', updated_at = ?
			WHERE id = ? AND tenant_id = ?`, num.ID, num.DisplayPhoneNumber, num.VerifiedName, coex, now(), id, tenantID); err != nil {
			return WASignup{}, err
		}
		r.Step = "subscribe"
		if !coex.Valid { // wait for Meta's window to say which kind of signup it was
			p.setSignup(id, SignupWaiting, "number", "", false)
			return done()
		}
	}
	if r.BusinessID == "" {
		biz, err := o.OwnerBusiness(ctx, token, r.WABAID)
		if err != nil || !metaID.MatchString(biz) {
			biz = r.hintBusiness // only shown to the owner and Meta support
		}
		if biz != "" {
			p.db.Exec(`UPDATE wa_signups SET business_id = ? WHERE id = ? AND tenant_id = ?`, biz, id, tenantID)
			r.BusinessID = biz
		}
	}

	// subscribe: webhooks of the WABA come to Renoxium.
	if !r.subscribed {
		if err := o.SubscribeApp(ctx, token, r.WABAID); err != nil {
			msg, retry := metaFailure("Meta refused to connect Renoxium to your WhatsApp account.", err)
			p.failSignup(id, "subscribe", msg, retry)
			return done()
		}
		p.db.Exec(`UPDATE wa_signups SET subscribed = 1, step = 'register', updated_at = ? WHERE id = ? AND tenant_id = ?`, now(), id, tenantID)
	}

	// register: a new number gets Cloud API and a two-step PIN. A number
	// that stays in the WhatsApp Business app is already registered.
	var pin string
	if len(r.pin) > 0 {
		if b, err := p.open(waSignupScope, id, r.pin); err == nil {
			pin = string(b)
		}
	}
	if !r.coexistence.Bool && !r.registered {
		if pin == "" { // the PIN it had when this tenant disconnected it
			var old []byte
			p.db.QueryRow(`SELECT pin FROM wa_disconnects WHERE tenant_id = ? AND phone_number_id = ?`, tenantID, r.PhoneNumberID).Scan(&old)
			if len(old) > 0 {
				if b, err := p.open(waPINScope, r.PhoneNumberID, old); err == nil {
					pin = string(b)
					if sealed, err := p.seal(waSignupScope, id, b); err == nil {
						p.db.Exec(`UPDATE wa_signups SET pin = ? WHERE id = ? AND tenant_id = ?`, sealed, id, tenantID)
					}
				}
			}
		}
		if pin == "" {
			if pin, err = randomPIN(); err != nil {
				return WASignup{}, err
			}
			sealed, err := p.seal(waSignupScope, id, []byte(pin))
			if err != nil {
				return WASignup{}, err
			}
			// Kept before Meta sees it, so a retry sends the same PIN.
			if _, err := p.db.Exec(`UPDATE wa_signups SET pin = ? WHERE id = ? AND tenant_id = ?`, sealed, id, tenantID); err != nil {
				return WASignup{}, err
			}
		}
		if err := o.RegisterNumber(ctx, token, r.PhoneNumberID, pin); err != nil {
			if whatsapp.ErrorCode(err) == whatsapp.CodePINMismatch {
				msg := "This number already has a two-step verification PIN. Type it below."
				if r.userPIN {
					msg = "That PIN is not the number's PIN. Type it again, or reset it in WhatsApp Manager."
				}
				p.setSignup(id, SignupNeedPIN, "register", msg, false)
				return done()
			}
			msg, retry := metaFailure("Meta refused to register the number.", err)
			p.failSignup(id, "register", msg, retry)
			return done()
		}
		p.db.Exec(`UPDATE wa_signups SET registered = 1, step = 'store', updated_at = ? WHERE id = ? AND tenant_id = ?`, now(), id, tenantID)
	}

	// store: the number is the tenant's, with the agent off.
	acc, err := p.storeSignupNumber(r, token, pin)
	if err != nil {
		if errors.Is(err, ErrNumberTaken) {
			p.failSignup(id, "store", "This WhatsApp number is already connected to another Renoxium account.", false)
			return done()
		}
		slog.Error("whatsapp signup: store", "tenant", tenantID, "signup", id, "err", err)
		p.failSignup(id, "store", "The number could not be saved.", true)
		return done()
	}
	if _, err := p.db.Exec(`UPDATE wa_signups SET status = ?, step = 'done', error = '', retryable = 0, account_id = ?, token = NULL, pin = NULL, updated_at = ?
		WHERE id = ? AND tenant_id = ?`, SignupConnected, acc.ID, now(), id, tenantID); err != nil {
		return WASignup{}, err
	}
	slog.Info("whatsapp number connected", "tenant", tenantID, "account", acc.ID, "coexistence", acc.Coexistence)
	if acc.Coexistence {
		p.SyncWhatsAppApp(ctx, tenantID, acc.ID)
	}
	return done()
}

// storeSignupNumber saves the number of a finished try for its tenant and
// gives a new tenant an agent profile.
func (p *Platform) storeSignupNumber(r signupRow, token, pin string) (WAAccount, error) {
	acc := WAAccount{TenantID: r.TenantID, WABAID: r.WABAID, PhoneNumberID: r.PhoneNumberID, DisplayNumber: r.DisplayNumber, Coexistence: r.coexistence.Bool}
	if err := p.UpsertWhatsAppAccount(acc, token); err != nil {
		return WAAccount{}, err
	}
	var sealedPIN []byte
	if pin != "" && !acc.Coexistence {
		var err error
		if sealedPIN, err = p.seal(waPINScope, r.PhoneNumberID, []byte(pin)); err != nil {
			return WAAccount{}, err
		}
	}
	now := time.Now().Unix()
	if _, err := p.db.Exec(`UPDATE wa_accounts SET coexistence = ?, pin = coalesce(?, pin), business_id = ?, token_expires_at = ?, connected_at = ?,
		health = 'ok', health_reason = '', health_at = 0 WHERE tenant_id = ? AND phone_number_id = ?`,
		acc.Coexistence, sealedPIN, r.BusinessID, r.tokenExpires, now, r.TenantID, r.PhoneNumberID); err != nil {
		return WAAccount{}, err
	}
	p.db.Exec(`DELETE FROM wa_disconnects WHERE tenant_id = ? AND phone_number_id = ?`, r.TenantID, r.PhoneNumberID)
	if _, err := p.AgentProfile(r.TenantID); errors.Is(err, sql.ErrNoRows) {
		name := strings.TrimSpace(r.businessName)
		if name == "" {
			name = r.verifiedName
		}
		if name == "" {
			name = "Our business"
		}
		if err := p.SaveAgentProfile(AgentProfile{TenantID: r.TenantID, BusinessName: clipRunes(name, 200), Fallback: DefaultAgentFallback}); err != nil {
			return WAAccount{}, err
		}
	} else if err != nil {
		return WAAccount{}, err
	}
	a, ok, err := p.WhatsAppAccountByNumber(r.PhoneNumberID)
	if err != nil || !ok || a.TenantID != r.TenantID {
		return WAAccount{}, fmt.Errorf("whatsapp connect: number not stored: %v", err)
	}
	return a, nil
}
