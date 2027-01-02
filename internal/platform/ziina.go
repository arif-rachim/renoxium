package platform

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/ziina"
)

// Ziina takes one-off payments for owners without a trade licence, beside
// Stripe. The owner pastes an API key made at ziina.com/business/connect;
// Renoxium keeps it sealed and uses it for payments.checkout (not holds),
// payments.refund and, in shops, to move Renoxium's fee from the owner's
// Ziina wallet to Renoxium's Ziina account (Config.ZiinaFeeAccount).
// Subscriptions and card holds stay on Stripe: Ziina has neither.
//
// The fee is FreePlanFeePercent of what the shopper paid, in AED after
// Ziina's conversion. When a payment is refunded, the fee is returned in
// proportion as a credit (a negative row) taken off the next fees moved.
// Fees are added up and moved in one transfer once they reach
// MinZiinaFeeTransfer, because Ziina refuses transfers under AED 2.

// ZiinaPrefix is the live return address of Ziina's payment page.
const ZiinaPrefix = "/_rx/ziina/"

// ziinaIDPrefix marks rx_payments rows paid through Ziina.
const ziinaIDPrefix = "zn_"

// MinZiinaFeeTransfer is the smallest fee transfer, in fils (AED 2).
const MinZiinaFeeTransfer = 200

// ziinaFeeMailAfter is how many failed fee transfers in a row it takes to
// email the owner.
const ziinaFeeMailAfter = 3

// ZiinaAccount is an app's link to its owner's Ziina account.
type ZiinaAccount struct {
	Connected   bool
	AccountID   string
	Ziiname     string
	DisplayName string
	Status      string // Ziina's: active, onboarding, locked, ...
	KeyHint     string // the key's last characters
	WebhookOK   bool   // Ziina accepted Renoxium's webhook
	FeeAgreedAt string // when the owner agreed to the fee transfers
	UpdatedAt   string
	// FeesOwed is the fee recorded but not moved yet, in AED; FeeCredit is
	// what refunds returned beyond it, taken off the next fees.
	FeesOwed, FeeCredit float64
}

// Active reports whether live checkouts may use Ziina.
func (a ZiinaAccount) Active() bool { return a.Connected && a.Status == "active" }

func (p *Platform) ensureZiinaTables() error {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS ziina_accounts (app TEXT PRIMARY KEY, account_id TEXT NOT NULL, key BLOB NOT NULL, hint TEXT NOT NULL,
			ziiname TEXT NOT NULL DEFAULT '', display_name TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT '',
			webhook_ok INTEGER NOT NULL DEFAULT 0, fee_agreed_at TEXT NOT NULL DEFAULT '', updated_at TEXT NOT NULL)`,
		// Payment intents made for an app, so a webhook finds its app.
		// return:<token> rows lead a shopper's return to the payment.
		`CREATE TABLE IF NOT EXISTS ziina_intents (id TEXT PRIMARY KEY, app TEXT NOT NULL, payment TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`,
		// Renoxium's fee per paid payment, in fils; transfer is the
		// operation id of the fee transfer that carries it ('' = not yet).
		`CREATE TABLE IF NOT EXISTS ziina_fees (payment TEXT PRIMARY KEY, app TEXT NOT NULL, amount INTEGER NOT NULL,
			transfer TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS ziina_fees_open ON ziina_fees (app, transfer)`,
		// Fee transfers. status: new (not accepted by Ziina yet), Ziina's
		// pending / requires_user_action / completed / failed / canceled.
		`CREATE TABLE IF NOT EXISTS ziina_fee_transfers (operation_id TEXT PRIMARY KEY, app TEXT NOT NULL, account_id TEXT NOT NULL,
			amount INTEGER NOT NULL, status TEXT NOT NULL, ziina_id TEXT NOT NULL DEFAULT '', attempts INTEGER NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL DEFAULT '', mailed INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
	} {
		if _, err := p.db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// ziinaOpen reports whether a fee transfer's status still needs work.
func ziinaOpen(status string) bool {
	return status != "completed" && status != "failed" && status != "canceled"
}

// ZiinaAccount returns the app's Ziina link.
func (p *Platform) ZiinaAccount(app string) (ZiinaAccount, error) {
	var a ZiinaAccount
	err := p.db.QueryRow(`SELECT account_id, ziiname, display_name, status, hint, webhook_ok, fee_agreed_at, updated_at FROM ziina_accounts WHERE app = ?`, app).
		Scan(&a.AccountID, &a.Ziiname, &a.DisplayName, &a.Status, &a.KeyHint, &a.WebhookOK, &a.FeeAgreedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	} else if err == nil {
		a.Connected = true
	}
	var owed int64
	p.db.QueryRow(`SELECT coalesce(sum(amount), 0) FROM ziina_fees WHERE app = ? AND transfer = ''`, app).Scan(&owed)
	if owed < 0 {
		a.FeeCredit = float64(-owed) / 100
	} else {
		a.FeesOwed = float64(owed) / 100
	}
	return a, err
}

func (p *Platform) ziinaClient(key string) *ziina.Client {
	return &ziina.Client{Key: key, BaseURL: p.cfg.ZiinaBaseURL}
}

// ziinaKey opens the app's Ziina key.
func (p *Platform) ziinaKey(app string) (*ziina.Client, ZiinaAccount, error) {
	a, err := p.ZiinaAccount(app)
	if err != nil {
		return nil, a, err
	}
	if !a.Connected {
		return nil, a, errors.New("the owner has not connected Ziina (Renoxium admin panel, Payments)")
	}
	var sealed []byte
	if err := p.db.QueryRow(`SELECT key FROM ziina_accounts WHERE app = ?`, app).Scan(&sealed); err != nil {
		return nil, a, err
	}
	key, err := p.open("ziina", a.AccountID, sealed)
	if err != nil {
		return nil, a, errors.New("the saved Ziina key cannot be read; connect Ziina again on the Payments page")
	}
	return p.ziinaClient(string(key)), a, nil
}

// ziinaWebhookSecret is the secret Ziina signs an account's webhooks with.
// It depends only on the account, so two apps on one Ziina account (which
// has a single webhook) share it.
func (p *Platform) ziinaWebhookSecret(accountID string) string {
	mac := hmac.New(sha256.New, p.live.key)
	mac.Write([]byte("renoxium ziina webhook v1 " + accountID))
	return hex.EncodeToString(mac.Sum(nil))
}

// ZiinaWebhookPath is where Ziina sends an account's events.
const ZiinaWebhookPath = "/ziina/webhook"

// ConnectZiina checks key with Ziina and links its account to the app. The
// owner must have agreed to the fee transfers (agreedFee) when the app
// pays a fee. Ziina's webhook is pointed at Renoxium; if Ziina refuses
// that, payments are still confirmed when the shopper comes back.
func (p *Platform) ConnectZiina(ctx context.Context, app, key string, agreedFee bool) (ZiinaAccount, error) {
	key = strings.TrimSpace(key)
	if len(key) < 16 || len(key) > 4096 || strings.ContainsAny(key, " \t\r\n") {
		return ZiinaAccount{}, errors.New("that does not look like a Ziina API key; copy the whole key from ziina.com/business/connect")
	}
	if p.feeApplies(app) && !agreedFee {
		return ZiinaAccount{}, fmt.Errorf("tick the box to agree that Renoxium moves its %d%% fee from your Ziina account", FreePlanFeePercent)
	}
	c := p.ziinaClient(key)
	acct, err := c.GetAccount(ctx)
	if err != nil {
		var ze *ziina.Error
		if errors.As(err, &ze) && ze.Unauthorized() {
			return ZiinaAccount{}, errors.New("Ziina did not accept this key; make a new one at ziina.com/business/connect and paste all of it")
		}
		return ZiinaAccount{}, err
	}
	if acct.ID == "" {
		return ZiinaAccount{}, errors.New("Ziina did not say which account this key belongs to; try again")
	}
	if !acct.Active() {
		return ZiinaAccount{}, fmt.Errorf("your Ziina account is %q, not active yet; finish the sign-up in the Ziina app (Emirates ID), then connect again", acct.Status)
	}
	sealed, err := p.seal("ziina", acct.ID, []byte(key))
	if err != nil {
		return ZiinaAccount{}, err
	}
	webhookOK := false
	if p.cfg.SiteURL != "" {
		if err := c.SetWebhook(ctx, p.cfg.SiteURL+ZiinaWebhookPath, p.ziinaWebhookSecret(acct.ID)); err == nil {
			webhookOK = true
		}
	}
	hint := key
	if len(hint) > 4 {
		hint = hint[len(hint)-4:]
	}
	agreedAt := ""
	if agreedFee {
		agreedAt = now()
	}
	_, err = p.db.ExecContext(ctx, `INSERT INTO ziina_accounts (app, account_id, key, hint, ziiname, display_name, status, webhook_ok, fee_agreed_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (app) DO UPDATE SET account_id = excluded.account_id, key = excluded.key, hint = excluded.hint,
		ziiname = excluded.ziiname, display_name = excluded.display_name, status = excluded.status, webhook_ok = excluded.webhook_ok,
		fee_agreed_at = CASE WHEN excluded.fee_agreed_at != '' THEN excluded.fee_agreed_at ELSE ziina_accounts.fee_agreed_at END, updated_at = excluded.updated_at`,
		app, acct.ID, sealed, "…"+hint, acct.Ziiname, acct.DisplayName, acct.Status, webhookOK, agreedAt, now())
	if err != nil {
		return ZiinaAccount{}, err
	}
	p.resumeCards(app)
	return p.ZiinaAccount(app)
}

// DisconnectZiina forgets the app's Ziina key. Live checkouts go back to
// Stripe; fees not moved yet stay recorded.
func (p *Platform) DisconnectZiina(app string) error {
	_, err := p.db.Exec(`DELETE FROM ziina_accounts WHERE app = ?`, app)
	return err
}

// feeApplies reports whether the app's card payments carry Renoxium's fee.
func (p *Platform) feeApplies(app string) bool { return p.applicationFee(app, 10000) > 0 }

// ziinaCheckout starts a payment on Ziina's page for a live stage. id is
// the rx_payments id; the shopper goes to url.
func (p *Platform) ziinaCheckout(ctx context.Context, st *stage, in checkoutInput, total int64) (id, url string, err error) {
	c, _, err := p.ziinaKey(st.app)
	if err != nil {
		return "", "", err
	}
	// The intent's id is only known once it exists, so every return
	// address carries a token of ours; the row is found by it.
	token := secretToken()[:24]
	back := p.URL(st.app, Live) + ZiinaPrefix + token
	msg := in.Reference
	if len(in.Items) == 1 {
		msg = in.Items[0].Name + " (" + in.Reference + ")"
	}
	pi, err := c.CreatePaymentIntent(ctx, ziina.PaymentParams{Amount: total, Currency: in.Currency, Message: truncate(msg, 120),
		SuccessURL: back + "?o=success", CancelURL: back + "?o=cancel", FailureURL: back + "?o=failure"})
	if err != nil {
		return "", "", err
	}
	if pi.ID == "" || !strings.HasPrefix(pi.RedirectURL, "https://") {
		return "", "", errors.New("Ziina did not return a payment page; try again")
	}
	id = ziinaIDPrefix + pi.ID
	p.db.ExecContext(ctx, `INSERT OR REPLACE INTO ziina_intents (id, app, payment, created_at) VALUES (?, ?, ?, ?)`, pi.ID, st.app, id, now())
	p.db.ExecContext(ctx, `INSERT OR REPLACE INTO ziina_intents (id, app, payment, created_at) VALUES (?, ?, ?, ?)`, "return:"+token, st.app, id, now())
	return id, pi.RedirectURL, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// ziinaStatus maps a payment intent's status to a payment's; "" = wait.
func ziinaStatus(s string) string {
	switch s {
	case "completed":
		return "paid"
	case "failed":
		return "failed"
	case "canceled":
		return "expired"
	}
	return ""
}

// syncZiinaPayment reads a payment intent from Ziina and records its
// status, with Renoxium's fee when it is paid.
func (p *Platform) syncZiinaPayment(ctx context.Context, st *stage, id string) (string, error) {
	c, acct, err := p.ziinaKey(st.app)
	if err != nil {
		return "", err
	}
	pi, err := c.GetPaymentIntent(ctx, strings.TrimPrefix(id, ziinaIDPrefix))
	if err != nil {
		return "", err
	}
	if pi.AccountID != "" && pi.AccountID != acct.AccountID {
		return "", errors.New("the payment belongs to another Ziina account")
	}
	status := ziinaStatus(pi.Status)
	if status == "" {
		return "pending", nil
	}
	if status == "paid" {
		// What reached the owner's wallet, in AED.
		var minor int64
		st.admin.QueryRowContext(ctx, `SELECT amount FROM rx_payments WHERE id = ?`, id).Scan(&minor)
		settled := minor
		if pi.Settled != nil && pi.Settled.Amount > 0 {
			settled = pi.Settled.Amount
		}
		if fee := p.applicationFee(st.app, settled); fee > 0 {
			p.db.ExecContext(ctx, `INSERT OR IGNORE INTO ziina_fees (payment, app, amount, created_at) VALUES (?, ?, ?, ?)`,
				st.app+"/"+id, st.app, fee, now())
			st.admin.ExecContext(ctx, `UPDATE rx_payments SET application_fee = ? WHERE id = ? AND application_fee = 0`, fee, id)
		}
	}
	return status, p.settle(ctx, st, id, status, "", "", strings.TrimPrefix(id, ziinaIDPrefix))
}

// serveZiinaReturn is where Ziina's page sends the shopper back: Renoxium
// asks Ziina how the payment went, records it, and sends the shopper on to
// the app's success or cancel page.
func (p *Platform) serveZiinaReturn(w http.ResponseWriter, r *http.Request, st *stage) {
	if st.name != Live || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	token := strings.TrimPrefix(r.URL.Path, ZiinaPrefix)
	var app, id string
	if token == "" || p.db.QueryRowContext(r.Context(), `SELECT app, payment FROM ziina_intents WHERE id = ?`, "return:"+token).Scan(&app, &id) != nil || app != st.app {
		http.NotFound(w, r)
		return
	}
	var success, cancel string
	if st.admin.QueryRowContext(r.Context(), `SELECT success_path, cancel_path FROM rx_payments WHERE id = ?`, id).Scan(&success, &cancel) != nil {
		http.NotFound(w, r)
		return
	}
	status := "pending"
	if p.allow("ziina:"+p.clientIP(r), requestsPerMinute, time.Minute) {
		ctx, done := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Second)
		s, err := p.syncZiinaPayment(ctx, st, id)
		done()
		if err != nil {
			p.event(st, "payment", "error", "", "Ziina payment "+id+" not checked: "+err.Error())
		} else {
			status = s
		}
	}
	to := cancel
	if status == "paid" || (status == "pending" && r.URL.Query().Get("o") == "success") {
		// A payment Ziina still processes ends with the webhook.
		to = success
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// ErrZiinaSignature is a webhook delivery with a wrong signature.
var ErrZiinaSignature = errors.New("bad Ziina webhook signature")

// HandleZiinaEvent applies a webhook delivery. Its content is only a hint:
// the payment is read again from Ziina with the app's key. It returns an
// error only for problems worth a retry by Ziina, or ErrZiinaSignature.
func (p *Platform) HandleZiinaEvent(ctx context.Context, body []byte, signature string) error {
	var e ziina.Event
	if err := json.Unmarshal(body, &e); err != nil {
		return nil
	}
	var data struct {
		ID        string `json:"id"`
		AccountID string `json:"account_id"`
		Status    string `json:"status"`
	}
	json.Unmarshal(e.Data, &data)
	if e.Event != "payment_intent.status.updated" || data.ID == "" {
		return nil
	}
	var app string
	if err := p.db.QueryRowContext(ctx, `SELECT app FROM ziina_intents WHERE id = ?`, data.ID).Scan(&app); err != nil {
		return nil // not a payment of ours
	}
	app = p.currentName(app)
	acct, err := p.ZiinaAccount(app)
	if err != nil {
		return err
	}
	if !acct.Connected {
		return nil
	}
	if !ziina.ValidSignature(body, signature, p.ziinaWebhookSecret(acct.AccountID)) {
		return ErrZiinaSignature
	}
	st, err := p.loadStage(app, Live)
	if err != nil || st == nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	_, err = p.syncZiinaPayment(ctx, st, ziinaIDPrefix+data.ID)
	return err
}

// refundZiina refunds minor of a Ziina payment on the owner's account.
func (p *Platform) refundZiina(ctx context.Context, st *stage, pm Payment, minor int64) error {
	c, _, err := p.ziinaKey(st.app)
	if err != nil {
		return err
	}
	r, err := c.CreateRefund(ctx, ziina.NewUUID(), strings.TrimPrefix(pm.ID, ziinaIDPrefix), minor, pm.Currency)
	if err != nil {
		return err
	}
	if r.Status == "failed" {
		msg := "Ziina refused the refund"
		if r.Error != nil && r.Error.Message != "" {
			msg += ": " + r.Error.Message
		}
		return errors.New(msg)
	}
	return nil
}

// creditZiinaFee returns Renoxium's fee on minor refunded of a Ziina
// payment, in proportion, as a credit against the app's next fee transfer.
func (p *Platform) creditZiinaFee(ctx context.Context, st *stage, pm Payment, minor int64) {
	if pm.fee <= 0 || pm.minor <= 0 {
		return
	}
	credit := int64(math.Round(float64(pm.fee) * float64(minor) / float64(pm.minor)))
	if left := pm.fee - int64(math.Round(float64(pm.fee)*float64(pm.refundedMinor)/float64(pm.minor))); credit > left {
		credit = left
	}
	if credit <= 0 {
		return
	}
	key := fmt.Sprintf("%s/%s/refund/%d", st.app, pm.ID, pm.refundedMinor+minor)
	if _, err := p.db.ExecContext(ctx, `INSERT OR IGNORE INTO ziina_fees (payment, app, amount, created_at) VALUES (?, ?, ?, ?)`,
		key, st.app, -credit, now()); err != nil {
		p.event(st, "payment", "error", "", fmt.Sprintf("Renoxium fee credit for the refund of %s not recorded: %v", pm.Reference, err))
		return
	}
	p.event(st, "payment", "info", "", fmt.Sprintf("Renoxium fee of AED %.2f returned for the refund of %s; it is taken off the next fees moved from Ziina",
		float64(credit)/100, pm.Reference))
}

// RunZiinaFees moves owed fees every interval until ctx ends.
func (p *Platform) RunZiinaFees(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = time.Hour
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.CollectZiinaFees(ctx)
		}
	}
}

// CollectZiinaFees moves each app's owed fees from its owner's Ziina
// wallet to Renoxium's, one transfer per app at a time. A transfer that
// Ziina has not accepted is sent again with the same operation id, so it
// is never made twice. It returns how many transfers completed.
func (p *Platform) CollectZiinaFees(ctx context.Context) int {
	if p.cfg.ZiinaFeeAccount == "" {
		return 0
	}
	rows, err := p.db.QueryContext(ctx, `SELECT DISTINCT app FROM ziina_fees WHERE transfer = ''
		UNION SELECT app FROM ziina_fee_transfers WHERE status NOT IN ('completed', 'failed', 'canceled')`)
	if err != nil {
		return 0
	}
	var apps []string
	for rows.Next() {
		var a string
		rows.Scan(&a)
		apps = append(apps, a)
	}
	rows.Close()
	done := 0
	for _, app := range apps {
		if p.collectZiinaFee(ctx, app) {
			done++
		}
	}
	return done
}

func (p *Platform) collectZiinaFee(ctx context.Context, app string) bool {
	c, acct, err := p.ziinaKey(app)
	if err != nil {
		return false // no key: the fees wait until Ziina is connected again
	}
	var op, ziinaID, status string
	var amount int64
	var attempts int
	var mailed bool
	err = p.db.QueryRowContext(ctx, `SELECT operation_id, ziina_id, status, amount, attempts, mailed FROM ziina_fee_transfers
		WHERE app = ? AND status NOT IN ('completed', 'failed', 'canceled') ORDER BY created_at LIMIT 1`, app).
		Scan(&op, &ziinaID, &status, &amount, &attempts, &mailed)
	if errors.Is(err, sql.ErrNoRows) {
		var owed int64
		p.db.QueryRowContext(ctx, `SELECT coalesce(sum(amount), 0) FROM ziina_fees WHERE app = ? AND transfer = ''`, app).Scan(&owed)
		if owed < MinZiinaFeeTransfer {
			return false
		}
		op, status, amount = ziina.NewUUID(), "new", owed
		tx, err := p.db.BeginTx(ctx, nil)
		if err != nil {
			return false
		}
		defer tx.Rollback()
		if _, err := tx.Exec(`INSERT INTO ziina_fee_transfers (operation_id, app, account_id, amount, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'new', ?, ?)`,
			op, app, acct.AccountID, amount, now(), now()); err != nil {
			return false
		}
		res, err := tx.Exec(`UPDATE ziina_fees SET transfer = ? WHERE app = ? AND transfer = ''`, op, app)
		if err != nil {
			return false
		}
		// A fee recorded between the sum and the update rides along.
		if _, err := tx.Exec(`UPDATE ziina_fee_transfers SET amount = (SELECT sum(amount) FROM ziina_fees WHERE transfer = ?) WHERE operation_id = ?`, op, op); err != nil {
			return false
		}
		if n, _ := res.RowsAffected(); n == 0 || tx.Commit() != nil {
			return false
		}
		p.db.QueryRowContext(ctx, `SELECT amount FROM ziina_fee_transfers WHERE operation_id = ?`, op).Scan(&amount)
	} else if err != nil {
		return false
	}

	var t ziina.Transfer
	if ziinaID != "" {
		t, err = c.GetTransfer(ctx, ziinaID)
	} else {
		t, err = c.CreateTransfer(ctx, op, p.cfg.ZiinaFeeAccount, amount, "aed",
			fmt.Sprintf("Renoxium %d%% fee, %s", FreePlanFeePercent, app))
	}
	st, _ := p.loadStage(app, Live)
	if err != nil {
		attempts++
		p.db.ExecContext(ctx, `UPDATE ziina_fee_transfers SET attempts = ?, last_error = ?, updated_at = ? WHERE operation_id = ?`,
			attempts, truncate(err.Error(), 300), now(), op)
		if st != nil {
			p.event(st, "payment", "warn", "", fmt.Sprintf("Renoxium fee of AED %.2f not moved from Ziina yet: %v", float64(amount)/100, err))
			if attempts >= ziinaFeeMailAfter && !mailed {
				p.db.ExecContext(ctx, `UPDATE ziina_fee_transfers SET mailed = 1 WHERE operation_id = ?`, op)
				p.mailOwner(ctx, st, "Renoxium fee could not be taken from Ziina",
					fmt.Sprintf("Renoxium tried %d times to move its %d%% fee of AED %.2f from your Ziina account and could not.\n\nZiina said: %v\n\n"+
						"Please keep enough balance in your Ziina wallet. Renoxium tries again every hour.", attempts, FreePlanFeePercent, float64(amount)/100, err))
			}
		}
		return false
	}
	status = t.Status
	if status == "" {
		status = "pending"
	}
	p.db.ExecContext(ctx, `UPDATE ziina_fee_transfers SET ziina_id = ?, status = ?, last_error = '', updated_at = ? WHERE operation_id = ?`,
		t.ID, status, now(), op)
	switch status {
	case "completed":
		if st != nil {
			p.event(st, "payment", "info", "", fmt.Sprintf("Renoxium fee of AED %.2f moved from Ziina", float64(amount)/100))
		}
		return true
	case "failed", "canceled":
		// The fees go back into the next transfer.
		p.db.ExecContext(ctx, `UPDATE ziina_fees SET transfer = '' WHERE transfer = ?`, op)
		if st != nil {
			p.event(st, "payment", "warn", "", fmt.Sprintf("Renoxium fee transfer of AED %.2f was %s by Ziina; it is tried again", float64(amount)/100, status))
		}
	case "requires_user_action":
		if st != nil && !mailed {
			p.db.ExecContext(ctx, `UPDATE ziina_fee_transfers SET mailed = 1 WHERE operation_id = ?`, op)
			p.mailOwner(ctx, st, "Approve Renoxium's fee in the Ziina app",
				fmt.Sprintf("Ziina asks you to approve the transfer of Renoxium's %d%% fee (AED %.2f) in the Ziina app.", FreePlanFeePercent, float64(amount)/100))
		}
	}
	return false
}
