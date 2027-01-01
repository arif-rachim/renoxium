package web

import (
	"html/template"
	"net/http"
	"time"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/files"
	"github.com/arif-rachim/renoxium/internal/mcpserver"
	"github.com/arif-rachim/renoxium/internal/platform"
)

// connectToolsPage is the public reference of the MCP server: every tool
// with its class, inputs, outputs and side effects, read from the tools as
// the server registers them (mcpserver.Docs), so it cannot drift from the
// code. Connector directories (Muse, ChatGPT, Claude) review against it.
func (s *Site) connectToolsPage(w http.ResponseWriter, r *http.Request) {
	docs, err := mcpserver.Docs()
	if err != nil {
		serverError(w, err)
		return
	}
	count := map[mcpserver.Class]int{}
	for _, d := range docs {
		count[d.Class]++
	}
	hidden := map[string]bool{}
	for _, n := range mcpserver.HiddenFromMuse {
		hidden[n] = true
	}
	render(w, http.StatusOK, "connect_tools", map[string]any{
		"Base": s.base, "MCP": s.base + "/mcp", "Tools": docs, "Count": len(docs),
		"Reads": count[mcpserver.ClassRead], "Writes": count[mcpserver.ClassWrite], "Sensitive": count[mcpserver.ClassSensitiveWrite],
		"HiddenFromMuse": hidden, "Scope": scope,
		"AccessHours": int(accounts.AccessTokenTTL / time.Hour), "RefreshDays": int(accounts.RefreshTokenTTL / (24 * time.Hour)),
		"Fee": platform.FreePlanFeePercent, "FreeApps": platform.AppsPerPlan[accounts.PlanFree], "MemberApps": platform.MaxAppsPerOwner,
		"ImageMB": files.MaxUpload >> 20, "ModelMB": files.MaxSize >> 20, "ShotsPerMin": platform.ScreenshotsPerAppPerMinute,
		"PickMinutes": int(platform.PickKeep / time.Minute), "CallsPerWindow": mcpserver.CallsPerWindow, "CallMinutes": int(mcpserver.CallWindow / time.Minute),
	})
}

var _ = template.Must(pages.Parse(`
{{define "connect_tools"}}{{template "wide" "Renoxium MCP tools reference"}}<style>
.tref{max-width:980px;margin:0 auto}.tref h2{margin-top:36px}.tref h3{margin:28px 0 4px;font-family:ui-monospace,Menlo,monospace}
.tref table{border-collapse:collapse;width:100%;margin:8px 0;font-size:14px}.tref th,.tref td{border:1px solid #ddd;padding:6px 8px;text-align:left;vertical-align:top;white-space:normal!important;max-width:none}.tref td:not(:last-child),.tref th:not(:last-child){white-space:nowrap!important}.tref td:last-child{overflow-wrap:break-word;width:100%}.tref .out code{white-space:nowrap}
.tref code{font-family:ui-monospace,Menlo,monospace;font-size:.95em}.tref .cls{display:inline-block;padding:1px 8px;border-radius:10px;font-size:13px;border:1px solid #bbb}
.tref .out{font-size:13px;color:#555}</style>
<article class="card tref">
<h1>Renoxium MCP tools reference</h1>
<p>Renoxium FZC builds and hosts web apps (online stores, bookings, quotes, work apps) for small businesses in the UAE from a chat with an AI assistant. This page documents the Renoxium MCP server: how to connect, how it keeps the live site safe, and every tool it offers ({{.Count}} tools: {{.Reads}} read, {{.Writes}} write, {{.Sensitive}} sensitive write). It is generated from the server's own tool definitions. How to install Renoxium in your assistant: <a href="/connect">Connect</a>.</p>

<h2 id="connection">Connection</h2>
<table><tbody>
<tr><th>Endpoint</th><td><code>{{.MCP}}</code></td></tr>
<tr><th>Transport</th><td>Streamable HTTP (stateless; JSON responses)</td></tr>
<tr><th>Authentication</th><td>OAuth 2.1 authorization code with PKCE (S256), browser sign-in to the user's Renoxium account. No API key. Public clients register themselves with dynamic client registration (RFC 7591); discovery at <code>{{.Base}}/.well-known/oauth-protected-resource/mcp</code>.</td></tr>
<tr><th>Scope</th><td><code>{{.Scope}}</code> (the only scope): the user's own apps. There is no read-only scope today.</td></tr>
<tr><th>Tokens</th><td>Access token {{.AccessHours}} hours; refresh token {{.RefreshDays}} days, rotated on every use (a rotated refresh token used again after a short grace period revokes the whole connection).</td></tr>
<tr><th>Disconnect</th><td>Account settings, Connected assistants (<a href="/account#assistants">{{.Base}}/account#assistants</a>): Disconnect deletes that assistant's tokens at once; the next call is refused.</td></tr>
</tbody></table>

<h2 id="safety">Safety model</h2>
<ul>
<li><strong>Preview first.</strong> Every change an assistant makes is saved as a new version on the app's private preview. The live site does not change.</li>
<li><strong>The owner confirms.</strong> <code>publish</code>, <code>rename_app</code> and <code>delete_app</code> change nothing: they return a <code>confirm_url</code>. The change happens only when the owner opens that link, signed in to Renoxium, and confirms (rename and delete also ask for the owner's password). Text an assistant reads somewhere cannot publish, rename or delete.</li>
<li><strong>Safe publishing.</strong> Publishing backs up the live data first and applies only additive schema changes. Every version is kept; publishing an earlier version rolls back.</li>
<li><strong>Test tools touch only the preview.</strong> <code>submit_form</code>, <code>try_page</code>, <code>upload_as_visitor</code>, <code>try_scheduled_jobs</code> and the other test tools act on the private preview. On the preview, emails and WhatsApp messages are logged, not sent, and checkout is simulated: no card is charged.</li>
<li><strong>Each user's apps only.</strong> Tools act only on apps the signed-in user owns.</li>
</ul>

<h2 id="pricing">Pricing and restrictions</h2>
<ul>
<li>A Renoxium account is required (free to create). A free account may have {{.FreeApps}} apps; a member (an owner who saved a card with Renoxium, which charges nothing by itself) up to {{.MemberApps}}.</li>
<li>No credits and no per-request charges: building and changing apps through the assistant is not counted.</li>
<li>Shop: AED 0 a month. Card payments go to the owner's own Stripe account; Stripe charges its own payment processing fees, and on top of them Renoxium takes {{.Fee}}% of each card payment as its platform fee. Renoxium does not hold shoppers' money. A work app pays a monthly subscription, and the same {{.Fee}}% on any card payments it takes. See <a href="/terms">Terms</a>.</li>
<li>Built for businesses in the United Arab Emirates (AED prices, English and Arabic apps).</li>
</ul>

<h2 id="classes">Tool classes</h2>
<ul>
<li><strong>Read</strong>: changes nothing.</li>
<li><strong>Write</strong>: changes the user's own app on the private preview, or stores an uploaded file. The live site does not change.</li>
<li><strong>Sensitive write</strong>: publish, rename or delete an app. The tool only returns a confirmation link; the owner confirms on renoxium.com.</li>
</ul>

<h2 id="limits">Limits and errors</h2>
<ul>
<li>Tool calls: at most {{.CallsPerWindow}} per account every {{.CallMinutes}} minutes. A call over the limit changes nothing and is refused with a message that says when to try again.</li>
<li><code>upload_file</code>: images (JPEG, PNG, GIF, WebP, AVIF) up to {{.ImageMB}} MB, 3D models (.glb) up to {{.ModelMB}} MB.</li>
<li><code>screenshot_preview</code>: {{.ShotsPerMin}} screenshots per app per minute (several viewports fit in one call).</li>
<li>Element picks (<code>get_pick</code>, <code>get_recent_picks</code>) are kept {{.PickMinutes}} minutes.</li>
<li>App limit per account: see Pricing.</li>
<li>Errors are returned as MCP tool errors with a plain-language message that says what went wrong and what to do (for example the app limit, a file too large, or a name already taken). There are no numeric error codes.</li>
</ul>

<h2 id="examples">Example prompts</h2>
<ul>
<li>"Build me an online store for my flower shop in Dubai: bouquets from AED 150, delivery AED 25, WhatsApp +971 50 123 4567, English and Arabic."</li>
<li>"Make a booking site for my salon with three services and opening hours 10 to 10."</li>
<li>"Change the delivery fee on my store to AED 20 and show me the preview."</li>
<li>"Why did the last order fail? Check the logs."</li>
<li>"Publish the new version of my store."</li>
</ul>

<h2 id="tools">Tools</h2>
<table><thead><tr><th>Tool</th><th>Class</th><th>What it does</th></tr></thead><tbody>
{{range .Tools}}<tr><td><a href="#{{.Name}}"><code>{{.Name}}</code></a></td><td>{{.Class}}</td><td>{{.Title}}</td></tr>
{{end}}</tbody></table>

{{range .Tools}}<section id="{{.Name}}"><h3>{{.Name}}</h3>
<p><span class="cls">{{.Class}}</span> {{.Title}}. Annotations: readOnly {{.ReadOnly}}, destructive {{.Destructive}}, idempotent {{.Idempotent}}, openWorld {{.OpenWorld}}.</p>
<p>{{.Description}}</p>
<p><strong>Side effects:</strong> {{.SideEffects}}</p>
{{if index $.HiddenFromMuse .Name}}<p><strong>Not offered to Muse.</strong> The code it returns works only on the preview of the user's own app.</p>{{end}}
{{if .Inputs}}<table><thead><tr><th>Input</th><th>Type</th><th>Required</th><th>Notes</th></tr></thead><tbody>
{{range .Inputs}}<tr><td><code>{{.Name}}</code></td><td>{{.Type}}</td><td>{{if .Required}}yes{{else}}no{{end}}</td><td>{{.Notes}}</td></tr>
{{end}}</tbody></table>{{else}}<p>No inputs.</p>{{end}}
{{if .Outputs}}<p class="out"><strong>Returns:</strong> {{range $i, $o := .Outputs}}{{if $i}}, {{end}}<code>{{$o.Name}}</code> ({{$o.Type}}){{end}}.</p>{{end}}
</section>
{{end}}

<h2 id="contact">Privacy, terms and support</h2>
<ul>
<li>Privacy policy: <a href="/privacy">{{.Base}}/privacy</a></li>
<li>Terms of service: <a href="/terms">{{.Base}}/terms</a></li>
<li>Support and security: <a href="mailto:developer@renoxium.com">developer@renoxium.com</a></li>
<li>Maintainer: Renoxium FZC</li>
</ul>
</article>{{template "bottom"}}{{end}}
`))
