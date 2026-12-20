package monitor

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

func whatsAppMonitor(t *testing.T) (*Monitor, *platform.Platform, *outbox, int64) {
	t.Helper()
	mail := &outbox{}
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", AgentGlobalDailyCap: 10}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if err := p.UpsertWhatsAppAccount(platform.WAAccount{TenantID: "u1", PhoneNumberID: "111"}, "tok"); err != nil {
		t.Fatal(err)
	}
	acc, _, _ := p.WhatsAppAccountByNumber("111")
	_, conv, _, err := p.RecordInbound(acc, whatsapp.Incoming{ID: "wamid.in", PhoneNumberID: "111", From: "+971500000001", Type: "text", Text: "hi", Time: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	m := &Monitor{Platform: p, Mailer: mail, Operators: []string{"ops@renoxium.test"}, DataDir: t.TempDir(), SiteURL: "https://renoxium.test"}
	return m, p, mail, conv
}

func alerted(m *Monitor, kind string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.sentOp[kind]
	return ok
}

func TestWhatsAppAlerts(t *testing.T) {
	old := DiskLowPercent
	DiskLowPercent = -1
	defer func() { DiskLowPercent = old }()
	ctx := context.Background()

	// Below every threshold: quiet.
	m, p, mail, conv := whatsAppMonitor(t)
	for i := 0; i < 4; i++ {
		p.RecordOutbound("u1", conv, "agent", "x", fmt.Sprintf("wamid.f%d", i), "failed")
	}
	for i := 0; i < 9; i++ {
		p.CountWebhookSignatureFailure()
	}
	p.CountWebhookError()
	p.CountWebhookError()
	for i := 0; i < 7; i++ { // 7 of 10 is under 80% of the global cap
		p.RecordAgentRun(platform.AgentRun{TenantID: "u1", ConversationID: conv, Outcome: "reply"})
	}
	m.Check(ctx)
	for _, kind := range []string{"whatsapp_send", "whatsapp_llm", "whatsapp_jobs", "whatsapp_webhook", "whatsapp_cost"} {
		if alerted(m, kind) {
			t.Errorf("%s alerted below its threshold", kind)
		}
	}
	if len(mail.subjects()) != 0 {
		t.Fatalf("emails: %q", mail.subjects())
	}

	// Each crossed: one alert of each kind.
	p.RecordOutbound("u1", conv, "agent", "x", "wamid.f9", "failed")
	p.CountWebhookSignatureFailure()
	for i := 0; i < 3; i++ { // 10 runs, 3 fallbacks (30%), 10 of 10 today
		p.RecordAgentRun(platform.AgentRun{TenantID: "u1", ConversationID: conv, Outcome: "fallback"})
	}
	p.EnqueueWhatsAppJob("u1", conv, "reply", nil)
	m.Check(ctx) // the job is due but not yet 5 minutes old
	if alerted(m, "whatsapp_jobs") {
		t.Error("whatsapp_jobs alerted for a fresh job")
	}
	got := strings.Join(mail.subjects(), "\n")
	for _, want := range []string{"5 WhatsApp messages not delivered", "fell back on 3 of 10 replies", "10 bad signatures", "10 of 10 replies today"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, kind := range []string{"whatsapp_send", "whatsapp_llm", "whatsapp_webhook", "whatsapp_cost"} {
		if !alerted(m, kind) {
			t.Errorf("%s did not alert", kind)
		}
	}
	old5 := WhatsAppOldestPending
	WhatsAppOldestPending = 0
	defer func() { WhatsAppOldestPending = old5 }()
	time.Sleep(1100 * time.Millisecond)
	m.Check(ctx)
	if !alerted(m, "whatsapp_jobs") {
		t.Error("whatsapp_jobs did not alert for a waiting job")
	}
}

func TestWhatsAppHealthAlert(t *testing.T) {
	old := DiskLowPercent
	DiskLowPercent = -1
	defer func() { DiskLowPercent = old }()
	m, p, mail, _ := whatsAppMonitor(t)
	m.Check(context.Background())
	if len(mail.subjects()) != 0 {
		t.Fatalf("alerts for a healthy number: %q", mail.subjects())
	}
	p.SetWhatsAppAccountHealth("111", platform.HealthFlagged, "quality flagged")
	m.Check(context.Background())
	m.Check(context.Background())
	if got := mail.subjects(); len(got) != 1 || !strings.Contains(got[0], "WhatsApp number 111 is flagged") {
		t.Fatalf("alerts %q", got)
	}
}
