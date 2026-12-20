# App collaborators: editors, roles, audit log and ownership transfer

Date: 2026-12-20. **Status:** built (20 Dec 2026, issues #165-#173). Differences from the plan below:
- `GET /apps/<app>/staff` still shows the page (emails and tests link to it) instead of redirecting to `/members`.
- The version author reaches `ApplyChange` through the request context (`platform.WithActor`), set for every MCP
  tool call, instead of a new parameter on each save function. Web edits of the definition do not exist, so only
  assistants' saves carry an author.
- The activity log is `platform.RecordActivity` / `platform.Activity` (the name `Audit` was already the operator
  audit). Plan changes record only "made the app a shop"; a work-app subscription starts in Stripe's webhook and is
  not recorded.
- Private uploaded files (`/apps/<app>/files/<id>`) are open to editors (ActRead), not only the owner.
- The staff overview, preview link and admin data pages keep their old rules: staff still open the preview.
- Editors see sidebar links Notifications and Activity; the owner also sees Members and Transfer app.

## Goal

One Renoxium app can be run by several people, and by their assistants. Today an app has exactly one
account that can change and publish it (`apps.owner`), plus staff who only edit data in the admin panel.
After this work the owner can invite an **editor**: another Renoxium account that changes the app,
tests the preview and (if allowed) publishes it, from the browser or from their own Claude/ChatGPT through
the Renoxium MCP connector. Money, the plan, the domain, members, rename and delete stay with the owner.

## What exists today

| Piece | Where | Behaviour |
| --- | --- | --- |
| Owner | `apps.owner` (user id), `CheckOwner` in `internal/platform/platform.go`, cached by `ownerOf` in `internal/platform/serve.go` | One account. Every change, publish and setting. |
| Staff | `app_staff (app, email, added_by)` in `internal/platform/staff.go`, page `internal/web/staff.go` | Matched by confirmed email. Admin panel data only (`Site.member` in `internal/web/admin.go`). Added at once, no acceptance. |
| Seat limit | `StaffLimit` in `internal/platform/staff.go` | Shop 2, paid work app 5 (+ paid seats AED 25/month up to 10), granted/business 10, free app 0. |
| MCP | `owns()` in `internal/mcpserver/mcpserver.go` | Every app tool calls `CheckOwner`; `list_apps` lists owned apps only. |
| Publish confirm | `publishForm` / `publishConfirm` in `internal/web/admin.go` | Only the owner can open `confirm_url`. |
| History | `versions (app, n, definition, created_at)` | No author, no audit log. |

## Decisions

1. **Three roles, one per person per app.**
   - **Owner**: exactly one. Billing, legal identity, everything.
   - **Editor** (new): change the definition, upload files, use every preview/test tool, read logs and picks,
     edit data in the admin panel like staff. Publishes only when the owner ticked **May publish** for them
     (ticked by default).
   - **Staff** (existing): admin panel data only. Unchanged.
   No custom roles or per-table rights in v1.
2. **Owner-only actions**: payments and Stripe connect, refunds and subscription cancels, the app plan and
   seats, domain, connections (stored secrets), members, rename, delete, export, ownership transfer.
3. **Editors are trusted with data.** An editor can write server-side scripts, so they can read any data
   the app holds. The invite page says this in plain words. That is why editors need the owner's invitation
   *and* their own acceptance, unlike staff.
4. **Seats.** Editors and staff share one pool: `StaffLimit` becomes the member limit, so no new prices.
   A free app (limit 0) cannot add editors; the error points to `/apps/<app>/plan` as staff do today.
   Paid work-app seats are synced to Stripe for editors the same way as for staff (`syncWorkSeats`).
5. **Quotas follow the owner.** Anything an editor does is counted against the owner's limits
   (`ownerOf` stays the source for scripts, usage, e-mail and WhatsApp limits). `create_app` by an editor
   creates an app in the editor's own account, never in the owner's.
6. **Invitation.** The owner enters an email and a role. Staff are added at once (as today). An editor gets
   an e-mail with a single-use link `/invite/<token>` (32 random bytes, only the SHA-256 is stored, valid
   7 days). Opening it requires signing in with a confirmed email equal to the invited one; accepting stores
   the member's **user id**, so later email changes do not move access. Owner can cancel a pending invite.
7. **Access is checked on every request** (web and MCP) from the database, so removing a member or
   changing a role takes effect on the next call; no token revocation is needed.
8. **MCP.** `owns()` is replaced by `can(p, req, app, action)`. `list_apps` returns owned apps plus apps
   the user edits, each with `role` (`owner` or `editor`). Staff get no MCP access to an app in v1.
   `rename_app`, `delete_app` stay owner-only. `publish` for an editor without May publish returns a
   problem in words ("ask the owner to publish or to allow you to publish"). `confirm_url` can be confirmed
   by the owner or by an editor with May publish.
9. **Concurrent edits.** Already handled: `edit_app` and `patch_app` refuse a stale `base_version`. The
   message gains the author of the newer version so the assistant can tell the person who changed it.
10. **Audit log.** New table `app_audit`. Every definition change, publish, member change, invite,
    transfer, payment action, plan, domain, connection, rename and delete is recorded with actor user id,
    actor label, channel (`web` or `mcp:<client name>`), action and a one-line detail. `versions` gains an
    `author` column. Page `/apps/<app>/activity` for owner and editors. Kept 365 days, at most 5,000 rows per
    app (oldest deleted by the existing daily job).
11. **Owner is told.** The owner gets an e-mail when an editor accepts and when an editor publishes
    (rate-limited like the staff invite, at most one publish notice per app per hour, the activity page has
    the rest).
12. **Ownership transfer.** The owner picks an **active editor** and confirms by typing the app name. The
    editor gets an e-mail and accepts on `/apps/<app>/transfer`. On accept, in one transaction: `apps.owner`
    becomes the editor, the old owner becomes an editor (May publish on), the editor row of the new owner is
    removed, `ownerOf` cache is cleared, the audit log records it. Refused while:
    - the app has an active paid work subscription (`work_status` paying), because a Stripe subscription
      cannot move between customers; the page says to end the plan first or contact support;
    - the new owner would go over their app count (`MaxAppsPerOwner` / free-plan limit);
    - the members would exceed the member limit the app has after the transfer.
    The app's Stripe connected account (`payment_accounts`) stays with the app; the accept page warns the new
    owner that payments keep going to the same Stripe account until they connect their own. A custom domain
    keeps working, but its verification code changes (`domains.go` signs with the owner), so the domain page
    shows the new code; nothing is re-checked automatically.
13. **Not in v1**: custom roles, per-table permissions, staff via MCP, agent-only accounts with API keys
    (an assistant always acts as a signed-in person through OAuth), approval workflow for editor publishes,
    two owners.

## Permission matrix

| Action (constant) | Owner | Editor | Editor, May publish | Staff |
| --- | --- | --- | --- | --- |
| `ActRead` read definition, outline, parts, logs, picks, `view_live_page` | yes | yes | yes | no |
| `ActEdit` `apply_change`, `edit_app`, `patch_app`, `upload_file` | yes | yes | yes | no |
| `ActPreview` `view_page`, `submit_form`, `upload_as_visitor`, `create_test_visitor`, `screenshot_preview`, `try_page`, `try_scheduled_jobs`, `change_preview_row`, `clear_test_rows`, `get_sign_in_code`, admin preview pages | yes | yes | yes | no |
| `ActData` admin panel tables, visitors, calendar, data stage | yes | yes | yes | yes |
| `ActPublish` `publish` tool, `/apps/<app>/publish` | yes | no | yes | no |
| `ActActivity` `/apps/<app>/activity` | yes | yes | yes | no |
| `ActNotifications` `/apps/<app>/notifications` | yes | yes | yes | no |
| `ActManage` payments, plan, domain, connections, members, rename, delete, export, transfer | yes | no | no | no |

## Sub-issues (order)

1. Members table with roles, migrated from `app_staff`.
2. Permission check in the platform (`Can`).
3. Members page and editor invitations.
4. Web routes use `Can`; shared apps on the console.
5. MCP tools use `Can`; `list_apps` shows shared apps.
6. Audit log, version author and activity page.
7. Owner notices for editor accepts and publishes.
8. Ownership transfer.
9. Docs, help text and MCP instructions.
