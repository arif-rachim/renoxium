package platform_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
	"github.com/arif-rachim/renoxium/internal/stripe"
)

// A failed work app payment emails the owner; when Stripe gives up the app
// runs on for WorkGrace and the owner is told the date. An owner who
// cancels gets no grace.
func TestWorkAppGraceAfterFailedPayment(t *testing.T) {
	box := &outbox{}
	owners := func(id string) (string, bool) { return "owner@club.ae", true }
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", SiteURL: "https://renoxium.test",
		Mailer: box, OwnerEmail: owners, OwnerPlan: func(string) string { return "free" }}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, app := range []string{"gym-crm", "cafe-queue"} {
		if _, err := p.CreateApp("usr_a", app); err != nil {
			t.Fatal(err)
		}
	}
	end := time.Now().Add(20 * 24 * time.Hour)
	paid := func(app string) bool { pl, _ := p.AppPlan(app); return pl.WorkPaid }

	p.SetWorkSubscription("gym-crm", "sub_1", "active", end)
	p.SetWorkSubscription("gym-crm", "sub_1", "past_due", end)
	if len(box.sent) != 1 || !strings.Contains(box.sent[0].Subject, "failed") || !paid("gym-crm") {
		t.Fatalf("after a failed payment: %d emails, paid %v", len(box.sent), paid("gym-crm"))
	}
	p.SetWorkSubscription("gym-crm", "sub_1", "past_due", end) // a second sync sends nothing
	p.SetWorkSubscription("gym-crm", "sub_1", "canceled", end)
	pl, _ := p.AppPlan("gym-crm")
	if !pl.WorkPaid || pl.WorkGraceUntil.Before(time.Now().Add(6*24*time.Hour)) || len(box.sent) != 2 || !strings.Contains(box.sent[1].Subject, "will be paused") {
		t.Fatalf("after Stripe gave up: %+v, %d emails", pl, len(box.sent))
	}
	if n := p.StaffLimit("gym-crm"); n != platform.WorkAppUsers {
		t.Fatalf("staff limit in the grace = %d", n)
	}
	// Subscribing again ends the grace.
	p.SetWorkSubscription("gym-crm", "sub_2", "active", end)
	if pl, _ := p.AppPlan("gym-crm"); !pl.WorkPaid || !pl.WorkGraceUntil.IsZero() {
		t.Fatalf("after subscribing again: %+v", pl)
	}

	// Cancelled by the owner: no grace, no email.
	p.SetWorkSubscription("cafe-queue", "sub_3", "active", end)
	p.SetWorkSubscription("cafe-queue", "sub_3", "canceled", end)
	if paid("cafe-queue") || len(box.sent) != 2 {
		t.Fatalf("cancelled: paid %v, %d emails", paid("cafe-queue"), len(box.sent))
	}
}

// When Stripe stops taking card payments for a shop, its owner is emailed
// once.
func TestOwnerEmailedWhenStripeStopsCharges(t *testing.T) {
	box := &outbox{}
	owners := func(id string) (string, bool) { return "owner@club.ae", true }
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https",
		Mailer: box, OwnerEmail: owners, OwnerPlan: func(string) string { return "free" }}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err := p.CreateApp("usr_a", "oud-shop"); err != nil {
		t.Fatal(err)
	}
	platform.ReadyShop(t, p, "oud-shop")
	send := func(charges bool) {
		obj, _ := json.Marshal(map[string]any{"id": "acct_ready_oud-shop", "charges_enabled": charges, "details_submitted": true})
		e := stripe.Event{ID: "evt_acct", Type: "account.updated"}
		e.Data.Object = obj
		if err := p.HandleStripeEvent(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	send(false)
	send(false) // still off: no second email
	if len(box.sent) != 1 || !strings.Contains(box.sent[0].Subject, "Stripe stopped taking card payments") {
		t.Fatalf("emails: %+v", box.sent)
	}
	send(true)
	if pa, _ := p.PaymentAccount("oud-shop"); !pa.ChargesEnabled || len(box.sent) != 1 {
		t.Fatalf("after Stripe is back: %+v, %d emails", pa, len(box.sent))
	}
}
