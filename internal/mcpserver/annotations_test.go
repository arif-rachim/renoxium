package mcpserver

import "testing"

// ChatGPT asked for permission on nearly every call of a test run (56
// prompts in 4 minutes) while every test tool was marked destructive and
// open-world; the annotations now say what each tool can really do. A tool
// review then pointed out that try_page can lose data and reach other
// sites: it sends the page's forms and clicks its buttons (a button may
// delete a row), and its browser loads public files from other sites, as
// screenshot_preview's does. submit_form sends forms too.
func TestPreviewToolAnnotations(t *testing.T) {
	want := map[string]struct{ readOnly, destructive, openWorld bool }{
		"view_page": {true, false, false}, "screenshot_preview": {true, false, true},
		"submit_form": {false, true, false}, "try_page": {false, true, true}, "create_test_visitor": {false, false, false},
		"upload_as_visitor": {false, false, false}, "clear_test_rows": {false, true, false}, "try_scheduled_jobs": {false, false, false},
		"change_preview_row": {false, true, false},
		"apply_change":       {false, false, false}, "patch_app": {false, false, false}, "edit_app": {false, false, false},
		"get_sign_in_code": {true, false, false}, "get_pick": {true, false, false}, "get_recent_picks": {true, false, false},
	}
	seen := 0
	for _, tool := range listTools(t) {
		w, ok := want[tool.Name]
		if !ok {
			continue
		}
		seen++
		a := tool.Annotations
		if a.ReadOnlyHint != w.readOnly || a.DestructiveHint == nil || *a.DestructiveHint != w.destructive || a.OpenWorldHint == nil || *a.OpenWorldHint != w.openWorld {
			t.Errorf("%s: readOnly %v destructive %v openWorld %v; want %v %v %v",
				tool.Name, a.ReadOnlyHint, deref(a.DestructiveHint), deref(a.OpenWorldHint), w.readOnly, w.destructive, w.openWorld)
		}
	}
	if seen != len(want) {
		t.Fatalf("found %d of %d tools", seen, len(want))
	}
}

func deref(b *bool) any {
	if b == nil {
		return nil
	}
	return *b
}
