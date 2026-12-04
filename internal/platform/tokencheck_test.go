package platform_test

import (
	"context"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// A page opened by a link with a token (/x/:token, sent to a buyer) has no
// row to render with until a visitor makes one. The check said "add seed
// rows to check it", which read as a failure and asked for made-up rows
// that would go live. It is a note now, with the test that does check it.
func TestTokenPageWithoutRowsIsANote(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "t-tok")
	def := &appdef.App{
		Tables:    []appdef.Table{{Name: "orders", Columns: []appdef.Column{{Name: "item", Type: "text"}, {Name: "token", Type: "text"}}}},
		Templates: map[string]string{"o": `<!doctype html><html><head></head><body>{{.o.item}}</body></html>`, "home": `<!doctype html><html><head></head><body>Home</body></html>`},
		Scripts: map[string]string{
			"o": `function handle(req) { const o = db.query("SELECT * FROM orders WHERE token = ?", req.params.token)[0]; if (!o) return {status: 404, text: "not found"}; return {template: "o", data: {o: o}} }`,
		},
		Routes: []appdef.Route{{Method: "GET", Path: "/", Template: "home"}, {Method: "GET", Path: "/x/:token", Script: "o"}},
	}
	res, err := p.ApplyChange(ctx, "t-tok", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	for _, c := range res.Checks {
		if c.Route != "GET /x/:token" {
			continue
		}
		if c.Error != "" || c.Status != 0 || !strings.Contains(c.Note, "no row to test with") || !strings.Contains(c.Note, "not an error") ||
			strings.Contains(c.Note, "add seed rows") {
			t.Fatalf("check: %+v", c)
		}
		return
	}
	t.Fatalf("no check for the token page: %+v", res.Checks)
}
