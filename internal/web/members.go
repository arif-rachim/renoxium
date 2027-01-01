package web

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/email"
	"github.com/arif-rachim/renoxium/internal/platform"
)

func (s *Site) registerActivity() {
	s.mux.HandleFunc("GET /apps/{app}/activity", s.activityPage)
}

// activityPage shows who changed, published and managed the app.
func (s *Site) activityPage(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.allowed(w, r, platform.ActActivity)
	if !ok {
		return
	}
	page, size, q := pageParam(r), listSize(r), r.URL.Query().Get("q")
	entries, total, err := s.platform.ActivityPage(app, q, page, size)
	if err != nil {
		serverError(w, err)
		return
	}
	var rows []ListRow
	for _, e := range entries {
		rows = append(rows, ListRow{Values: map[string]any{"at": e.At, "who": e.ActorLabel, "where": activityChannel(e.Channel), "what": activityAction(e.Action), "detail": e.Detail}})
	}
	lv := &ListView{Title: "Activity", Noun: "entry", Nouns: "entries", SearchHint: "Search by person, action or detail", Rows: rows, Total: total, Page: page, PageSize: size, Query: q,
		EmptyState: "Nothing yet. Who changed, published and managed the app shows here, newest first, for a year.",
		Columns: []ListColumn{{Key: "at", Label: "When", Type: "date", Mobile: "secondary"}, {Key: "who", Label: "Who", Mobile: "secondary"}, {Key: "where", Label: "Where", Mobile: "hidden", Tablet: "hidden"},
			{Key: "what", Label: "What", Mobile: "title"}, {Key: "detail", Label: "Detail", Mobile: "hidden"}}}
	render(w, http.StatusOK, "admin_activity", map[string]any{"Shell": s.shell(r, u, app, "Activity", "/apps/"+app+"/activity", false), "App": app, "List": lv.Build(r)})
}

func activityChannel(ch string) string {
	switch {
	case ch == "web":
		return "Renoxium website"
	case ch == "mcp":
		return "AI assistant"
	case strings.HasPrefix(ch, "mcp:"):
		return "AI assistant (" + strings.TrimPrefix(ch, "mcp:") + ")"
	}
	return ch
}

// activityActions names the recorded actions in words; an action not listed reads as its code with spaces.
var activityActions = map[string]string{
	"version.saved": "Saved a new version", "publish": "Published", "plan.changed": "Changed the plan",
	"payment.refund": "Refunded a payment", "payment.capture": "Took a card hold", "payment.release": "Released a card hold",
	"payment.cancel_subscription": "Cancelled a subscription", "payment.connect_ziina": "Connected Ziina", "payment.disconnect_ziina": "Disconnected Ziina",
	"member.invited": "Invited a member", "member.joined": "Member joined", "member.link": "Made an invitation link", "member.may_publish": "Changed who may publish",
	"member.removed": "Removed a member", "member.cancelled": "Cancelled an invitation", "domain.changed": "Changed the domain",
	"transfer.started": "Offered the app to a new owner", "transfer.cancelled": "Cancelled the transfer", "transfer.accepted": "Took over the app",
	"api_key.created": "Made an API key", "api_key.revoked": "Revoked an API key", "connection.changed": "Changed a connection", "app.renamed": "Renamed the app",
}

func activityAction(a string) string {
	if t, ok := activityActions[a]; ok {
		return t
	}
	return strings.NewReplacer(".", " ", "_", " ").Replace(a)
}

// ownerAccount is the account that owns app, when it has a confirmed email.
func (s *Site) ownerAccount(app string) (accounts.User, bool) {
	o, err := s.accounts.User(s.platform.OwnerOf(app))
	return o, err == nil && o.Email != "" && o.EmailConfirmed
}

// editorJoined tells the owner that an invited editor accepted.
func (s *Site) editorJoined(r *http.Request, app string, editor accounts.User) {
	o, ok := s.ownerAccount(app)
	if !ok {
		return
	}
	s.send(r.Context(), email.Message{To: o.Email, Tag: "editor_joined", ReplyTo: editor.Email, Subject: editor.Label() + " can now edit " + app,
		Text: editor.Label() + " accepted your invitation and can now change " + app + " on Renoxium.\n\nSee and change who helps run the app:\n\n" +
			s.base + "/apps/" + app + "/members\n"})
}

// editorPublished tells the owner that an editor made a version live, at
// most once an hour per app; the activity page has every publish.
func (s *Site) editorPublished(r *http.Request, app string, editor accounts.User, version int) {
	o, ok := s.ownerAccount(app)
	if !ok || !s.publishNotices.allow("editor-publish:"+app) {
		return
	}
	s.send(r.Context(), email.Message{To: o.Email, Tag: "editor_published", ReplyTo: editor.Email,
		Subject: fmt.Sprintf("%s published %s version %d", editor.Label(), app, version),
		Text:    fmt.Sprintf("%s published version %d of %s.\n\nSee what changed and who changed it:\n\n%s/apps/%s/activity\n", editor.Label(), version, app, s.base, app)})
}
