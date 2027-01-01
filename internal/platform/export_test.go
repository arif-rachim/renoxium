package platform

import (
	"bytes"
	"fmt"
	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/stripe"
	"testing"
	"time"
)

// SeedFiles records n placeholder files for an app in one transaction, so a
// test can reach the file limit without n uploads that each sync the disk.
func SeedFiles(t *testing.T, p *Platform, app string, n int) {
	t.Helper()
	tx, err := p.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := 0; i < n; i++ {
		hash := fmt.Sprintf("seed%060d", i)
		if _, err := tx.Exec(`INSERT INTO blobs (hash, size, content_type, created_at) VALUES (?, 1, 'image/png', ?)`, hash, now()); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(`INSERT INTO app_files (app, hash, created_at) VALUES (?, ?, ?)`, app, hash, now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// SetDemoClock moves the time demo schedules are built around, until the
// test ends.
func SetDemoClock(t *testing.T, now func() time.Time) {
	old := demoClock
	demoClock = now
	t.Cleanup(func() { demoClock = old })
}

// PreviewRows runs a query on an app's preview database, as platform code.
func PreviewRows(t *testing.T, p *Platform, app, query string, args ...any) []map[string]any {
	t.Helper()
	st, err := p.loadStage(app, Preview)
	if err != nil || st == nil {
		t.Fatalf("preview of %s: %v", app, err)
	}
	rows, err := st.admin.Query(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out []map[string]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		m := map[string]any{}
		for i, c := range cols {
			m[c] = vals[i]
		}
		out = append(out, m)
	}
	return out
}

// CurrentNameForTest follows renames from an old app name.
func CurrentNameForTest(p *Platform, name string) string { return p.currentName(name) }

// DemoExtraRows returns the rows a demo gets on top of its template's seed
// rows in one table, so a test can build the same site.
func DemoExtraRows(example, table string) []map[string]any { return demoExtras[example][table].rows }

// SetMaxTestBody changes where a test response's body is cut and returns a
// function that puts the old limit back, for a test that needs a page's
// last inline script.
func SetMaxTestBody(n int) (restore func()) {
	old := maxTestBody
	maxTestBody = n
	return func() { maxTestBody = old }
}

// AgeRenames makes every rename so far look older than the wait between
// two renames, so a test can rename an app again.
func AgeRenames(t *testing.T, p *Platform) {
	t.Helper()
	if _, err := p.db.Exec(`UPDATE app_renames SET renamed_at = renamed_at - ?`, int64(RenameEvery/time.Second)+60); err != nil {
		t.Fatal(err)
	}
}

// LeftoverRows counts rows that still name app in any platform table with
// an app column.
func LeftoverRows(t *testing.T, p *Platform, app string) int {
	t.Helper()
	tables, err := p.tablesWithAppColumn()
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, table := range tables {
		var n int
		if err := p.db.QueryRow(`SELECT count(*) FROM "`+table+`" WHERE app = ?`, app).Scan(&n); err != nil {
			t.Fatal(err)
		}
		total += n
	}
	return total
}

// AddFileAsBefore stores a file for an app the way uploads were stored
// before photos were shrunk: as sent, and not yet made to fit.
func AddFileAsBefore(t *testing.T, p *Platform, app string, raw []byte) string {
	t.Helper()
	b, _, err := p.files.Put(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.db.Exec(`INSERT INTO blobs (hash, size, content_type, created_at, fitted) VALUES (?, ?, ?, ?, 0)`, b.Hash, b.Size, b.ContentType, now()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.db.Exec(`INSERT INTO app_files (app, hash, created_at) VALUES (?, ?, ?)`, app, b.Hash, now()); err != nil {
		t.Fatal(err)
	}
	return fileURL(b)
}

// UseDirectPayments sets an app's card payments to the Stripe key's own
// account, as ImportApp does on a self-hosted server.
func UseDirectPayments(t *testing.T, p *Platform, app string) {
	t.Helper()
	if _, err := p.db.Exec(`INSERT OR REPLACE INTO payment_accounts (app, stripe_account, charges_enabled, details_submitted, updated_at)
		VALUES (?, 'direct', 1, 1, ?)`, app, now()); err != nil {
		t.Fatal(err)
	}
}

// ReadyShop makes an app a shop whose Stripe account can take payments, as
// if its owner had chosen shop and finished Stripe onboarding.
func ReadyShop(t *testing.T, p *Platform, app string) {
	t.Helper()
	if err := p.SetAppKind(app, KindShop); err != nil {
		t.Fatal(err)
	}
	if _, err := p.db.Exec(`INSERT OR IGNORE INTO payment_accounts (app, stripe_account, charges_enabled, details_submitted, updated_at)
		VALUES (?, ?, 1, 1, ?)`, app, "acct_ready_"+app, now()); err != nil {
		t.Fatal(err)
	}
}

// ZiinaShop makes an app a shop whose card payments go to a Ziina account,
// so it may go live and keeps the free limits (Stripe has not checked who
// the owner is).
func ZiinaShop(t *testing.T, p *Platform, app string) {
	t.Helper()
	if err := p.SetAppKind(app, KindShop); err != nil {
		t.Fatal(err)
	}
	if _, err := p.db.Exec(`INSERT OR IGNORE INTO ziina_accounts (app, account_id, key, hint, status, updated_at)
		VALUES (?, ?, x'00', '0000', 'active', ?)`, app, "ziina_"+app, now()); err != nil {
		t.Fatal(err)
	}
}

// PaidWorkApp makes an app a work app with a subscription in force.
func PaidWorkApp(t *testing.T, p *Platform, app string) {
	t.Helper()
	if err := p.SetAppKind(app, KindWork); err != nil {
		t.Fatal(err)
	}
	if err := p.SetWorkSubscription(app, "sub_"+app, "active", time.Now().Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
}

// UseWhatsApp counts n WhatsApp messages of this month for an account, as
// sign-in codes and notices would.
func UseWhatsApp(p *Platform, owner string, n int) {
	for i := 0; i < n; i++ {
		p.addUsage(owner, "whatsapp")
	}
}

// EmptySeedWarnings is emptySeedWarnings, for tests.
func EmptySeedWarnings(def *appdef.App) []string { return emptySeedWarnings(def) }

// WhatsAppLastInboundForTest reads a conversation's last_inbound_at.
func (p *Platform) WhatsAppLastInboundForTest(tenantID string, conversationID int64) int64 {
	var at int64
	p.db.QueryRow(`SELECT last_inbound_at FROM wa_conversations WHERE tenant_id = ? AND id = ?`, tenantID, conversationID).Scan(&at)
	return at
}

// WhatsAppContactsForTest counts every tenant's contacts.
func (p *Platform) WhatsAppContactsForTest() int {
	var n int
	p.db.QueryRow(`SELECT count(*) FROM wa_contacts`).Scan(&n)
	return n
}

// ConnectStripeForTest links a Stripe account that can charge to an app, as
// finishing Stripe's onboarding does (without calling Stripe).
func ConnectStripeForTest(t *testing.T, p *Platform, app string) {
	t.Helper()
	if p.cfg.Stripe == nil {
		p.cfg.Stripe = &stripe.Client{}
	}
	if err := p.savePaymentAccount(app, stripe.Account{ID: "acct_" + app, ChargesEnabled: true, DetailsSubmitted: true}); err != nil {
		t.Fatal(err)
	}
}

// SeedTrafficDay adds page views to an app's traffic for one UAE day.
func SeedTrafficDay(t *testing.T, p *Platform, app, day string, views int) {
	t.Helper()
	if _, err := p.db.Exec(`INSERT INTO traffic_days (app, day, views) VALUES (?, ?, ?)
		ON CONFLICT (app, day) DO UPDATE SET views = views + excluded.views`, app, day, views); err != nil {
		t.Fatal(err)
	}
}
