package platform_test

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

// Each fair use level is reported once per app and month, only for apps
// that pay their own way (not granted accounts), by the app's kind.
func TestFairUseDue(t *testing.T) {
	plans := map[string]string{"usr_a": "free", "usr_g": "granted"}
	p, err := platform.New(platform.Config{DataDir: t.TempDir(), AppsDomain: "renoxium.test", PublicScheme: "https", SiteURL: "https://www.renoxium.test",
		OwnerPlan: func(id string) string { return plans[id] }}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx := context.Background()
	scripted := func() *appdef.App {
		return &appdef.App{Scripts: map[string]string{"home": `function handle(req) { return {html: 'hi'} }`},
			Routes: []appdef.Route{{Method: "GET", Path: "/", Script: "home"}}}
	}
	p.CreateApp("usr_a", "site") // nothing but pages: a free site
	for _, app := range []string{"shop", "work"} {
		if _, err := p.CreateApp("usr_a", app); err != nil {
			t.Fatal(err)
		}
		if _, err := p.ApplyChange(ctx, app, scripted()); err != nil {
			t.Fatal(err)
		}
	}
	p.SetAppKind("shop", platform.KindShop)
	p.SetAppKind("work", platform.KindWork)
	p.CreateApp("usr_g", "gift")

	now := time.Date(2027, 3, 10, 8, 0, 0, 0, time.UTC)
	platform.SeedTrafficDay(t, p, "site", "2027-03-02", platform.FairUseStaticViews*80/100) // 80%
	platform.SeedTrafficDay(t, p, "site", "2027-02-27", 100000)                             // last month: not counted
	platform.SeedTrafficDay(t, p, "shop", "2027-03-05", platform.FairUseShopViews/2)        // 50%
	platform.SeedTrafficDay(t, p, "work", "2027-03-01", platform.FairUseWorkViews+1)        // past 100% at once
	platform.SeedTrafficDay(t, p, "gift", "2027-03-01", 10*platform.FairUseShopViews)       // granted

	got := p.FairUseDue(now)
	sort.Slice(got, func(i, j int) bool { return got[i].App < got[j].App })
	want := []platform.FairUse{
		{App: "site", Kind: "static", Views: 24000, Limit: platform.FairUseStaticViews, Percent: 80, Month: "2027-03"},
		{App: "work", Kind: platform.KindWork, Views: 50001, Limit: platform.FairUseWorkViews, Percent: 100, Month: "2027-03"},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("due = %+v, want %+v", got, want)
	}
	if again := p.FairUseDue(now); len(again) != 0 {
		t.Fatalf("reported twice: %+v", again)
	}
	// The site reaches 100%: one more report, then quiet.
	platform.SeedTrafficDay(t, p, "site", "2027-03-09", platform.FairUseStaticViews*20/100)
	if got := p.FairUseDue(now); len(got) != 1 || got[0].App != "site" || got[0].Percent != 100 {
		t.Fatalf("site at 100%%: %+v", got)
	}
	if again := p.FairUseDue(now); len(again) != 0 {
		t.Fatalf("reported twice: %+v", again)
	}
	// A new month starts again from nothing.
	platform.SeedTrafficDay(t, p, "work", "2027-04-01", platform.FairUseWorkViews*90/100)
	if got := p.FairUseDue(time.Date(2027, 4, 2, 8, 0, 0, 0, time.UTC)); len(got) != 1 || got[0].App != "work" || got[0].Percent != 80 {
		t.Fatalf("new month: %+v", got)
	}
}
