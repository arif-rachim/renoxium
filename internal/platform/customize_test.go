package platform_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/examples"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/applog"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// One call makes a store with the business's own settings and products.
// Mistakes in the data are reported before an app is made.
func TestCreateCustomized(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	if _, _, err := p.CreateCustomized(ctx, "usr_test", "bad-shop", "store-uae", platform.Customize{
		Settings: map[string]any{"whatsap": "+971501234567"}}); err == nil || !strings.Contains(err.Error(), "whatsapp") {
		t.Fatalf("unknown settings column: %v", err)
	}
	if _, _, err := p.CreateCustomized(ctx, "usr_test", "bad-shop", "store-uae", platform.Customize{
		Rows: map[string][]map[string]any{"items": {{"name": "x"}}}}); err == nil || !strings.Contains(err.Error(), "products") {
		t.Fatalf("unknown table: %v", err)
	}
	if apps, _ := p.Apps("usr_test"); len(apps) != 0 {
		t.Fatalf("a refused call made an app: %v", apps)
	}

	_, res, err := p.CreateCustomized(ctx, "usr_test", "oud-house", "store-uae", platform.Customize{
		Business: "Oud House",
		Settings: map[string]any{"whatsapp": "+971501234567", "delivery_fee": 20},
		Rows: map[string][]map[string]any{"products": {
			{"name": "Royal Oud", "price": 250, "active": 1, "stock": 5},
			{"name": "Amber Musk", "price": 120, "active": 1, "stock": 9},
		}},
	})
	if err != nil || !res.OK {
		t.Fatalf("create: %v %+v", err, res)
	}
	home, err := p.TestRequest(ctx, "oud-house", platform.TestRequestInput{Path: "/"})
	if err != nil || home.Status != 200 {
		t.Fatalf("home: %v %d", err, home.Status)
	}
	for _, want := range []string{"Oud House", "Royal Oud", "Amber Musk"} {
		if !strings.Contains(home.Body, want) {
			t.Errorf("home page lacks %q", want)
		}
	}
}

// A page whose browser script calls another site passes every check, but
// visitors see nothing: the save says so, and names the way that works.
func TestBrowserFetchWarning(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "gold")
	def := catalog(t)
	def.Templates["rates"] = `<!doctype html><p id="g"></p><script>fetch("https://api.goldprice.example/v1/aed").then(r => r.json()).then(d => g.textContent = d.price)</script>
<script>fetch("/api/products")</script>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/rates", Template: "rates"})
	res, err := p.ApplyChange(ctx, "gold", def)
	if err != nil || !res.OK {
		t.Fatal(err, res)
	}
	got := strings.Join(res.Warnings, " ")
	if len(res.Warnings) != 1 || !strings.Contains(got, "api.goldprice.example") || !strings.Contains(got, "http.fetch") ||
		!strings.Contains(got, "not in the app's hosts") || !strings.Contains(got, "may fail") || strings.Contains(got, "see nothing") {
		t.Fatalf("warnings: %q", res.Warnings)
	}
	// Declared, the host is not called undeclared; the warning stays (it is still unchecked).
	def.Hosts = []appdef.Host{{Host: "api.goldprice.example", Purpose: "gold price"}}
	if res, _ := p.ApplyChange(ctx, "gold", def); len(res.Warnings) != 1 || strings.Contains(res.Warnings[0], "not in the app's hosts") {
		t.Fatalf("declared host: %q", res.Warnings)
	}
	// The finished examples call no other site from the browser.
	for i, ex := range []string{"store-uae", "booking-uae", "home-service-uae", "reservation-uae", "quote-portal-uae", "listings-uae", "clinic-queue-uae"} {
		_, res, err := p.CreateFromExample(ctx, "usr_test", "ex-"+string(rune('a'+i))+"-app", ex)
		if err != nil || len(res.Warnings) > 0 {
			t.Errorf("%s: %v %q", ex, err, res.Warnings)
		}
	}
}

// A section written into a template no page renders is reported:
// souq-al-oud's gold price went into store-uae's home_boutique, which the
// home page includes only with the boutique theme on. Templates the change
// did not touch, and edits to rendered ones, are not reported.
func TestUnusedEditedTemplateWarning(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	_, res, err := p.CreateCustomized(ctx, "usr_test", "oud", "store-uae", platform.Customize{Settings: map[string]any{"font": "modern"}})
	if err != nil || len(res.Warnings) > 0 {
		t.Fatalf("create: %v %q", err, res.Warnings)
	}
	def, _, _ := p.Definition("oud", 0)
	def.Templates["home_boutique"] += "<section>Gold today</section>"
	def.Templates["home"] += "<!-- edited -->"
	res, err = p.ApplyChange(ctx, "oud", def)
	if err != nil || !res.OK || len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "templates.home_boutique") ||
		!strings.Contains(res.Warnings[0], "none of the checked pages rendered it") {
		t.Fatalf("edit of home_boutique: %v %q", err, res.Warnings)
	}
	def.Templates["gold_box"] = "<section>Gold</section>"
	res, _ = p.ApplyChange(ctx, "oud", def)
	if got := strings.Join(res.Warnings, " "); !strings.Contains(got, "templates.gold_box") || !strings.Contains(got, "no page renders it") ||
		strings.Contains(got, "home_boutique") {
		t.Fatalf("new unused template: %q", res.Warnings)
	}
}

// An app made for a business from any example keeps none of the example
// business's legal name, address or contacts: not in its definition, not on
// its home page. What else is still the example's is reported.
func TestCreateForBusinessLeavesNoExampleIdentity(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	identity := regexp.MustCompile(`^(legal_name|address|whatsapp|phone|email|licence|bank_details|office_reg_value)(_ar)?$`)
	n := 0
	for _, e := range examples.All() {
		def, _ := appdef.Parse(e.JSON)
		if def == nil || def.Brand == nil || len(def.Seed[def.Brand.Table]) == 0 {
			continue
		}
		var values []string
		for k, v := range def.Seed[def.Brand.Table][0] {
			if s, ok := v.(string); ok && len(s) > 5 && identity.MatchString(k) {
				values = append(values, s)
			}
		}
		if len(values) == 0 {
			t.Fatalf("%s: no identity values to look for", e.Name)
		}
		n++
		app := fmt.Sprintf("biz-%d-app", n)
		_, res, left, err := p.CreateForBusiness(ctx, "usr_test", app, e.Name, platform.Customize{Business: "Test Biz", ForBusiness: true})
		if err != nil || !res.OK {
			t.Fatalf("%s: %v %+v", e.Name, err, res.Problems)
		}
		for _, c := range res.Checks {
			if c.Error != "" || c.Status >= 500 {
				t.Errorf("%s: %s fails without the example's contacts: %d %s", e.Name, c.Route, c.Status, c.Error)
			}
		}
		got, _, _ := p.Definition(app, 0)
		raw, _ := json.Marshal(got.Seed) // column help may show a made-up example of the format
		home, _ := p.TestRequest(ctx, app, platform.TestRequestInput{Path: "/"})
		for _, v := range values {
			if strings.Contains(string(raw), v) || strings.Contains(home.Body, v) {
				t.Errorf("%s: still has the example's %q", e.Name, v)
			}
		}
		if len(left.Cleared) == 0 || len(left.Kept) == 0 {
			t.Errorf("%s: leftovers %+v", e.Name, left)
		}
		if !strings.Contains(home.Body, "Test Biz") {
			t.Errorf("%s: home page lacks the business name", e.Name)
		}
	}
	if n < 7 {
		t.Fatalf("only %d examples have a settings row", n)
	}
}

// Empty placeholder rows in the starting data are reported (salma's four
// blank, inactive services); the examples have none.
func TestEmptySeedRowsWarning(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "blank")
	def := catalog(t)
	def.Seed["products"] = append(def.Seed["products"], map[string]any{"name": "", "price_aed": 0}, map[string]any{"name": " ", "price_aed": 0})
	res, err := p.ApplyChange(ctx, "blank", def)
	if err != nil || !res.OK || !strings.Contains(strings.Join(res.Warnings, " "), "seed.products: row") {
		t.Fatalf("warnings: %v %q %q", err, res.Warnings, res.Problems)
	}
	for _, e := range examples.All() {
		d, _ := appdef.Parse(e.JSON)
		if w := emptySeedWarningsOf(d); len(w) > 0 {
			t.Errorf("%s: %q", e.Name, w)
		}
	}
}

// emptySeedWarningsOf is ApplyChange's empty-row warning for a definition.
func emptySeedWarningsOf(d *appdef.App) []string { return platform.EmptySeedWarnings(d) }

// Whole numbers from rows are int64: {{printf "%.2f" .n}} printed
// %!f(int64=34) on barakah-distribution's stock plan. printf now takes any
// number for a number verb, and a mismatch that still reaches a page is
// reported by the checks.
func TestPrintfTakesAnyNumber(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "stock")
	def := catalog(t)
	def.Scripts["plan"] = `function handle(req) { return {template: "plan", data: {n: 34, f: 2.5, s: "7", word: "abc"}} }`
	def.Templates["plan"] = `<p>{{printf "%.2f" .n}}|{{printf "%d" .f}}|{{printf "%.1f" .s}}|{{printf "%d%%" .n}}</p>`
	def.Templates["oops"] = `<p>{{printf "%d" .word}}</p>`
	def.Scripts["oops"] = `function handle(req) { return {template: "oops", data: {word: "abc"}} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/plan", Script: "plan"}, appdef.Route{Method: "GET", Path: "/oops", Script: "oops"})
	res, err := p.ApplyChange(ctx, "stock", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	page, _ := p.TestRequest(ctx, "stock", platform.TestRequestInput{Path: "/plan"})
	if !strings.Contains(page.Body, "<p>34.00|3|7.0|34%</p>") {
		t.Fatalf("plan: %s", page.Body)
	}
	var found bool
	for _, c := range res.Checks {
		if c.Route == "GET /oops" && strings.Contains(strings.Join(c.Warnings, " "), "a number did not format") {
			found = true
		}
		if c.Route == "GET /plan" && len(c.Warnings) > 0 {
			t.Errorf("plan warnings: %q", c.Warnings)
		}
	}
	if !found {
		t.Fatalf("checks: %+v", res.Checks)
	}
}

// "Save order" got a bare 400 and the page showed nothing; nobody could
// tell why. On the preview, the log line of a 4xx or 5xx the app's script
// gave says the route, the script and what it answered, and submit_form
// returns the same reason.
func TestFailedAnswersSayWhy(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "orders")
	def := catalog(t)
	def.Scripts["order"] = `function handle(req) { if (!req.form.qty) return {status: 400, json: {error: "qty is required"}}; return {status: 422, text: ""} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "POST", Path: "/my-route/order", Script: "order"})
	if res, err := p.ApplyChange(ctx, "orders", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	r, err := p.TestRequest(ctx, "orders", platform.TestRequestInput{Method: "POST", Path: "/my-route/order", Form: map[string]string{"shop": "1"}})
	if err != nil || r.Status != 400 || !strings.Contains(r.Reason, "route POST /my-route/order, script order") || !strings.Contains(r.Reason, "qty is required") {
		t.Fatalf("400: %v %+v", err, r.Reason)
	}
	r, _ = p.TestRequest(ctx, "orders", platform.TestRequestInput{Method: "POST", Path: "/my-route/order", Form: map[string]string{"qty": "2"}})
	if r.Status != 422 || !strings.Contains(r.Reason, "empty body") {
		t.Fatalf("422: %+v", r.Reason)
	}
	events, _ := p.Logs("orders", applog.Filter{Stage: platform.Preview})
	var logged bool
	for _, e := range events {
		logged = logged || strings.Contains(e.Message, "POST /my-route/order -> 400") && strings.Contains(e.Message, "qty is required")
	}
	if !logged {
		t.Fatal("get_logs does not say why the order failed")
	}
}

// Logs are in UTC, and an assistant reported 20:01 UTC as UAE time. Every
// event also carries the time in the app's time zone, with its offset.
func TestLogsHaveLocalTime(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "clock")
	if res, err := p.ApplyChange(ctx, "clock", catalog(t)); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	r, _ := p.TestRequest(ctx, "clock", platform.TestRequestInput{Path: "/"})
	if len(r.Logs) == 0 || !strings.HasSuffix(r.Logs[0].LocalTime, "+04:00 Asia/Dubai") || !strings.HasSuffix(r.Logs[0].Time, "Z") {
		t.Fatalf("test request log: %+v", r.Logs)
	}
	events, _ := p.Logs("clock", applog.Filter{})
	utc, _ := time.Parse(time.RFC3339Nano, events[0].Time)
	if want := utc.In(time.FixedZone("", 4*3600)).Format("2006-01-02 15:04:05") + " +04:00 Asia/Dubai"; events[0].LocalTime != want {
		t.Fatalf("local_time %q, want %q", events[0].LocalTime, want)
	}
}

// rayyan-distribution's order form was multipart (it had a file input):
// req.form was empty, the script read shop_id as 0 and answered 403. Its
// text fields now reach the script, files are dropped with a warning in
// the log, the checks flag the form, and submit_form {from_page} sends the
// page's own form (hidden shop_id, selected option, multipart) as a
// browser does.
func TestMultipartFormsReachScripts(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "rayyan")
	def := catalog(t)
	def.Templates["order"] = `<!doctype html><form method="post" action="/order" enctype="multipart/form-data">
<input type="hidden" name="shop_id" value="{{.query.shop}}"><select name="product"><option value="1">Water</option><option value="2" selected>Juice</option></select>
<input name="qty" value="1"><input type="checkbox" name="urgent" value="yes"><input type="file" name="shelf_photo"><button>Save order</button></form>`
	def.Scripts["save"] = `function handle(req) { if (!Number(req.form.shop_id)) return {status: 403, text: "This shop is not assigned to you today"};
	  return {text: "order " + req.form.shop_id + " " + req.form.product + " x" + req.form.qty + " urgent=" + (req.form.urgent || "no")} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/order-form", Template: "order"}, appdef.Route{Method: "POST", Path: "/order", Script: "save"})
	res, err := p.ApplyChange(ctx, "rayyan", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	var flagged []string
	for _, c := range res.Checks {
		if c.Route == "GET /order-form" {
			flagged = c.Warnings
		}
	}
	if got := strings.Join(flagged, " "); !strings.Contains(got, `multipart/form-data`) || !strings.Contains(got, `"shelf_photo" has no data-rx-upload`) {
		t.Fatalf("checks: %q", flagged)
	}

	// A browser's multipart post: text fields reach the script.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("shop_id", "2")
	mw.WriteField("product", "1")
	mw.WriteField("qty", "4")
	fw, _ := mw.CreateFormFile("shelf_photo", "shelf.jpg")
	fw.Write([]byte("not really a photo"))
	mw.Close()
	r := httptest.NewRequest("POST", "http://rayyan--preview.renoxium.test/order", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("Origin", "https://rayyan--preview.renoxium.test")
	w := httptest.NewRecorder()
	p.ServeApp(w, r)
	if w.Code != 200 || w.Body.String() != "order 2 1 x4 urgent=no" {
		t.Fatalf("multipart post: %d %s", w.Code, w.Body.String())
	}
	events, _ := p.Logs("rayyan", applog.Filter{Stage: platform.Preview})
	var warned bool
	for _, e := range events {
		warned = warned || strings.Contains(e.Message, "a form sent a file to POST /order (field shelf_photo)")
	}
	if !warned {
		t.Fatal("no warning about the dropped file")
	}

	// The page's own form, as a browser sends it.
	sent, err := p.TestRequest(ctx, "rayyan", platform.TestRequestInput{Method: "POST", Path: "/order", FromPage: "/order-form?shop=7", Form: map[string]string{"qty": "3"}})
	if err != nil || sent.Body != "order 7 2 x3 urgent=no" || !strings.Contains(sent.SentAs, "through the form on /order-form") || !strings.Contains(sent.SentAs, "shelf_photo") {
		t.Fatalf("from_page: %v %q %q", err, sent.Body, sent.SentAs)
	}
	if _, err := p.TestRequest(ctx, "rayyan", platform.TestRequestInput{Method: "POST", Path: "/order", FromPage: "/order-form?shop=7", Form: map[string]string{"shop": "9"}}); err == nil || !strings.Contains(err.Error(), "shop_id, product, qty") {
		t.Fatalf("unknown field: %v", err)
	}
	direct, _ := p.TestRequest(ctx, "rayyan", platform.TestRequestInput{Method: "POST", Path: "/order", Form: map[string]string{"shop_id": "1"}})
	if !strings.Contains(direct.SentAs, "sent directly") {
		t.Fatalf("direct: %q", direct.SentAs)
	}
}

// Omar, the owner testing as a salesman, checked in on the preview; every
// change wiped it and the assistant once called it "preserved". Rows a
// person adds through the preview's own pages are carried into the
// rebuilt preview data, the change says so, and says when they are gone;
// the assistant's test rows are not carried.
func TestOwnersPreviewRowsSurviveChanges(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "omar")
	def := catalog(t)
	def.Tables = append(def.Tables, appdef.Table{Name: "visits", Columns: []appdef.Column{{Name: "shop", Type: "text"}}})
	def.Scripts["checkin"] = `function handle(req) { db.exec("INSERT INTO visits (shop) VALUES (?)", req.form.shop); return {text: "ok"} }`
	def.Scripts["visits"] = `function handle(req) { return {text: db.query("SELECT shop FROM visits ORDER BY id").map(r => r.shop).join(",")} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/visits", Script: "visits"}, appdef.Route{Method: "POST", Path: "/check-in", Script: "checkin"})
	if res, err := p.ApplyChange(ctx, "omar", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	host := "omar--preview.renoxium.test"
	if r := do(t, p, "POST", host, "/check-in", url.Values{"shop": {"Al Noor Grocery"}}); r.status != 200 {
		t.Fatalf("owner's check-in: %d %s", r.status, r.body)
	}
	if r, _ := p.TestRequest(ctx, "omar", platform.TestRequestInput{Method: "POST", Path: "/check-in", Form: map[string]string{"shop": "Test shop"}}); r.Status != 200 {
		t.Fatalf("test check-in: %d", r.Status)
	}
	def.Scripts["checkin"] += "\n// v2"
	res, err := p.ApplyChange(ctx, "omar", def)
	if err != nil || !res.OK || !strings.Contains(res.PreviewData, "Kept 1 rows people added while testing on the preview (visits 1)") ||
		!strings.Contains(res.PreviewData, "The 1 test rows of your tests are gone") {
		t.Fatalf("change: %v %q", err, res.PreviewData)
	}
	if r, _ := p.TestRequest(ctx, "omar", platform.TestRequestInput{Path: "/visits"}); r.Body != "Al Noor Grocery" {
		t.Fatalf("visits after the change: %q", r.Body)
	}
	// A change that drops the table says the row is gone.
	def.Tables = def.Tables[:len(def.Tables)-1]
	delete(def.Scripts, "checkin")
	delete(def.Scripts, "visits")
	def.Routes = def.Routes[:len(def.Routes)-2]
	res, _ = p.ApplyChange(ctx, "omar", def)
	if !strings.Contains(res.PreviewData, "Gone: 1 rows people added while testing") || !strings.Contains(res.PreviewData, "visits#1") {
		t.Fatalf("dropped table: %q", res.PreviewData)
	}
}

// A test order took 2 cartons off warehouse_stock; clear_test_rows removed
// the order but left 418 instead of 420. It now puts rows a test changed
// back as they were, unless they changed again since, which it reports.
func TestClearTestRowsRestoresWhatTestsChanged(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "stock")
	def := catalog(t)
	def.Tables = append(def.Tables,
		appdef.Table{Name: "warehouse_stock", Columns: []appdef.Column{{Name: "item", Type: "text"}, {Name: "cartons", Type: "integer"}}},
		appdef.Table{Name: "sales", Columns: []appdef.Column{{Name: "item", Type: "text"}, {Name: "qty", Type: "integer"}}})
	def.Seed["warehouse_stock"] = []map[string]any{{"item": "Water", "cartons": 420}, {"item": "Juice", "cartons": 80}}
	def.Scripts["sell"] = `function handle(req) { const q = Number(req.form.qty);
	  db.exec("INSERT INTO sales (item, qty) VALUES (?, ?)", req.form.item, q);
	  db.exec("UPDATE warehouse_stock SET cartons = cartons - ? WHERE item = ?", q, req.form.item); return {text: "ok"} }`
	def.Scripts["stock"] = `function handle(req) { return {text: db.query("SELECT item, cartons FROM warehouse_stock ORDER BY id").map(r => r.item + "=" + r.cartons).join(",") + " sales=" + db.query("SELECT count(*) AS n FROM sales")[0].n} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "POST", Path: "/sell", Script: "sell"}, appdef.Route{Method: "GET", Path: "/stock", Script: "stock"})
	if res, err := p.ApplyChange(ctx, "stock", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	stock := func() string {
		r, _ := p.TestRequest(ctx, "stock", platform.TestRequestInput{Path: "/stock"})
		return r.Body
	}
	p.TestRequest(ctx, "stock", platform.TestRequestInput{Method: "POST", Path: "/sell", Form: map[string]string{"item": "Water", "qty": "2"}})
	p.TestRequest(ctx, "stock", platform.TestRequestInput{Method: "POST", Path: "/sell", Form: map[string]string{"item": "Juice", "qty": "5"}})
	if got := stock(); got != "Water=418,Juice=75 sales=2" {
		t.Fatalf("after the test orders: %s", got)
	}
	// Someone changes the juice row after the test: it is not overwritten.
	if _, err := p.TestRequest(ctx, "stock", platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "warehouse_stock", ID: 2,
		Values: map[string]any{"item": "Juice", "cartons": 60}}}); err != nil {
		t.Fatal(err)
	}
	// A row added with change_preview_row (the owner's made-up history, in
	// noor-distribution) is not a test row.
	if _, err := p.TestRequest(ctx, "stock", platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "insert", Table: "sales",
		Values: map[string]any{"item": "Water", "qty": 40}}}); err != nil {
		t.Fatal(err)
	}
	out, err := p.ClearTestRows(ctx, "stock")
	if err != nil || out.Restored["warehouse_stock"] != 1 || len(out.NotRestored) != 1 || !strings.Contains(out.NotRestored[0], "warehouse_stock#2 (changed again") {
		t.Fatalf("clear: %v %+v", err, out)
	}
	// It says, per table, what it removed and which tool wrote it.
	if got := strings.Join(out.RemovedBy, "; "); got != "sales: 2 by submit_form" || !strings.Contains(out.Note, "rows added with change_preview_row are not removed") {
		t.Fatalf("removed_by: %q, note %q", got, out.Note)
	}
	if got := stock(); got != "Water=420,Juice=60 sales=1" {
		t.Fatalf("after clearing: %s", got)
	}
	// change_preview_row is logged as the assistant's change.
	events, _ := p.Logs("stock", applog.Filter{Stage: platform.Preview})
	var byAssistant bool
	for _, e := range events {
		byAssistant = byAssistant || strings.Contains(e.Message, "assistant@renoxium.test changed warehouse_stock #2")
	}
	if !byAssistant {
		t.Fatal("change_preview_row is not logged as the assistant's")
	}
}

// patch_app dropped new labels of existing columns without a word, and the
// assistant told the owner they were relabelled. Labels, help and options
// of existing columns now apply; a type or constraint change, which the
// data cannot follow, is kept as it was and said in warnings.
func TestPatchChangesExistingColumns(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "labels")
	if res, err := p.ApplyChange(ctx, "labels", catalog(t)); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	res, err := p.ApplyPatch(ctx, "labels", platform.Patch{Tables: []appdef.Table{{Name: "orders", Columns: []appdef.Column{
		{Name: "product_id", Type: "integer", Label: "Legacy salesman number - DO NOT USE", Help: "Kept for old rows"}}}}})
	if err != nil || !res.OK || len(res.Warnings) != 0 {
		t.Fatalf("label patch: %v %+v %q", err, res.Problems, res.Warnings)
	}
	def, _, _ := p.Definition("labels", 0)
	var got appdef.Column
	for _, tb := range def.Tables {
		for _, c := range tb.Columns {
			if tb.Name == "orders" && c.Name == "product_id" {
				got = c
			}
		}
	}
	if got.Label != "Legacy salesman number - DO NOT USE" || got.Help != "Kept for old rows" || got.Type != "integer" {
		t.Fatalf("column after the patch: %+v", got)
	}
	res, _ = p.ApplyPatch(ctx, "labels", platform.Patch{Tables: []appdef.Table{{Name: "orders", Columns: []appdef.Column{
		{Name: "product_id", Type: "text", Required: true}}}}})
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "column orders.product_id: type integer -> text") {
		t.Fatalf("type change: %q", res.Warnings)
	}
	def, _, _ = p.Definition("labels", 0)
	for _, tb := range def.Tables {
		for _, c := range tb.Columns {
			if tb.Name == "orders" && c.Name == "product_id" && c.Type != "integer" {
				t.Fatal("the stored definition took the type change")
			}
		}
	}
}

// rayyan-distribution's public home page showed stock, shops and deliveries
// to anyone, and nothing pointed it out. A change lists the pages a
// signed-out visitor can open that read tables (through lib functions too);
// pages behind sign-in are not listed.
func TestPublicDataIsListed(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "pub")
	def := catalog(t)
	def.Tables = append(def.Tables, appdef.Table{Name: "warehouse_stock", Columns: []appdef.Column{{Name: "cartons", Type: "integer"}}})
	def.Lib = map[string]string{"stock": "function stockLeft() { return db.query(\"SELECT sum(cartons) AS n FROM warehouse_stock\")[0].n }"}
	def.Scripts["dash"] = `function handle(req) { return {text: "stock " + stockLeft() + " " + db.query("SELECT count(*) AS n FROM orders o JOIN products p ON p.id = o.product_id")[0].n} }`
	def.Scripts["mine"] = `function handle(req) { return {json: db.query("SELECT * FROM orders")} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/dash", Script: "dash"}, appdef.Route{Method: "GET", Path: "/mine", Script: "mine", Auth: "user"})
	res, err := p.ApplyChange(ctx, "pub", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	var dash, mine bool
	for _, r := range res.PublicData {
		if r.Route == "GET /dash" && strings.Join(r.Tables, ",") == "orders,products,warehouse_stock" {
			dash = true
		}
		mine = mine || r.Route == "GET /mine"
	}
	if !dash || mine || res.PublicDataNote == "" {
		t.Fatalf("public data: %+v", res.PublicData)
	}
	// Starting rows on a first publish.
	if rows := p.StartingRows("pub", 0); rows["products"] == 0 {
		t.Fatalf("starting rows: %v", rows)
	}
}

// An approval in the admin panel's preview data whose on_admin_change made
// rows is not carried over a change (it is the owner's business data, which
// belongs in seed rows): the change says those rows are gone too.
func TestPreviewDataSaysAdminHookRowsGo(t *testing.T) {
	c := platform.PreviewCarry{UnsavedEdits: 1}
	if s := c.Sentence(); !strings.Contains(s, "any rows their on_admin_change made") {
		t.Fatalf("sentence: %s", s)
	}
}

// The owner ordered as Yusuf (warehouse water 420 -> 410); the next change
// kept the order but reset the stock to 420, and the assistant set it back
// by hand. The owner's change to the seed row is applied again, and when
// it no longer fits, the change result says the row went back.
func TestOwnersChangesToSeedRowsSurvive(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "yusuf")
	def := catalog(t)
	def.Tables = append(def.Tables,
		appdef.Table{Name: "warehouse_stock", Columns: []appdef.Column{{Name: "item", Type: "text"}, {Name: "cartons", Type: "integer"}}},
		appdef.Table{Name: "sales", Columns: []appdef.Column{{Name: "item", Type: "text"}, {Name: "qty", Type: "integer"}}})
	def.Seed["warehouse_stock"] = []map[string]any{{"item": "Water", "cartons": 420}}
	def.Scripts["sell"] = `function handle(req) { const q = Number(req.form.qty);
	  db.exec("INSERT INTO sales (item, qty) VALUES (?, ?)", req.form.item, q);
	  db.exec("UPDATE warehouse_stock SET cartons = cartons - ? WHERE item = ?", q, req.form.item); return {text: "ok"} }`
	def.Scripts["stock"] = `function handle(req) { return {text: db.query("SELECT cartons FROM warehouse_stock")[0].cartons + " " + db.query("SELECT count(*) AS n FROM sales")[0].n} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "POST", Path: "/sell", Script: "sell"}, appdef.Route{Method: "GET", Path: "/stock", Script: "stock"})
	if res, err := p.ApplyChange(ctx, "yusuf", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	if r := do(t, p, "POST", "yusuf--preview.renoxium.test", "/sell", url.Values{"item": {"Water"}, "qty": {"10"}}); r.status != 200 {
		t.Fatalf("owner's order: %d", r.status)
	}
	stock := func() string {
		r, _ := p.TestRequest(ctx, "yusuf", platform.TestRequestInput{Path: "/stock"})
		return r.Body
	}
	def.Scripts["sell"] += "\n// v2"
	res, _ := p.ApplyChange(ctx, "yusuf", def)
	if got := stock(); got != "410 1" || !strings.Contains(res.PreviewData, "Kept 1 changes people made on the preview to existing rows (warehouse_stock 1)") {
		t.Fatalf("after a change: %s %q", got, res.PreviewData)
	}
	// The seed now starts from another value: the change no longer fits, and it is said.
	def.Seed["warehouse_stock"] = []map[string]any{{"item": "Water", "cartons": 500}}
	res, _ = p.ApplyChange(ctx, "yusuf", def)
	if got := stock(); got != "500 1" || !strings.Contains(res.PreviewData, "warehouse_stock#1 (cartons: the owner had changed it from 420 to 410)") {
		t.Fatalf("seed changed: %s %q", got, res.PreviewData)
	}
}

// The owner added a product in the admin panel's preview data; the
// assistant saw only its field names and asked the owner to type the SKU
// and price again. Unsaved preview changes carry the values.
func TestUnsavedChangesCarryValues(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "vals")
	if res, err := p.ApplyChange(ctx, "vals", catalog(t)); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	long := strings.Repeat("Crisp, cold and from a spring. ", 20)
	if _, err := p.TestRequest(ctx, "vals", platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "insert", Table: "products",
		Values: map[string]any{"name": "Mai Dubai 24x500ml", "price_aed": 18.5, "description": long}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.TestRequest(ctx, "vals", platform.TestRequestInput{Admin: &platform.TestAdminInput{Action: "update", Table: "products", ID: 1,
		Values: map[string]any{"price_aed": 99}}}); err != nil {
		t.Fatal(err)
	}
	var added, changed platform.PreviewEdit
	for _, e := range p.UnsavedPreviewChanges("vals") {
		if e.Action == "insert" {
			added = e
		} else {
			changed = e
		}
	}
	desc, _ := added.Values["description"].(string)
	if added.Values["name"] != "Mai Dubai 24x500ml" || fmt.Sprint(added.Values["price_aed"]) != "18.5" || len([]rune(desc)) != 203 {
		t.Fatalf("insert values: %+v", added.Values)
	}
	if fmt.Sprint(changed.Values) != "map[price_aed:99]" {
		t.Fatalf("update values: %+v", changed.Values)
	}
}

// sahra-trading v1 set brand to the shops table: the sign-in page said "Al
// Reef Grocery", the first shop. A brand table with more than one row is
// warned about; the examples' settings rows are not.
func TestBrandOnAListIsWarned(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "brand")
	def := catalog(t)
	def.Brand = &appdef.Brand{Table: "products", Name: "name"}
	res, err := p.ApplyChange(ctx, "brand", def)
	if err != nil || !res.OK || !strings.Contains(strings.Join(res.Warnings, " "), "brand reads the first row of products") {
		t.Fatalf("warnings: %v %q %q", err, res.Warnings, res.Problems)
	}
	if _, res, _ := p.CreateFromExample(ctx, "usr_test", "brand-ok", "store-uae"); strings.Contains(strings.Join(res.Warnings, " "), "brand reads") {
		t.Fatalf("example warned: %q", res.Warnings)
	}
}

// v18 of waha-distribution rewrote My route to add stock counting and
// silently dropped the map, Check out and the phone's GPS. A change lists,
// per template, the forms, buttons, links, maps and browser APIs it
// removed; a change that only adds lists none.
func TestRemovedFeaturesPerTemplate(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "waha")
	def := catalog(t)
	def.Templates["my_route"] = `<h1>My route</h1><iframe src="https://maps.google.com/maps?q=25.2,55.3&output=embed"></iframe>
<form method="post" action="/my-route/checkin"><button>Check in</button></form>
<form method="post" action="/my-route/checkout"><button>Check out</button></form><a href="/shops">All shops</a>
<script>navigator.geolocation.getCurrentPosition((p) => { document.querySelector("[name=lat]").value = p.coords.latitude })</script>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/my-route", Template: "my_route"})
	if res, err := p.ApplyChange(ctx, "waha", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	// Only adds: nothing listed for the page.
	def.Templates["my_route"] += `<form method="post" action="/my-route/count"><button>Save count</button></form>`
	if res, _ := p.ApplyChange(ctx, "waha", def); strings.Contains(strings.Join(res.Removed, " "), "my_route") {
		t.Fatalf("an addition listed removals: %q", res.Removed)
	}
	// The rewrite.
	def.Templates["my_route"] = `<h1>My route</h1><form method="post" action="/my-route/checkin"><input type="hidden" name="lat" value="25.2"><button>Check in</button></form>
<form method="post" action="/my-route/count"><button>Save count</button></form><a href="/shops">All shops</a>`
	res, _ := p.ApplyChange(ctx, "waha", def)
	got := strings.Join(res.Removed, "\n")
	for _, want := range []string{"template my_route: removed", "the form posting to /my-route/checkout", `the button "Check out"`,
		"the map (maps.google.com)", "the use of navigator.geolocation"} {
		if !strings.Contains(got, want) {
			t.Errorf("removed lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, `"Check in"`) || strings.Contains(got, "All shops") {
		t.Errorf("kept parts listed:\n%s", got)
	}
}

// noor-distribution v15 rewrote Optimize: the button and form stayed, the
// distance ordering (dist, nearest) and its read of the warehouse went.
// removed lists the helper functions and tables a script no longer has;
// renaming a local variable, or moving a helper to lib, lists nothing.
func TestRemovedScriptLogic(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "noor-logic")
	def := catalog(t)
	def.Tables = append(def.Tables,
		appdef.Table{Name: "warehouse", Columns: []appdef.Column{{Name: "lat", Type: "real"}}},
		appdef.Table{Name: "stops", Columns: []appdef.Column{{Name: "risk", Type: "integer"}, {Name: "visit_order", Type: "integer"}}})
	def.Scripts["optimize"] = `function dist(a, b) { return Math.hypot(a.lat - b.lat, a.lng - b.lng) }
const nearest = (from, left) => left.reduce((best, s) => dist(from, s) < dist(from, best) ? s : best)
function handle(req) {
  const home = db.query("SELECT lat, lat AS lng FROM warehouse LIMIT 1")[0];
  let stops = db.query("SELECT id, risk, visit_order FROM stops");
  let order = []; let at = home;
  while (stops.length) { const n = nearest(at, stops); order.push(n); stops = stops.filter(s => s !== n); at = n }
  order.forEach((s, i) => db.exec("UPDATE stops SET visit_order = ? WHERE id = ?", i + 1, s.id));
  return {redirect: "/"} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "POST", Path: "/optimize", Script: "optimize"})
	if res, err := p.ApplyChange(ctx, "noor-logic", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	// A rename of a local variable: nothing listed.
	def.Scripts["optimize"] = strings.ReplaceAll(def.Scripts["optimize"], "order", "route")
	if res, _ := p.ApplyChange(ctx, "noor-logic", def); strings.Contains(strings.Join(res.Removed, " "), "optimize") {
		t.Fatalf("a rename listed removals: %q", res.Removed)
	}
	// Moving dist to lib: nothing listed for it.
	def.Lib = map[string]string{"geo": "function dist(a, b) { return Math.hypot(a.lat - b.lat, a.lng - b.lng) }"}
	def.Scripts["optimize"] = strings.Replace(def.Scripts["optimize"], "function dist(a, b) { return Math.hypot(a.lat - b.lat, a.lng - b.lng) }\n", "", 1)
	if res, _ := p.ApplyChange(ctx, "noor-logic", def); strings.Contains(strings.Join(res.Removed, " "), "dist()") {
		t.Fatalf("a helper moved to lib was listed: %q", res.Removed)
	}
	// The rewrite: sort by risk, then the old order.
	def.Scripts["optimize"] = `function handle(req) {
  const stops = db.query("SELECT id FROM stops ORDER BY risk DESC, visit_order");
  stops.forEach((s, i) => db.exec("UPDATE stops SET visit_order = ? WHERE id = ?", i + 1, s.id));
  return {redirect: "/"} }`
	res, _ := p.ApplyChange(ctx, "noor-logic", def)
	got := strings.Join(res.Removed, "\n")
	for _, want := range []string{"script optimize: no longer defines nearest()", "script optimize: no longer reads or writes the table warehouse"} {
		if !strings.Contains(got, want) {
			t.Errorf("removed lacks %q:\n%s", want, got)
		}
	}
	// dist stays in lib, but the script no longer calls it.
	if strings.Contains(got, "stops") || strings.Contains(got, "defines dist()") || !strings.Contains(got, "script optimize: no longer calls dist()") {
		t.Errorf("kept parts listed, or the unused helper not:\n%s", got)
	}
	// Removing the helper from lib is listed there.
	def.Lib["geo"] = "const R = 6371"
	res, _ = p.ApplyChange(ctx, "noor-logic", def)
	if got := strings.Join(res.Removed, "\n"); !strings.Contains(got, "lib geo: no longer defines dist()") {
		t.Errorf("lib removal not listed:\n%s", got)
	}
}

// noor-distribution put the order form on a new /orders page that no page
// linked to. A new GET page nothing links to gets a check warning; a link
// from another page (or a parameter route's fixed part) clears it.
func TestUnlinkedNewPageIsReported(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "noor-links")
	def := catalog(t)
	if res, err := p.ApplyChange(ctx, "noor-links", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	warning := func(res platform.ApplyResult, route string) string {
		for _, c := range res.Checks {
			if c.Route == route {
				return strings.Join(c.Warnings, " ")
			}
		}
		return strings.Join(res.Warnings, " ")
	}
	def.Templates["orders"] = `<!doctype html><h1>Orders</h1><form method="post" action="/orders"><button>Save</button></form>`
	def.Templates["order"] = `<!doctype html><h1>Order</h1>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/orders", Template: "orders"},
		appdef.Route{Method: "GET", Path: "/orders/:id", Template: "order"})
	res, err := p.ApplyChange(ctx, "noor-links", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	if got := warning(res, "GET /orders"); !strings.Contains(got, "GET /orders is not linked from any page: visitors cannot reach it") {
		t.Fatalf("no warning for /orders: %q", got)
	}
	if got := warning(res, "GET /orders/:id"); !strings.Contains(got, "GET /orders/:id is not linked") {
		t.Fatalf("no warning for /orders/:id: %q", got)
	}
	// A link from the home page and a link to one order clear both.
	def.Templates["orders"] += `<a href="/orders/{{.id}}">Order</a>`
	def.Templates["home"] += `<a href="/orders?day=mon">Orders</a>`
	def.Templates["extra"] = `<!doctype html><h1>Extra</h1>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/extra", Template: "extra"})
	def.Templates["orders"] += `<a href="/extra-old">x</a>` // a longer path does not link /extra
	res, _ = p.ApplyChange(ctx, "noor-links", def)
	all := fmt.Sprint(res.Checks, res.Warnings)
	if strings.Contains(all, "GET /orders is not linked") || strings.Contains(all, "GET /orders/:id is not linked") {
		t.Fatalf("linked pages reported: %s", all)
	}
	if got := warning(res, "GET /extra"); !strings.Contains(got, "GET /extra is not linked") {
		t.Fatalf("/extra not reported: %q %v", got, res.Problems)
	}
}

// Three runs in a row, an order was saved and the page went straight back
// to My route with no message; the assistant's test read the database and
// passed. A form sent with from_page that returns to the same page, which
// shows nothing new, gets a page check; a confirmation clears it.
func TestSaveThatShowsNothingIsReported(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "silent")
	def := catalog(t)
	def.Tables = append(def.Tables, appdef.Table{Name: "sales", Columns: []appdef.Column{{Name: "qty", Type: "integer"}}})
	def.Templates["route"] = `<h1>My route</h1>{{if eq .query.saved "order"}}<p class="ok">Order saved</p>{{end}}
<form method="post" action="/order"><input type="hidden" name="csrf" value="x"><input name="qty" value="1"><button>Save order</button></form>`
	def.Scripts["order"] = `function handle(req) { db.exec("INSERT INTO sales (qty) VALUES (?)", Number(req.form.qty)); return {redirect: req.form.confirm ? "/my-route?saved=order" : "/my-route"} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/my-route", Template: "route"}, appdef.Route{Method: "POST", Path: "/order", Script: "order"})
	if res, err := p.ApplyChange(ctx, "silent", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	r, err := p.TestRequest(ctx, "silent", platform.TestRequestInput{Method: "POST", Path: "/order", FromPage: "/my-route", Form: map[string]string{"qty": "3"}, Follow: true})
	if err != nil || len(r.PageChecks) != 1 || !strings.Contains(r.PageChecks[0], "shows nothing about it") || !strings.Contains(r.SentAs, "through the form") {
		t.Fatalf("silent save: %v %q %q", err, r.PageChecks, r.SentAs)
	}
	// The script confirms when the form asks it to.
	def.Templates["route"] = strings.Replace(def.Templates["route"], `<input name="qty" value="1">`, `<input name="qty" value="1"><input type="hidden" name="confirm" value="1">`, 1)
	p.ApplyChange(ctx, "silent", def)
	r, _ = p.TestRequest(ctx, "silent", platform.TestRequestInput{Method: "POST", Path: "/order", FromPage: "/my-route", Form: map[string]string{"qty": "3"}, Follow: true})
	if len(r.PageChecks) != 0 || !strings.Contains(r.Body, "Order saved") {
		t.Fatalf("confirmed save: %q", r.PageChecks)
	}
}

// The change that added WhatsApp sign-in was followed by "it must be
// enabled on Renoxium" and "I can't see the code". That change now says how
// the owner tests sign-in on the preview; later changes do not repeat it.
func TestSignInNoteWhenSignInIsAdded(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "waha-signin")
	def := catalog(t)
	if res, _ := p.ApplyChange(ctx, "waha-signin", def); res.SignInNote != "" {
		t.Fatalf("no sign-in yet: %q", res.SignInNote)
	}
	def.Templates["mine"] = `<p>Mine</p><a href="/_rx/auth/phone?next=/mine">Sign in with WhatsApp</a>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/mine", Template: "mine", Auth: "user"})
	res, err := p.ApplyChange(ctx, "waha-signin", def)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.SignInNote, "get_sign_in_code {app, phone_or_email}") || !strings.Contains(res.SignInNote, `get_logs {kind: "codes"}`) || !strings.Contains(res.SignInNote, "nothing needs enabling") {
		t.Fatalf("sign-in note: %q %v %q", res.SignInNote, res.OK, res.Problems)
	}
	def.Templates["mine"] += "<!-- v3 -->"
	if res, _ := p.ApplyChange(ctx, "waha-signin", def); res.SignInNote != "" {
		t.Fatalf("repeated: %q", res.SignInNote)
	}
}

// waha-distribution's scripts answered refusals with {status: 403, text}:
// the visitor saw bare text and no way back. {status, message} is shown
// as a simple page with the message and a Back link to the page before.
func TestScriptMessagePage(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "waha-msg")
	def := catalog(t)
	def.Scripts["deny"] = `function handle(req) { return {status: 403, message: "This shop <b>is not</b> assigned to you today"} }`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/visit", Script: "deny"})
	res, err := p.ApplyChange(ctx, "waha-msg", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	r := httptest.NewRequest("GET", "http://waha-msg--preview.renoxium.test/visit", nil)
	r.Header.Set("Referer", "http://waha-msg--preview.renoxium.test/shops?day=mon")
	w := httptest.NewRecorder()
	p.ServeApp(w, r)
	body := w.Body.String()
	if w.Code != 403 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("status %d, type %q", w.Code, w.Header().Get("Content-Type"))
	}
	for _, want := range []string{"This shop &lt;b&gt;is not&lt;/b&gt; assigned to you today", `href="/shops?day=mon"`, ">Back<", "Forbidden"} {
		if !strings.Contains(body, want) {
			t.Fatalf("page lacks %q:\n%s", want, body)
		}
	}
	events, _ := p.Logs("waha-msg", applog.Filter{Stage: platform.Preview})
	var logged bool
	for _, e := range events {
		logged = logged || strings.Contains(e.Message, "a page saying: This shop <b>is not</b> assigned")
	}
	if !logged {
		t.Fatal("the log does not give the message")
	}
}

// The change result's preview note says the same rule.
func TestPreviewNoteSaysWhatIsKept(t *testing.T) {
	p := newPlatform(t)
	p.CreateApp("usr_test", "noor-keep")
	res, err := p.ApplyChange(context.Background(), "noor-keep", catalog(t))
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	if !strings.Contains(res.PreviewData, platform.PreviewKeepRule) || !strings.Contains(res.PreviewData, "Nothing needs exporting before a change") {
		t.Fatalf("preview_data: %q", res.PreviewData)
	}
}

// noor-distribution was written from scratch, without brand: its sign-in
// page said "This site". The page now shows the app's name in words, and
// the change gets a warning to add a settings row; with brand, neither.
func TestSignInPageWithoutBrand(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "noor-brandless")
	def := catalog(t)
	def.Brand = nil
	def.Templates["mine"] = `<p>Mine</p>`
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/mine", Template: "mine", Auth: "user"})
	res, err := p.ApplyChange(ctx, "noor-brandless", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	if got := strings.Join(res.Warnings, " "); !strings.Contains(got, `the sign-in pages show "Noor Brandless"`) || !strings.Contains(got, "set brand") {
		t.Fatalf("warnings: %q", res.Warnings)
	}
	owner := newVisitor(t, p, "noor-brandless--preview.renoxium.test")
	link, _ := url.Parse(p.PreviewLink("noor-brandless"))
	owner.do("GET", link.RequestURI(), nil)
	w := owner.doAt("noor-brandless--preview--id.renoxium.test", "GET", "/_rx/auth/login", nil)
	if body := w.Body.String(); !strings.Contains(body, "<strong>Noor Brandless</strong>") || strings.Contains(body, "This site") {
		t.Fatalf("sign-in page: %d %s", w.Code, body)
	}
	// With brand: no warning.
	def.Tables = append(def.Tables, appdef.Table{Name: "settings", Columns: []appdef.Column{{Name: "business_name", Type: "text"}}})
	def.Seed["settings"] = []map[string]any{{"business_name": "Noor Foods"}}
	def.Brand = &appdef.Brand{Table: "settings", Name: "business_name"}
	if res, _ := p.ApplyChange(ctx, "noor-brandless", def); strings.Contains(strings.Join(res.Warnings, " "), "no brand") {
		t.Fatalf("warned with brand: %q", res.Warnings)
	}
}

// noor-distribution's morning email was shown regrouped and shortened.
// try_scheduled_jobs' note says to quote the messages as sent; a job that
// sends nothing gets no note.
func TestTriedJobEmailsAreQuotedAsSent(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "noor-jobs")
	def := catalog(t)
	def.Scripts["quiet"] = `function handle(req) { return {text: "ok"} }`
	def.Jobs = []appdef.Job{{Name: "quiet", Script: "quiet", DailyAt: "07:00"}}
	if res, err := p.ApplyChange(ctx, "noor-jobs", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	runs, err := p.TryScheduledJobs(ctx, "noor-jobs")
	if err != nil || platform.JobsNote(runs) != "" {
		t.Fatalf("a job that sends nothing: %v %q", err, platform.JobsNote(runs))
	}
	def.Scripts["morning"] = `function handle(req) { notify.owner({subject: "Morning plan", text: "Shop A\nShop A\nShop B"}); return {text: "sent"} }`
	def.Jobs = append(def.Jobs, appdef.Job{Name: "morning", Script: "morning", DailyAt: "07:00"})
	if res, err := p.ApplyChange(ctx, "noor-jobs", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	runs, _ = p.TryScheduledJobs(ctx, "noor-jobs")
	if note := platform.JobsNote(runs); !strings.Contains(note, "shown exactly as the job sent them") || !strings.Contains(note, "word for word") {
		t.Fatalf("note: %q %+v", note, runs)
	}
	// The message is in the run's logs as sent, repeated line and all.
	if got := fmt.Sprint(runs[1].Logs); !strings.Contains(got, "Shop A\nShop A\nShop B") {
		t.Fatalf("morning logs: %s", got)
	}
}

// noor-distribution: new order scripts answered {status: 403, text}, and
// My route ran UPDATE salesmen SET phone=... on every visit. A change that
// adds such scripts behind a page is warned; a conditional write, a json
// API answer and unchanged scripts are not.
func TestScriptWarningsForPages(t *testing.T) {
	p := newPlatform(t)
	ctx := context.Background()
	p.CreateApp("usr_test", "noor-scripts")
	def := catalog(t)
	def.Tables = append(def.Tables, appdef.Table{Name: "salesmen", Columns: []appdef.Column{{Name: "phone", Type: "text"}}})
	if res, err := p.ApplyChange(ctx, "noor-scripts", def); err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	def.Templates["route"] = `<!doctype html><h1>My route</h1><form method="post" action="/order2"><button>Order</button></form>`
	def.Scripts["my_route"] = `function handle(req) {
  db.exec("UPDATE salesmen SET phone = '+971500000001' WHERE id = 1");
  if (req.query.reset) db.exec("DELETE FROM salesmen WHERE id = 2");
  return {template: "route", data: {}} }`
	def.Scripts["order2"] = `function handle(req) { if (!req.user) return {status: 403, text: "Not your shop"}; return {redirect: "/route?saved=order"} }`
	def.Scripts["api"] = `function handle(req) { return {status: 404, text: "no such item"} }` // fetched by code, not a page
	def.Routes = append(def.Routes, appdef.Route{Method: "GET", Path: "/route", Script: "my_route"},
		appdef.Route{Method: "POST", Path: "/order2", Script: "order2"}, appdef.Route{Method: "POST", Path: "/api/item", Script: "api"})
	res, err := p.ApplyChange(ctx, "noor-scripts", def)
	if err != nil || !res.OK {
		t.Fatal(err, res.Problems)
	}
	got := strings.Join(res.Warnings, "\n")
	for _, want := range []string{"script order2 answers an error with text", `{status: 403, message: "..."}`,
		"script my_route (a GET page) runs UPDATE on every visit"} {
		if !strings.Contains(got, want) {
			t.Errorf("warnings lack %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "script api") || strings.Contains(got, "runs DELETE") {
		t.Errorf("warned about an API answer or a conditional write:\n%s", got)
	}
	// Fixed: message, and the phones in seed rows.
	def.Scripts["order2"] = strings.Replace(def.Scripts["order2"], "text:", "message:", 1)
	def.Scripts["my_route"] = `function handle(req) { if (req.query.reset) { db.exec("DELETE FROM salesmen WHERE id = 2") } return {template: "route", data: {}} }`
	res, _ = p.ApplyChange(ctx, "noor-scripts", def)
	if got := strings.Join(res.Warnings, "\n"); strings.Contains(got, "script order2") || strings.Contains(got, "script my_route") {
		t.Errorf("warned after the fix:\n%s", got)
	}
}
