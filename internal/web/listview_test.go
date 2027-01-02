package web

import (
	"bytes"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

func buildList(t *testing.T, target string, lv ListView) (*ListView, string) {
	t.Helper()
	r := httptest.NewRequest("GET", target, nil)
	lv.Build(r)
	var b bytes.Buffer
	if err := pages.ExecuteTemplate(&b, "listview", &lv); err != nil {
		t.Fatal(err)
	}
	return &lv, b.String()
}

func TestListViewKeepsStateInTheAddress(t *testing.T) {
	rows := make([]ListRow, 25)
	for i := range rows {
		rows[i] = ListRow{ID: int64(150 - i), Href: "/x", Values: map[string]any{"key": "k", "en": "e", "created_at": "2027-01-01 06:46:00"}}
	}
	lv, page := buildList(t, "/apps/a/t/texts?q=shop&sort=key&dir=asc&size=25&cols=key,en&page=3", ListView{
		Title: "Shop texts", HasID: true, Rows: rows, Total: 150, Page: 3, PageSize: 25, Sort: "key", Asc: true, Query: "shop",
		Columns: []ListColumn{{Key: "key", Label: "Key", Sortable: true}, {Key: "en", Label: "English", Sortable: true}, {Key: "created_at", Label: "Created", Type: "date", Sortable: true}},
	})
	// Every page link keeps the search, the sort, the columns and the size.
	for _, l := range lv.Pager.Links {
		if l.Ellip {
			continue
		}
		v, _ := url.ParseQuery(strings.TrimPrefix(l.Href, "?"))
		if v.Get("q") != "shop" || v.Get("sort") != "key" || v.Get("dir") != "asc" || v.Get("cols") != "key,en" || v.Get("size") != "25" || v.Get("page") != l.Label {
			t.Fatalf("page link %q loses state: %s", l.Label, l.Href)
		}
	}
	// A new search, a new sort and a new page size start again at page 1.
	for _, k := range append(append(lv.SearchKeep, lv.SizeKeep...), lv.MenuKeep...) {
		if k.Name == "page" {
			t.Fatal("a form carries page=")
		}
	}
	for _, c := range lv.Columns {
		if strings.Contains(c.SortHref, "page=") {
			t.Fatalf("sort link keeps the page: %s", c.SortHref)
		}
	}
	if !strings.Contains(lv.Columns[0].SortHref, "dir=") && lv.Columns[0].SortDir != "asc" {
		t.Fatalf("sorted column: %+v", lv.Columns[0])
	}
	// The search form keeps sort, size and columns but not the old query.
	keep := map[string]string{}
	for _, k := range lv.SearchKeep {
		keep[k.Name] = k.Value
	}
	if keep["q"] != "" || keep["sort"] != "key" || keep["size"] != "25" || keep["cols"] != "key,en" {
		t.Fatalf("search keeps %v", keep)
	}
	if lv.ClearHref != "?cols=key%2Cen&dir=asc&size=25&sort=key" {
		t.Fatalf("clear link %s", lv.ClearHref)
	}
	for _, want := range []string{"51–75 of 150", `aria-current="page" aria-label="Page 3"`, `rel="prev"`, `rel="next"`, "150 rows matching", `Clear search`, `aria-sort="ascending"`, `class="lv-sbtn on"`} {
		if !strings.Contains(page, want) {
			t.Fatalf("page lacks %q", want)
		}
	}
}

func TestListViewOnePageAndEmpty(t *testing.T) {
	_, page := buildList(t, "/x", ListView{Title: "Products", Rows: []ListRow{{Values: map[string]any{"name": "Oud"}}}, Total: 1,
		Columns: []ListColumn{{Key: "name", Label: "Name"}}})
	if strings.Contains(page, `class="lv-pages"`) || strings.Contains(page, `rel="next"`) || !strings.Contains(page, "1 row") || strings.Contains(page, `id="lv-size"`) {
		t.Fatal("one page shows page controls or no count")
	}
	_, page = buildList(t, "/x?q=zzz", ListView{Title: "Products", Query: "zzz", Columns: []ListColumn{{Key: "name", Label: "Name"}}})
	if !strings.Contains(page, "Nothing matches") || !strings.Contains(page, "Clear the search") {
		t.Fatal("no-results state")
	}
	_, page = buildList(t, "/x", ListView{Title: "Notes", Columns: []ListColumn{{Key: "name", Label: "Name"}}, EmptyLink: ListAction{Label: "Add the first one", Href: "/new"}})
	if !strings.Contains(page, "No rows yet.") || !strings.Contains(page, `href="/new"`) || strings.Contains(page, `class="lv-mbar"`) {
		t.Fatal("empty state")
	}
	_, page = buildList(t, "/x", ListView{Title: "Notes", ReadOnly: true, Columns: []ListColumn{{Key: "name", Label: "Name"}}, EmptyLink: ListAction{Label: "Add the first one", Href: "/new"},
		Head: []ListAction{{Label: "Add", Href: "/new"}}, CSRF: "c"})
	if strings.Contains(page, `href="/new"`) || strings.Contains(page, "data-swipe ") {
		t.Fatal("read-only list offers Add or swipe")
	}
}

func TestListViewDefaultsAndFormats(t *testing.T) {
	lv, page := buildList(t, "/x", ListView{Title: "Orders", HasID: true, CSRF: "tok",
		Columns: []ListColumn{{Key: "photo", Type: "image"}, {Key: "customer"}, {Key: "status", Type: "status"}, {Key: "total", Type: "money", Currency: "AED"},
			{Key: "phone"}, {Key: "created_at", Type: "date"}},
		Rows: []ListRow{{ID: 7, Href: "/o/7", Edit: "/o/7", Delete: "/o/7/delete", Values: map[string]any{"customer": "Mariam", "status": "paid", "total": 1250.5,
			"created_at": "2026-03-04 09:05:00"}}}, Total: 1})
	want := []string{"m-img", "m-title", "m-sec", "m-sec", "m-hide", "m-hide t-hide"}
	for i, c := range lv.Columns {
		if !strings.HasPrefix(c.Cls, want[i]) {
			t.Fatalf("column %s: %q, want %q", c.Key, c.Cls, want[i])
		}
	}
	for _, s := range []string{`<span class="n">1,250.50</span> <span class="cur">AED</span>`, `<span class="tag t-ok"><bdi>paid</bdi></span>`, "4 Mar 2026, 09:05", `title="4 Mar 2026, 09:05:00 UTC"`,
		`data-edit="/o/7"`, `data-del="/o/7/delete"`, `data-name="Mariam"`, `data-swipe data-csrf="tok"`} {
		if !strings.Contains(page, s) {
			t.Fatalf("page lacks %s", s)
		}
	}
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if got := shortStamp(time.Date(2027, 1, 1, 6, 46, 0, 0, time.UTC), now); got != "1 Jan, 06:46" {
		t.Fatal(got)
	}
	if got := moneyText(-3.005); got != "-3.01" && got != "-3.00" {
		t.Fatal(got)
	}
}

// defaultColumns: a booking calendar shows who, what, with whom and when,
// not the price; "(unused)" columns are never picked; other tables keep at
// most five columns besides the photo.
func TestDefaultColumns(t *testing.T) {
	raw, err := os.ReadFile("../../examples/booking-uae.json")
	if err != nil {
		t.Fatal(err)
	}
	def, errs := appdef.Parse(raw)
	if def == nil {
		t.Fatalf("parse: %v", errs)
	}
	var bookings appdef.Table
	for _, tb := range def.Tables {
		if tb.Name == "bookings" {
			bookings = tb
		}
	}
	got := strings.Join(defaultColumns(bookings), ",")
	for _, want := range []string{"customer_name", "item", "staff_name", "date", "time", "status"} {
		if !strings.Contains(","+got+",", ","+want+",") {
			t.Errorf("bookings defaults %s miss %s", got, want)
		}
	}
	if strings.Contains(","+got+",", ",price,") {
		t.Errorf("bookings defaults %s include the price", got)
	}

	fridges := appdef.Table{Name: "fridges", Columns: []appdef.Column{
		{Name: "photo", Type: "image"}, {Name: "name", Type: "text"}, {Name: "brand", Type: "text", Label: "Brand (unused)"},
		{Name: "model", Type: "text", Label: "Model (unused)"}, {Name: "size", Type: "text"}, {Name: "location", Type: "text"},
		{Name: "condition", Type: "text"}, {Name: "serial", Type: "text"}, {Name: "notes_short", Type: "text"},
	}}
	cols := defaultColumns(fridges)
	if s := strings.Join(cols, ","); strings.Contains(s, "brand") || strings.Contains(s, "model") {
		t.Errorf("unused columns picked: %s", s)
	}
	if len(cols) > 6 || cols[0] != "photo" {
		t.Errorf("a table without a calendar keeps the photo and at most five columns: %v", cols)
	}
}

func TestPillTone(t *testing.T) {
	for in, want := range map[string]string{"Needs repair": "bad", "Good condition": "ok", "pending": "wait", "400L chest freezer": "", "": ""} {
		if got := pillTone(in); got != want {
			t.Errorf("pillTone(%q) = %q, want %q", in, got, want)
		}
	}
	_, page := buildList(t, "/x", ListView{Title: "Fridges", Rows: []ListRow{{ID: 1, Values: map[string]any{"condition": "Needs repair"}}},
		Total: 1, Page: 1, PageSize: 25, Columns: []ListColumn{{Key: "condition", Label: "Condition", Type: "status"}}})
	if !strings.Contains(page, `class="tag t-bad"`) {
		t.Fatalf("a Needs repair pill should be red: %s", page)
	}
}
