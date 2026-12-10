package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// What directory reviewers (OpenAI's scan) read: the server instructions
// and every tool's description, input schema and annotations.
func TestWhatReviewersRead(t *testing.T) {
	s := New(nil, Options{ConfirmRename: func(a, n string) string { return "" }, ConfirmDelete: func(a string) string { return "" }})
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := s.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "review"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	instr := cs.InitializeResult().Instructions
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Short instructions: the workflow, not the reference (that is in get_example).
	if len(instr) > 4000 || strings.Contains(instr, "payments.checkout") || !strings.Contains(reference, "payments.checkout") {
		t.Errorf("instructions are %d characters; the reference belongs in get_example", len(instr))
	}
	const idRule = "Renoxium needs no government-issued ID numbers or ID documents (passport, Emirates ID, driver's licence, visa) from users,"
	for _, want := range []string{idRule, "and no card numbers or passwords", "there are no other operations", "The assistant does not execute them",
		// Ask about an existing app only when it does the same job for the same business.
		"same business and same kind of app", "Otherwise create the new app without asking",
		// Things ChatGPT claimed without a tool call in the from-scratch runs.
		"A preview sign-in code the owner or a tester asks for, in any chat, is in get_sign_in_code {app, phone_or_email}",
		"preview_tables say what was kept, reset or dropped",
		"the owner starts a new chat", "Renoxium has no public docs on the web", "realtime", "uploads", "emails", "data-types (form bodies",
		"copy their values from unsaved_preview_changes into the seed", "from_page", "try_page",
		"(test rows too)", "Before handing the preview back, call clear_test_rows"} {
		if !strings.Contains(instr, want) {
			t.Errorf("instructions lack %q", want)
		}
	}
	// No government ID words anywhere else that reviewers read.
	idWords := regexp.MustCompile(`(?i)passport|emirates id|national id|licen[cs]e|\bssn\b|\bvisas?\b|\bkyc\b`)
	all, _ := json.Marshal(res.Tools)
	for _, text := range []string{strings.Replace(instr, idRule, "", 1), string(all)} {
		if m := idWords.FindString(text); m != "" {
			i := strings.Index(text, m)
			t.Errorf("reviewers read %q: …%s…", m, text[max(0, i-80):min(len(text), i+40)])
		}
	}
	if m := idWords.FindAllString(strings.Replace(reference, "(passport, Emirates ID, driver's licence, visa)", "", 1), -1); len(m) > 0 {
		t.Errorf("the reference mentions %v", m)
	}

	want := map[string]struct{ readOnly, destructive, openWorld bool }{
		"list_apps": {true, false, false}, "get_app": {true, false, false}, "get_app_outline": {true, false, false}, "get_app_parts": {true, false, false}, "get_example": {true, false, false}, "get_logs": {true, false, false}, "get_sign_in_code": {true, false, false},
		"get_pick": {true, false, false}, "get_recent_picks": {true, false, false},
		"create_app": {false, false, false}, "apply_change": {false, false, false}, "patch_app": {false, false, false},
		"upload_file": {false, false, true}, "publish": {false, false, false},
		"view_page": {true, false, false}, "view_live_page": {true, false, false}, "submit_form": {false, true, false},
		"upload_as_visitor": {false, false, false}, "try_scheduled_jobs": {false, false, false}, "clear_test_rows": {false, true, false}, "try_page": {false, true, true}, "change_preview_row": {false, true, false},
		"edit_app": {false, false, false}, "create_test_visitor": {false, false, false}, "screenshot_preview": {true, false, true},
		"rename_app": {false, false, false}, "delete_app": {false, false, false},
	}
	if len(res.Tools) != len(want) {
		t.Fatalf("%d tools, want %d", len(res.Tools), len(want))
	}
	for _, tool := range res.Tools {
		w, a := want[tool.Name], tool.Annotations
		if a == nil || a.Title == "" || a.ReadOnlyHint != w.readOnly || a.DestructiveHint == nil || *a.DestructiveHint != w.destructive ||
			a.OpenWorldHint == nil || *a.OpenWorldHint != w.openWorld {
			t.Errorf("%s annotations %+v, want %+v", tool.Name, a, w)
		}
		// Every input property is described and no other property is accepted.
		var schema map[string]any
		b, _ := json.Marshal(tool.InputSchema)
		json.Unmarshal(b, &schema)
		checkSchema(t, tool.Name, schema)
		checkTyped(t, tool.Name, schema)
		// Results may gain fields: clients that keep an older tool list
		// must not reject them ("Structured content does not match").
		if tool.OutputSchema != nil {
			out, _ := json.Marshal(tool.OutputSchema)
			if strings.Contains(string(out), `"additionalProperties":false`) {
				t.Errorf("%s: its output schema refuses fields added later", tool.Name)
			}
		}
	}
	// What a visitor does is one tool per operation: none takes an HTTP
	// method, a stage or a command that would choose the operation.
	// Reading an app is one tool per operation too, with no mode switch.
	for _, tool := range res.Tools {
		b, _ := json.Marshal(tool.InputSchema)
		for _, mode := range []string{`"outline"`, `"only"`, `"with_reference"`} {
			if strings.HasPrefix(tool.Name, "get_") && strings.Contains(string(b), mode) {
				t.Errorf("%s takes %s: each way of reading is a tool of its own", tool.Name, mode)
			}
		}
	}
	visitorTools := map[string]bool{"view_page": true, "view_live_page": true, "submit_form": true, "upload_as_visitor": true, "try_scheduled_jobs": true}
	for _, tool := range res.Tools {
		if !visitorTools[tool.Name] {
			continue
		}
		b, _ := json.Marshal(tool.InputSchema)
		for _, generic := range []string{`"method"`, `"stage"`, `"command"`, `"admin"`, `"files"`, `"job"`} {
			if strings.Contains(string(b), generic) {
				t.Errorf("%s takes %s: each operation is a tool of its own", tool.Name, generic)
			}
		}
		if strings.Contains(string(b), "/_rx/") || strings.Contains(tool.Description, "/_rx/") {
			t.Errorf("%s names a platform address: a tool describes its own operation", tool.Name)
		}
	}
	says := map[string]string{"create_app": "not executed by the assistant", "apply_change": "not executed by the assistant", "patch_app": "not executed by the assistant",
		"publish": "changes nothing live", "view_page": "nothing on the live site is modified",
		"view_live_page": "nothing on the live site is modified", "submit_form": "nothing on the live site is modified",
		"upload_as_visitor": "does not reach the live site", "try_scheduled_jobs": "nothing on the live site is modified", "change_preview_row": "nothing on the live site is modified",
		"edit_app": "not executed by the assistant", "create_test_visitor": "does not reach the live site", "screenshot_preview": "the live site is not opened",
		"get_sign_in_code": "live sign-in messages are not shown here",
		"rename_app":       "This call changes nothing", "delete_app": "This call changes nothing"}
	for _, tool := range res.Tools {
		if want, ok := says[tool.Name]; ok && !strings.Contains(tool.Description, want) {
			t.Errorf("%s's description does not say %q", tool.Name, want)
		}
	}
}

func checkSchema(t *testing.T, path string, s map[string]any) {
	t.Helper()
	if props, ok := s["properties"].(map[string]any); ok {
		if s["additionalProperties"] != false {
			t.Errorf("%s accepts other properties", path)
		}
		for k, v := range props {
			p, _ := v.(map[string]any)
			if d, _ := p["description"].(string); d == "" {
				t.Errorf("%s.%s has no description", path, k)
			}
			// Directories refuse a parameter whose schema names no type.
			if _, typed := p["type"]; !typed {
				t.Errorf("%s.%s has no type", path, k)
			}
			checkSchema(t, path+"."+k, p)
		}
	}
	if items, ok := s["items"].(map[string]any); ok {
		checkSchema(t, path+"[]", items)
	}
}

// checkTyped finds values a directory cannot type: "anything" (an empty
// schema or additionalProperties true) and "this or null" for parameters
// that are simply left out when not given.
func checkTyped(t *testing.T, path string, v any) {
	t.Helper()
	s, ok := v.(map[string]any)
	if !ok {
		return
	}
	if len(s) == 0 {
		t.Errorf("%s may be anything", path)
	}
	if s["additionalProperties"] == true {
		t.Errorf("%s holds values of any type", path)
	}
	if types, ok := s["type"].([]any); ok && len(types) == 2 && (types[0] == "null" || types[1] == "null") {
		t.Errorf("%s is %v: leave the parameter out instead of null", path, types)
	}
	for _, k := range []string{"properties", "$defs"} {
		if props, ok := s[k].(map[string]any); ok {
			for name, sub := range props {
				checkTyped(t, path+"."+name, sub)
			}
		}
	}
	checkTyped(t, path+"[]", s["items"])
	checkTyped(t, path+"{}", s["additionalProperties"])
}

// The places a preview sign-in code is asked for say where it is.
func TestCodesAreFindable(t *testing.T) {
	s := New(nil, Options{ConfirmRename: func(a, n string) string { return "" }, ConfirmDelete: func(a string) string { return "" }})
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	s.Connect(ctx, st, nil)
	cs, _ := mcp.NewClient(&mcp.Implementation{Name: "x"}, nil).Connect(ctx, ct, nil)
	res, _ := cs.ListTools(ctx, nil)
	for _, tool := range res.Tools {
		if (tool.Name == "create_test_visitor" || tool.Name == "get_logs") && (!strings.Contains(tool.Description, `kind`) || !strings.Contains(tool.Description, "get_sign_in_code")) {
			t.Errorf("%s does not say where preview codes are", tool.Name)
		}
	}
}

// A job's email said "0.3333333333333333 days": the reference says how to
// format numbers next to emails.
func TestReferenceFormatsNumbersInMessages(t *testing.T) {
	if !strings.Contains(reference, "toFixed") || !strings.Contains(reference, "0.3333333333333333") {
		t.Fatal("the reference does not say how to format numbers in messages")
	}
}

// Notes from real runs (Intl missing in scripts, escaped query values,
// hidden cards shown, req.body read for a form, pf_ ids used as images,
// role checks by any phone field, single backslashes in RegExp strings,
// step/min mismatches, on_payment contract, 2,028 for a year, 999-day
// sentinels) are in the reference part they are about.
func TestReferenceNotesFromRuns(t *testing.T) {
	part := map[string]string{}
	for _, p := range refParts {
		part[p.Key] += p.Text
	}
	want := map[string][]string{
		"app-definition": {`reference part "pages"`},
		"pages": {"[hidden]{display:none!important}", "data attributes", "%26lang%3dar", "build the whole\n  href in the script",
			`step="any"`, "2028, not 2,028", "no sales yet"},
		"data-types": {"req.body is null for it", "multipart/form-data", `new RegExp("^\\d{4}$")`, `reference part "dates"`},
		"dates": {"There is no Intl", "dates.format(", "dates.parse(", "dates.today()", "dates.startOfToday()", "dates.zone", `"2026-12-04T23:47:51.511Z"`,
			"datetime(?)", "ready_at"},
		"visitor-accounts": {"req.user.verified", "role", "proves nothing"},
		"payments": {`req.path "/_rx/payment"`, `{text: "ok"}`, "returning nothing is logged as an error", "preview.buyer@example.com",
			"crypto.randomId(8)", "WHERE reference = ?"},
		"uploads": {`"pf_" and 32 hex characters`, "/_rx/files/pf_... answers 404", "files.url(row.document)", "never arrive"},
	}
	for key, phrases := range want {
		for _, ph := range phrases {
			if !strings.Contains(part[key], ph) {
				t.Errorf("reference part %s lacks %q", key, ph)
			}
		}
	}
}

// Details moved out of the instructions to make room are in the tools they
// are about.
func TestMovedDetailsAreInTheirTools(t *testing.T) {
	s := New(nil, Options{ConfirmRename: func(a, n string) string { return "" }, ConfirmDelete: func(a string) string { return "" }})
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	s.Connect(ctx, st, nil)
	cs, _ := mcp.NewClient(&mcp.Implementation{Name: "x"}, nil).Connect(ctx, ct, nil)
	res, _ := cs.ListTools(ctx, nil)
	want := map[string]string{
		"apply_change": "Only for a definition written from scratch",
		"edit_app":     "Brand colour, font and logo are in the settings row",
		"upload_file":  "the attachment itself, not converted",
		"create_app":   "give the business's data in the same call",
		"get_logs":     "kind",
	}
	for _, tool := range res.Tools {
		if w, ok := want[tool.Name]; ok && !strings.Contains(tool.Description, w) {
			t.Errorf("%s's description lacks %q", tool.Name, w)
		}
	}
}

// noor-distribution's assistant refused a change, thinking it would wipe
// the preview's check-ins ("replaces its private preview database"). The
// change tools say which rows a change keeps, and none says it replaces
// the preview's data.
func TestChangeToolsSayWhatPreviewRowsAreKept(t *testing.T) {
	s := New(nil, Options{ConfirmRename: func(a, n string) string { return "" }, ConfirmDelete: func(a string) string { return "" }})
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	s.Connect(ctx, st, nil)
	cs, _ := mcp.NewClient(&mcp.Implementation{Name: "x"}, nil).Connect(ctx, ct, nil)
	res, _ := cs.ListTools(ctx, nil)
	n := 0
	for _, tool := range res.Tools {
		switch tool.Name {
		case "apply_change", "patch_app", "edit_app":
			n++
			if !strings.Contains(tool.Description, "A change keeps the preview's data: every row stays with its id") ||
				!strings.Contains(tool.Description, "seed rows the change adds, changes or removes are applied to the preview") ||
				!strings.Contains(tool.Description, "the first change after a publish starts the preview again from a copy of the live data") ||
				!strings.Contains(tool.Description, "(preview_tables)") {
				t.Errorf("%s does not say which preview rows a change keeps", tool.Name)
			}
			if strings.Contains(tool.Description, "replacing the previous preview and its data") {
				t.Errorf("%s still says a change replaces the preview's data", tool.Name)
			}
		}
	}
	if n != 3 {
		t.Fatalf("found %d change tools", n)
	}
}

// noor-distribution's chat showed "Creating Test Visitor Account" for
// minutes; nothing told whether the tool was slow. Every tool call's time
// is in the server log.
func TestToolCallsAreTimed(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)
	s := New(nil, Options{ConfirmRename: func(a, n string) string { return "" }, ConfirmDelete: func(a string) string { return "" }})
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	s.Connect(ctx, st, nil)
	cs, _ := mcp.NewClient(&mcp.Implementation{Name: "x"}, nil).Connect(ctx, ct, nil)
	cs.CallTool(ctx, &mcp.CallToolParams{Name: "get_example", Arguments: map[string]any{"reference_only": true}})
	if got := buf.String(); !strings.Contains(got, "msg=\"mcp tool\" tool=get_example ms=") {
		t.Fatalf("log: %s", got)
	}
}
