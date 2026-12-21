# Roadmap: agent-only customers, app API and stability

Date: 2026-12-21. **Status:** built (21 Dec 2026), except Litestream (see phase 6). Phase 1 built (per-app change lock, background lane in the worker pool with `Reserve`, idle stages closed after 30 min, read pool `rdb` for platform.db, server memory tile on /operator/resources, `MemoryMax=70%`, 6 workers on the 8 GB host). Phase 2 built: `auth: "api_key"` routes (Bearer key, 401/429 JSON, `req.api_key`, `req.headers`, PUT/PATCH/DELETE on API routes), keys on `/apps/<app>/api` (hash only, shown once, revoke stops within 30 s), test key for checks and for `view_page`/`submit_form` with `api_key: true`, reference part `api`. Private MCP tools behind a key were left out: none of the asks needed them. Phase 3 built: `api.cors_origins` (preflight and response headers only for listed origins, no credentials), `api.docs` public/private, route `doc`, `/_rx/api` and `/openapi.json`, owner link on the API page (`/apps/<app>/api/docs` when private). A test key also opens the private preview's API routes (and nothing else) for the business's own software. PUT/PATCH/DELETE work for callers but the assistant's test tools send only GET and POST (the tools keep one operation each), so the reference steers API writes to POST. Phase 4 built: an app with tables may have no routes (or only API routes) and its address shows a plain page with the business name; example `agent-data` (business, services, customers, bookings with a calendar; tools `store_info`, `my_bookings`, `book`, `cancel_booking`; `GET /api/bookings`); **Make a data store** on `/account/whatsapp/agent` when no app is linked (the owner still chooses a plan and publishes before linking). Tools the agent calls get `req.whatsapp {wa_id, name}` from the conversation, never from the model, so a customer sees and changes only their own rows. Phase 5 built: `wa_contact_notes`, agent tool `remember_customer` (add/replace/forget), notes in the prompt as `<customer_notes>` data, a platform check that refuses ID, passport, card, account and IBAN numbers, passwords, codes and health words in any note (agent or owner), notes on the conversation page (add, delete), deleted on opt-out, with the contact, and after `WA_RETENTION` without change; privacy page updated; two `wa-eval` cases. Phase 6 built: `renoxium.socket` (systemd keeps port 8080 open across restarts; the binary takes the socket, keeps it from script workers, and falls back to `-addr`), restore drill `deploy/restore-check.sh` with `renoxium restore-check` (reads every live app of a restored copy, starts nothing) and a monitor alert when the last passing drill is over 8 days old, quick tests on every push in CI (about 15 s; the full suites stay manual), spare-server steps in `docs/deploy-ubuntu.md`. Not done: continuous replication with Litestream. The daily archive plus the off-site rclone copy stay the backup (up to a day of data at risk); Litestream needs one entry per database and apps add databases, so it is worth its own decision.

## Goal

Two kinds of customers ask for things Renoxium cannot fully do today:

1. A business that **only wants the WhatsApp agent**, but still needs its data kept (bookings, orders, customer
   profiles) and its persona kept.
2. A business that wants **other software to call its Renoxium app** (its own mobile app, a POS, an ERP, Zapier).

This roadmap closes those gaps, and puts the stability work from the scalability analysis (21 Dec) first, because
every new customer type adds load to the same single server.

## What exists today

| Need | Today | Where |
| --- | --- | --- |
| Agent persona | Name, tone, rules, languages, fallback per account | `wa_agent_profiles`, `internal/platform/waprofile.go` |
| Agent knowledge | Free-text entries per account | `wa_knowledge`, `/account/whatsapp/agent` |
| Chat history | Contacts and messages, last `AgentHistoryMax` turns go to the model | `wa_contacts`, `wa_messages`, `internal/platform/wareply.go` |
| Business data for the agent | Only through a **live app** linked to the number; its `tools` become `store_*` | `internal/platform/wastore.go` |
| App that is only data | Not possible: every app needs at least one route | `appdef.App.Validate` (`routes: at least one route is required`) |
| Memory per customer | None beyond chat history | — |
| JSON API | A route script can read a JSON POST body (`req.body`) and answer `{json: ...}` | `internal/platform/serve.go` |
| MCP tools | Public, no sign-in, at `/mcp` on the app's address | `internal/platform/appmcp.go` |
| Caller authentication | **None.** Scripts get no request headers; `auth: user` means a signed-in visitor (cookie) | `sandbox.Request` |
| CORS | **None.** No preflight answer, no `Access-Control-*` headers | — |
| API docs | **None** for the caller | — |

## Order of work

Each phase is one PR (or a small batch), shipped and live before the next starts.

### Phase 1: Stability first (scalability stage 1)

Why first: the WhatsApp agent is live, and phases 2-5 bring API traffic and more agent tenants to the same process.

- Raise `MemoryMax` in the systemd unit (800M today on an 8 GB VPS) and make `deploy.sh` apply it.
- Basic metrics: requests, script time, queue waits, memory, per app. One page for the operator.
- Lock per app instead of the global `p.change` lock in `ApplyChange`.
- Separate script worker pools (visitor requests, jobs/agent tools), and allow more than 4 in production.
- Close idle stages (`p.stages` are never closed today).
- Read pool for `platform.db` (`MaxOpenConns 1` today) with WAL, writes stay single.

Done when: a load test with 50 apps and the agent running shows no global stalls, and memory stays under the limit.

### Phase 2: API keys for app routes

- The owner creates keys in the admin panel (**API keys** page): name, live or preview, created, last used, revoke.
  Only a hash is stored; the full key (`rx_live_...` / `rx_test_...`) is shown once.
- New route option `auth: "api_key"`. The platform checks `Authorization: Bearer <key>` **before** the script runs,
  answers 401 JSON on failure, and gives the script `req.api_key = {id, name}`.
- Rate limit per key (and per app), counted in the existing meter.
- `req.headers`: an allowlist of safe request headers (Content-Type, Accept, Idempotency-Key, X-Request-Id), never
  Cookie or Authorization.
- MCP tools may also be marked `auth: "api_key"`, for private tools used by the business's own systems.
- Test tools: `try_page` / `submit_form` take an `api_key: "test"` flag so assistants can test these routes on preview.

Done when: a route with `auth: "api_key"` answers 401 without a key, 200 with a live key on live and a test key on
preview, a revoked key fails within a minute, and the key never appears in logs.

### Phase 3: CORS and API docs

- App-level `api.cors_origins` (exact `https://` origins). The platform answers `OPTIONS` preflights and adds
  `Access-Control-Allow-Origin` only for those origins, only on `auth: "api_key"` routes, never with credentials.
- Optional `doc` on a route: summary, parameters, example request and response.
- The platform serves `/openapi.json` and a readable `/_rx/api` page for the live app, built from the
  `auth: "api_key"` routes and their `doc`. Linked from the API keys page.
- Reference part `api` in `get_example`, so assistants build API routes the same way every time.

Done when: a browser page on an allowed origin can call the API with a key, another origin is refused, and the docs
page lists every API route.

### Phase 4: "Agent only" (data app without public pages)

- Allow an app with **no routes** when it has tables (a *data app*). Its address shows a plain "this business is on
  Renoxium" page; the admin panel, jobs, tools and API routes work as usual.
- A finished example `agent-data` (customers, bookings or orders, `store_*` tools for search / create / update) so
  `create_app` makes one in a single step.
- On `/account/whatsapp/agent`: **Create a data store for my agent** when no app is linked; it creates and links the
  data app.
- Pricing of a data app is an owner decision (see Open questions); until then it follows the work-app rules.

Done when: a new account can turn on the agent, create the data store from the agent page, and have the agent create
and read a booking (with the existing YES confirmation for writes) without building any web page.

### Phase 5: Memory per customer for the agent

- Table `wa_contact_notes (tenant_id, contact_id, body, source, updated_at)`: short facts such as "prefers Arabic",
  "usual order: 2 kg dates". At most 20 notes per contact, 300 characters each.
- Agent tool `remember_customer` (add / replace / forget a note). The contact's notes go into the system prompt as
  data, the same way knowledge does.
- Rules in the prompt: never store ID numbers, card numbers, passwords, health details or other people's data.
- The owner sees, edits and deletes notes in the conversation view on `/account/whatsapp`. Notes follow
  `WA_RETENTION`, and are deleted with the contact on opt-out or a deletion request. Privacy page updated.
- Structured data (bookings, orders) stays in the linked data app from phase 4; notes are only for soft facts.

Done when: a test conversation stores a preference, a new conversation days later uses it, the owner can delete it,
and `wa-eval` has a case that the agent refuses to store an ID number.

### Phase 6: Backup and restarts without a gap (scalability stage 2)

- Continuous backup of `platform.db` and app databases (Litestream to R2), with a tested restore.
- Restart without dropped requests (socket handover or two processes behind the proxy).
- `go test` in CI for the packages the API and agent touch.
- A spare server that can be restored to within an hour.

Done when: a restore drill brings the platform back from backup, and a deploy during a load test drops no requests.

## Open questions for the owner

1. Price of a data app (phase 4): free with the agent add-on, or the normal work-app price?
2. Should API access be on every paid app, or only on a higher plan?
3. Phase order: keep stability first, or ship API keys (phase 2) first for a waiting customer?
