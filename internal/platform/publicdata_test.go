package platform_test

import (
	"context"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// A customer page reached by an unguessable link (/orders/:token) was
// listed as public data on every change although it is meant to be open.
// A route marked "access": "token" whose script looks rows up by the token
// is listed apart, as reached by link only; one whose script does not
// filter by the token stays in public_data with a note.
func TestTokenRouteIsListedAsLinkOnly(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-link")
	def := &appdef.App{
		Tables: []appdef.Table{
			{Name: "orders", Columns: []appdef.Column{{Name: "token", Type: "text"}, {Name: "item_id", Type: "integer"}}},
			{Name: "items", Columns: []appdef.Column{{Name: "name", Type: "text"}}},
		},
		Seed: map[string][]map[string]any{"orders": {{"token": "abc123", "item_id": 1}}, "items": {{"name": "Box"}}},
		Scripts: map[string]string{
			"order": `function handle(req) {
  const o = db.query('SELECT o.*, i.name FROM orders o JOIN items i ON i.id = o.item_id WHERE o.token = ?', String(req.params.token))[0];
  return {text: o ? o.name : 'none'};
}`,
			"track": `function handle(req) {
  const code = String(req.params.code || '').trim();
  const rows = db.query("SELECT * FROM orders WHERE active = 1 AND token = ? LIMIT 1", code);
  return {json: rows};
}`,
			"leaky": `function handle(req) { return {json: db.query('SELECT * FROM orders')} }`,
		},
		Routes: []appdef.Route{
			{Method: "GET", Path: "/orders/:token", Script: "order", Access: "token"},
			{Method: "GET", Path: "/track/:code", Script: "track", Access: "token"},
			{Method: "GET", Path: "/all/:token", Script: "leaky", Access: "token"},
		},
	}
	def.Tables[0].Columns = append(def.Tables[0].Columns, appdef.Column{Name: "active", Type: "integer"})
	res, err := p.ApplyChange(ctx, "t-link", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	link := map[string]string{}
	for _, r := range res.LinkPages {
		link[r.Route] = r.By + " " + strings.Join(r.Tables, ",")
	}
	if link["GET /orders/:token"] != "token items,orders" || link["GET /track/:code"] != "code orders" || len(link) != 2 || res.LinkPagesNote == "" {
		t.Fatalf("link pages: %+v", res.LinkPages)
	}
	if len(res.PublicData) != 1 || res.PublicData[0].Route != "GET /all/:token" || !strings.Contains(res.PublicData[0].Note, "does not look rows up") {
		t.Fatalf("public data: %+v", res.PublicData)
	}
	if got := p.LinkReadsOf("t-link", 0); len(got) != 2 {
		t.Fatalf("link reads of version: %+v", got)
	}
}

// The owner can publish without made-up starting rows: the tables left out
// start empty on live, the others get their seed rows, and a later publish
// that leaves a table out never removes the rows live already has.
func TestPublishWithoutSeedRows(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-seed")
	def := &appdef.App{
		Tables: []appdef.Table{
			{Name: "items", Columns: []appdef.Column{{Name: "name", Type: "text"}}},
			{Name: "visits", Columns: []appdef.Column{{Name: "day", Type: "text"}}},
		},
		Seed: map[string][]map[string]any{"items": {{"name": "Box"}, {"name": "Bag"}}, "visits": {{"day": "mon"}, {"day": "tue"}, {"day": "wed"}}},
		Scripts: map[string]string{"count": `function handle(req) {
  return {text: db.query('SELECT count(*) AS n FROM items')[0].n + ' ' + db.query('SELECT count(*) AS n FROM visits')[0].n};
}`},
		Routes: []appdef.Route{{Method: "GET", Path: "/count", Script: "count"}},
	}
	if res, err := p.ApplyChange(ctx, "t-seed", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	res, err := p.PublishWithoutSeed("t-seed", 0, []string{"visits"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(res.Migrations, ";"), "seeded visits") {
		t.Fatalf("migrations: %v", res.Migrations)
	}
	if got := do(t, p, "GET", "t-seed.renoxium.test", "/count", nil); got.body != "2 0" {
		t.Fatalf("live after first publish: %d %q", got.status, got.body)
	}
	// A later publish leaving items out keeps live's rows.
	def.Tables = append(def.Tables, appdef.Table{Name: "notes", Columns: []appdef.Column{{Name: "text", Type: "text"}}})
	if res, err := p.ApplyChange(ctx, "t-seed", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	if _, err := p.PublishWithoutSeed("t-seed", 0, []string{"items", "visits"}); err != nil {
		t.Fatal(err)
	}
	if got := do(t, p, "GET", "t-seed.renoxium.test", "/count", nil); got.body != "2 0" {
		t.Fatalf("live after second publish: %q", got.body)
	}
}
