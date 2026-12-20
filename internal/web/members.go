package web

import (
	"fmt"
	"net/http"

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
	entries, err := s.platform.Activity(app, 200)
	if err != nil {
		serverError(w, err)
		return
	}
	render(w, http.StatusOK, "admin_activity", map[string]any{"Shell": s.shell(r, u, app, "Activity", "/apps/"+app+"/activity", false), "App": app, "Entries": entries})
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
