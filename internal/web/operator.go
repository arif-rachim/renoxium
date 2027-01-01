package web

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/platform"
)

func (s *Site) registerOperator() {
	s.mux.HandleFunc("GET /operator", s.operatorPage("overview"))
	s.mux.HandleFunc("GET /operator/accounts", s.operatorPage("accounts"))
	s.mux.HandleFunc("GET /operator/apps", s.operatorPage("apps"))
	s.mux.HandleFunc("POST /operator/plan", s.operatorPlan)
	s.mux.HandleFunc("POST /operator/suspend", s.operatorSuspend)
	s.mux.HandleFunc("POST /operator/abuse/{id}/resolve", s.operatorResolve)
	s.mux.HandleFunc("GET /operator/growth", s.growthPage("funnel"))
	s.mux.HandleFunc("GET /operator/growth/weeks", s.growthPage("weeks"))
	s.mux.HandleFunc("GET /operator/growth/economics", s.growthPage("economics"))
	s.mux.HandleFunc("GET /operator/growth/templates", s.growthPage("templates"))
	s.mux.HandleFunc("POST /operator/growth", s.operatorGrowth)
	s.mux.HandleFunc("GET /operator/growth.csv", s.operatorGrowthCSV)
}

// operator returns the signed-in operator. Anyone else gets 404, so the page
// does not reveal that it exists.
func (s *Site) operator(w http.ResponseWriter, r *http.Request) (accounts.User, bool) {
	u, ok := s.currentUser(r)
	if !ok || !u.EmailConfirmed || !s.isOperator(u.Email) {
		http.NotFound(w, r)
		return u, false
	}
	return u, true
}

func (s *Site) isOperator(email string) bool {
	if strings.TrimSpace(email) == "" {
		return false // an account without email, or an empty list entry
	}
	for _, o := range s.Operators {
		if strings.EqualFold(strings.TrimSpace(o), email) {
			return true
		}
	}
	return false
}

func (s *Site) operatorPage(tab string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.operatorView(w, r, tab) }
}

func (s *Site) operatorView(w http.ResponseWriter, r *http.Request, tab string) {
	op, ok := s.operator(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	total, perPlan, granted, err := s.accounts.PlanCounts()
	if err != nil {
		serverError(w, err)
		return
	}
	stats, _ := s.platform.Stats()
	// Account plans cost nothing; work apps are each their own subscription.
	workApps := s.platform.PaidWorkApps()
	mrr := platform.WorkAppPriceAED * workApps
	page, size := pageParam(r), listSize(r)
	var list *ListView
	csrf := s.csrfToken(w, r)
	appSearch := q
	if u, err := s.accounts.UserByEmail(q); err == nil {
		appSearch = u.ID // searching an owner's email lists their apps
	}
	switch tab {
	case "accounts":
		users, _ := s.accounts.Users(q, 100000)
		list = &ListView{ID: "accounts", Title: "Accounts", Noun: "account", SearchHint: "Search by name, email or WhatsApp", Total: len(users), Page: page, PageSize: size, Query: q, CSRF: csrf,
			Note:    "An account is a member when it has a card saved. Granting membership here makes it a member by agreement: its apps pay no shop fee and need no work app subscription.",
			Columns: []ListColumn{{Key: "name", Label: "Name"}, {Key: "email", Label: "Email"}, {Key: "phone", Label: "WhatsApp", Tablet: "hidden"}, {Key: "plan", Label: "Plan", Type: "status"}, {Key: "created_at", Label: "Joined", Type: "date"}}}
		from, to := pageOf(len(users), page, size)
		for _, u := range users[from:to] {
			name := ListValue{Text: u.Name}
			if u.Name == "" {
				name = ListValue{Text: "no name", Tone: "muted"}
			}
			email := ListValue{Text: u.Email, Href: "/operator/apps?q=" + url.QueryEscape(u.Email)}
			if u.Email == "" {
				email = ListValue{Text: "no email", Tone: "muted"}
			} else if !u.Verified {
				email.Sub = "unconfirmed"
			}
			plan := u.Plan
			if u.Status != "" {
				plan += " · " + u.Status
			}
			list.Rows = append(list.Rows, ListRow{Name: u.Email, Values: map[string]any{"name": name, "email": email, "phone": u.Phone, "plan": plan, "created_at": u.CreatedAt},
				Actions: []ListAction{{Label: "Set plan", Style: "secondary", Post: "/operator/plan", Hidden: []listKeep{{"user", u.ID}, {"q", q}},
					Select: &ListSelect{Name: "plan", Label: "Plan", Options: []listKeep{{"no grant", "free"}, {"member by agreement", "member"}}}}}})
		}
		list.Build(r)
	case "apps":
		rows, _ := s.platform.AllApps(appSearch, 100000)
		list = &ListView{ID: "apps", Title: "Apps", Noun: "app", SearchHint: "Search by app name or owner's email", Total: len(rows), Page: page, PageSize: size, Query: q, CSRF: csrf,
			Columns: []ListColumn{{Key: "app", Label: "App"}, {Key: "owner", Label: "Owner"}, {Key: "live", Label: "Live", Type: "status"}, {Key: "stripe", Label: "Stripe", Type: "status"}}}
		from, to := pageOf(len(rows), page, size)
		emails := map[string]string{}
		for _, a := range rows[from:to] {
			if _, seen := emails[a.Owner]; !seen {
				if u, err := s.accounts.User(a.Owner); err == nil {
					emails[a.Owner] = u.Label()
				}
			}
			info, _ := s.platform.Info(a.Name)
			app := ListValue{Text: a.Name, Href: info.LiveURL, External: true}
			if a.Suspended != "" {
				app.Sub, app.Tone = "suspended: "+a.Suspended, "bad"
			}
			owner := ListValue{Text: emails[a.Owner], Full: emails[a.Owner]}
			if owner.Text == "" {
				owner = ListValue{Text: "none", Tone: "muted"}
			}
			live := "not published"
			if a.LiveVersion > 0 {
				live = "v" + strconv.Itoa(a.LiveVersion)
			}
			stripe := "none"
			if a.ChargesEnabled {
				stripe = "ready"
			} else if a.StripeAccount != "" {
				stripe = "setting up"
			}
			act := ListAction{Label: "Suspend", Style: "danger", Post: "/operator/suspend", Name: "action", Value: "suspend", Hidden: []listKeep{{"app", a.Name}, {"q", q}},
				Input: &ListInput{Name: "reason", Placeholder: "Reason", Label: "Reason to suspend", Required: true}}
			if a.Suspended != "" {
				act = ListAction{Label: "Bring back", Style: "secondary", Post: "/operator/suspend", Name: "action", Value: "unsuspend", Hidden: []listKeep{{"app", a.Name}, {"q", q}}}
			}
			list.Rows = append(list.Rows, ListRow{Name: a.Name, Values: map[string]any{"app": app, "owner": owner, "live": live, "stripe": stripe}, Actions: []ListAction{act}})
		}
		list.Build(r)
	}
	reports, _ := s.platform.AbuseReports(50)
	open := 0
	for _, rep := range reports {
		if !rep.Resolved {
			open++
		}
	}
	var health any
	if s.Monitor != nil {
		health = s.Monitor.Status()
	}
	here := map[string]string{"overview": "/operator", "accounts": "/operator/accounts", "apps": "/operator/apps"}[tab]
	render(w, http.StatusOK, "operator", map[string]any{"Q": q, "Health": health, "CSRF": csrf, "Accounts": total, "PerPlan": perPlan,
		"Granted": granted, "WorkApps": workApps, "MRR": mrr, "Stats": stats, "List": list, "Reports": reports, "OpenReports": open, "HandledReports": len(reports) - open, "ShowHandled": r.URL.Query().Get("handled") != "",
		"Tab": tab, "Here": here,
		"Shell":      s.ownerShell(op, map[string]string{"overview": "Platform", "accounts": "Accounts", "apps": "Apps"}[tab], here, csrf)})
}

func (s *Site) operatorPlan(w http.ResponseWriter, r *http.Request) {
	op, ok := s.operator(w, r)
	if !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	user, plan := r.PostFormValue("user"), r.PostFormValue("plan")
	if err := s.accounts.GrantPlan(user, plan); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	platform.ForgetPlan(user)
	s.forgetGrowth()
	slog.Info("operator granted plan", "operator", op.Email, "user", user, "plan", plan)
	http.Redirect(w, r, "/operator/accounts?q="+url.QueryEscape(r.PostFormValue("q")), http.StatusSeeOther)
}

func (s *Site) operatorSuspend(w http.ResponseWriter, r *http.Request) {
	op, ok := s.operator(w, r)
	if !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	app := r.PostFormValue("app")
	var err error
	if r.PostFormValue("action") == "unsuspend" {
		err = s.platform.Unsuspend(app)
	} else {
		reason := strings.TrimSpace(r.PostFormValue("reason"))
		if reason == "" {
			reason = "suspended by Renoxium"
		}
		err = s.platform.Suspend(app, reason)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.forgetGrowth()
	slog.Warn("operator changed app", "operator", op.Email, "app", app, "action", r.PostFormValue("action"))
	http.Redirect(w, r, "/operator/apps?q="+url.QueryEscape(r.PostFormValue("q")), http.StatusSeeOther)
}

func (s *Site) operatorResolve(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.operator(w, r); !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.platform.ResolveAbuseReport(id); err != nil {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/operator?handled=1#handled", http.StatusSeeOther)
}
