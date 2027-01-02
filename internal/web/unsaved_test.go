package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// Business data changed only in the preview's test data (change_preview_row)
// is reported by get_app, and publish makes no confirm link until it is
// saved in the definition or dropped on purpose. The rows stay in the
// preview's data across a change; once the seed rows hold their values,
// they are no longer reported.
func TestUnsavedPreviewChangesBlockPublish(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "sara@salon.ae")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	if _, errText := call(t, s, "create_app", map[string]any{"app": "sara-salon", "from_example": "booking-uae"}); errText != "" {
		t.Fatal(errText)
	}
	// A test booking is test data: nothing to report.
	if out, _ := call(t, s, "get_app_outline", map[string]any{"app": "sara-salon"}); out["unsaved_preview_changes"] != nil {
		t.Fatalf("fresh app: %v", out["unsaved_preview_changes"])
	}
	if _, errText := call(t, s, "change_preview_row", map[string]any{"app": "sara-salon", "action": "update", "table": "services", "id": 1, "test_only": true,
		"values": map[string]any{"name": "Keratin blow-dry"}}); errText != "" {
		t.Fatal(errText)
	}
	app, _ := call(t, s, "get_app", map[string]any{"app": "sara-salon"})
	if got := fmt.Sprint(app["unsaved_preview_changes"]); !strings.Contains(got, "services") || !strings.Contains(got, "name") || app["unsaved_note"] == nil {
		t.Fatalf("get_app: %v %v", app["unsaved_preview_changes"], app["unsaved_note"])
	}
	pub, errText := call(t, s, "publish", map[string]any{"app": "sara-salon"})
	if errText != "" || pub["confirm_url"] != nil || pub["unsaved_preview_changes"] == nil || !strings.Contains(fmt.Sprint(pub["note"]), "discard_preview_changes") {
		t.Fatalf("publish with unsaved rows: %v %s", pub, errText)
	}
	// The owner's confirm page warns too.
	resp, _ := c.Get(e.base + "/apps/sara-salon/publish?version=1")
	if page := read(t, resp); !strings.Contains(page, "Not in this version") || !strings.Contains(page, "Services (appointments) #1 (name changed)") {
		t.Fatalf("publish page: %s", page)
	}
	// A change that does not save them keeps them, and keeps blocking.
	version := int(app["version"].(float64))
	if out, errText := call(t, s, "edit_app", map[string]any{"app": "sara-salon", "base_version": version, "edits": []any{
		map[string]any{"target": "templates.css_extra", "old_text": "", "new_text": "<style>:root{--r:1}</style>"}}}); errText != "" || out["ok"] != true ||
		!strings.Contains(fmt.Sprint(out["preview_data"]), "1 rows changed only in the preview's test data") {
		t.Fatalf("edit: %v %s", out, errText)
	}
	if pub, _ := call(t, s, "publish", map[string]any{"app": "sara-salon"}); pub["confirm_url"] != nil {
		t.Fatalf("publish after an unrelated change: %v", pub)
	}
	// Saving the values in the seed rows clears it.
	parts, _ := call(t, s, "get_app_parts", map[string]any{"app": "sara-salon", "paths": []any{"seed.services"}})
	rows := parts["parts"].(map[string]any)["seed.services"].([]any)
	rows[0].(map[string]any)["name"] = "Keratin blow-dry"
	if out, errText := call(t, s, "patch_app", map[string]any{"app": "sara-salon", "base_version": version + 1, "seed": map[string]any{"services": rows}}); errText != "" || out["ok"] != true {
		t.Fatalf("patch: %v %s", out, errText)
	}
	if pub, _ := call(t, s, "publish", map[string]any{"app": "sara-salon"}); pub["confirm_url"] == nil {
		t.Fatalf("publish after saving: %v", pub)
	}
	// Dropping them on purpose works too.
	call(t, s, "change_preview_row", map[string]any{"app": "sara-salon", "action": "delete", "table": "staff", "id": 1, "test_only": true})
	if pub, _ := call(t, s, "publish", map[string]any{"app": "sara-salon"}); pub["confirm_url"] != nil {
		t.Fatalf("publish after a deleted staff row: %v", pub)
	}
	if pub, _ := call(t, s, "publish", map[string]any{"app": "sara-salon", "discard_preview_changes": true}); pub["confirm_url"] == nil {
		t.Fatalf("publish discarding: %v", pub)
	}
}

// The results that start building repeat the photo rule, which models
// follow better there than in the server instructions.
func TestBuildResultsSayNoWebImages(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "lina@shop.ae")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"get_example", map[string]any{}},
		{"get_example", map[string]any{"name": "tasks"}},
		{"create_app", map[string]any{"app": "lina-shop", "from_example": "store-uae"}},
		{"create_app", map[string]any{"app": "lina-empty"}},
	} {
		out, errText := call(t, s, tc.tool, tc.args)
		if errText != "" || !strings.Contains(fmt.Sprint(out["note"]), "do not search the web for images") {
			t.Errorf("%s %v: note %v %s", tc.tool, tc.args, out["note"], errText)
		}
	}
}

// After publishing, the admin panel shows live data again: neither the
// publish page nor the app's pages keep the "Preview data" banner.
func TestPublishLeavesPreviewData(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "rana@shop.ae")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	call(t, s, "create_app", map[string]any{"app": "rana-shop", "from_example": "store-uae"})
	c.Get(e.base + "/apps/rana-shop/data-stage?stage=preview&back=/apps/rana-shop")
	if resp, _ := c.Get(e.base + "/apps/rana-shop"); !strings.Contains(read(t, resp), "Preview data.") {
		t.Fatal("the switch did not show preview data")
	}
	pub, _ := call(t, s, "publish", map[string]any{"app": "rana-shop"})
	if resp, _ := c.Get(fmt.Sprint(pub["confirm_url"])); strings.Contains(read(t, resp), "Preview data.") {
		t.Fatal("the publish page shows the preview data banner")
	}
	e.confirmPublish(c, pub)
	if resp, _ := c.Get(e.base + "/apps/rana-shop"); strings.Contains(read(t, resp), "Preview data.") {
		t.Fatal("after publishing, the app still shows preview data")
	}
}

// The assistant's test order stays in the preview's data and made the
// owner's own test show "Order booked for tomorrow". submit_form says
// which rows a test added, the admin panel's preview data tags them, and
// clear_test_rows removes them and the test visitor, but not the owner's
// rows or the starting data.
func TestTestRowsAreMarkedAndCleared(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "omar@dist.ae")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	call(t, s, "create_app", map[string]any{"app": "omar-dist"})
	def := map[string]any{
		"tables":    []any{map[string]any{"name": "orders", "columns": []any{map[string]any{"name": "shop", "type": "text"}}}},
		"seed":      map[string]any{"orders": []any{map[string]any{"shop": "Starter row"}}},
		"templates": map[string]any{"home": "<p>{{len .orders}} orders</p>"},
		"scripts": map[string]any{
			"home":  `function handle(req) { return {template: "home", data: {orders: db.query("SELECT id FROM orders")}} }`,
			"order": `function handle(req) { db.exec("INSERT INTO orders (shop) VALUES (?)", req.form.shop); return {redirect: "/"} }`,
		},
		"routes": []any{map[string]any{"method": "GET", "path": "/", "script": "home"}, map[string]any{"method": "POST", "path": "/order", "script": "order"}},
	}
	if out, errText := call(t, s, "apply_change", map[string]any{"app": "omar-dist", "definition": def}); errText != "" || out["ok"] != true {
		t.Fatalf("apply: %v %s", out, errText)
	}
	v, _ := call(t, s, "create_test_visitor", map[string]any{"app": "omar-dist", "name": "Test Salesman"})
	out, errText := call(t, s, "submit_form", map[string]any{"app": "omar-dist", "path": "/order", "form": map[string]any{"shop": "Al Noor Grocery"}, "as_visitor": v["email"]})
	if errText != "" || fmt.Sprint(out["test_rows"]) != "[orders#2]" || !strings.Contains(fmt.Sprint(out["test_rows_note"]), "clear_test_rows") {
		t.Fatalf("submit_form: %v %s", out, errText)
	}
	// The owner's own order on the preview data is not a test row.
	c.Get(e.base + "/apps/omar-dist/data-stage?stage=preview&back=/apps/omar-dist/t/orders")
	if r, err := c.PostForm(e.base+"/apps/omar-dist/t/orders/new", url.Values{"csrf": {e.csrf(c, "/apps/omar-dist/t/orders/new")}, "shop": {"Owner's shop"}}); err != nil || r.StatusCode != http.StatusSeeOther {
		t.Fatalf("owner's row: %v %v", err, r)
	}
	resp, _ := c.Get(e.base + "/apps/omar-dist/t/orders")
	if page := read(t, resp); strings.Count(page, ">test</span>") != 1 {
		t.Fatalf("admin list should tag one test row: %s", page)
	}
	cleared, errText := call(t, s, "clear_test_rows", map[string]any{"app": "omar-dist"})
	if errText != "" || fmt.Sprint(cleared["removed"]) != "map[orders:1 rx_users:1]" {
		t.Fatalf("clear: %v %s", cleared, errText)
	}
	home, _ := call(t, s, "view_page", map[string]any{"app": "omar-dist", "path": "/"})
	if !strings.Contains(fmt.Sprint(home["body"]), "2 orders") {
		t.Fatalf("after clearing, the starting row and the owner's row stay: %v", home["body"])
	}
}

// view_page returns 8000 characters unless asked for more, so a long page
// does not fill a free plan chat; truncated says when it was cut.
func TestViewPageIsShortByDefault(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "hala@shop.ae")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	call(t, s, "create_app", map[string]any{"app": "hala-shop", "from_example": "store-uae"})
	page, _ := call(t, s, "view_page", map[string]any{"app": "hala-shop", "path": "/"})
	if body, _ := page["body"].(string); len(body) > 8000 || page["truncated"] != true {
		t.Fatalf("default: %d characters, truncated %v", len(body), page["truncated"])
	}
	more, _ := call(t, s, "view_page", map[string]any{"app": "hala-shop", "path": "/", "max_chars": 15000})
	if body, _ := more["body"].(string); len(body) <= 8000 || len(body) > 15000 {
		t.Fatalf("max_chars 15000: %d", len(body))
	}
}

// A change that drops working parts says so (barakah-distribution's v11
// lost the map and "Optimize route" while adding something else), get_app
// summarises what the newest version changed, and a definition written
// from scratch gets the photo note too.
func TestChangesListWhatTheyRemove(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "zaid@dist.ae")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	call(t, s, "create_app", map[string]any{"app": "zaid-dist"})
	route := `<div id="map"></div><p id="km"></p><button id="optimize" onclick="optimizeRoute()">Optimize route</button>
<form method="post" action="/my-route/visit"><button>Check in</button></form><script>function optimizeRoute() {} function drawMap() {}</script>`
	def := map[string]any{
		"templates": map[string]any{"route": route, "stock": "<p>stock</p>"},
		"routes": []any{map[string]any{"method": "GET", "path": "/my-route", "template": "route"},
			map[string]any{"method": "GET", "path": "/stock", "template": "stock"}},
	}
	out, errText := call(t, s, "apply_change", map[string]any{"app": "zaid-dist", "definition": def})
	if errText != "" || out["ok"] != true || !strings.Contains(fmt.Sprint(out["note"]), "do not search the web for images") {
		t.Fatalf("first version: %v %s", out, errText)
	}
	def["templates"] = map[string]any{"route": `<h1>Today's shops</h1><form method="post" action="/my-route/visit"><button>Check in</button></form>`}
	def["routes"] = []any{map[string]any{"method": "GET", "path": "/my-route", "template": "route"}}
	out, _ = call(t, s, "apply_change", map[string]any{"app": "zaid-dist", "definition": def})
	removed := fmt.Sprint(out["removed"])
	for _, want := range []string{"route GET /stock", "template stock", "element id km, map, optimize", "script function drawMap, optimizeRoute"} {
		if !strings.Contains(removed, want) {
			t.Errorf("removed lacks %q: %s", want, removed)
		}
	}
	if strings.Contains(removed, "/my-route/visit") {
		t.Errorf("a kept form is listed: %s", removed)
	}
	app, _ := call(t, s, "get_app_outline", map[string]any{"app": "zaid-dist"})
	last, _ := app["last_change"].(map[string]any)
	if last["version"] != float64(2) || !strings.Contains(fmt.Sprint(last["changed"]), "changed template route") || !strings.Contains(fmt.Sprint(last["removed"]), "route GET /stock") {
		t.Fatalf("last_change: %v", app["last_change"])
	}
}

// rayyan-distribution v11 moved routes only with change_preview_row and
// told the owner it was done. On a table with seed rows it is refused,
// pointing at seed rows, unless test_only says it is only a test; then the
// result says plainly that it is test data.
func TestChangePreviewRowOnSeedTables(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "rami@dist.ae")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	call(t, s, "create_app", map[string]any{"app": "rami-salon", "from_example": "booking-uae"})
	args := map[string]any{"app": "rami-salon", "action": "update", "table": "services", "id": 1, "values": map[string]any{"name": "Saturday route"}}
	if _, errText := call(t, s, "change_preview_row", args); !strings.Contains(errText, "seed rows") || !strings.Contains(errText, "test_only") {
		t.Fatalf("refusal: %q", errText)
	}
	args["test_only"] = true
	out, errText := call(t, s, "change_preview_row", args)
	if errText != "" || !strings.Contains(fmt.Sprint(out["note"]), "This is test data only") {
		t.Fatalf("test_only: %v %s", out, errText)
	}
}

// The owner approving shops had to type the salesman's number. A ref
// column shows a drop-down of the other table's rows by name, shows the
// name in the list, and refuses an id that is not one of them.
func TestRefColumnIsADropDownOfRows(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "huda@dist.ae")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	call(t, s, "create_app", map[string]any{"app": "huda-dist"})
	def := map[string]any{
		"tables": []any{
			map[string]any{"name": "salesmen", "columns": []any{map[string]any{"name": "phone", "type": "text"}, map[string]any{"name": "name", "type": "text"}}},
			map[string]any{"name": "shops", "columns": []any{map[string]any{"name": "shop", "type": "text"},
				map[string]any{"name": "salesman_id", "type": "integer", "label": "Salesman", "ref": "salesmen", "ref_label": "name"}}},
		},
		"seed": map[string]any{
			"salesmen": []any{map[string]any{"phone": "+971500000001", "name": "Omar"}, map[string]any{"phone": "+971500000002", "name": "Bilal"}},
			"shops":    []any{map[string]any{"shop": "Al Noor Grocery", "salesman_id": 2}},
		},
		"templates": map[string]any{"home": "<p>hi</p>"},
		"routes":    []any{map[string]any{"method": "GET", "path": "/", "template": "home"}},
	}
	if out, errText := call(t, s, "apply_change", map[string]any{"app": "huda-dist", "definition": def}); errText != "" || out["ok"] != true {
		t.Fatalf("apply: %v %s", out, errText)
	}
	bad := map[string]any{"tables": []any{map[string]any{"name": "x", "columns": []any{map[string]any{"name": "s", "type": "text", "ref": "salesmen"}}}},
		"templates": map[string]any{"home": "<p>hi</p>"}, "routes": []any{map[string]any{"method": "GET", "path": "/", "template": "home"}}}
	if out, _ := call(t, s, "apply_change", map[string]any{"app": "huda-dist", "definition": bad}); !strings.Contains(fmt.Sprint(out["problems"]), "ref is only for integer columns") {
		t.Fatalf("ref on text: %v", out["problems"])
	}
	c.Get(e.base + "/apps/huda-dist/data-stage?stage=preview&back=/apps/huda-dist/t/shops")
	resp, _ := c.Get(e.base + "/apps/huda-dist/t/shops/1")
	page := read(t, resp)
	if !strings.Contains(page, `<option value="2" selected>Bilal</option>`) || !strings.Contains(page, `<option value="1">Omar</option>`) {
		t.Fatalf("form: %s", page)
	}
	resp, _ = c.Get(e.base + "/apps/huda-dist/t/shops")
	if list := read(t, resp); !strings.Contains(list, "Bilal") {
		t.Fatalf("list does not show the name: %s", list)
	}
	r, _ := c.PostForm(e.base+"/apps/huda-dist/t/shops/1", url.Values{"csrf": {e.csrf(c, "/apps/huda-dist/t/shops/1")}, "shop": {"Al Noor Grocery"}, "salesman_id": {"9"}})
	if body := read(t, r); r.StatusCode != 422 || !strings.Contains(body, "choose one of the salesmen rows") {
		t.Fatalf("unknown id: %d", r.StatusCode)
	}
}

// Before going live, the owner sees what a stranger can open and which
// rows the live site starts with (made-up history would show here).
func TestPublishShowsPublicDataAndStartingRows(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "lama@dist.ae")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	call(t, s, "create_app", map[string]any{"app": "lama-dist"})
	def := map[string]any{
		"tables":  []any{map[string]any{"name": "route_visits", "columns": []any{map[string]any{"name": "shop", "type": "text"}}}},
		"seed":    map[string]any{"route_visits": []any{map[string]any{"shop": "A"}, map[string]any{"shop": "B"}, map[string]any{"shop": "C"}}},
		"scripts": map[string]any{"home": `function handle(req) { return {text: db.query("SELECT count(*) AS n FROM route_visits")[0].n + " visits"} }`},
		"routes":  []any{map[string]any{"method": "GET", "path": "/", "script": "home"}},
	}
	if out, errText := call(t, s, "apply_change", map[string]any{"app": "lama-dist", "definition": def}); errText != "" || out["ok"] != true {
		t.Fatalf("apply: %v %s", out, errText)
	}
	pub, _ := call(t, s, "publish", map[string]any{"app": "lama-dist"})
	if !strings.Contains(fmt.Sprint(pub["public_data"]), "route_visits") || fmt.Sprint(pub["starting_rows"]) != "map[route_visits:3]" {
		t.Fatalf("publish: %v", pub)
	}
	resp, _ := c.Get(fmt.Sprint(pub["confirm_url"]))
	page := read(t, resp)
	if !strings.Contains(page, "Anyone can see this without signing in:</strong> Route visits.") || !strings.Contains(page, "GET / (no sign-in) shows rows from route_visits") ||
		!strings.Contains(page, "<li>Route visits: 3 rows</li>") {
		t.Fatalf("publish page: %s", page)
	}
}

// The confirm page warned that made-up starting rows would go live but
// offered no way out: the owner can tick a table to publish it without its
// starting rows (the other tables keep theirs). A token page reached by
// its own link is listed as such, not as open to anyone.
func TestPublishWithoutStartingRows(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "nora@example.com")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	call(t, s, "create_app", map[string]any{"app": "nora-items"})
	def := map[string]any{
		"tables": []any{
			map[string]any{"name": "items", "columns": []any{map[string]any{"name": "name", "type": "text"}}},
			map[string]any{"name": "visits", "columns": []any{map[string]any{"name": "day", "type": "text"}}},
			map[string]any{"name": "orders", "columns": []any{map[string]any{"name": "token", "type": "text"}}},
		},
		"seed": map[string]any{"items": []any{map[string]any{"name": "Box"}},
			"visits": []any{map[string]any{"day": "mon"}, map[string]any{"day": "tue"}}},
		"scripts": map[string]any{
			"count": `function handle(req) { return {text: db.query("SELECT count(*) AS n FROM items")[0].n + " items " + db.query("SELECT count(*) AS n FROM visits")[0].n + " visits"} }`,
			"order": `function handle(req) { return {json: db.query("SELECT * FROM orders WHERE token = ?", req.params.token)} }`,
		},
		"routes": []any{
			map[string]any{"method": "GET", "path": "/", "script": "count"},
			map[string]any{"method": "GET", "path": "/orders/:token", "script": "order", "access": "token"},
		},
	}
	if out, errText := call(t, s, "apply_change", map[string]any{"app": "nora-items", "definition": def}); errText != "" || out["ok"] != true {
		t.Fatalf("apply: %v %s", out, errText)
	}
	pub, _ := call(t, s, "publish", map[string]any{"app": "nora-items"})
	if strings.Contains(fmt.Sprint(pub["public_data"]), "/orders/") || !strings.Contains(fmt.Sprint(pub["link_pages"]), "/orders/:token") {
		t.Fatalf("publish: %v", pub)
	}
	link, _ := pub["confirm_url"].(string)
	path := strings.TrimPrefix(link, e.base)
	resp, _ := c.Get(link)
	page := read(t, resp)
	if !strings.Contains(page, `name="skip_seed" value="visits"`) || !strings.Contains(page, `name="skip_seed" value="items"`) ||
		!strings.Contains(page, "GET /orders/:token (reached by link only) reads orders by :token") {
		t.Fatalf("publish page: %s", page)
	}
	r, err := c.PostForm(e.base+strings.Split(path, "?")[0], url.Values{"csrf": {e.csrf(c, path)}, "version": {fmt.Sprint(pub["version"])},
		"skip_seed": {"visits", "not_a_table"}})
	if err != nil {
		t.Fatal(err)
	}
	if body := read(t, r); r.StatusCode != 200 || !strings.Contains(body, "is live") {
		t.Fatalf("confirm: %d %s", r.StatusCode, body)
	}
	w := httptest.NewRecorder()
	e.p.ServeApp(w, httptest.NewRequest("GET", "http://nora-items.renoxium.test/", nil))
	if got := w.Body.String(); got != "1 items 0 visits" {
		t.Fatalf("live: %q", got)
	}
}

// The assistant cannot open the owner's admin form and said a number box
// was a drop-down. get_app_parts admin.<table> says how each field shows.
// The change result of a from-scratch app also says not to search the web
// for Renoxium documentation.
func TestAdminFormIsReadable(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "nada@dist.ae")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	call(t, s, "create_app", map[string]any{"app": "nada-dist"})
	def := map[string]any{
		"tables": []any{
			map[string]any{"name": "salesmen", "columns": []any{map[string]any{"name": "name", "type": "text"}}},
			map[string]any{"name": "prospects", "columns": []any{map[string]any{"name": "status", "type": "text", "options": []any{"new", "approved"}},
				map[string]any{"name": "salesman_no", "type": "integer", "label": "Salesman number"},
				map[string]any{"name": "salesman_id", "type": "integer", "label": "Salesman", "ref": "salesmen"}}},
		},
		"templates": map[string]any{"home": "<p>hi</p>"},
		"routes":    []any{map[string]any{"method": "GET", "path": "/", "template": "home"}},
	}
	out, _ := call(t, s, "apply_change", map[string]any{"app": "nada-dist", "definition": def})
	if !strings.Contains(fmt.Sprint(out["note"]), "Do not search the web for Renoxium") {
		t.Fatalf("note: %v", out["note"])
	}
	parts, errText := call(t, s, "get_app_parts", map[string]any{"app": "nada-dist", "paths": []any{"admin.prospects"}})
	got := fmt.Sprint(parts["parts"])
	for _, want := range []string{`status: "status", drop-down with the fixed choices new, approved`, `salesman_no: "Salesman number", number box`,
		`salesman_id: "Salesman", drop-down of the salesmen rows, by name`} {
		if !strings.Contains(got, want) {
			t.Errorf("admin form lacks %q: %s %s", want, got, errText)
		}
	}
}

// The tools the assistant calls anyway say when rows are changed only in
// the preview's data, so "it stays" is not said without looking.
func TestReadResultsMentionUnsavedChanges(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "sami@dist.ae")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	call(t, s, "create_app", map[string]any{"app": "sami-shop", "from_example": "store-uae"})
	if page, _ := call(t, s, "view_page", map[string]any{"app": "sami-shop", "path": "/"}); page["unsaved_preview_changes"] != nil {
		t.Fatalf("nothing unsaved yet: %v", page["unsaved_preview_changes"])
	}
	call(t, s, "change_preview_row", map[string]any{"app": "sami-shop", "action": "insert", "table": "products", "test_only": true,
		"values": map[string]any{"name": "Rose water", "price": 25, "active": 1, "stock": 3}})
	page, _ := call(t, s, "view_page", map[string]any{"app": "sami-shop", "path": "/"})
	logs, _ := call(t, s, "get_logs", map[string]any{"app": "sami-shop"})
	for name, out := range map[string]map[string]any{"view_page": page, "get_logs": logs} {
		if got := fmt.Sprint(out["unsaved_preview_changes"]); !strings.Contains(got, "products #") || !strings.Contains(got, "seed rows") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// noor-distribution: the owner added a product in the admin panel's
// preview data, and the assistant asked for its SKU, units and price twice,
// though the outline listed them. unsaved_note says to copy the values,
// and get_app_parts gives them with that table's seed.
func TestUnsavedValuesAreCopiedNotAskedFor(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "noor@example.com")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	if _, errText := call(t, s, "create_app", map[string]any{"app": "noor-copy", "from_example": "booking-uae"}); errText != "" {
		t.Fatal(errText)
	}
	if _, errText := call(t, s, "change_preview_row", map[string]any{"app": "noor-copy", "action": "update", "table": "services", "id": 1, "test_only": true,
		"values": map[string]any{"name": "Keratin blow-dry"}}); errText != "" {
		t.Fatal(errText)
	}
	const copy = "copy them from values into the seed as they are; do not ask the owner to type them again"
	out, _ := call(t, s, "get_app_outline", map[string]any{"app": "noor-copy"})
	if !strings.Contains(fmt.Sprint(out["unsaved_note"]), copy) {
		t.Fatalf("outline note: %v", out["unsaved_note"])
	}
	parts, errText := call(t, s, "get_app_parts", map[string]any{"app": "noor-copy", "paths": []any{"seed.services"}})
	if errText != "" || !strings.Contains(fmt.Sprint(parts["unsaved_note"]), copy) || !strings.Contains(fmt.Sprint(parts["unsaved_preview_changes"]), "Keratin blow-dry") {
		t.Fatalf("parts: %v %s", parts, errText)
	}
	// Another table's seed: nothing about services.
	if parts, _ := call(t, s, "get_app_parts", map[string]any{"app": "noor-copy", "paths": []any{"seed.staff"}}); parts["unsaved_preview_changes"] != nil {
		t.Fatalf("staff seed: %v", parts)
	}
}

// The one-line "Preview data" banner is printed only on the pages that show
// data (the overview, the tables and the visitors); settings pages such as the
// domain and the plan keep only the switch in the side menu.
func TestPreviewNoteOnlyOnDataPages(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "noor@shop.ae")
	s := e.mcpSession(e.connect(c, e.registerClient()).AccessToken)
	call(t, s, "create_app", map[string]any{"app": "noor-shop", "from_example": "store-uae"})
	c.Get(e.base + "/apps/noor-shop/data-stage?stage=preview&back=/apps/noor-shop")
	for _, path := range []string{"/apps/noor-shop", "/apps/noor-shop/t/products"} {
		resp, _ := c.Get(e.base + path)
		if page := read(t, resp); !strings.Contains(page, "Preview data.") || !strings.Contains(page, "Changes here do not affect your live site.") {
			t.Fatalf("%s should show the preview banner: %s", path, page)
		}
	}
	for _, path := range []string{"/apps/noor-shop/domain", "/apps/noor-shop/plan"} {
		resp, _ := c.Get(e.base + path)
		if page := read(t, resp); strings.Contains(page, "Preview data.") || !strings.Contains(page, "Back to live data") {
			t.Fatalf("%s should keep only the side menu switch: %s", path, page)
		}
	}
	c.Get(e.base + "/apps/noor-shop/data-stage?back=/apps/noor-shop")
	if resp, _ := c.Get(e.base + "/apps/noor-shop/t/products"); strings.Contains(read(t, resp), "Preview data.") {
		t.Fatal("back on live data, the table page still shows the preview banner")
	}
}

// In preview mode the overview counted the live rows ("Fridges: 0 rows")
// while the table page showed the preview's row. Both read the same stage.
func TestOverviewCountsPreviewRows(t *testing.T) {
	e := newEnv(t)
	c := e.browser()
	e.signup(c, "sami@cold.ae")
	e.publishDef(c, "sami-cold", &appdef.App{
		Tables:    []appdef.Table{{Name: "fridges", Columns: []appdef.Column{{Name: "name", Type: "text"}}}},
		Templates: map[string]string{"t": "fridges"},
		Routes:    []appdef.Route{{Method: "GET", Path: "/", Template: "t"}},
	})
	tile := func() string {
		resp, _ := c.Get(e.base + "/apps/sami-cold")
		page := read(t, resp)
		i := strings.Index(page, "<strong>Fridges</strong><span>")
		if i < 0 {
			t.Fatalf("no Fridges tile: %s", page)
		}
		rest := page[i+len("<strong>Fridges</strong><span>"):]
		return rest[:strings.Index(rest, "</span>")]
	}
	c.Get(e.base + "/apps/sami-cold/data-stage?stage=preview&back=/apps/sami-cold")
	if r, err := c.PostForm(e.base+"/apps/sami-cold/t/fridges/new", url.Values{"csrf": {e.csrf(c, "/apps/sami-cold/t/fridges/new")}, "name": {"Chest freezer"}}); err != nil || r.StatusCode != http.StatusSeeOther {
		t.Fatalf("preview row: %v %v", err, r)
	}
	if got := tile(); !strings.HasPrefix(got, "1 row") {
		t.Fatalf("preview overview shows %q, want 1 row", got)
	}
	c.Get(e.base + "/apps/sami-cold/data-stage?back=/apps/sami-cold")
	if got := tile(); !strings.HasPrefix(got, "0 rows") {
		t.Fatalf("live overview shows %q, want 0 rows", got)
	}
}
