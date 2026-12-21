package platform

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/llm"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

// A connected number can be linked to one of its tenant's live apps (a
// store). The agent then gets that app's own tools (appdef.Tool), run on
// the live stage with callTool: read-only tools directly, others only the
// owner allowed and only after the customer replies YES. The app always
// comes from wa_accounts, never from the model.

// storeToolPrefix marks the app's tools among the agent's tools.
const storeToolPrefix = "store_"

// storeResultMax caps one tool result given to the model.
const storeResultMax = 8 << 10

// AgentMaxStepsStore is the model calls per reply when store tools exist.
const AgentMaxStepsStore = 5

// pendingActionTTL is how long a customer has to confirm a store action.
const pendingActionTTL = 30 * time.Minute

// ErrNoLiveApp is returned when an app to link has no live version.
var ErrNoLiveApp = errors.New("the app has no live version yet: publish it first")

var storeToolName = regexp.MustCompile(`^[a-z0-9_]{1,50}$`)

// WAStoreTool is one tool of a linked app, as the owner sees it.
type WAStoreTool struct {
	Name, Description string
	ReadOnly          bool
	Allowed           bool // a non-read-only tool the owner let the agent use
}

func (p *Platform) ensureWhatsAppStore() error {
	for _, alter := range []string{`ALTER TABLE wa_accounts ADD COLUMN app TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE wa_accounts ADD COLUMN store_actions TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE wa_conversations ADD COLUMN pending_action TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE wa_conversations ADD COLUMN pending_at INTEGER NOT NULL DEFAULT 0`} {
		if _, err := p.db.Exec(alter); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return err
		}
	}
	return nil
}

// SetWhatsAppStore links a tenant's number to one of the tenant's live
// apps; "" unlinks it. Changing the app clears the allowed actions.
func (p *Platform) SetWhatsAppStore(tenantID string, accountID int64, app string) error {
	if _, err := p.whatsAppAccount(tenantID, accountID); err != nil {
		return err
	}
	if app != "" {
		if err := p.CheckOwner(tenantID, app); err != nil {
			return err
		}
		if st, err := p.loadStage(app, Live); err != nil {
			return err
		} else if st == nil {
			return ErrNoLiveApp
		}
	}
	_, err := p.db.Exec(`UPDATE wa_accounts SET app = ?, store_actions = CASE WHEN app = ? THEN store_actions ELSE '' END
		WHERE tenant_id = ? AND id = ?`, app, app, tenantID, accountID)
	return err
}

// SetWhatsAppStoreActions sets which non-read-only tools of the linked app
// the agent may use (after the customer confirms). Unknown and read-only
// names are dropped.
func (p *Platform) SetWhatsAppStoreActions(tenantID string, accountID int64, names []string) error {
	app, _, err := p.whatsAppStore(tenantID, accountID)
	if err != nil {
		return err
	}
	tools, err := p.WhatsAppStoreTools(tenantID, accountID)
	if err != nil {
		return err
	}
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	var keep []string
	for _, t := range tools {
		if !t.ReadOnly && want[t.Name] {
			keep = append(keep, t.Name)
		}
	}
	if app == "" {
		keep = nil
	}
	_, err = p.db.Exec(`UPDATE wa_accounts SET store_actions = ? WHERE tenant_id = ? AND id = ?`, strings.Join(keep, ","), tenantID, accountID)
	return err
}

// whatsAppStore returns the linked app and the allowed action names.
func (p *Platform) whatsAppStore(tenantID string, accountID int64) (app string, actions map[string]bool, err error) {
	var list string
	if err := p.db.QueryRow(`SELECT app, store_actions FROM wa_accounts WHERE tenant_id = ? AND id = ?`, tenantID, accountID).Scan(&app, &list); err != nil {
		return "", nil, err
	}
	actions = map[string]bool{}
	for _, n := range strings.Split(list, ",") {
		if n != "" {
			actions[n] = true
		}
	}
	return app, actions, nil
}

// WhatsAppStoreApp is the app a tenant's number is linked to, or "".
func (p *Platform) WhatsAppStoreApp(tenantID string, accountID int64) string {
	app, _, _ := p.whatsAppStore(tenantID, accountID)
	return app
}

// WhatsAppStoreTools lists the tools of the app linked to a number.
func (p *Platform) WhatsAppStoreTools(tenantID string, accountID int64) ([]WAStoreTool, error) {
	app, actions, err := p.whatsAppStore(tenantID, accountID)
	if err != nil || app == "" {
		return nil, err
	}
	st, err := p.liveStoreStage(tenantID, app)
	if err != nil || st == nil {
		return nil, err
	}
	var out []WAStoreTool
	for _, t := range st.def.Tools {
		out = append(out, WAStoreTool{Name: t.Name, Description: t.Description, ReadOnly: t.ReadOnly, Allowed: !t.ReadOnly && actions[t.Name]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// liveStoreStage loads the live stage of a tenant's linked app; nil when
// the app is gone, no longer the tenant's, unpublished or suspended.
func (p *Platform) liveStoreStage(tenantID, app string) (*stage, error) {
	if app == "" || p.CheckOwner(tenantID, app) != nil || p.isSuspended(app) || p.planLapsed(app) {
		return nil, nil
	}
	return p.loadStage(app, Live)
}

// storeTools are the agent's tools from the linked app: read-only ones and
// the actions the owner allowed.
type storeTools struct {
	st      *stage
	tools   map[string]appdef.Tool // by the model's name (store_...)
	actions map[string]bool
}

func (p *Platform) agentStoreTools(tenantID string, accountID int64) (*storeTools, []llm.Tool) {
	app, actions, err := p.whatsAppStore(tenantID, accountID)
	if err != nil || app == "" {
		return nil, nil
	}
	st, err := p.liveStoreStage(tenantID, app)
	if err != nil || st == nil {
		if err != nil {
			slog.Warn("whatsapp store tools not loaded", "tenant", tenantID, "app", app, "err", err)
		}
		return nil, nil
	}
	s := &storeTools{st: st, tools: map[string]appdef.Tool{}, actions: actions}
	var out []llm.Tool
	for _, t := range st.def.Tools {
		if !storeToolName.MatchString(t.Name) || (!t.ReadOnly && !actions[t.Name]) {
			continue
		}
		props := map[string]any{}
		required := []string{}
		for _, prm := range t.Params {
			prop := map[string]any{"type": prm.Type}
			if prm.Description != "" {
				prop["description"] = prm.Description
			}
			props[prm.Name] = prop
			if prm.Required {
				required = append(required, prm.Name)
			}
		}
		schema := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			schema["required"] = required
		}
		desc := t.Description
		if !t.ReadOnly {
			desc += " (This changes the store: the customer is asked to reply YES first; it runs only after that.)"
		}
		name := storeToolPrefix + t.Name
		s.tools[name] = t
		out = append(out, llm.Tool{Name: name, Description: desc, Schema: schema})
	}
	if len(out) == 0 {
		return nil, nil
	}
	return s, out
}

// pendingAction is a store action waiting for the customer's YES.
type pendingAction struct {
	Tool string         `json:"tool"` // the app's tool name
	Args map[string]any `json:"args"`
}

// runStoreTool runs a read-only tool, or for an action stores it as
// pending. The result text goes back to the model.
func (p *Platform) runStoreTool(ctx context.Context, s *storeTools, tenantID string, conversationID int64, call llm.ToolCall, t *agentTurn) llm.ToolResult {
	tool, ok := s.tools[call.Name]
	if !ok {
		return llm.ToolResult{CallID: call.ID, Content: "unknown tool", IsError: true}
	}
	if !tool.ReadOnly {
		raw, _ := json.Marshal(pendingAction{Tool: tool.Name, Args: call.Input})
		if _, err := p.db.Exec(`UPDATE wa_conversations SET pending_action = ?, pending_at = ? WHERE tenant_id = ? AND id = ?`,
			string(raw), time.Now().Unix(), tenantID, conversationID); err != nil {
			return llm.ToolResult{CallID: call.ID, Content: "could not ask for confirmation", IsError: true}
		}
		t.confirm = actionSummary(tool, call.Input)
		return llm.ToolResult{CallID: call.ID, Content: "Not done yet: the customer is asked to reply YES to confirm. " +
			"Tell them briefly what will happen; do not say it is done. The confirmation line is added to your reply automatically."}
	}
	out, err := p.callTool(withWhatsAppCaller(sandbox.Background(ctx), p.conversationCaller(tenantID, conversationID)), s.st, tool, call.Input)
	if err != nil {
		return llm.ToolResult{CallID: call.ID, Content: wrapToolResult(tool.Name, err.Error()), IsError: true}
	}
	return llm.ToolResult{CallID: call.ID, Content: wrapToolResult(tool.Name, out)}
}

// wrapToolResult marks app output as data for the model.
func wrapToolResult(name, text string) string {
	return `<tool_result tool="` + name + `">` + html.EscapeString(clipBytes(text, storeResultMax)) + `</tool_result>`
}

// actionSummary is the platform's own line asking the customer to confirm.
func actionSummary(t appdef.Tool, args map[string]any) string {
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %v", strings.ReplaceAll(k, "_", " "), args[k]))
	}
	what := strings.ReplaceAll(t.Name, "_", " ")
	if len(parts) > 0 {
		what += " (" + clipRunes(strings.Join(parts, ", "), 300) + ")"
	}
	return "To go ahead with " + what + ", reply YES. Any other reply cancels it."
}

// yesWords confirm a pending action.
var yesWords = map[string]bool{"yes": true, "y": true, "ya": true, "iya": true, "ok yes": true, "yes please": true, "نعم": true, "ايوه": true}

// takePendingAction settles a conversation's pending action against the
// customer's latest message: a YES within pendingActionTTL runs it; any
// other message (or a late one) cancels it. The returned note tells the
// model what happened ("" when nothing was pending).
func (p *Platform) takePendingAction(ctx context.Context, tenantID string, conversationID, accountID int64, lastCustomer string, t *agentTurn) string {
	var raw string
	var at int64
	if err := p.db.QueryRow(`SELECT pending_action, pending_at FROM wa_conversations WHERE tenant_id = ? AND id = ?`, tenantID, conversationID).
		Scan(&raw, &at); err != nil || raw == "" {
		return ""
	}
	// Taken once: a retried job never runs the action twice.
	res, err := p.db.Exec(`UPDATE wa_conversations SET pending_action = '', pending_at = 0 WHERE tenant_id = ? AND id = ? AND pending_action = ?`,
		tenantID, conversationID, raw)
	if err != nil {
		return ""
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ""
	}
	var a pendingAction
	if json.Unmarshal([]byte(raw), &a) != nil {
		return ""
	}
	if time.Since(time.Unix(at, 0)) > pendingActionTTL {
		return "<pending_action_expired tool=\"" + a.Tool + "\">The customer did not confirm in time; it was not done.</pending_action_expired>"
	}
	if !yesWords[keyword(lastCustomer)] {
		return "<pending_action_cancelled tool=\"" + a.Tool + "\">The customer did not reply YES, so it was not done.</pending_action_cancelled>"
	}
	s, _ := p.agentStoreTools(tenantID, accountID)
	tool, ok := appdef.Tool{}, false
	if s != nil {
		tool, ok = s.tools[storeToolPrefix+a.Tool]
	}
	if !ok || tool.ReadOnly {
		return "<pending_action_failed tool=\"" + a.Tool + "\">The store no longer offers this action; it was not done.</pending_action_failed>"
	}
	t.tools = append(t.tools, storeToolPrefix+a.Tool+":confirmed")
	out, err := p.callTool(withWhatsAppCaller(sandbox.Background(ctx), p.conversationCaller(tenantID, conversationID)), s.st, tool, a.Args)
	slog.Info("whatsapp store action confirmed", "tenant", tenantID, "conversation", conversationID, "tool", a.Tool, "ok", err == nil)
	if err != nil {
		return "<pending_action_failed tool=\"" + a.Tool + "\">The customer confirmed but it failed: " + html.EscapeString(clipRunes(err.Error(), 500)) +
			"</pending_action_failed>"
	}
	return "<confirmed_action tool=\"" + a.Tool + "\">The customer replied YES and it was done. " + wrapToolResult(a.Tool, out) + "</confirmed_action>"
}

// conversationAccount is the account a conversation came in on.
func (p *Platform) conversationAccount(tenantID string, conversationID int64) (int64, error) {
	var id int64
	err := p.db.QueryRow(`SELECT account_id FROM wa_conversations WHERE tenant_id = ? AND id = ?`, tenantID, conversationID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	return id, err
}

// waCallerKey carries the customer of the conversation into the app's tool
// scripts as req.whatsapp.
type waCallerKey struct{}

func withWhatsAppCaller(ctx context.Context, c *sandbox.WhatsAppCaller) context.Context {
	if c == nil {
		return ctx
	}
	return context.WithValue(ctx, waCallerKey{}, c)
}

func whatsAppCallerFrom(ctx context.Context) *sandbox.WhatsAppCaller {
	c, _ := ctx.Value(waCallerKey{}).(*sandbox.WhatsAppCaller)
	return c
}

// conversationCaller is the customer of a conversation, or nil.
func (p *Platform) conversationCaller(tenantID string, conversationID int64) *sandbox.WhatsAppCaller {
	var c sandbox.WhatsAppCaller
	err := p.db.QueryRow(`SELECT c.wa_id, c.name FROM wa_conversations v JOIN wa_contacts c ON c.id = v.contact_id
		WHERE v.tenant_id = ? AND v.id = ?`, tenantID, conversationID).Scan(&c.WaID, &c.Name)
	if err != nil {
		return nil
	}
	return &c
}
