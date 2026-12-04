package mcpserver

import "testing"

// ChatGPT asked for permission on nearly every call of a test run (56
// prompts in 4 minutes). The preview test tools act only on the user's own
// private preview, never on the live site or anything outside Renoxium:
// none is open-world, the ones that only open a page are read-only, and
// only change_preview_row (which deletes or changes a row by id) is
// destructive. The change tools keep every earlier version, so they are
// not destructive either.
func TestPreviewToolAnnotations(t *testing.T) {
	want := map[string]struct{ readOnly, destructive bool }{
		"view_page": {true, false}, "screenshot_preview": {true, false},
		"submit_form": {false, false}, "try_page": {false, false}, "create_test_visitor": {false, false},
		"upload_as_visitor": {false, false}, "clear_test_rows": {false, false}, "try_scheduled_jobs": {false, false},
		"change_preview_row": {false, true},
		"apply_change":       {false, false}, "patch_app": {false, false}, "edit_app": {false, false},
		"get_sign_in_code": {true, false},
	}
	seen := 0
	for _, tool := range listTools(t) {
		w, ok := want[tool.Name]
		if !ok {
			continue
		}
		seen++
		a := tool.Annotations
		if a.ReadOnlyHint != w.readOnly || a.DestructiveHint == nil || *a.DestructiveHint != w.destructive || a.OpenWorldHint == nil || *a.OpenWorldHint {
			t.Errorf("%s: readOnly %v destructive %v openWorld %v; want readOnly %v destructive %v, closed world",
				tool.Name, a.ReadOnlyHint, deref(a.DestructiveHint), deref(a.OpenWorldHint), w.readOnly, w.destructive)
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
