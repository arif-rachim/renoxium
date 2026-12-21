package appdef

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

// API holds the settings of an app's API routes (routes with auth api_key).
type API struct {
	CORSOrigins []string `json:"cors_origins,omitempty" jsonschema:"exact origins of web pages on other sites allowed to call the API routes from a browser, e.g. https://app.example.com; leave out when only servers and mobile apps call the API"`
	Docs        string   `json:"docs,omitempty" jsonschema:"public (default) or private: public serves a readable description of the API routes at <app address>/_rx/api and an OpenAPI file at /openapi.json; private shows it only on the owner's API page"`
	Description string   `json:"description,omitempty" jsonschema:"one or two sentences at the top of the API description, e.g. what the API is for; at most 500 characters"`
}

// RouteDoc describes an API route for the people who call it.
type RouteDoc struct {
	Summary  string            `json:"summary" jsonschema:"what the route does, in one sentence"`
	Query    map[string]string `json:"query,omitempty" jsonschema:"query parameters it reads, name to description"`
	Body     map[string]any    `json:"body,omitempty" jsonschema:"an example JSON object it takes as body"`
	Response map[string]any    `json:"response,omitempty" jsonschema:"an example JSON object it answers"`
}

// MaxCORSOrigins is how many origins api.cors_origins may list.
const MaxCORSOrigins = 10

// PublicDocs reports whether the app's API description is public.
func (a *App) PublicDocs() bool { return a.API == nil || a.API.Docs != "private" }

// AllowsOrigin reports whether a browser page on origin may call the API.
func (a *App) AllowsOrigin(origin string) bool {
	if a.API == nil || origin == "" {
		return false
	}
	for _, o := range a.API.CORSOrigins {
		if strings.EqualFold(o, origin) {
			return true
		}
	}
	return false
}

// APIRoutes lists the routes with auth api_key.
func (a *App) APIRoutes() []Route {
	var out []Route
	for _, r := range a.Routes {
		if r.Auth == "api_key" {
			out = append(out, r)
		}
	}
	return out
}

// APIMethods lists the methods of the API routes that serve a path.
func (a *App) APIMethods(path string) []string {
	want := splitPath(path)
	var out []string
	for _, r := range a.Routes {
		if r.Auth != "api_key" {
			continue
		}
		have := splitPath(r.Path)
		if len(have) != len(want) {
			continue
		}
		ok := true
		for i, seg := range have {
			if !strings.HasPrefix(seg, ":") && seg != want[i] {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, r.Method)
		}
	}
	return out
}

func (api *API) validate(add func(string, ...any)) {
	if len(api.CORSOrigins) > MaxCORSOrigins {
		add("api.cors_origins: %d origins; at most %d", len(api.CORSOrigins), MaxCORSOrigins)
	}
	for _, o := range api.CORSOrigins {
		u, err := url.Parse(o)
		local := err == nil && u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
		if err != nil || (u.Scheme != "https" && !local) || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || o == "*" {
			add("api.cors_origins: %q must be an origin such as https://app.example.com (scheme and host, no path; http only for localhost)", o)
		}
	}
	if api.Docs != "" && api.Docs != "public" && api.Docs != "private" {
		add("api.docs must be public or private")
	}
	if n := utf8.RuneCountInString(api.Description); n > 500 {
		add("api.description: %d characters; at most 500", n)
	}
}

func (d *RouteDoc) validate(where string, add func(string, ...any)) {
	if strings.TrimSpace(d.Summary) == "" {
		add("%s: doc.summary is required", where)
	}
	if n := utf8.RuneCountInString(d.Summary); n > 200 {
		add("%s: doc.summary: %d characters; at most 200", where, n)
	}
	if len(d.Query) > 20 {
		add("%s: doc.query: at most 20 parameters", where)
	}
}

// DataOnly reports whether the app has no pages: a data app, whose tables
// are kept in the admin panel and used through its tools (the WhatsApp agent,
// AI assistants), API routes and jobs.
func (a *App) DataOnly() bool {
	for _, r := range a.Routes {
		if r.Auth != "api_key" {
			return false
		}
	}
	return true
}
