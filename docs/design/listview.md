# ListView: every list page in the console and admin panel

Every page that lists rows with search, sorting, pages or a column picker draws them with `ListView`
(`internal/web/listview.go`, templates and CSS in `listview_tmpl.go`). A page passes config and rows, and
nothing else: no table markup, pager, toolbar or responsive CSS of its own. **New list pages must use it.**

What you get for free:

| Part | Template | What it does |
| --- | --- | --- |
| `ListView` | `listview` | page layout; only the table body scrolls on tablet and desktop; normal page scroll on phones and short screens (under 620px high) |
| `ListToolbar` | `listtoolbar` | title and row count on one line, filter tabs, search, the Columns / Rows per page menu, page buttons (e.g. Add) |
| `DataTable` | `datatable` | sticky header, sort links, `#id` column, row links, swipe Edit/Delete on phones, row actions, empty states |
| `Pager` | `listpager` | "1–25 of 150", previous/next, page numbers, rows per page (25/50/100); page controls hidden when there is one page |
| `MobileListBar` | `mobilelistbar` | phone bar above the bottom menu: search icon (opens the search box at the top of the screen) and "‹ 1–25 of 150 ›" |

Search (`q`), sort (`sort`, `dir`), page (`page`), rows per page (`size`), columns (`cols`) and the filter
(`status`, `view`) live in the address, so refresh, back and shared links keep them. A new search goes back to
page 1; changing page keeps everything else.

Row height, spacing and breakpoints are CSS tokens defined once (`--lv-row` 36px desktop, `--lv-row-touch`
44px tablet, `--lv-row-m` 64px phone). Phones are up to 760px, tablets 761–999px, desktops 1000px and up.

## Minimal example

```go
list := &ListView{ID: "notes", Title: "Notes", Total: total, Page: pageParam(r), PageSize: listSize(r), Query: r.URL.Query().Get("q"),
	Columns: []ListColumn{{Key: "title", Label: "Title"}, {Key: "amount", Label: "Amount", Type: "money"}, {Key: "created_at", Label: "Created", Type: "date"}}}
for _, n := range notes {
	list.Rows = append(list.Rows, ListRow{ID: n.ID, Href: "/notes/" + n.ID, Values: map[string]any{"title": n.Title, "amount": n.Amount, "created_at": n.Created}})
}
list.Build(r)
render(w, http.StatusOK, "notes", map[string]any{"Shell": shell, "List": list})
// template: {{template "apptop" .}}{{template "listview" .List}}{{template "appbottom"}}
```

With only that, the defaults already fit every screen:

- Phone line 1 is the first text column (with `#id`); line 2 is the next two columns.
- `created_at` is hidden on phones and tablets (still in Columns on tablets).
- Dates read "1 Jan, 06:46" (with the year when it is not this year) and show the full time on hover; money is
  grouped with 2 decimals and a currency; status is a pill.
- Data in memory instead of SQL? Page it with `from, to := pageOf(len(rows), page, size)`.

## Full example

```go
list := &ListView{
	ID: "orders", Title: "Orders", Noun: "order", Nouns: "orders", HasID: true,
	Total: total, Page: page, PageSize: size, Sort: sort, Asc: asc, Query: q,
	SearchHint: "Search by customer or phone",
	Columns: []ListColumn{
		{Key: "photo", Label: "Photo", Type: "image"},
		{Key: "customer", Label: "Customer", Sortable: true, Mobile: "title"},
		{Key: "status", Label: "Status", Type: "status", Sortable: true, Mobile: "secondary"},
		{Key: "total", Label: "Total", Type: "money", Currency: "AED", Mobile: "secondary"},
		{Key: "note", Label: "Note", Mobile: "hidden", Tablet: "hidden"},
		{Key: "created_at", Label: "Created", Type: "date", Tablet: "show"},
	},
	Choices: allColumns,                 // shows the Columns menu; chosen columns come back in ?cols=
	Views:   []shellLink{{Label: "List", Href: listURL, Current: true}, {Label: "Calendar", Href: calURL}},
	Filters: statusTabs,                 // tabs such as All / Paid / Refunded
	Head:    []ListAction{{Label: "Add", Href: addURL}},
	EmptyState: "No orders yet.", EmptyLink: ListAction{Label: "Add the first one", Href: addURL},
	ReadOnly: demo,                      // drops Add, swipe and row actions
	CSRF:     csrf,                      // turns on swipe Edit/Delete for rows with Edit/Delete
	Note:     "Refunds go back to the card in 5–10 days.",
}
list.Rows = append(list.Rows, ListRow{ID: id, Href: editURL, Edit: editURL, Delete: deleteURL,
	Values: map[string]any{
		"customer": ListValue{Text: name, Sub: "unconfirmed"},           // a second muted line
		"total":    ListMoney{Amount: 250, Currency: "AED", Sub: "50.00 refunded"},
		"status":   "paid",
	},
	Actions: []ListAction{{Label: "Refund", Style: "secondary", Post: refundURL,
		Input: &ListInput{Name: "amount", Placeholder: "All", Mask: "dec"},
		Confirm: "Refund this payment?", ConfirmOK: "Refund"}},
})
list.Build(r)
```

`Inline: true` is for a list that sits under other content on the same page: the page scrolls and the
toolbar and pager stick to the screen instead. Prefer folding the other content (see the Payments page's
"Payment accounts" line) so the list keeps the screen.

## Rules

- Add an option to `ListView` only when more than one page can use it; otherwise raise it in review.
- Do not format dates, money or status in the page: give the raw value and the column `Type`.
- Buttons inside rows are `ListAction`s; a button that deletes or takes money needs `Confirm`.
  On phones they come out when the row is swiped left; an action with an `Input` or `Select` opens its form in a
  sheet from the bottom. Tablets and desktops show them in the row.
- Icon-only buttons need an `aria-label` (the search icon has one).
- Check a new list at 375, 820 and 1440px wide, and at 1024×600.
