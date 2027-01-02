package platform_test

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
	"github.com/arif-rachim/renoxium/internal/ziina"
)

// fakeZiina answers the Ziina API calls Renoxium makes.
type fakeZiina struct {
	mu       sync.Mutex
	status   string // account status
	intents  map[string]map[string]any
	webhooks []map[string]string
	refunds  []map[string]any
	// transfers are the POST /transfer bodies; transferFail makes the next
	// ones answer 400 (e.g. a low balance).
	transfers    []map[string]any
	transferFail int
	transferIDs  map[string]string // operation_id -> transfer id
}

func (f *fakeZiina) server(t *testing.T) *httptest.Server {
	f.intents = map[string]map[string]any{}
	f.transferIDs = map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer zk_live_merchant_key_123" {
			w.WriteHeader(401)
			w.Write([]byte(`{"message":"Unauthorized"}`))
			return
		}
		var in map[string]any
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &in)
		switch {
		case r.Method == "GET" && r.URL.Path == "/account":
			json.NewEncoder(w).Encode(map[string]any{"account_id": "acc_merchant", "account_type": "business", "status": f.status,
				"ziiname": "oudhouse", "display_name": "Oud House"})
		case r.Method == "POST" && r.URL.Path == "/webhook":
			f.webhooks = append(f.webhooks, map[string]string{"url": in["url"].(string), "secret": in["secret"].(string)})
			w.Write([]byte(`{}`))
		case r.Method == "POST" && r.URL.Path == "/payment_intent":
			id := "pi-" + strconv.Itoa(len(f.intents)+1)
			pi := map[string]any{"id": id, "account_id": "acc_merchant", "amount": in["amount"], "currency_code": in["currency_code"],
				"status": "requires_payment_instrument", "redirect_url": "https://pay.ziina.com/" + id, "success_url": in["success_url"]}
			f.intents[id] = pi
			json.NewEncoder(w).Encode(pi)
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/payment_intent/"):
			pi, ok := f.intents[strings.TrimPrefix(r.URL.Path, "/payment_intent/")]
			if !ok {
				w.WriteHeader(404)
				return
			}
			json.NewEncoder(w).Encode(pi)
		case r.Method == "POST" && r.URL.Path == "/refund":
			f.refunds = append(f.refunds, in)
			json.NewEncoder(w).Encode(map[string]any{"id": in["id"], "payment_intent_id": in["payment_intent_id"], "amount": in["amount"],
				"currency_code": in["currency_code"], "status": "completed"})
		case r.Method == "POST" && r.URL.Path == "/transfer":
			f.transfers = append(f.transfers, in)
			if f.transferFail > 0 {
				f.transferFail--
				w.WriteHeader(400)
				w.Write([]byte(`{"message":"Insufficient balance"}`))
				return
			}
			op := in["operation_id"].(string)
			id, ok := f.transferIDs[op]
			if !ok {
				id = "tr-" + strconv.Itoa(len(f.transferIDs)+1)
				f.transferIDs[op] = id
			}
			json.NewEncoder(w).Encode(map[string]any{"id": id, "account_id": "acc_renoxium", "amount": in["amount"], "currency_code": "AED",
				"status": "completed", "operation_id": op})
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func (f *fakeZiina) setIntent(id, status string, settled int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.intents[id]["status"] = status
	if settled > 0 {
		f.intents[id]["settled"] = map[string]any{"amount": settled, "currency_code": "AED"}
	}
}

func TestLiveCheckoutThroughZiina(t *testing.T) {
	fz := &fakeZiina{status: "onboarding"}
	srv := fz.server(t)
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", SiteURL: "https://renoxium.test",
		ZiinaBaseURL: srv.URL, ZiinaFeeAccount: "@renoxium", OwnerPlan: func(string) string { return "free" }}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx := context.Background()
	p.CreateApp("usr_test", "oud")
	p.ApplyChange(ctx, "oud", shopWithCheckout())
	p.SetAppKind("oud", platform.KindShop)
	// A shop goes live only once card payments can reach its owner.
	if _, err := p.Publish("oud", 0); err == nil || !strings.Contains(err.Error(), "/apps/oud/payments") {
		t.Fatalf("shop published without card payments: %v", err)
	}
	host := "oud.renoxium.test"

	// A wrong key, an account still onboarding, or no consent to the fee
	// are refused.
	if _, err := p.ConnectZiina(ctx, "oud", "zk_live_wrong_key_9999", true); err == nil || !strings.Contains(err.Error(), "did not accept") {
		t.Fatalf("wrong key: %v", err)
	}
	if _, err := p.ConnectZiina(ctx, "oud", "zk_live_merchant_key_123", true); err == nil || !strings.Contains(err.Error(), "onboarding") {
		t.Fatalf("onboarding account: %v", err)
	}
	fz.status = "active"
	if _, err := p.ConnectZiina(ctx, "oud", "zk_live_merchant_key_123", false); err == nil || !strings.Contains(err.Error(), "fee") {
		t.Fatalf("without consent: %v", err)
	}
	za, err := p.ConnectZiina(ctx, "oud", "zk_live_merchant_key_123", true)
	if err != nil || !za.Active() || za.AccountID != "acc_merchant" || za.KeyHint != "…_123" || !za.WebhookOK || za.FeeAgreedAt == "" {
		t.Fatalf("connect: %+v %v", za, err)
	}
	if _, err := p.Publish("oud", 0); err != nil {
		t.Fatal(err)
	}
	if len(fz.webhooks) != 1 || fz.webhooks[0]["url"] != "https://renoxium.test/ziina/webhook" || len(fz.webhooks[0]["secret"]) < 32 {
		t.Fatalf("webhook: %v", fz.webhooks)
	}
	secret := fz.webhooks[0]["secret"]
	if st := p.PaymentStatus("oud"); !st.ZiinaConnected || !st.CanCharge {
		t.Fatalf("payment status: %+v", st)
	}

	// Checkout goes to Ziina's page, without Stripe on the server.
	r := do(t, p, "POST", host, "/buy", url.Values{})
	if r.status != 303 || r.header.Get("Location") != "https://pay.ziina.com/pi-1" {
		t.Fatalf("buy: %d %s %s", r.status, r.header.Get("Location"), r.body)
	}
	pi := fz.intents["pi-1"]
	back, _ := pi["success_url"].(string)
	if pi["amount"] != 50000.0 || pi["currency_code"] != "AED" || !strings.HasPrefix(back, "https://oud.renoxium.test/_rx/ziina/") {
		t.Fatalf("intent: %v", pi)
	}
	status := func() string {
		r := do(t, p, "GET", host, "/thanks?order=1", nil)
		var out struct{ Order struct{ Status string } }
		json.Unmarshal([]byte(r.body), &out)
		return out.Order.Status
	}
	backPath := strings.TrimPrefix(back, "https://oud.renoxium.test")

	// Back before paying (cancelled): the cancel page, nothing recorded.
	if r := do(t, p, "GET", host, strings.Replace(backPath, "o=success", "o=cancel", 1), nil); r.status != 303 || r.header.Get("Location") != "/" {
		t.Fatalf("return unpaid: %d %s", r.status, r.header.Get("Location"))
	}
	if status() != "awaiting payment" {
		t.Fatal("unpaid payment recorded")
	}
	// A made-up return address is not found.
	if r := do(t, p, "GET", host, "/_rx/ziina/nothing?o=success", nil); r.status != 404 {
		t.Fatalf("unknown return: %d", r.status)
	}

	// Paid: the return reads Ziina, records it once, and goes to success.
	fz.setIntent("pi-1", "completed", 50000)
	if r := do(t, p, "GET", host, backPath, nil); r.status != 303 || r.header.Get("Location") != "/thanks?order=1" {
		t.Fatalf("return paid: %d %s", r.status, r.header.Get("Location"))
	}
	if status() != "paid" {
		t.Fatalf("status = %q", status())
	}

	// A webhook with a wrong signature is refused; a right one changes
	// nothing more (already paid) and on_payment ran once.
	body, _ := json.Marshal(map[string]any{"event": "payment_intent.status.updated", "data": map[string]any{"id": "pi-1", "account_id": "acc_merchant", "status": "completed"}})
	if err := p.HandleZiinaEvent(ctx, body, "00ff"); err != platform.ErrZiinaSignature {
		t.Fatalf("bad signature: %v", err)
	}
	if err := p.HandleZiinaEvent(ctx, body, hex.EncodeToString(ziina.Sign(body, secret))); err != nil {
		t.Fatal(err)
	}
	logs, _ := p.Logs("oud", logFilterAll())
	if n := countMessages(logs, "console: on_payment paid 500 aed"); n != 1 {
		t.Fatalf("on_payment ran %d times", n)
	}
	list, _ := p.Payments(ctx, "oud", 10)
	if len(list) != 1 || list[0].ID != "zn_pi-1" || list[0].Status != "paid" {
		t.Fatalf("payments: %+v", list)
	}
	if za, _ := p.ZiinaAccount("oud"); za.FeesOwed != 10 {
		t.Fatalf("fee owed = %v, want 10 AED", za.FeesOwed)
	}

	// A refund goes to Ziina; Renoxium's fee is returned in proportion
	// (AED 100 of 500: AED 2 of the AED 10 fee), off the next transfer.
	if _, err := p.AdminRefund(ctx, "oud", "zn_pi-1", "100", "owner@oud.ae"); err != nil {
		t.Fatal(err)
	}
	if len(fz.refunds) != 1 || fz.refunds[0]["payment_intent_id"] != "pi-1" || fz.refunds[0]["amount"] != 10000.0 || len(fz.refunds[0]["id"].(string)) != 36 {
		t.Fatalf("refunds: %v", fz.refunds)
	}
	if za, _ := p.ZiinaAccount("oud"); za.FeesOwed != 8 {
		t.Fatalf("fee after refund = %v, want 8 AED", za.FeesOwed)
	}

	// The fee transfer: a low balance is retried with the same operation
	// id, so it is made once.
	fz.transferFail = 1
	if n := p.CollectZiinaFees(ctx); n != 0 {
		t.Fatalf("collected %d with a low balance", n)
	}
	if n := p.CollectZiinaFees(ctx); n != 1 {
		t.Fatalf("collected %d after the retry", n)
	}
	if len(fz.transfers) != 2 || fz.transfers[0]["operation_id"] != fz.transfers[1]["operation_id"] || fz.transfers[1]["amount"] != 800.0 ||
		fz.transfers[1]["to_ziinames"].([]any)[0] != "renoxium" {
		t.Fatalf("transfers: %v", fz.transfers)
	}
	if za, _ := p.ZiinaAccount("oud"); za.FeesOwed != 0 {
		t.Fatalf("fee owed after the transfer = %v", za.FeesOwed)
	}
	if n := p.CollectZiinaFees(ctx); n != 0 || len(fz.transfers) != 2 {
		t.Fatal("a fee was moved twice")
	}

	// Refunding the rest after the fee was moved leaves a credit for the
	// next fees, and nothing is moved while it lasts.
	if _, err := p.AdminRefund(ctx, "oud", "zn_pi-1", "", "owner@oud.ae"); err != nil {
		t.Fatal(err)
	}
	if za, _ := p.ZiinaAccount("oud"); za.FeesOwed != 0 || za.FeeCredit != 8 {
		t.Fatalf("after the full refund: owed %v, credit %v, want 0 and 8", za.FeesOwed, za.FeeCredit)
	}
	if n := p.CollectZiinaFees(ctx); n != 0 || len(fz.transfers) != 2 {
		t.Fatal("a fee was moved while a credit was left")
	}

	if err := p.DisconnectZiina("oud"); err != nil {
		t.Fatal(err)
	}
	if st := p.PaymentStatus("oud"); st.ZiinaConnected || st.CanCharge {
		t.Fatalf("after disconnect: %+v", st)
	}
}

func TestZiinaFeesWaitUntilTwoDirhams(t *testing.T) {
	fz := &fakeZiina{status: "active"}
	srv := fz.server(t)
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https",
		ZiinaBaseURL: srv.URL, ZiinaFeeAccount: "@renoxium", OwnerPlan: func(string) string { return "free" }}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx := context.Background()
	p.CreateApp("usr_test", "tea")
	shop := shopWithCheckout()
	shop.Scripts["buy"] = strings.Replace(shop.Scripts["buy"], "price: 250, quantity: 2", "price: 25, quantity: 1", 1)
	p.ApplyChange(ctx, "tea", shop)
	p.SetAppKind("tea", platform.KindShop)
	if _, err := p.ConnectZiina(ctx, "tea", "zk_live_merchant_key_123", true); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Publish("tea", 0); err != nil {
		t.Fatal(err)
	}
	pay := func(n int) {
		r := do(t, p, "POST", "tea.renoxium.test", "/buy", url.Values{})
		id := strings.TrimPrefix(r.header.Get("Location"), "https://pay.ziina.com/")
		fz.setIntent(id, "completed", 0)
		back := strings.TrimPrefix(fz.intents[id]["success_url"].(string), "https://tea.renoxium.test")
		do(t, p, "GET", "tea.renoxium.test", back, nil)
	}
	pay(1) // AED 25: fee AED 0.50
	if n := p.CollectZiinaFees(ctx); n != 0 || len(fz.transfers) != 0 {
		t.Fatal("moved a fee under AED 2")
	}
	for i := 2; i <= 4; i++ {
		pay(i)
	}
	if n := p.CollectZiinaFees(ctx); n != 1 || len(fz.transfers) != 1 || fz.transfers[0]["amount"] != 200.0 {
		t.Fatalf("transfers: %v", fz.transfers)
	}
}
