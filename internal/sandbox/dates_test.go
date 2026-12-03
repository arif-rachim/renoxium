package sandbox

import (
	"context"
	"testing"
	"time"
)

// Scripts got "ReferenceError: Intl is not defined" and toLocaleString
// ignored its options: dates.* shows stored instants on the app's clock.
func TestDatesHelper(t *testing.T) {
	g := NewGoja()
	src := `function handle(req) {
		const stored = "2026-12-04T23:47:51.511Z";
		return {json: {
			zone: dates.zone,
			fmt: dates.format(stored, "YYYY-MM-DD HH:mm"),
			def: dates.format(stored),
			words: dates.format(stored, "ddd D MMM YYYY, h:mm A [at] HH:mm:ss"),
			ms: dates.format(Date.parse(stored), "DD/MM/YYYY"),
			date: dates.format(new Date(stored), "YYYY-MM-DD"),
			local: dates.toISO("2026-12-05 03:47"),
			created: dates.format(dates.parse("2026-12-04 23:47:51", "UTC"), "HH:mm"),
			plain: dates.parse("2026-12-05"),
			bad: dates.parse("next week"),
			badfmt: dates.format("soon"),
			none: dates.format(null),
			today: dates.today(),
			start: dates.startOfToday(),
		}};
	}`
	r, err := g.Run(context.Background(), src, Request{Method: "GET", Path: "/", Zone: "Asia/Dubai"}, &fakeHost{})
	if err != nil {
		t.Fatal(err)
	}
	got := r.JSON.(map[string]any)
	dubai, _ := time.LoadLocation("Asia/Dubai")
	n := time.Now().In(dubai)
	want := map[string]any{
		"zone": "Asia/Dubai", "fmt": "2026-12-05 03:47", "def": "2026-12-05 03:47",
		"words": "Sat 5 Dec 2026, 3:47 AM at 03:47:51", "ms": "05/12/2026", "date": "2026-12-05",
		"local": "2026-12-04T23:47:00.000Z", "created": "03:47",
		"plain": time.Date(2026, 12, 5, 0, 0, 0, 0, dubai).UnixMilli(), "bad": nil, "badfmt": "soon", "none": "",
		"today":  n.Format(time.DateOnly),
		"start":  time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, dubai).UTC().Format(isoLayout),
	}
	for k, w := range want {
		g := got[k]
		if f, ok := g.(float64); ok {
			g = int64(f)
		}
		if g != w {
			t.Errorf("%s = %#v, want %#v", k, got[k], w)
		}
	}

	// Another zone, and an unknown one falls back to the default.
	r, err = g.Run(context.Background(), `function handle() { return {text: dates.zone + " " + dates.format("2026-12-04T23:47:51Z", "HH:mm")} }`,
		Request{Zone: "Europe/London"}, &fakeHost{})
	if err != nil || r.Text != "Europe/London 23:47" {
		t.Fatalf("London: %q %v", r.Text, err)
	}
	r, err = g.Run(context.Background(), `function handle() { return {text: dates.zone} }`, Request{Zone: "Mars/Base"}, &fakeHost{})
	if err != nil || r.Text != DefaultZone {
		t.Fatalf("unknown zone: %q %v", r.Text, err)
	}
	if err := g.CheckLib([]Lib{{Name: "a", Src: "const D0 = dates.today();"}}, `function handle() {}`); err != nil {
		t.Fatalf("dates in a lib: %v", err)
	}
}

// In a worker (restricted, no files) the app's zone arrives with the
// request and the zone data comes with the binary.
func TestPoolDatesUseTheRequestZone(t *testing.T) {
	p := newPool(t, 1)
	r, err := p.Run(context.Background(), `function handle() { return {text: dates.zone + " " + dates.format("2026-12-04T23:47:51Z", "HH:mm")} }`,
		Request{Zone: "Asia/Kolkata"}, &fakeHost{})
	if err != nil || r.Text != "Asia/Kolkata 05:17" {
		t.Fatalf("got %q %v", r.Text, err)
	}
}
