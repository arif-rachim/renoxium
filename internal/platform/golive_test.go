package platform_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/examples"
	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

func ownerPlatform(t *testing.T) (*platform.Platform, string) {
	t.Helper()
	dir := t.TempDir()
	p, err := platform.New(platform.Config{DataDir: dir, AppsDomain: "renoxium.test", PublicScheme: "https",
		OwnerEmail: func(id string) (string, bool) {
			if id == "usr_wa" {
				return "", false
			}
			return "owner@bait.ae", true
		}}, sandbox.NewGoja())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p, dir
}

func stageRows(t *testing.T, dir, app, stage, query string, args ...any) []map[string]any {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "apps", app, stage+".db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(query, args...)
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

// An owner's copy of a template is the owner's: its sample photos come
// along, its staff pages are the owner's instead of anyone signed in, and
// the example business's name is gone from its texts.
func TestOwnerCopyOfTemplate(t *testing.T) {
	p, dir := ownerPlatform(t)
	ctx := context.Background()
	if _, res, err := p.CreateCustomized(ctx, "usr_1", "bait-al-mandi", "restaurant-uae", platform.Customize{Business: "Bait Al Mandi", ForBusiness: true}); err != nil || !res.OK {
		t.Fatalf("create: %v %+v", err, res)
	}
	def, _, err := p.Definition("bait-al-mandi", 0)
	if err != nil {
		t.Fatal(err)
	}
	if staff := def.Seed["staff"]; len(staff) != 1 || staff[0]["email"] != "owner@bait.ae" {
		t.Errorf("staff of the copy: %v", staff)
	}
	r := def.Seed["restaurant"][0]
	if r["hero_image"] == "" || r["hero_image"] == nil {
		t.Errorf("the copy has no hero photo: %v", r["hero_image"])
	}
	photos := 0
	for _, d := range def.Seed["dishes"] {
		if s, _ := d["image"].(string); s != "" {
			photos++
		}
	}
	if photos == 0 {
		t.Error("the copy's dishes have no photos")
	}
	if r["script_line"] != "welcome to Bait Al Mandi" || strings.Contains(r["script_line_ar"].(string), "السماق") {
		t.Errorf("example name left in the texts: %q / %q", r["script_line"], r["script_line_ar"])
	}
	// The preview shows them.
	home, err := p.TestRequest(ctx, "bait-al-mandi", platform.TestRequestInput{Path: "/"})
	if err != nil || home.Status != 200 || strings.Contains(home.Body, "Sumac") || !strings.Contains(home.Body, "/_rx/files/") {
		t.Fatalf("home of the copy: %v %d sumac=%v", err, home.Status, strings.Contains(home.Body, "Sumac"))
	}
	if rows := stageRows(t, dir, "bait-al-mandi", "preview", `SELECT email FROM staff`); len(rows) != 1 || rows[0]["email"] != "owner@bait.ae" {
		t.Errorf("preview staff: %v", rows)
	}

	// Short forms of the example's name go too.
	if _, _, err := p.CreateCustomized(ctx, "usr_1", "lavender-lounge", "salon-uae", platform.Customize{Business: "Lavender Lounge", ForBusiness: true}); err != nil {
		t.Fatal(err)
	}
	sd, _, _ := p.Definition("lavender-lounge", 0)
	if b := sd.Seed["business"][0]; b["script_line"] != "Welcome to Lavender Lounge" || strings.Contains(b["story_ar"].(string), "ريان") {
		t.Errorf("salon texts: %q / %q", b["script_line"], b["story_ar"])
	}

	// An owner without an email (signed up with WhatsApp) gets no staff row.
	if _, _, err := p.CreateCustomized(ctx, "usr_wa", "wa-kitchen", "restaurant-uae", platform.Customize{Business: "WA Kitchen", ForBusiness: true}); err != nil {
		t.Fatal(err)
	}
	wd, _, _ := p.Definition("wa-kitchen", 0)
	if len(wd.Seed["staff"]) != 0 {
		t.Errorf("staff of a WhatsApp-only owner's copy: %v", wd.Seed["staff"])
	}
}

// Publishing never puts an "anyone signed in" staff row on a live site and
// switches card payments off until the app can charge; they switch back on
// once Stripe is connected.
func TestPublishLeavesTryOutSettings(t *testing.T) {
	p, dir := ownerPlatform(t)
	ctx := context.Background()
	const app = "raw-kitchen"
	if _, err := p.CreateApp("usr_1", app); err != nil {
		t.Fatal(err)
	}
	ex, _ := examples.Get("restaurant-uae")
	def, problems := appdef.Parse(ex.JSON) // the example as an assistant would send it: staff "*"
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	if res, err := p.ApplyChange(ctx, app, def); err != nil || !res.OK {
		t.Fatalf("apply: %v %+v", err, res)
	}
	warn := strings.Join(p.PublishWarnings(app, 1), "\n")
	if !strings.Contains(warn, "anyone signed in") || !strings.Contains(warn, "Card payments") {
		t.Fatalf("warnings before publishing: %s", warn)
	}
	res, err := p.Publish(app, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(res.Notes, "\n"), "card payments off") {
		t.Errorf("publish notes: %v", res.Notes)
	}
	if rows := stageRows(t, dir, app, "live", `SELECT email FROM staff WHERE trim(email) = '*'`); len(rows) != 0 {
		t.Errorf("live staff has a wildcard row: %v", rows)
	}
	if rows := stageRows(t, dir, app, "live", `SELECT card_enabled FROM restaurant`); rows[0]["card_enabled"] != int64(0) {
		t.Errorf("live card_enabled: %v", rows)
	}
	// The next change copies live data to the preview, where card payments are simulated: on there.
	if res, err := p.ApplyChange(ctx, app, def); err != nil || !res.OK {
		t.Fatalf("apply after publish: %v %+v", err, res)
	}
	if rows := stageRows(t, dir, app, "preview", `SELECT card_enabled FROM restaurant`); rows[0]["card_enabled"] != int64(1) {
		t.Errorf("preview card_enabled after publish: %v", rows)
	}
	platform.ConnectStripeForTest(t, p, app)
	if rows := stageRows(t, dir, app, "live", `SELECT card_enabled FROM restaurant`); rows[0]["card_enabled"] != int64(1) {
		t.Errorf("live card_enabled after Stripe: %v", rows)
	}
	if w := p.PublishWarnings(app, 2); len(w) != 0 {
		t.Errorf("warnings once the app can charge and has no wildcard: %v", w)
	}

	// A live site that already has a wildcard row (published before this
	// rule) loses it on its next publish.
	db, _ := sql.Open("sqlite", "file:"+filepath.Join(dir, "apps", app, "live.db"))
	db.Exec(`INSERT INTO staff (email, name, active) VALUES ('*', 'old', 1)`)
	db.Close()
	if w := strings.Join(p.PublishWarnings(app, 2), "\n"); !strings.Contains(w, "anyone signed in") {
		t.Errorf("warning for a live wildcard row: %s", w)
	}
	if _, err := p.Publish(app, 2); err != nil {
		t.Fatal(err)
	}
	if rows := stageRows(t, dir, app, "live", `SELECT email FROM staff WHERE trim(email) = '*'`); len(rows) != 0 {
		t.Errorf("the old wildcard row is still live: %v", rows)
	}
}
