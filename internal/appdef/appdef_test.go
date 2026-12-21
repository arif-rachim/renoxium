package appdef

import (
	"strings"
	"testing"
)

func TestValidateReportsProblems(t *testing.T) {
	a := &App{
		Tables:    []Table{{Name: "Products", Columns: []Column{{Name: "id", Type: "text"}, {Name: "x", Type: "money"}}}},
		Templates: map[string]string{"home": "{{.Broken"},
		Routes: []Route{
			{Method: "GET", Path: "/", Template: "missing"},
			{Method: "PUT", Path: "nope", Script: "s"},
			{Method: "GET", Path: "/_rx/log", Template: "home"},
		},
	}
	got := strings.Join(a.Validate(), "\n")
	for _, want := range []string{"table \"Products\"", "added automatically", "unknown type \"money\"", "templates:", "method PUT is only for API routes",
		"path must start with /", "reserved", "script \"s\" is not defined"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing problem %q in:\n%s", want, got)
		}
	}
}

// "access": "token" marks a GET page without sign-in reached by its link:
// it needs a path parameter and a script.
func TestValidateAccessToken(t *testing.T) {
	a := &App{
		Scripts:   map[string]string{"s": "function handle(req) { return {text: 'x'} }"},
		Templates: map[string]string{"t": "x"},
		Routes: []Route{
			{Method: "GET", Path: "/orders/:token", Script: "s", Access: "token"},
		},
	}
	if problems := a.Validate(); len(problems) != 0 {
		t.Fatalf("good token route: %v", problems)
	}
	for _, c := range []struct {
		r    Route
		want string
	}{
		{Route{Method: "POST", Path: "/orders/:token", Script: "s", Access: "token"}, "is for GET routes with a path parameter"},
		{Route{Method: "GET", Path: "/orders", Script: "s", Access: "token"}, "is for GET routes with a path parameter"},
		{Route{Method: "GET", Path: "/orders/:token", Script: "s", Access: "token", Auth: "user"}, "with auth \"user\" leave access out"},
		{Route{Method: "GET", Path: "/orders/:token", Template: "t", Access: "token"}, "needs a script"},
		{Route{Method: "GET", Path: "/orders/:token", Script: "s", Access: "link"}, "access must be empty or \"token\""},
	} {
		a.Routes = []Route{c.r}
		if got := strings.Join(a.Validate(), "\n"); !strings.Contains(got, c.want) {
			t.Errorf("%+v: want %q in %q", c.r, c.want, got)
		}
	}
}

func TestMatch(t *testing.T) {
	a := &App{Routes: []Route{{Method: "GET", Path: "/"}, {Method: "GET", Path: "/products/:id"}}}
	if r, _ := a.Match("GET", "/"); r == nil || r.Path != "/" {
		t.Fatal("root not matched")
	}
	r, p := a.Match("GET", "/products/42")
	if r == nil || p["id"] != "42" {
		t.Fatalf("got %v %v", r, p)
	}
	if r, _ := a.Match("POST", "/"); r != nil {
		t.Fatal("method ignored")
	}
}

func TestFixStyleSlots(t *testing.T) {
	head := `<head>{{template "css" .}}{{template "css_extra" .}}</head>`
	a := &App{Templates: map[string]string{"page": head, "css": "<style>a{}</style>", "css_extra": ".hero{color:red}"}}
	fixed, problems := a.FixStyleSlots()
	if len(fixed) != 1 || len(problems) != 0 || a.Templates["css_extra"] != "<style>\n.hero{color:red}\n</style>" {
		t.Fatalf("bare CSS: %q %q %q", fixed, problems, a.Templates["css_extra"])
	}
	a.Templates["css_extra"] = "<style>a{}</style>\n.hero{color:red}"
	if _, problems := a.FixStyleSlots(); len(problems) != 1 || !strings.Contains(problems[0], "show as text") {
		t.Fatalf("text after style: %q", problems)
	}
	a.Templates["css_extra"] = "{{if .x}}<style>a{}</style>{{end}}<link rel=\"stylesheet\" href=\"https://fonts.googleapis.com/x\">"
	if fixed, problems := a.FixStyleSlots(); len(fixed)+len(problems) != 0 {
		t.Fatalf("good slot: %q %q", fixed, problems)
	}
	// Included inside <style> by the page: the slot is CSS by design.
	a.Templates["page"] = `<style>{{template "css_extra" .}}</style>`
	a.Templates["css_extra"] = ".hero{color:red}"
	if fixed, problems := a.FixStyleSlots(); len(fixed)+len(problems) != 0 || a.Templates["css_extra"] != ".hero{color:red}" {
		t.Fatalf("inside style: %q %q", fixed, problems)
	}
}

func TestAnnotateSource(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"home", "<div class=\"a\">\n  <p>{{.X}}</p>\n</div>", "<div data-rx=\"home:1:1\" class=\"a\">\n  <p data-rx=\"home:2:3\">{{.X}}</p>\n</div>"},
		{"t", `<a href="{{.U}}">`, `<a data-rx="t:1:1" href="{{.U}}">`},
		{"t", `{{if lt .A 3}}<b>x</b>{{end}}`, `{{if lt .A 3}}<b data-rx="t:1:15">x</b>{{end}}`},
		{"t", `<script>if (a<b) x()</script><i>y</i>`, `<script>if (a<b) x()</script><i data-rx="t:1:30">y</i>`},
		{"t", `<!-- <div> -->`, `<!-- <div> -->`},
		{"t", `<html><head><meta charset="utf-8"></head><body>`, `<html><head><meta charset="utf-8"></head><body data-rx="t:1:42">`},
		{"t", `<div data-rx="x:9">`, `<div data-rx="x:9">`},
		{"t", "<style>\na<b{}\n</style>\n<p>", "<style>\na<b{}\n</style>\n<p data-rx=\"t:4:1\">"},
		{"t", "<p>é</p><i>", `<p data-rx="t:1:1">é</p><i data-rx="t:1:9">`}, // the column counts characters
		{"a\"b", `<br/>`, `<br data-rx="a&#34;b:1:1"/>`},
	} {
		if got := AnnotateSource(c.name, c.src); got != c.want {
			t.Errorf("%q:\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}
