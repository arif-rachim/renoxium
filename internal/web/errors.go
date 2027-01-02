package web

import (
	"net/http"
	"net/url"
	"sort"

	"github.com/arif-rachim/renoxium/internal/applog"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// recentErrors is how many of each live app's latest errors count as
// "recent": the dashboard's figure and the errors page use the same number.
const recentErrors = 20

// currentErrors counts the events logged by the version that is live now:
// the alerts count only these, while the error lists keep older ones.
func currentErrors(evs []applog.Event, live int) int {
	n := 0
	for _, e := range evs {
		if e.Version == live {
			n++
		}
	}
	return n
}

// errorRow is one error on the errors page.
type errorRow struct {
	App, Time, Source, Message string
	Plain                      plainError
	Version                    int
	at                         string // the UTC time, for sorting
}

// errorApp is one app in the errors page's filter.
type errorApp struct {
	App     string
	Count   int
	Href    string
	Current bool
}

// errorsPage lists the recent errors of the owner's live apps, newest first,
// optionally for one app (?app=).
func (s *Site) errorsPage(w http.ResponseWriter, r *http.Request) {
	u, ok := s.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/login?next=%2Ferrors", http.StatusSeeOther)
		return
	}
	apps, err := s.platform.Apps(u.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	only := r.URL.Query().Get("app")
	var rows []errorRow
	var filter []errorApp
	total := 0
	for _, a := range apps {
		if a.LiveVersion == 0 {
			continue
		}
		evs, err := s.platform.Logs(a.App, applog.Filter{Stage: platform.Live, Level: "error", Limit: recentErrors})
		if err != nil || len(evs) == 0 {
			continue
		}
		total += len(evs)
		filter = append(filter, errorApp{App: a.App, Count: len(evs), Href: "/errors?app=" + url.QueryEscape(a.App), Current: a.App == only})
		if only != "" && a.App != only {
			continue
		}
		for _, e := range evs {
			t := e.LocalTime
			if t == "" {
				t = e.Time
			}
			row := errorRow{App: a.App, Time: t, Source: e.Source, Message: e.Message, Version: e.Version, at: e.Time, Plain: friendlyError(e.Message)}
			rows = append(rows, row)
		}
	}
	// Newest first across apps: RFC 3339 UTC times sort as text.
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].at > rows[j].at })
	sort.Slice(filter, func(i, j int) bool { return filter[i].Count > filter[j].Count })
	csrf := s.csrfToken(w, r)
	render(w, http.StatusOK, "errors", map[string]any{"User": u, "Rows": rows, "Apps": filter, "Only": only, "Total": total,
		"Shell": s.ownerShell(u, "Errors", "/", csrf)})
}
