package monitor

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

// An app past 80% of its fair use traffic emails its owner and the
// operators once; nothing more until it reaches 100%.
func TestFairUseAlerts(t *testing.T) {
	dir := t.TempDir()
	mail := &outbox{}
	p, err := platform.New(platform.Config{DataDir: dir, AppsDomain: "renoxium.test", PublicScheme: "https", Mailer: mail, SiteURL: "https://renoxium.test",
		OwnerEmail: func(string) (string, bool) { return "owner@site.ae", true }, OwnerPlan: func(string) string { return "free" }}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.CreateApp("usr_1", "site")
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "platform.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	day := time.Now().UTC().Add(4 * time.Hour).Format(time.DateOnly)
	if _, err := db.Exec(`INSERT INTO traffic_days (app, day, views) VALUES ('site', ?, ?)`, day, platform.FairUseStaticViews*85/100); err != nil {
		t.Fatal(err)
	}
	m := &Monitor{Platform: p, Mailer: mail, Operators: []string{"ops@renoxium.test"}, DataDir: dir, SiteURL: "https://renoxium.test"}
	m.Check(context.Background())
	got := strings.Join(mail.subjects(), "\n")
	for _, want := range []string{"owner@site.ae: [site] 80% of this month's fair use traffic",
		"ops@renoxium.test: [Renoxium alert] site (a free site) reached 80% of its fair use traffic: 25,500 of 30,000 page views this month"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	n := len(mail.subjects())
	m.Check(context.Background())
	if len(mail.subjects()) != n {
		t.Errorf("sent again: %v", mail.subjects()[n:])
	}
	db.Exec(`UPDATE traffic_days SET views = ? WHERE app = 'site'`, platform.FairUseStaticViews)
	m.Check(context.Background())
	if got := strings.Join(mail.subjects()[n:], "\n"); !strings.Contains(got, "owner@site.ae: [site] Past this month's fair use traffic") ||
		!strings.Contains(got, "reached 100% of its fair use traffic") {
		t.Errorf("at 100%%: %s", got)
	}
}
