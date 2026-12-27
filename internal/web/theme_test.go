package web

import "testing"

// The phone's bottom bar shows the overview, the daily table, the inbox when there is one and
// what the app sells; with too few of those it falls back to the first Business page.
func TestAppBottom(t *testing.T) {
	sh := appShell{Main: []shellLink{{Label: "Overview", Href: "/apps/a", Current: true}},
		Business: []shellLink{{Label: "Payments", Href: "/apps/a/payments"}}}
	orders := &shellLink{Label: "Orders", Href: "/apps/a/t/orders"}
	products := &shellLink{Label: "Products", Href: "/apps/a/t/products"}
	labels := func(b []bottomLink) (s []string) {
		for _, l := range b {
			s = append(s, l.Label)
		}
		return
	}
	for _, c := range []struct {
		daily, offer *shellLink
		inbox        bool
		want         []string
	}{
		{orders, products, true, []string{"Home", "Orders", "Inbox", "Products"}},
		{orders, products, false, []string{"Home", "Orders", "Products", "Payments"}},
		{nil, nil, false, []string{"Home", "Payments"}},
	} {
		got := labels(appBottom(sh, c.daily, c.offer, c.inbox))
		if len(got) != len(c.want) {
			t.Fatalf("got %v, want %v", got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		}
	}
	if b := appBottom(sh, orders, products, false); !b[0].Current {
		t.Fatal("Home should be marked as the current page")
	}
}

func TestShortLabel(t *testing.T) {
	for in, want := range map[string]string{"Bookings and enquiries": "Bookings", "Services (appointments)": "Services", "Orders": "Orders", "Customer messages": "Customer", "Gift cards": "Gift cards"} {
		if got := shortLabel(in); got != want {
			t.Errorf("shortLabel(%q) = %q, want %q", in, got, want)
		}
	}
}
