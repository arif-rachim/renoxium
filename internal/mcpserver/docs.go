package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Class is how a connector directory sorts a tool by what it can do. Muse
// uses these three names: a read changes nothing, a write changes the
// user's own data, and a sensitive write is asked about every time.
type Class string

const (
	ClassRead           Class = "Read"
	ClassWrite          Class = "Write"
	ClassSensitiveWrite Class = "Sensitive write"
)

// toolClass is each tool's class. A tool marked read-only in its
// annotations is a read; publish, rename_app and delete_app are sensitive
// writes although they change nothing themselves, because the link they
// return publishes, renames or deletes once the owner confirms.
var toolClass = map[string]Class{
	"list_apps": ClassRead, "get_app": ClassRead, "get_app_outline": ClassRead, "get_app_parts": ClassRead,
	"get_example": ClassRead, "get_logs": ClassRead, "get_sign_in_code": ClassRead, "get_pick": ClassRead,
	"get_recent_picks": ClassRead, "view_page": ClassRead, "view_live_page": ClassRead, "screenshot_preview": ClassRead,
	"create_app": ClassWrite, "apply_change": ClassWrite, "patch_app": ClassWrite, "edit_app": ClassWrite,
	"upload_file": ClassWrite, "submit_form": ClassWrite, "upload_as_visitor": ClassWrite, "create_test_visitor": ClassWrite,
	"try_scheduled_jobs": ClassWrite, "clear_test_rows": ClassWrite, "try_page": ClassWrite, "change_preview_row": ClassWrite,
	"publish": ClassSensitiveWrite, "rename_app": ClassSensitiveWrite, "delete_app": ClassSensitiveWrite,
}

// Param is one input or output field of a tool.
type Param struct {
	Name, Type, Notes string
	Required          bool
}

// ToolDoc is the public reference entry of a tool, read from the tool as
// the server registers it, so the reference cannot drift from the code.
type ToolDoc struct {
	Name, Title, Description string
	Class                    Class
	SideEffects              string
	ReadOnly, Destructive    bool
	Idempotent, OpenWorld    bool
	Inputs, Outputs          []Param
}

// Docs lists every tool the server offers with Options that offer all of
// them, in the order of the reference: reads, writes, sensitive writes,
// then by name.
func Docs() ([]ToolDoc, error) {
	tools, err := allTools()
	if err != nil {
		return nil, err
	}
	var out []ToolDoc
	for _, t := range tools {
		c, ok := toolClass[t.Name]
		if !ok {
			return nil, fmt.Errorf("tool %s has no class in toolClass", t.Name)
		}
		fx, ok := sideEffects[t.Name]
		if !ok {
			return nil, fmt.Errorf("tool %s has no entry in sideEffects", t.Name)
		}
		d := ToolDoc{Name: t.Name, Title: t.Title, Description: t.Description, Class: c, SideEffects: fx}
		if a := t.Annotations; a != nil {
			d.ReadOnly, d.Idempotent = a.ReadOnlyHint, a.IdempotentHint
			d.Destructive = a.DestructiveHint != nil && *a.DestructiveHint
			d.OpenWorld = a.OpenWorldHint != nil && *a.OpenWorldHint
		}
		d.Inputs, d.Outputs = params(t.InputSchema), params(t.OutputSchema)
		out = append(out, d)
	}
	rank := map[Class]int{ClassRead: 0, ClassWrite: 1, ClassSensitiveWrite: 2}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].Class] != rank[out[j].Class] {
			return rank[out[i].Class] < rank[out[j].Class]
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// allTools lists the tools as an MCP client sees them.
func allTools() ([]*mcp.Tool, error) {
	link := func(...any) string { return "" }
	s := New(nil, Options{ConfirmPublish: func(string, int) string { return link() },
		ConfirmRename: func(string, string) string { return link() }, ConfirmDelete: func(string) string { return link() }})
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	ss, err := s.Connect(ctx, st, nil)
	if err != nil {
		return nil, err
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "docs"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		return nil, err
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		return nil, err
	}
	return res.Tools, nil
}

// params reads the top-level properties of a JSON schema.
func params(schema any) []Param {
	raw, err := json.Marshal(schema)
	if err != nil {
		return nil
	}
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	required := map[string]bool{}
	for _, r := range s.Required {
		required[r] = true
	}
	var out []Param
	for name, p := range s.Properties {
		var f struct {
			Type        any    `json:"type"`
			Description string `json:"description"`
			Items       *struct {
				Type any `json:"type"`
			} `json:"items"`
		}
		json.Unmarshal(p, &f)
		typ := typeName(f.Type)
		if typ == "array" && f.Items != nil {
			if it := typeName(f.Items.Type); it != "" {
				typ = "array of " + it
			}
		}
		out = append(out, Param{Name: name, Type: typ, Notes: f.Description, Required: required[name]})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Required != out[j].Required {
			return out[i].Required
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func typeName(t any) string {
	switch v := t.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, x := range v {
			if s, ok := x.(string); ok && s != "null" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, " or ")
	}
	return "any"
}

// sideEffects says in one or two sentences what each tool changes, for the
// public tool reference. Every tool needs an entry (Docs fails without one).
var sideEffects = map[string]string{
	"list_apps":           "None.",
	"get_app":             "None.",
	"get_app_outline":     "None.",
	"get_app_parts":       "None.",
	"get_example":         "None. Returns Renoxium's own example apps and reference, not user data.",
	"get_logs":            "None. Log entries can contain what visitors typed into the user's own app (for example an order's details), as any server log does.",
	"get_sign_in_code":    "None. Returns the newest sign-in code or sign-in link that someone asked for on the private preview of the user's own app; live sign-in messages are never returned.",
	"get_pick":            "None.",
	"get_recent_picks":    "None.",
	"view_page":           "Opens a preview page; the page's own script may record the visit as a preview test row. The live site is not touched.",
	"view_live_page":      "None. The live page's script runs read-only: nothing is saved, no message is sent and no other service is called.",
	"screenshot_preview":  "Opens a preview page in a browser, which loads the public fonts, libraries and map tiles the page asks for. The live site is not touched.",
	"create_app":          "Creates an app with an empty or example preview. Nothing goes live. Refused when the account's app limit (3 free, 50 member) is reached.",
	"apply_change":        "Saves a new version and rebuilds the private preview from it. Earlier versions are kept, so it can be rolled back. The live site is not touched.",
	"patch_app":           "Saves a new version and rebuilds the private preview from it, like apply_change.",
	"edit_app":            "Saves a new version and rebuilds the private preview from it, like apply_change. All edits apply or none.",
	"upload_file":         "Stores the image or 3D model and makes it publicly reachable at the returned url. With url, Renoxium downloads the file from that public address.",
	"submit_form":         "Sends a form on the preview as a visitor would; the form may add, change or delete preview rows. Preview emails and WhatsApp messages are logged, not sent; preview checkout is simulated. The live site is not touched.",
	"upload_as_visitor":   "Stores one file on the preview as a test visitor's upload. The live site is not touched.",
	"create_test_visitor": "Adds a confirmed test visitor account to the preview. The live site is not touched.",
	"try_scheduled_jobs":  "Runs the app's scheduled jobs once on the preview; they may add, change or delete preview rows. Messages are logged, not sent. The live site is not touched.",
	"clear_test_rows":     "Deletes the preview rows and test visitors the test tools made. Business data and the live site are not touched.",
	"try_page":            "Uses a preview page in a browser: clicks, types and sends forms, which may add, change or delete preview rows. Checkout is simulated. The live site is not touched.",
	"change_preview_row":  "Adds, changes or deletes one preview row as the owner, then runs the app's on_admin_change script. The live site is not touched.",
	"publish":             "Changes nothing by itself: returns confirm_url. The version goes live only when the signed-in owner opens the link and chooses Publish; live data is backed up first and only additive schema changes are applied.",
	"rename_app":          "Changes nothing by itself: returns confirm_url. The app is renamed only when the signed-in owner confirms there with their password; old addresses redirect for a year.",
	"delete_app":          "Changes nothing by itself: returns confirm_url, where the signed-in owner can export the app and deletes it by typing its name and their password.",
}

// HiddenFromMuse are the tools not offered to Muse. get_sign_in_code
// returns preview sign-in codes and links, and Muse's connector guidelines
// ask that no credentials appear in tool responses, so the owner chose to
// leave it out there; other assistants keep it.
var HiddenFromMuse = []string{"get_sign_in_code"}

// IsMuseClient tells whether an OAuth client registered by Muse made the
// request, from the name and redirect addresses it registered with. A
// client that only claims the name loses the hidden tools and nothing else.
func IsMuseClient(name string, redirectURIs []string) bool {
	for _, w := range strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !('a' <= r && r <= 'z') }) {
		if w == "muse" {
			return true
		}
	}
	for _, r := range redirectURIs {
		u, err := url.Parse(r)
		if err != nil {
			continue
		}
		h := strings.ToLower(u.Hostname())
		if h == "muse.ai" || strings.HasSuffix(h, ".muse.ai") {
			return true
		}
	}
	return false
}
