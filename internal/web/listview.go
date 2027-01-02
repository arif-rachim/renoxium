package web

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ListView is the one list page of the console, the admin panel and the
// operator pages. A page fills in the config and the rows, calls Build and
// renders the "listview" template; the toolbar, the table, the pager, the
// phone's bottom bar and every bit of layout and responsive CSS live here.
// See docs/design/listview.md.
//
// Its parts, each a template of its own:
//   - listview: the layout (scroll area, fill the screen on tablet and desktop)
//   - listtoolbar: title, row count, search, Columns
//   - datatable: sticky header, sorting, rows; compact rows on phones
//   - listpager: range, previous/next, page numbers, rows per page
//   - mobilelistbar: search icon and compact pager above the bottom navigation
type ListView struct {
	ID         string // unique on the page when it has more than one list; default "lv"
	Title      string
	Noun       string // what one row is, for "150 rows"; default "row" (plural adds s, or set Nouns)
	Nouns      string
	Columns    []ListColumn // what the table shows, in order
	Choices    []ListColumn // the Columns menu (Key, Label, Shown); empty = no menu for columns
	Rows       []ListRow
	Total      int // rows in the whole list, not just this page
	Page       int // from pageParam; 0 = 1
	PageSize   int // 0 = ListPageSize
	Sizes      []int
	Sort       string // the column sorted on; "" = the list's own order
	Asc        bool
	Query      string
	NoSearch   bool
	SearchHint string
	HasID      bool         // show #id as the first column (line 1 on phones)
	Views      []shellLink  // a List | Calendar switch
	Filters    []shellLink  // a status filter
	Head       []ListAction // buttons beside the title, such as Add
	EmptyState string       // text when there are no rows at all
	EmptyLink  ListAction   // e.g. "Add the first one"
	ReadOnly   bool         // a demo: no swipe, no row actions, no Add
	Inline     bool         // the page has more above the list: the page scrolls, and the toolbar and the pager stick to the screen's edges
	Note       string       // a line of help under the list
	CSRF       string       // swipe's Delete posts with it

	// Set by Build.
	Pager      pager
	Count      string // "150 rows"
	SearchKeep []listKeep
	MenuKeep   []listKeep
	SizeKeep   []listKeep
	ClearHref  string
	Swipe      bool
	HasActions bool
	MinWidth   int
	IDSortHref string
	IDSortDir  string
	ShowSizes  bool
}

// listSize reads the page size from the address: one of ListPageSizes, else ListPageSize.
func listSize(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("size"))
	for _, s := range ListPageSizes {
		if n == s {
			return n
		}
	}
	return ListPageSize
}

// pageOf cuts one page out of a list held in memory; n is the list's length.
func pageOf(n, page, size int) (from, to int) {
	from = min(max(page-1, 0)*size, n)
	return from, min(from+size, n)
}

// ListPageSize is the rows on one page unless the owner picks 50 or 100.
const ListPageSize = 25

// ListPageSizes are the sizes the Rows per page choice offers.
var ListPageSizes = []int{25, 50, 100}

// ListColumn is one column. Only Key and Label are needed; the rest has defaults.
type ListColumn struct {
	Key, Label string
	Type       string // text (default), number, money, date, status, image
	Sortable   bool
	Mobile     string // title, secondary or hidden; "" = automatic (first text column is the title, the next two the secondary line)
	Tablet     string // show or hidden; "" = automatic (Created is hidden)
	Currency   string // money: shown after the amount
	Shown      bool   // in Choices: ticked in the Columns menu

	SortHref, SortDir, Cls string // set by Build
}

// ListRow is one row. Values holds the raw value of each column by Key:
// a string, int, int64, float64, bool, time.Time, nil, a ListValue or a ListMoney.
type ListRow struct {
	ID       int64  // shown as #id when the list HasID
	Href     string // the row's own page: the title, the #id and the whole row open it
	Name     string // the row in "Delete Oud Gift Set?"; default the title text, else #id
	Values   map[string]any
	Edit     string // phones: swipe left shows Edit (this link) ...
	Delete   string // ... and Delete (a post to this address, asked first)
	Actions  []ListAction
	Badge    string // a small label after the #id, such as "test"
	BadgeTip string

	Cells []listCell // set by Build
}

// ListValue is a text cell with more to it: a link, a second line, a colour.
type ListValue struct {
	Text     string
	Href     string
	External bool   // opens in a new tab
	Sub      string // a second, quieter line
	Tone     string // "", "muted", "bad" or "ok"
	Full     string // a tooltip when Text is short for something longer
}

// ListMoney is an amount in a currency, with an optional note under it.
type ListMoney struct {
	Amount   float64
	Currency string
	Sub      string
}

// ListAction is a button: a link (Href) or a form that posts (Post).
type ListAction struct {
	Label         string
	Href          string
	Post          string
	Hidden        []listKeep
	Name, Value   string // the button's own name and value
	Style         string // "" (main), "secondary" or "danger"
	Confirm       string // asks first, in the shared dialog
	ConfirmDetail string
	ConfirmOK     string
	Input         *ListInput
	Select        *ListSelect
}

// ListInput is a small box in front of an action's button (an amount, a reason).
type ListInput struct {
	Name, Placeholder, Label, Mask string
	Required                       bool
}

// ListSelect is a small choice in front of an action's button.
type ListSelect struct {
	Name, Label string
	Options     []listKeep // Name is the label, Value the value
}

type listKeep struct{ Name, Value string }

type listCell struct {
	Cls, Label                 string
	Text, Full, Href, Sub      string
	Tone, Image, Pill, Cur     string
	PillTone                   string // ok, wait or bad: the colour of a status pill
	External, Num, Title, Date bool
}

// pillTone reads what a status means from its words: "bad" for a problem
// (needs repair, cancelled), "wait" for something still open (pending,
// unpaid), "ok" for a good state (confirmed, paid), and "" when it says
// neither.
func pillTone(s string) string {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) })
	has := func(list ...string) bool {
		for _, w := range words {
			for _, l := range list {
				if w == l {
					return true
				}
			}
		}
		return false
	}
	switch {
	case has("repair", "broken", "failed", "cancelled", "canceled", "overdue", "rejected", "expired"):
		return "bad"
	case has("pending", "waiting", "draft", "unpaid", "processing"):
		return "wait"
	case has("good", "confirmed", "paid", "active", "delivered", "completed", "done", "approved"):
		return "ok"
	}
	return ""
}

// Build fills in the defaults and everything the template needs: the
// phone and tablet roles of the columns, the sort links, the pager, the
// cells and the hidden fields that keep search, sort, columns and page size
// in the URL.
func (lv *ListView) Build(r *http.Request) *ListView {
	if lv.ID == "" {
		lv.ID = "lv"
	}
	if lv.Page < 1 {
		lv.Page = 1
	}
	if len(lv.Sizes) == 0 {
		lv.Sizes = ListPageSizes
	}
	if lv.PageSize <= 0 {
		lv.PageSize = ListPageSize
	}
	if lv.Noun == "" {
		lv.Noun = "row"
	}
	if lv.Nouns == "" {
		lv.Nouns = lv.Noun + "s"
	}
	if lv.SearchHint == "" {
		lv.SearchHint = "Search " + lv.Title
	}
	noun := lv.Nouns
	if lv.Total == 1 {
		noun = lv.Noun
	}
	lv.Count = fmtInt(lv.Total) + " " + noun
	lv.Pager = newPager(r, lv.Page, lv.PageSize, lv.Total)

	q := r.URL.Query()
	keep := func(skip ...string) []listKeep {
		var out []listKeep
		for _, k := range []string{"q", "sort", "dir", "size", "cols", "status", "view"} {
			if v := q.Get(k); v != "" && !contains(skip, k) {
				out = append(out, listKeep{k, v})
			}
		}
		return out
	}
	lv.SearchKeep = keep("q")
	lv.MenuKeep = keep("size")
	if len(lv.Choices) > 0 {
		lv.MenuKeep = keep("size", "cols")
	}
	lv.SizeKeep = keep("size")
	clear := url.Values{}
	for _, k := range keep("q") {
		clear.Set(k.Name, k.Value)
	}
	lv.ClearHref = "?" + clear.Encode()

	// Roles: the title on a phone is the column marked so, else the first
	// text column; the secondary line the ones marked so, else the next two
	// visible columns. Created stays off phones and tablets unless asked.
	title := -1
	for i, c := range lv.Columns {
		if c.Mobile == "title" {
			title = i
			break
		}
	}
	for i, c := range lv.Columns {
		if title < 0 && (c.Type == "" || c.Type == "text") && c.Mobile != "hidden" {
			title = i
		}
	}
	marked := false
	for _, c := range lv.Columns {
		marked = marked || c.Mobile == "secondary"
	}
	secondary := 0
	image := -1
	for i := range lv.Columns {
		c := &lv.Columns[i]
		if c.Type == "" {
			c.Type = "text"
		}
		created := c.Key == "created_at"
		var cls []string
		switch {
		case i == title:
			cls = append(cls, "m-title")
		case c.Type == "image" && image < 0 && c.Mobile != "hidden":
			image = i
			cls = append(cls, "m-img")
		case c.Mobile == "secondary" || (!marked && c.Mobile == "" && !created && secondary < 2):
			cls = append(cls, "m-sec")
			secondary++
		default:
			cls = append(cls, "m-hide")
		}
		if c.Tablet == "hidden" || (c.Tablet == "" && created) {
			cls = append(cls, "t-hide")
		}
		cls = append(cls, "c-"+c.Type)
		c.Cls = strings.Join(cls, " ")
		if c.Sortable {
			c.SortHref, c.SortDir = lv.sortHref(r, c.Key)
		}
	}

	if lv.HasID {
		lv.IDSortHref, lv.IDSortDir = lv.sortHref(r, "id")
	}
	lv.ShowSizes = len(lv.Sizes) > 1 && (lv.Total > lv.Sizes[0] || lv.PageSize != lv.Sizes[0])

	now := time.Now().UTC()
	lv.Swipe = lv.CSRF != "" && !lv.ReadOnly
	lv.MinWidth = 0
	for _, c := range lv.Columns {
		lv.MinWidth += map[string]int{"image": 64, "number": 96, "money": 120, "date": 130, "status": 120}[c.Type]
		if c.Type == "text" {
			lv.MinWidth += 150
		}
	}
	if lv.HasID {
		lv.MinWidth += 80
	}
	for i := range lv.Rows {
		row := &lv.Rows[i]
		if lv.ReadOnly {
			row.Actions, row.Edit, row.Delete = nil, "", ""
		}
		lv.HasActions = lv.HasActions || len(row.Actions) > 0
		for k := range row.Actions {
			if a := &row.Actions[k]; a.Post != "" && lv.CSRF != "" {
				a.Hidden = append([]listKeep{{"csrf", lv.CSRF}}, a.Hidden...)
			}
		}
		row.Cells = row.Cells[:0]
		for j, c := range lv.Columns {
			ce := formatCell(c, row.Values[c.Key], now)
			ce.Cls, ce.Label, ce.Title = c.Cls, c.Label, j == title
			if ce.Title && ce.Href == "" {
				ce.Href = row.Href
			}
			if ce.Title && row.Name == "" && ce.Text != "" {
				row.Name = ce.Text
			}
			row.Cells = append(row.Cells, ce)
		}
		if row.Name == "" {
			row.Name = "#" + strconv.FormatInt(row.ID, 10)
		}
	}
	if lv.HasActions {
		lv.MinWidth += 200
	}
	if lv.ReadOnly {
		lv.Head = nil
		lv.EmptyLink = ListAction{}
	}
	return lv
}

// sortHref is the link on a column's header: the first click sorts
// newest (or largest) first, the next one oldest first. A new sort goes
// back to page 1.
func (lv *ListView) sortHref(r *http.Request, col string) (href, dir string) {
	v := r.URL.Query()
	v.Del("page")
	v.Set("sort", col)
	if lv.Sort == col || (lv.Sort == "" && col == "id") {
		dir = "desc"
		if lv.Asc {
			dir = "asc"
		}
	}
	if dir == "desc" {
		v.Set("dir", "asc")
	} else {
		v.Del("dir")
	}
	return "?" + v.Encode(), dir
}

// formatCell turns a raw value into what the column's type shows: dates
// short ("1 Jan, 06:46", with the year when it is not this year) with the
// whole time in a tooltip, money with two decimals and its currency,
// numbers grouped, a status as a pill, long text cut with a tooltip.
func formatCell(c ListColumn, v any, now time.Time) listCell {
	var ce listCell
	switch x := v.(type) {
	case nil:
		return ce
	case ListValue:
		ce.Text, ce.Href, ce.External, ce.Sub, ce.Tone, ce.Full = x.Text, x.Href, x.External, x.Sub, x.Tone, x.Full
		if c.Type == "status" && ce.Text != "" {
			ce.Pill, ce.Text = ce.Text, ""
			ce.PillTone = pillTone(ce.Pill)
		}
		return ce
	case ListMoney:
		ce.Num, ce.Text, ce.Cur, ce.Sub = true, moneyText(x.Amount), x.Currency, x.Sub
		return ce
	}
	switch c.Type {
	case "image":
		if s, _ := v.(string); s != "" {
			ce.Image = s
		}
	case "date":
		ce.Date = true
		t, ok := listTime(v)
		if !ok {
			ce.Text = short(fmt.Sprint(v))
			break
		}
		ce.Text, ce.Full = shortStamp(t, now), t.Format("2 Jan 2006, 15:04:05")+" UTC"
	case "money":
		f, ok := listNumber(v)
		if !ok {
			ce.Text = short(fmt.Sprint(v))
			break
		}
		ce.Num, ce.Text, ce.Cur = true, moneyText(f), c.Currency
	case "number":
		f, ok := listNumber(v)
		if !ok {
			ce.Text = short(fmt.Sprint(v))
			break
		}
		ce.Num = true
		if f == math.Trunc(f) && math.Abs(f) < 1e15 {
			ce.Text = fmtInt(int(f))
		} else {
			ce.Text = strconv.FormatFloat(f, 'f', -1, 64)
		}
	case "status":
		switch b := v.(type) {
		case bool:
			ce.Pill = map[bool]string{true: "Yes", false: "No"}[b]
		default:
			ce.Pill = short(fmt.Sprint(v))
			ce.PillTone = pillTone(fmt.Sprint(v))
		}
	default:
		full := fmt.Sprint(v)
		if b, ok := v.(bool); ok {
			full = map[bool]string{true: "Yes", false: "No"}[b]
		}
		ce.Text = short(full)
		if ce.Text != full {
			ce.Full = strings.Join(strings.Fields(full), " ")
		}
	}
	return ce
}

func listNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case float64:
		return x, true
	case string:
		f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(x), ",", ""), 64)
		return f, err == nil
	}
	return 0, false
}

func listTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		return x.UTC(), !x.IsZero()
	case int64: // unix seconds
		return time.Unix(x, 0).UTC(), x > 0
	case string:
		for _, layout := range []string{time.DateTime, time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04", time.DateOnly} {
			if t, err := time.Parse(layout, strings.TrimSpace(x)); err == nil {
				return t.UTC(), true
			}
		}
	}
	return time.Time{}, false
}

// shortStamp is "1 Jan, 06:46", or "1 Jan 2026, 06:46" in another year.
func shortStamp(t, now time.Time) string {
	if t.Year() != now.Year() {
		return t.Format("2 Jan 2006, 15:04")
	}
	return t.Format("2 Jan, 15:04")
}

// moneyText is 1,250.50: grouped, two decimals.
func moneyText(f float64) string {
	neg := f < 0
	f = math.Abs(f)
	cents := int64(math.Round(f * 100))
	s := fmtInt(int(cents/100)) + "." + fmt.Sprintf("%02d", cents%100)
	if neg {
		s = "-" + s
	}
	return s
}
