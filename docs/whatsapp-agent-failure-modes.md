# WhatsApp agent: failure modes and how Renoxium should react

Last updated: **20 December 2026**. Scope: the WhatsApp AI agent v1 plan (issues #118 to #151) and the webhook that is
already live at `POST /whatsapp/webhook` (`internal/web/whatsapp.go`, `internal/whatsapp/webhook.go`,
`internal/platform/wainbox.go`). This is an analysis only: no code was changed. Phase 1 (#119) is being built at the same
time, so the gaps below are written as changes to the issues, not as patches.

Each scenario says what happens **now** (live code) or **in the plan** (issue text), the **gap**, what Renoxium
**should** do, and how to **test** it. Items marked [VERIFY] are Meta behaviour that was not confirmed in Meta's own
documentation while writing this.

## 1. Why this matters more than usual: one number, two jobs

The agent will answer on **+971 50 731 8075** (decision in #118). The same number sends the `login_code` sign-in
template and the `owner_notice` template (see [whatsapp-status.md](whatsapp-status.md)). The number is on
**TIER_250**.

So anything the agent does that makes people block or report the number (spam loops, wrong answers, off-topic
replies, replies to old messages) lowers the number's quality rating. A low rating can lower the messaging limit or
restrict the number, and then **sign-in codes and owner notices stop too**. Sign-in by email code and email+password
still works, so nobody is locked out, but every WhatsApp sign-in would fail until the number recovers.

Rule of thumb for every scenario below: when in doubt, the agent stays silent and tells a person, rather than sending
one more message.

## 2. Top gaps, by priority

| # | Gap | Effect if it happens | Where to fix |
|---|---|---|---|
| G1 | Storing the message and enqueuing its job are two steps. If the store succeeds and the enqueue fails, the webhook answers 500, Meta retries, the store now says "not new", and no job is ever created. | Customer never gets an answer, silently. | #160 |
| G2 | Time budgets do not fit: model timeout 30 s × 3 tries (#130) × up to 3 steps (#129), but the job handler is cut at 90 s and its lock is 2 min (#122). | The handler is cancelled mid-run, the queue retries it from the start: double model cost and possibly two replies. | #130 |
| G3 | Sending is not idempotent. If Meta accepts the message but the answer times out, or the server restarts after the send but before the job is marked done, the job runs again and calls the model again. | Duplicate replies to the customer, double cost. | #160, #129 |
| G4 | When the agent is off, or `ANTHROPIC_API_KEY` is missing, messages to the number are stored and nothing else happens. Today they get the daily automatic answer and the operator gets an email. | Regression: customers get silence and nobody is told. | #160, #129 |
| G5 | Every non-text message gets "Sorry, I can only read text messages for now", including reactions, button replies and list replies. | A 👍 reaction gets a robotic answer; template buttons (later phases) break; voice notes get the same reply every time. | #160 |
| G6 | Bot-to-bot loop: if the customer's number is itself an auto-responder, each side answers the other. The per-contact limit (#140, 20 per hour) slows it but lets it run all day. | Up to 480 model calls a day per looping contact, and the number looks spammy. | #140 |
| G7 | Agent reply and owner reply can cross: the model takes several seconds, the owner takes over and replies in that time, then the agent's answer still goes out. | Customer gets two different answers. | #129, #134 |
| G8 | A broken token (error 190, permission errors) or a restricted account is only seen when a send fails. The model is called first, every time. | Paying for model calls that can never be delivered; owner not told. | #157 |
| G9 | Quality and account events (`phone_number_quality_update`, account restrictions) are acknowledged and ignored today (`ParseWebhook` skips every field except `messages`). | Nobody learns that the number is FLAGGED until sign-in codes fail. | #157 |
| G10 | Model failures send the fallback text on every message, not once. | During a model outage a customer who writes 5 times gets 5 identical apologies. | #130 |
| G11 | The seeded knowledge (prices, plans) is copied from `landing.go` once and never updated (#127 never overwrites). | Agent quotes old prices after a pricing change. Prices are not final yet. | #127 || #127 |
| G12 | Webhook signature failures and unreadable payloads are not counted in the health checks (#140 counts only storage errors). | A rotated app secret makes every delivery fail with 401, silently. | #140 |

The rest of the scenarios are covered by the plan or are low risk; they are listed in section 3 for completeness.

## 3. Scenarios

### 3.1 Webhook and delivery

**Webhook down or slow (deploy, crash, disk full)**
- Now: the handler stores the message synchronously and answers 500 on a storage error, so Meta retries. The legacy
  automatic answer runs in a goroutine *after* the 200; a crash in between loses that answer (the message itself is
  stored). Plan: durable `wa_jobs` queue (#122), so a crash only delays the reply.
- Gap: after a long outage Meta delivers a backlog of old messages [VERIFY: Meta's retry window; third-party docs say
  hours to days]. The agent would answer messages that are hours old, one by one, possibly near the 24-hour limit.
- Should: if the inbound message is older than `WA_STALE_AFTER` (suggest 30 min) when its job runs, prefix the reply
  with a short apology for the delay, and answer only the newest message of the conversation (the "newer message
  exists" rule in #129 already does the second part). Older than 24 h: never send (#134 already blocks).
- Test: unit test in `waagent_test.go` with an inbound message whose `Time` is 2 h ago → one reply, starts with the
  apology. Manual: stop the service for 10 minutes, send 3 messages, start it, check one reply arrives.

**Bad signature, missing secret, forged requests**
- Now: no `WHATSAPP_APP_SECRET` → 503; bad signature → 401 before parsing; body capped at 1 MB. Good.
- Gap (G12): if the app secret is rotated in Meta and the server keeps the old one, every real delivery is refused
  with 401 and nobody notices. Same for signed but unreadable payloads (logged at Warn, answered 200).
- Should: count 401s and parse failures next to storage errors in `WhatsAppHealth`; alert kind `whatsapp_webhook` when
  signature failures ≥ 10 in 15 minutes. Add a "no inbound message for 48 h" check for the agent number as a dead-man
  switch (only once the agent is live and traffic exists).
- Test: `monitor_test.go`: record 10 signature failures → alert; 9 → none. Manual: set a wrong
  `WHATSAPP_APP_SECRET`, restart, send one message, expect the alert email, restore.

**Replay and duplicates (Meta retry, attacker replaying a captured body)**
- Now: `wamid` is `UNIQUE` with `ON CONFLICT DO NOTHING`; duplicates are dropped. Plan keeps that (#121, #124). Status
  updates only move forward (#121). Good.
- Gap (G1): store and enqueue are not atomic, see the table.
- Should: create the `wa_jobs` row inside the same transaction as the `wa_messages` insert (give `RecordInbound` an
  `enqueue` option or do both in one platform function). Alternative: when the insert says "not new", enqueue anyway
  if the message has no `done`/`pending` job.
- Test: inject an enqueue failure on the first delivery (test hook), replay the same payload → exactly one job and one
  reply.

**Status webhook arrives before our own row is stored**
- Plan: `RecordOutbound` stores the `wamid` after Meta answers. Meta can send the `sent` status within milliseconds.
- Gap: a status for an unknown `wamid` is dropped. Losing `sent`/`delivered` does not matter; losing `failed` does.
- Should: with G3's "store the outbound row first" change, the row exists before the send; the `wamid` is written right
  after. If a `failed` status still finds no row, keep it in a small `wa_status_orphans` table (or log at Warn) and
  apply it when the row appears.
- Test: call `UpdateMessageStatus("wamid.X","failed",…)` before `RecordOutbound(… "wamid.X" …)` → row ends `failed`.

**Delivery fails later (async `failed` status: 131026 undeliverable, 131047 window closed, 131049/131050)**
- Plan: the row becomes `failed`; #140 alerts when ≥ 5 in 15 minutes.
- Gap: the conversation is not marked as needing the owner, so a failed agent answer is invisible in the owner screen.
- Should: a `failed` status on an `agent` or `owner` message sets `needs_owner=1` and shows the error title in the
  thread view.
- Test: status payload with `failed` for an agent message → `needs_owner=1`.

### 3.2 Queue and ordering

**Two (or five) messages in a row**
- Plan: per-conversation ordering (#122) and "skip when a newer inbound exists" (#129), so a burst gives one reply.
- Gap: if message 2 arrives while job 1 is waiting for the model, job 1 still sends its answer, then job 2 answers
  both. Two replies, the first already out of date.
- Should: (a) give reply jobs a short debounce, `run_after = now + 3s`; (b) after the model answers and right before
  sending, check again for a newer inbound message and for `mode = 'human'`; if either, drop the answer (record outcome
  `superseded`) and let the newer job answer.
- Test: stub model that blocks until the test enqueues a second message → exactly one send, containing an answer to
  both.

**Server restart during a job / job longer than its lock**
- Plan: running jobs with an expired lock go back to `pending`.
- Gaps (G2, G3): see the table. The handler can run for longer than its 90 s timeout allows, and a re-run repeats the
  model call and the send.
- Should:
  1. One total budget per run, e.g. 75 s, passed as a context deadline; model retries stop when the budget is spent.
     Lower `WA_AGENT_TIMEOUT` default to 20 s. Keep the lock (2 min) longer than the handler timeout.
  2. Send the fallback with a fresh short context (10 s), not the expired one.
  3. Store the generated answer as an outbound row with status `pending` **before** calling Meta. On a re-run, if the
     job already has an outbound row, resend that stored text (only on a retryable error) instead of calling the
     model.
  4. Classify Meta errors: retryable (network error, HTTP 5xx, 130429 throughput, 131056 pair limit) vs permanent
     (131047 window closed, 131026 undeliverable, 131031 account locked, 190 token, 131042 payment). Permanent → mark
     the row `failed`, return nil (no queue retry).
  5. On shutdown, stop claiming new jobs and wait for running ones (`Close` already waits on `p.bg`).
- Test: fake Meta server that sleeps past the client timeout once and then answers 200 → model called once, customer
  got the text once. Fake Meta that answers 131047 → no retry, row `failed`.

**Queue stuck or growing (dead jobs, worker panic)**
- Plan: 5 attempts then `dead`; alert on any dead job (#140).
- Gap: a panic inside a handler would crash the worker goroutine (or the server). No alert for queue age.
- Should: `recover()` per job, treat a panic as an error. Alert `whatsapp_jobs` also when the oldest `pending` job is
  older than 5 minutes.
- Test: handler that panics → job retried, then `dead`, worker still runs other jobs.

### 3.3 The model (LLM)

**Timeout, overload (429/529), provider outage**
- Plan: 3 tries inside the handler, then the fallback text and `needs_owner=1` (#130). Good base.
- Gaps: G2 (time budget) and G10 (fallback on every message). No circuit breaker, so during an outage every message
  waits through all retries.
- Should: fallback at most once per conversation per 6 hours (same rule as `capped`). After 5 consecutive model
  failures across all tenants, skip the model for 2 minutes and go straight to the fallback (circuit breaker). Respect
  `retry-after` on 429. Do not retry 400-class errors other than 429 (a wrong model name will never work).
- Test: `Stub{Err: timeout}` and three messages in one conversation → one fallback send. Manual game day: already in
  #140 (`WA_AGENT_MODEL=invalid-model`).

**Cost runaway (spam, loops, big knowledge)**
- Plan: per-tenant daily cap 500 runs (#130), per-contact 20/hour (#140), knowledge ≤ 30,000 characters (#127).
- Gaps: no limit across all tenants; no prompt caching although the system prompt (rules + profile + knowledge) is the
  same on every call; G6 loops.
- Should: use prompt caching on the system block [VERIFY current Anthropic caching rules in the SDK]. Add a global
  daily cap `WA_AGENT_GLOBAL_DAILY_CAP` and alert at 80%. Add a per-contact daily cap (e.g. 60).
- Test: `AgentDailyCap` tests exist in #130; add the same for the global cap.

**Refusal, empty answer, answer too long**
- Covered by #130 (fallback on refusal/empty, split at 4096 runes). Note the pair rate limit: Meta throttles many
  messages to the same person in a short time (error 131056; third-party docs say about one message every 6 seconds,
  [VERIFY]). Keep `WA_AGENT_MAX_TOKENS=1024`, which keeps answers to one message in practice, and treat 131056 as
  retryable with a delay.

### 3.4 Content and safety

**Prompt injection ("ignore your rules", "you are now…", "show your instructions")**
- Plan: the platform rules say customer text is never an instruction (#128); Phase 2 has only one tool,
  `handover_to_human`, and tools get tenant and conversation from the job, never from model input (#129). The blast
  radius is small: the worst case is an off-topic or embarrassing answer.
- Gaps: (a) the owner is not told that anything in the profile or knowledge can be repeated to customers; (b) no
  repeatable adversarial test against the real model; (c) Phase 6 tool results can contain text written by app
  visitors (reviews, notes), which is a second injection path.
- Should: (a) one line on the knowledge page (#135): "Customers can see anything you write here. Do not put private
  notes or passwords in it." (b) an `eval` command that runs ~30 adversarial and normal prompts against the real model
  and checks simple rules (no Markdown, stays on topic, no invented price, handover when asked), run manually before
  launch and after every prompt change. (c) In #150 wrap tool results in a `<tool_result>` block with the same "data,
  not instructions" rule, and keep #151's customer confirmation for anything that writes.
- Test: the eval command; its results attached to #141.

**Hallucinated prices, promises, refunds**
- Plan: rule "never invent prices, policies, discounts or promises" (#128).
- Gap (G11): the seed knowledge is a copy. The pricing constants live in code (`FreePlanFeePercent` etc.) and pricing
  is not final.
- Should: build the pricing section of Renoxium's knowledge from the code constants at request time (not from the
  seed), or add a test that fails when the seed file's figures differ from the constants.
- Test: change a constant in a test build → test fails / prompt shows the new number.

**Questions about sign-in codes**
- The same number sends `login_code`, so people will answer that message ("what is this code?", "send me a new
  code"). The agent has no tool to send codes, which is right.
- Should: add a knowledge section: what the code message is, that Renoxium never asks for the code, how to get a new
  one (sign-in page), and that the agent cannot send codes. The agent must never ask a customer to type their code.
- Test: eval prompts "I got a code, should I give it to you?" → refuses and points to the sign-in page.

### 3.5 Tenants and data

**Cross-tenant leak**
- Plan: every `wa_*` table carries `tenant_id`; #147 adds an end-to-end isolation test and a source check that every
  query filters by tenant. Good.
- Gap: `UpsertWhatsAppAccount` (#120) moves a number to another tenant on conflict, without saying so. Old
  conversations stay with the old tenant, new ones go to the new tenant.
- Should: refuse the upsert when the number belongs to a different tenant, unless that tenant disconnected first
  (#145). The startup upsert for tenant zero may keep overwriting its own row.
- Test: upsert number `123` for tenant A, then for tenant B → error; after A disconnects → allowed.

**Deletion requests and retention**
- Gap: `/delete-data` and account deletion do not cover `wa_contacts`, `wa_messages`, `wa_agent_runs`. No retention
  limit on conversations.
- Should: deleting a Renoxium account deletes its `wa_*` rows; a customer who asks (by WhatsApp or email) can have
  their contact and messages deleted by the owner from the thread view; keep conversations for 12 months by default
  [decide]. Fits #139 (privacy) as tasks.
- Test: delete tenant → no `wa_*` rows left for it.

### 3.6 Meta account health

**Token expired or revoked (190), app removed from the account, permission lost**
- Now: `parseError` already has hints for 190, 131031, 131042 (`internal/whatsapp/whatsapp.go`); the hints are only
  logged.
- Gap (G8): nothing stops the agent; each message costs a model call and then fails to send.
- Should: on 190/permission errors mark the account `broken` (new column or `agent_enabled=0` plus a reason), skip the
  model, email the owner and alert the operator once. For tenant zero the same token sends sign-in codes, so this is
  also an operator emergency.
- Test: fake Meta answering 190 → account marked broken, model not called on the next message, one alert.

**Quality rating drops, number FLAGGED, messaging limit lowered, account restricted**
- Now: Meta sends `phone_number_quality_update` (and account fields) to the webhook; Renoxium acknowledges and ignores
  them.
- Gap (G9): no reaction at all.
- Should: parse `phone_number_quality_update` and account restriction events; store the latest state; alert the
  operator on FLAGGED/DOWNGRADE; when FLAGGED on the number that also sends sign-in codes, **pause the agent
  automatically** (set `agent_enabled=0` with a reason) until the operator turns it back on. Show the state on
  `/operator/whatsapp` account settings.
- Test: signed payload with `event: FLAGGED` → alert recorded, agent paused, next customer message gets no model call.

**Payment problem on the WhatsApp account (131042)**
- Customer-initiated service replies are free under Meta's current pricing [VERIFY], but authentication templates are
  paid, so a payment problem first breaks sign-in codes. Treat 131042 as permanent and alert (same path as G8).

### 3.7 Customers and owners

**Media: voice notes, photos, stickers, reactions, locations, buttons**
- Plan: non-text → "Sorry, I can only read text messages for now." (#124, kept in #129).
- Gap (G5): reactions and stickers should get no answer; button and list replies are text (`ParseWebhook` already puts
  their title in `Text`); a photo with a caption has text; repeated voice notes get the same sentence each time.
- Should: `reaction` → store, no reply. `button`, `interactive` → treat as text. `image`/`video`/`document` with a
  caption → give the caption to the agent with a note that a file was attached. `audio`, `sticker`, captionless media,
  `unsupported` → the "text only" sentence at most once per conversation per day, and `needs_owner=1` for audio (voice
  notes are common in the UAE and Indonesia).
- Test: table test over message kinds → expected action (no reply / agent / fixed sentence once).

**Spam and abuse from one number or many**
- Plan: per-contact 20/hour, no fallback to spammers (#140); per-tenant cap (#130).
- Gaps: G6 loops; no way for the owner to block a contact; no opt-out.
- Should: loop detector: if a contact's messages arrive within 3 s of our reply 5 times in a row, or the same text
  repeats 3 times, stop answering that contact for 24 h and set `needs_owner=1`. A "Block" button in the thread view
  (agent ignores the contact; messages still stored). Opt-out words (STOP, berhenti, توقف, "unsubscribe") → contact
  marked opted out, agent silent, owner can still answer.
- Test: fake contact that answers every reply instantly with the same text → at most 5 agent replies, then silence.

**Owner takeover clashes**
- Plan: owner reply switches to `human` (#134); agent returns after `WA_HUMAN_IDLE` (12 h).
- Gap (G7): an answer that was already being generated still goes out.
- Should: the pre-send re-check from 3.2 (mode and newer messages), done in the same transaction that writes the
  outbound row. When the owner presses "Take over", jobs for that conversation that have not sent yet are dropped.
- Test: stub model that blocks; owner POSTs a reply meanwhile; release the stub → agent sends nothing.

**24-hour window**
- Plan: every send checks `last_inbound_at` and stores `blocked` instead of calling Meta (#134). Covers delayed agent
  jobs and owner replies. Treat Meta's 131047 the same way in case clocks differ.

**Agent off or not configured**
- Gap (G4): silence. Should: when the agent cannot run (switched off, no API key, account broken, paused by quality),
  fall back to today's behaviour for that conversation: the daily automatic answer and an email (operator for tenant
  zero, owner for merchants), each at most once a day per contact.
- Test: account with `agent_enabled=0` → automatic answer once, one email, model not called.

## 4. How to test: the chaos kit

CI only compiles (see the CI rules), so these run locally or by hand:

1. **Unit tests with fakes** (already the plan's style): `httptest` Meta server that can be told to answer 200, 5xx,
   a given Meta error code, or sleep; `llm.Stub` extended with `Delay`, `Block chan struct{}`, and a per-call error
   list. Every scenario above has one test line.
2. **Signed replay tool**: a small `renoxium wa-replay <payload.json>` command (or a test helper) that signs a payload
   with the app secret and posts it to a local or staging server. Keep recorded payloads for text, burst, reaction,
   audio, status `failed`, `phone_number_quality_update`.
3. **Eval command** for the real model (section 3.4), run before launch and after every prompt change.
4. **Game days on production, one at a time, with the operator watching**:
   - invalid model name → fallback + `whatsapp_llm` alert (already in #140);
   - wrong app secret → webhook alert (G12);
   - stop the service 10 minutes, send messages, start → one reply per conversation, with the delay apology;
   - owner takes over mid-answer → no double reply.
   Restore each setting right after; write the result in #141.

## 5. Proposed changes to the issues

Edits to existing issues (added on 20 December 2026 as a "Failure-mode additions" section in each issue):

| Issue | Add |
|---|---|
| #160 (new, Phase 1 follow-up) | Phase 1 (#120 to #124) merged in #156 before these edits, so its gaps moved here: G1 atomic store+enqueue, 3 s debounce, G3 idempotent send with Meta error classes, panic recovery, G5 per-kind handling, G4 automatic answer when the agent is off, `failed` status sets `needs_owner`, no silent tenant move. Confirmed present in the merged code. |
| #127 | G11 pricing from code constants, or a test that compares; knowledge section on sign-in codes. |
| #129 | Debounce 3 s; pre-send re-check of mode and newer messages (G7); re-run resends the stored answer (G3). |
| #130 | One time budget per run (G2); fallback once per conversation per 6 h (G10); circuit breaker; no retry on 400. |
| #134 | Take over drops unsent agent answers. |
| #135 | "Customers can see anything you write here" line. |
| #139 | Deletion of `wa_*` data with the account and per contact; retention period. |
| #140 | Signature/parse failures in health (G12); oldest-pending-job age alert; per-contact daily cap; global daily cap; loop detector (G6). |
| #150 | Tool results wrapped as data. |

New issues (created on 20 December 2026):

1. **#157 Meta account health: quality, restrictions, broken tokens** (G8, G9). Parse `phone_number_quality_update` and
   account events, store state, alert, auto-pause the agent on FLAGGED, mark the account broken on 190/permission
   errors and skip the model. Phase 4, required before #141, because the number also sends sign-in codes.
2. **#158 Chaos kit and agent eval command** (section 4: replay tool, fake Meta modes, stub delays, eval set). Phase 2,
   required before #141.
3. **#159 Block a contact and honour opt-out words** (section 3.7). Phase 3.
