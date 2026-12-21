package web

import (
	"net/http"

	"github.com/arif-rachim/renoxium/internal/platform"
)

// /apps/<app>/api: the owner's API keys, for routes with auth api_key that
// the business's other software calls.

func (s *Site) registerAPIKeys() {
	s.mux.HandleFunc("GET /apps/{app}/api", s.apiKeysPage)
	s.mux.HandleFunc("POST /apps/{app}/api", s.apiKeysAction)
}

func (s *Site) renderAPIKeys(w http.ResponseWriter, r *http.Request, app string, status int, errText string, made *platform.APIKey, secret string) {
	keys, err := s.platform.APIKeys(app)
	if err != nil {
		serverError(w, err)
		return
	}
	var routes []string
	if def, _, err := s.platform.Definition(app, 0); err == nil && def != nil {
		for _, rt := range def.Routes {
			if rt.Auth == "api_key" {
				routes = append(routes, rt.Method+" "+rt.Path)
			}
		}
	}
	u, _ := s.currentUser(r)
	render(w, status, "admin_api", map[string]any{"Shell": s.shell(r, u, app, "API", "/apps/"+app+"/api", false), "App": app, "Keys": keys,
		"Routes": routes, "LiveURL": s.platform.URL(app, platform.Live), "CSRF": s.csrfToken(w, r), "Error": errText, "Made": made, "Secret": secret,
		"Max": platform.MaxAPIKeys, "PerMinute": platform.APIKeyPerMinute})
}

func (s *Site) apiKeysPage(w http.ResponseWriter, r *http.Request) {
	if _, app, ok := s.owner(w, r); ok {
		s.renderAPIKeys(w, r, app, http.StatusOK, "", nil, "")
	}
}

// apiKeysAction makes or revokes a key. Only the owner: a key reads and
// changes the app's data through its API routes.
func (s *Site) apiKeysAction(w http.ResponseWriter, r *http.Request) {
	u, app, ok := s.owner(w, r)
	if !ok {
		return
	}
	if !s.checkCSRF(r) {
		http.Error(w, "the form expired; go back and try again", http.StatusForbidden)
		return
	}
	switch r.PostFormValue("action") {
	case "create":
		k, secret, err := s.platform.CreateAPIKey(app, r.PostFormValue("name"), r.PostFormValue("kind") == "test")
		if err != nil {
			s.renderAPIKeys(w, r, app, http.StatusBadRequest, err.Error(), nil, "")
			return
		}
		s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "api_key.created", k.Name+" ("+k.Prefix+"…)")
		// Shown once, on this answer only; never in a redirect or a log.
		w.Header().Set("Cache-Control", "no-store")
		s.renderAPIKeys(w, r, app, http.StatusOK, "", &k, secret)
	case "revoke":
		if err := s.platform.RevokeAPIKey(app, r.PostFormValue("id")); err != nil {
			s.renderAPIKeys(w, r, app, http.StatusBadRequest, err.Error(), nil, "")
			return
		}
		s.platform.RecordActivity(app, callerOf(u), u.Label(), "web", "api_key.revoked", r.PostFormValue("id"))
		http.Redirect(w, r, "/apps/"+app+"/api", http.StatusSeeOther)
	default:
		http.Redirect(w, r, "/apps/"+app+"/api", http.StatusSeeOther)
	}
}
