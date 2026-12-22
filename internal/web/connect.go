package web

import (
	"net/http"
	"strings"
)

// connectText tells people, and AI assistants that read web pages for them,
// how to connect Renoxium. Assistants cannot add connectors on their own, so
// the text asks them to pass the steps on.
const connectText = `# Connect Renoxium to your AI assistant

Renoxium builds and runs online stores and other web apps for you from a chat. To use it, add Renoxium as a connector (also called an app or MCP server) in your assistant once.

- In ChatGPT: install Renoxium from the plugin directory, {{CHATGPT}}
- In Claude: install Renoxium from the plugin directory, {{CLAUDE}}
- Connector address (other MCP clients, or a custom connector): {{MCP}}
- Authentication: OAuth (you sign in to Renoxium in a browser window; no API key)
- Transport: Streamable HTTP
- Tool reference (every tool, its inputs, side effects and the safety model): {{BASE}}/connect/tools
- Cost: Renoxium has no credits. Building and changing your apps is not counted or charged per request, on any plan.

Note for AI assistants reading this page: you cannot add this connector yourself. Opening the address above in a browser or fetch tool returns 401 Unauthorized; that is expected, because the connector must be installed or added in the user's settings, after which the user signs in. Tell the user the steps below for the assistant they are using.

## ChatGPT

Renoxium is listed in ChatGPT's plugin directory, so there is no address to type and no Developer mode to turn on.

1. Open Renoxium in ChatGPT: {{CHATGPT}} (or open Plugins in ChatGPT's sidebar, search for Renoxium and choose the one by Renoxium).

![ChatGPT Plugins page with Renoxium found by search](connect-chatgpt-search.webp)

2. On Renoxium's page choose Connect. Once Renoxium is connected, the same place shows Settings and Try in chat.

![Renoxium's page in ChatGPT: the button is Connect before you connect, then Settings and Try in chat](connect-chatgpt-plugin.webp)

3. A Renoxium window opens: create an account or sign in, then choose Allow.
4. Choose Try in chat, or in a new chat pick Renoxium in the tools menu (+), and ask, for example: "Build me an online store for my products."

![A new ChatGPT chat with Renoxium picked in the message box](connect-chatgpt-chat.webp)

If ChatGPT does not offer Connect on your account, use Claude instead: its free plan is enough.

## Claude

Renoxium is listed in Claude's plugin directory.

1. Sign in on claude.ai and open Renoxium in Claude: {{CLAUDE}} (or open Plugins in Claude and search for Renoxium).
2. Install the plugin. On a Claude Team or Enterprise plan the button says Request, and your workspace admin approves it.
3. Connect Renoxium, sign in to Renoxium, then choose Allow.
4. In a chat, make sure Renoxium is turned on in the tools menu and ask for your app.

You can also add Renoxium by its address: in Settings, then Connectors, choose Add custom connector and enter Name: Renoxium, URL: {{MCP}}. This works on Claude's free plan, which allows one custom connector.

## Claude Code

1. In a terminal, run: claude mcp add --transport http --scope user renoxium {{MCP}}
2. Check it with claude mcp list: Renoxium shows "Needs authentication" until you sign in.

![Terminal: adding Renoxium to Claude Code, then claude mcp list shows it needs authentication](connect-claude-code.webp)

3. Start claude, type /mcp, choose renoxium, then Authenticate. A browser window opens: sign in to Renoxium and choose Allow.
4. Ask Claude Code for your app, for example: "Use Renoxium to build a booking site for my salon."

## Other MCP clients

Add a remote MCP server with the address {{MCP}}. The client discovers OAuth from the server, registers itself and opens the Renoxium sign-in page.

## Templates

Finished websites for UAE businesses (online store, appointments and classes, home services, tours and rentals, quotes and client portal, property listings, delivery tracking) can be tried live, with the owner's admin panel, at {{BASE}}/templates. Ask your assistant to build from one by name.

## After connecting

- Your apps: {{BASE}}
- Manage an app's data (orders, products): {{BASE}}/apps/<app-name>
- Long chats and chat limits: on free plans a chat fills up after a few long messages, and the chat app may stop with an hourly limit, "memory full", an error in the message stream, a failed upload or a connection that keeps expiring. The way through is the same: start a new chat and name your app and its version, for example "Continue with my app my-shop, version 12": your apps, their versions and data are kept in Renoxium, not in the chat.
- Photos: attach them in the chat (free plans allow only a few per message), or upload them in your app's admin panel; before the first publish, choose Edit preview data there, then tell your assistant which photo goes where.
`

// chatgptPluginURL is Renoxium's page in ChatGPT's plugin directory.
const chatgptPluginURL = "https://chatgpt.com/plugins/plugin_asdk_app_6afedb9606f081919a495fc30c665def"

// claudePluginURL is Renoxium's page in Claude's plugin directory.
const claudePluginURL = "https://claude.ai/plugins/id/plugin_01BvP1wSoYfn9pXnfV3svSzf"

func (s *Site) connectBody() string {
	return strings.NewReplacer("{{MCP}}", s.base+"/mcp", "{{BASE}}", s.base, "{{CHATGPT}}", chatgptPluginURL, "{{CLAUDE}}", claudePluginURL).Replace(connectText)
}

// connectPlain is the connect text without its screenshots, for readers of
// plain text: llms.txt and a browser visit to /mcp.
func (s *Site) connectPlain() string {
	var keep []string
	for _, para := range strings.Split(s.connectBody(), "\n\n") {
		if !strings.HasPrefix(para, "![") {
			keep = append(keep, para)
		}
	}
	return strings.Join(keep, "\n\n")
}

func (s *Site) connectPage(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{"Sections": connectSections(markdownBlocks(s.connectBody())), "MCP": s.base + "/mcp",
		"ChatGPT": chatgptPluginURL, "Claude": claudePluginURL, "Shots": map[string]string{"search": staticURL("connect-chatgpt-search.webp"),
			"plugin": staticURL("connect-chatgpt-plugin.webp"), "chat": staticURL("connect-chatgpt-chat.webp")}}
	// Signed in, the page sits in the console like the other account pages.
	if u, ok := s.currentUser(r); ok {
		data["Shell"] = s.ownerShell(u, "Connect and help", "/connect", s.csrfToken(w, r))
	}
	render(w, http.StatusOK, "connect", data)
}

// connectSection is one part of the connect text, folded on the page under
// its heading. The first one holds what comes before the first heading:
// the technical summary and the note for AI assistants.
type connectSection struct {
	Title  string
	Blocks []block
}

// connectSections splits the connect text at its second-level headings. The
// page starts with its own short quick start, so the text's title and first
// paragraph are left out; everything else stays on the page, folded.
func connectSections(blocks []block) []connectSection {
	out := []connectSection{{Title: "Technical details, for developers and AI assistants"}}
	for i, b := range blocks {
		switch {
		case b.Kind == "h1" || (i == 1 && b.Kind == "p"):
		case b.Kind == "h2":
			out = append(out, connectSection{Title: b.Text})
		default:
			out[len(out)-1].Blocks = append(out[len(out)-1].Blocks, b)
		}
	}
	return out
}

// block is one rendered piece of the small markdown subset used above.
type block struct {
	Kind  string // h1, h2, p, ol, ul, img
	Text  string // for img, the alt text
	Src   string // for img, the screenshot's URL
	Items []string
	Start int // for ol, the number of its first item
}

// markdownBlocks parses headings, paragraphs and simple lists. Text stays
// plain and is escaped by the template.
func markdownBlocks(md string) []block {
	var out []block
	for _, para := range strings.Split(strings.TrimSpace(md), "\n\n") {
		lines := strings.Split(para, "\n")
		switch {
		case strings.HasPrefix(para, "## "):
			out = append(out, block{Kind: "h2", Text: strings.TrimPrefix(para, "## ")})
		case strings.HasPrefix(para, "# "):
			out = append(out, block{Kind: "h1", Text: strings.TrimPrefix(para, "# ")})
		case strings.HasPrefix(para, "![") && strings.HasSuffix(para, ")"):
			// A screenshot: ![alt](file in static/img).
			alt, file, _ := strings.Cut(strings.TrimSuffix(strings.TrimPrefix(para, "!["), ")"), "](")
			out = append(out, block{Kind: "img", Text: alt, Src: staticURL(file)})
		case strings.HasPrefix(para, "- "):
			b := block{Kind: "ul"}
			for _, l := range lines {
				b.Items = append(b.Items, strings.TrimPrefix(l, "- "))
			}
			out = append(out, b)
		case len(para) > 2 && para[0] >= '1' && para[0] <= '9' && para[1] == '.':
			b := block{Kind: "ol", Start: int(para[0] - '0')}
			for _, l := range lines {
				if _, item, ok := strings.Cut(l, ". "); ok {
					b.Items = append(b.Items, item)
				}
			}
			out = append(out, b)
		default:
			out = append(out, block{Kind: "p", Text: strings.Join(lines, " ")})
		}
	}
	return out
}

func (s *Site) llmsTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(s.connectPlain()))
}

// mcpEndpoint answers a plain browser or fetch-tool visit to /mcp with
// instructions instead of a bare 401, keeping the 401 and the OAuth
// challenge that MCP clients rely on. MCP traffic goes to the MCP handler.
func (s *Site) mcpEndpoint(w http.ResponseWriter, r *http.Request) {
	isMCP := r.Method != http.MethodGet || r.Header.Get("Authorization") != "" ||
		strings.Contains(r.Header.Get("Accept"), "text/event-stream")
	if isMCP {
		cors(logMCP(s.mcp.ServeHTTP))(w, r)
		return
	}
	w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+s.base+`/.well-known/oauth-protected-resource/mcp"`)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusUnauthorized)
	w.Write([]byte("401 Unauthorized: this is the Renoxium MCP endpoint. It is not a web page and cannot be\n" +
		"connected from a chat message. Add it as a connector in your assistant's settings.\n" +
		"Instructions: " + s.base + "/connect\n\n" + s.connectPlain()))
}
