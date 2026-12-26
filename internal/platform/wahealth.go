package platform

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// WhatsApp health for the monitor: counts of what went wrong recently, so
// the operator hears about failing sends, a failing model, stuck jobs and
// webhook trouble before customers complain.

// DefaultAgentGlobalDailyCap is Config.AgentGlobalDailyCap when it is zero.
const DefaultAgentGlobalDailyCap = 20000

// WhatsAppHealth is what happened since a moment.
type WhatsAppHealth struct {
	FailedSends       int // outgoing messages Meta did not deliver
	AgentRuns         int // agent replies (every outcome)
	Fallbacks         int // runs that ended in the fallback text
	DeadJobs          int // jobs given up after their last try
	WebhookErrors     int // deliveries answered 500 (storage errors)
	SignatureFailures int // deliveries with a bad signature (401)
	Unreadable        int // signed deliveries that could not be parsed
	HealthEvents      int // Meta quality or account warnings
	OldestPending     time.Duration
	RunsToday         int // agent runs today (Dubai time), all tenants
	GlobalCap         int // the daily cap over all tenants
}

// waCounters keeps the times of webhook events for the last hour.
type waCounters struct {
	mu     sync.Mutex
	events map[string][]time.Time
}

func (c *waCounters) add(kind string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.events == nil {
		c.events = map[string][]time.Time{}
	}
	now := time.Now()
	list := c.events[kind]
	for len(list) > 0 && now.Sub(list[0]) > time.Hour {
		list = list[1:]
	}
	c.events[kind] = append(list, now)
}

func (c *waCounters) since(kind string, t time.Time) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, at := range c.events[kind] {
		if !at.Before(t) {
			n++
		}
	}
	return n
}

// CountWebhookError records a webhook delivery that could not be stored.
func (p *Platform) CountWebhookError() { p.waCount.add("error") }

// CountWebhookSignatureFailure records a delivery with a bad signature.
func (p *Platform) CountWebhookSignatureFailure() { p.waCount.add("signature") }

// CountWebhookUnreadable records a signed delivery that could not be parsed.
func (p *Platform) CountWebhookUnreadable() { p.waCount.add("unreadable") }

// CountWhatsAppHealthEvent records a quality or account warning from Meta.
func (p *Platform) CountWhatsAppHealthEvent() { p.waCount.add("health") }

// OldestPendingWhatsAppJob is how long the oldest due job has waited; 0
// when none waits.
func (p *Platform) OldestPendingWhatsAppJob() time.Duration {
	var runAfter int64
	p.db.QueryRow(`SELECT coalesce(min(run_after), 0) FROM wa_jobs WHERE status = 'pending' AND run_after <= ?`, time.Now().Unix()).Scan(&runAfter)
	if runAfter == 0 {
		return 0
	}
	return time.Since(time.Unix(runAfter, 0))
}

// agentRunsTodayAll counts agent runs today over all tenants.
func (p *Platform) agentRunsTodayAll() (int, error) {
	var n int
	err := p.db.QueryRow(`SELECT count(*) FROM wa_agent_runs WHERE at >= ?`, startOfAgentDay(time.Now()).Unix()).Scan(&n)
	return n, err
}

func (p *Platform) agentGlobalCap() int {
	if p.cfg.AgentGlobalDailyCap > 0 {
		return p.cfg.AgentGlobalDailyCap
	}
	return DefaultAgentGlobalDailyCap
}

// WhatsAppHealth counts what went wrong since the given time.
func (p *Platform) WhatsAppHealth(since time.Time) WhatsAppHealth {
	h := WhatsAppHealth{GlobalCap: p.agentGlobalCap()}
	s := since.Unix()
	p.db.QueryRow(`SELECT count(*) FROM wa_messages WHERE direction = 'out' AND status = 'failed' AND at >= ?`, s).Scan(&h.FailedSends)
	p.db.QueryRow(`SELECT count(*), coalesce(sum(outcome IN ('fallback', 'step_limit')), 0) FROM wa_agent_runs WHERE at >= ?`, s).Scan(&h.AgentRuns, &h.Fallbacks)
	// A dead job's last claim set locked_until a lease after its last try.
	p.db.QueryRow(`SELECT count(*) FROM wa_jobs WHERE status = 'dead' AND locked_until >= ?`, s).Scan(&h.DeadJobs)
	h.WebhookErrors = p.waCount.since("error", since)
	h.SignatureFailures = p.waCount.since("signature", since)
	h.Unreadable = p.waCount.since("unreadable", since)
	h.HealthEvents = p.waCount.since("health", since)
	h.OldestPending = p.OldestPendingWhatsAppJob()
	h.RunsToday, _ = p.agentRunsTodayAll()
	return h
}

// Number health: Meta can flag a number's quality, restrict or disable the
// account, or stop accepting its token. A number that is not ok makes no
// model calls (wareply.go): flagged ones get the agent-off behaviour,
// restricted and broken ones send nothing.
const (
	HealthOK         = "ok"
	HealthFlagged    = "flagged"
	HealthRestricted = "restricted"
	HealthBroken     = "broken"
)

var healthText = map[string]string{
	HealthFlagged:    "Meta flagged this number (quality or policy)",
	HealthRestricted: "Meta restricted or disabled this WhatsApp account",
	HealthBroken:     "Meta no longer accepts this number's access token or permissions",
}

// SetWhatsAppAccountHealth records a number's health. A change away from ok
// tells the number's owner once; flagging the number that also sends
// sign-in codes switches its agent off until someone switches it on again.
func (p *Platform) SetWhatsAppAccountHealth(phoneNumberID, health, reason string) error {
	if _, ok := healthText[health]; !ok && health != HealthOK {
		return fmt.Errorf("whatsapp account health %q", health)
	}
	a, found, err := p.WhatsAppAccountByNumber(phoneNumberID)
	if err != nil || !found {
		return err
	}
	if a.Health == health && a.HealthReason == reason {
		return nil
	}
	if _, err := p.db.Exec(`UPDATE wa_accounts SET health = ?, health_reason = ?, health_at = ? WHERE id = ?`,
		health, clipBytes(reason, 500), time.Now().Unix(), a.ID); err != nil {
		return err
	}
	if health == HealthOK {
		slog.Info("whatsapp number health back to ok", "phone_number_id", phoneNumberID)
		return nil
	}
	slog.Warn("whatsapp number health changed", "phone_number_id", phoneNumberID, "health", health, "reason", reason)
	if health == HealthFlagged && phoneNumberID == p.cfg.WhatsAppSignInNumberID && a.AgentEnabled {
		if err := p.SetWhatsAppAgentEnabled(a.TenantID, a.ID, false); err != nil {
			return err
		}
		slog.Warn("whatsapp agent paused: the flagged number also sends sign-in codes", "phone_number_id", phoneNumberID)
	}
	if a.Health != health && p.cfg.OwnerNotify != nil {
		number := a.DisplayNumber
		if number == "" {
			number = phoneNumberID
		}
		text := fmt.Sprintf("%s: %s.\nReason: %s\n\nThe agent does not answer on this number until this is solved. Details: %s/account/whatsapp/agent\n",
			number, healthText[health], reason, p.cfg.SiteURL)
		p.cfg.OwnerNotify(context.Background(), a.TenantID, "WhatsApp: "+healthText[health], text)
	}
	return nil
}

func digitsOnly(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// ApplyWhatsAppQuality records a quality update: FLAGGED or DOWNGRADE flags
// the number whose display number matches. It reports whether a connected
// number matched.
func (p *Platform) ApplyWhatsAppQuality(q whatsapp.QualityUpdate) (bool, error) {
	if q.Event != "FLAGGED" && q.Event != "DOWNGRADE" {
		return false, nil
	}
	accs, err := p.WhatsAppAccounts("")
	if err != nil {
		return false, err
	}
	matched := false
	for _, a := range accs {
		if d := digitsOnly(a.DisplayNumber); d != "" && d == digitsOnly(q.DisplayPhone) && (q.WABAID == "" || a.WABAID == "" || a.WABAID == q.WABAID) {
			matched = true
			if err := p.SetWhatsAppAccountHealth(a.PhoneNumberID, HealthFlagged, "quality "+strings.ToLower(q.Event)+", limit "+q.Limit); err != nil {
				return matched, err
			}
		}
	}
	return matched, nil
}

// ApplyWhatsAppAccountUpdate records an account update for every number
// of that WhatsApp Business Account: restrictions and violations flag them;
// a ban, deletion or offboarding restricts them; PARTNER_REMOVED (the
// merchant disconnected Renoxium) removes them.
func (p *Platform) ApplyWhatsAppAccountUpdate(u whatsapp.AccountUpdate) error {
	var health string
	switch u.Event {
	case "ACCOUNT_RESTRICTION", "ACCOUNT_VIOLATION":
		health = HealthFlagged
	case "DISABLED_UPDATE":
		if strings.Contains(u.Reason, "REINSTATE") {
			return nil // the operator marks the number ok again by hand
		}
		health = HealthRestricted
	case "ACCOUNT_DELETED", "ACCOUNT_OFFBOARDED":
		health = HealthRestricted
	case "PARTNER_REMOVED":
		if u.WABAID == "" {
			return nil
		}
		return p.applyPartnerRemoved(u.WABAID)
	default:
		return nil
	}
	if u.WABAID == "" {
		return nil
	}
	accs, err := p.WhatsAppAccounts("")
	if err != nil {
		return err
	}
	for _, a := range accs {
		if a.WABAID == u.WABAID {
			if err := p.SetWhatsAppAccountHealth(a.PhoneNumberID, health, strings.ToLower(u.Event)+" "+u.Reason); err != nil {
				return err
			}
		}
	}
	return nil
}

// isBrokenError reports a Meta error meaning the token or its permissions
// no longer work for the number.
func isBrokenError(err error) (string, bool) {
	var we *whatsapp.Error
	if !errors.As(err, &we) {
		return "", false
	}
	switch we.Code {
	case 190, 10, 200, 131031, 131042:
		return fmt.Sprintf("Meta error %d", we.Code), true
	}
	return "", false
}
