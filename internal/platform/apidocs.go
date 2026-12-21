package platform

import (
	"context"
	"bytes"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// The API description of an app: a readable page at /_rx/api and an
// OpenAPI 3.1 file at /openapi.json, both built from the routes with auth
// api_key and their doc. CORS for those routes is answered here too.

// APIDocsPath and OpenAPIPath are where an app describes its API routes.
const (
	APIDocsPath = "/_rx/api"
	OpenAPIPath = "/openapi.json"
)

// corsAllowHeaders are the request headers a browser page may send to an API.
const corsAllowHeaders = "Authorization, Content-Type, Accept, Idempotency-Key, X-Request-Id"

// servePreflight answers a browser's CORS preflight (OPTIONS) for an API
// path: allowed only for an origin in api.cors_origins, and never with
// credentials, since API routes act for a key, not for a signed-in visitor.
func servePreflight(w http.ResponseWriter, r *http.Request, def *appdef.App) {
	methods := def.APIMethods(r.URL.Path)
	origin := r.Header.Get("Origin")
	h := w.Header()
	h.Add("Vary", "Origin")
	if len(methods) == 0 || !def.AllowsOrigin(origin) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	h.Set("Access-Control-Allow-Origin", origin)
	h.Set("Access-Control-Allow-Methods", strings.Join(append(methods, "OPTIONS"), ", "))
	h.Set("Access-Control-Allow-Headers", corsAllowHeaders)
	h.Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
}

// corsHeaders lets an allowed browser page read the answer of an API route.
func corsHeaders(h http.Header, r *http.Request, def *appdef.App, route *appdef.Route) {
	if route == nil || route.Auth != "api_key" {
		return
	}
	h.Add("Vary", "Origin")
	if origin := r.Header.Get("Origin"); def.AllowsOrigin(origin) {
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Access-Control-Expose-Headers", "X-Request-Id")
	}
}

// openAPIPath turns /orders/:id into /orders/{id}.
func openAPIPath(path string) string {
	segs := strings.Split(path, "/")
	for i, s := range segs {
		if strings.HasPrefix(s, ":") && len(s) > 1 {
			segs[i] = "{" + s[1:] + "}"
		}
	}
	return strings.Join(segs, "/")
}

// OpenAPI is the OpenAPI 3.1 description of an app stage's API routes.
func (p *Platform) OpenAPI(app, stageName string) ([]byte, error) {
	st, err := p.loadStage(app, stageName)
	if err != nil {
		return nil, err
	}
	if st == nil || len(st.def.APIRoutes()) == 0 {
		return nil, errors.New("this app has no API routes")
	}
	return openAPIDoc(app, p.URL(app, stageName), st.version, st.def)
}

func openAPIDoc(app, server string, version int, def *appdef.App) ([]byte, error) {
	paths := map[string]map[string]any{}
	for _, r := range def.APIRoutes() {
		op := map[string]any{
			"responses": map[string]any{
				"200": map[string]any{"description": "OK"},
				"401": map[string]any{"description": "No valid API key"},
				"429": map[string]any{"description": "Too many requests for this key"},
			},
		}
		var params []any
		for _, name := range appdef.PathParams(r.Path) {
			params = append(params, map[string]any{"name": name, "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
		}
		if r.Doc != nil {
			op["summary"] = r.Doc.Summary
			names := make([]string, 0, len(r.Doc.Query))
			for n := range r.Doc.Query {
				names = append(names, n)
			}
			sort.Strings(names)
			for _, n := range names {
				params = append(params, map[string]any{"name": n, "in": "query", "description": r.Doc.Query[n], "schema": map[string]any{"type": "string"}})
			}
			if r.Doc.Body != nil {
				op["requestBody"] = map[string]any{"content": map[string]any{"application/json": map[string]any{"example": r.Doc.Body}}}
			}
			if r.Doc.Response != nil {
				op["responses"].(map[string]any)["200"] = map[string]any{"description": "OK",
					"content": map[string]any{"application/json": map[string]any{"example": r.Doc.Response}}}
			}
		}
		if len(params) > 0 {
			op["parameters"] = params
		}
		path := openAPIPath(r.Path)
		if paths[path] == nil {
			paths[path] = map[string]any{}
		}
		paths[path][strings.ToLower(r.Method)] = op
	}
	info := map[string]any{"title": app + " API", "version": "v" + strconv.Itoa(version)}
	if def.API != nil && def.API.Description != "" {
		info["description"] = def.API.Description
	}
	doc := map[string]any{
		"openapi":    "3.1.0",
		"info":       info,
		"servers":    []any{map[string]any{"url": server}},
		"security":   []any{map[string]any{"apiKey": []any{}}},
		"components": map[string]any{"securitySchemes": map[string]any{"apiKey": map[string]any{"type": "http", "scheme": "bearer", "description": "A key the app's owner makes on the app's API page"}}},
		"paths":      paths,
	}
	return json.MarshalIndent(doc, "", "  ")
}

type apiDocRoute struct {
	Method, Path, Summary string
	Query                 map[string]string
	Body, Response        string
	Curl                  string
}

var apiDocsTmpl = template.Must(template.New("api").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>{{.App}} API</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:820px;margin:0 auto;padding:24px;color:#1a1a1a}code,pre{font:14px ui-monospace,monospace}
pre{background:#f4f4f2;padding:12px;border-radius:8px;overflow:auto}.m{display:inline-block;min-width:64px;font-weight:700}section{border-top:1px solid #ddd;padding:12px 0}
.muted{color:#666}</style></head><body>
<h1>{{.App}} API</h1>{{with .Description}}<p>{{.}}</p>{{end}}
<p>Base address: <code>{{.Server}}</code>. Send the key the business gave you as <code>Authorization: Bearer &lt;key&gt;</code> and JSON bodies with <code>Content-Type: application/json</code>.
Without a valid key the answer is <code>401</code>; past {{.PerMinute}} requests a minute for one key, <code>429</code>.{{if .Test}} This is the preview: it takes test keys (<code>rx_test_…</code>).{{end}}</p>
<p class="muted">Machine-readable: <a href="{{.OpenAPI}}">OpenAPI</a>.</p>
{{range .Routes}}<section><h2><span class="m">{{.Method}}</span><code>{{.Path}}</code></h2>{{with .Summary}}<p>{{.}}</p>{{end}}
{{if .Query}}<p>Query parameters:</p><ul>{{range $k, $v := .Query}}<li><code>{{$k}}</code>: {{$v}}</li>{{end}}</ul>{{end}}
{{with .Body}}<p>Example body:</p><pre>{{.}}</pre>{{end}}{{with .Response}}<p>Example answer:</p><pre>{{.}}</pre>{{end}}
<pre>{{.Curl}}</pre></section>{{end}}
<p class="muted">Served by Renoxium.</p></body></html>`))

// APIDocsHTML is the readable description of an app stage's API routes.
func (p *Platform) APIDocsHTML(app, stageName string) ([]byte, error) {
	st, err := p.loadStage(app, stageName)
	if err != nil {
		return nil, err
	}
	if st == nil || len(st.def.APIRoutes()) == 0 {
		return nil, errors.New("this app has no API routes")
	}
	server := p.URL(app, stageName)
	var routes []apiDocRoute
	for _, r := range st.def.APIRoutes() {
		d := apiDocRoute{Method: r.Method, Path: r.Path}
		curl := "curl -X " + r.Method + " '" + server + r.Path + "' -H 'Authorization: Bearer $KEY'"
		if r.Doc != nil {
			d.Summary, d.Query = r.Doc.Summary, r.Doc.Query
			if r.Doc.Body != nil {
				b, _ := json.MarshalIndent(r.Doc.Body, "", "  ")
				d.Body = string(b)
				compact, _ := json.Marshal(r.Doc.Body)
				curl += " -H 'Content-Type: application/json' -d '" + strings.ReplaceAll(string(compact), "'", `'\''`) + "'"
			}
			if r.Doc.Response != nil {
				b, _ := json.MarshalIndent(r.Doc.Response, "", "  ")
				d.Response = string(b)
			}
		}
		d.Curl = curl
		routes = append(routes, d)
	}
	desc := ""
	if st.def.API != nil {
		desc = st.def.API.Description
	}
	var buf bytes.Buffer
	err = apiDocsTmpl.Execute(&buf, map[string]any{"App": app, "Description": desc, "Server": server, "Routes": routes,
		"PerMinute": APIKeyPerMinute, "Test": stageName == Preview, "OpenAPI": OpenAPIPath})
	return buf.Bytes(), err
}

// serveAPIDocs answers /_rx/api and /openapi.json on the app's address.
func (p *Platform) serveAPIDocs(w http.ResponseWriter, r *http.Request, st *stage) {
	if len(st.def.APIRoutes()) == 0 || !st.def.PublicDocs() {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	var body []byte
	var err error
	if r.URL.Path == OpenAPIPath {
		body, err = openAPIDoc(st.app, p.URL(st.app, st.name), st.version, st.def)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Access-Control-Allow-Origin", "*") // a description of public routes, no data
	} else {
		body, err = p.APIDocsHTML(st.app, st.name)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	}
	if err != nil {
		http.Error(w, "the API description could not be built", http.StatusInternalServerError)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=60")
	w.Write(body)
}

// dataAppHome is the address of a data app: it has no pages of its own.
func (p *Platform) dataAppHome(ctx context.Context, st *stage) result {
	name, _ := p.brandOf(ctx, st, "en")
	if name == "" {
		name = st.app
	}
	body := sysPage(sysPageData{Title: name, Heading: name,
		Body: "<p>This business keeps its data on Renoxium and answers its customers on WhatsApp. It has no web pages here.</p>"})
	return result{status: http.StatusOK, contentType: "text/html; charset=utf-8", body: body}
}
