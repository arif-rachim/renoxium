# Renoxium UI standard (console, admin panel, sign-in pages)

Read this before you add or change a page under `internal/web`. It covers the pages Renoxium itself draws:
the owner's console, every app's admin panel, the operator pages and the Renoxium sign-in pages. An app's
own public pages (the templates in `examples/*.json`) follow `docs/design/templates.md` instead.

## 1. Look

- Calm and flat. Plain light page (`--bg #f3f4f7`), white cards with a soft shadow and no outline,
  solid navy (`#1B2F5B`) for the top bar, the menus and the main button, gold (`#C9A227`) only for the
  page you are on and today's bar in a chart. Dark mode is navy. All of it lives in `internal/web/theme.go`.
- No textures, marble, leather, stitching, gold rings, knobs or "fluid" waves on these pages. Fluid,
  asymmetric shapes are only for the shop templates.
- Never shrink text or zoom a page to make it fit. The page scrolls. Cards are as tall as what they hold.
- Wide tables become labelled cards on phones and tablets. Text never shares a line with a button if it
  could get squeezed: stack them.
- Check every change at 360, 390, 820, 1234 and 1600 px wide, light and dark.
- Gold is never text on a light background (it fails contrast): use `--gold-text` for gold words and numbers.
- Keyboard focus is a visible outline: navy on light areas, gold on navy (top bar, side menu, bottom bar).

## 2. Motion and speed

- Animate only `transform` and `opacity`, at most about 0.3 s. No filters, big blurs, big gradients,
  `background-attachment: fixed` or animated `clip-path`: they stutter on old, cheap Android phones,
  which is what many owners (and the founder) use.
- Measure with a Chromium trace (RasterTask) while scrolling, opening the menu and changing page.
  Throttling the CPU alone does not show paint cost.
- Respect `prefers-reduced-motion`.

## 3. Form parts (always use these)

The shared parts are in `internal/web/uikit.go` (template `uikit`, included in every page's head, and
template `phonefield`). Do not build another dropdown, date box or phone box.

### Dropdowns: a plain `<select>`

Write an ordinary `<select>` with a `<label for>`. On a phone (up to 760 px wide) the kit replaces it with a
button that opens a **panel that slides up from the bottom**, titled with the label, with a check mark on
the current choice. The panel scrolls when the list is tall, gets a search box when there are more than 10
choices, and closes with the ×, a tap on the dimmed page, Esc or a swipe down on its handle. On wider
screens the browser's own select stays. The select still holds the value, fires `change` (so
`onchange="this.form.submit()"` keeps working) and is what the form sends.

- `<select multiple>` is left alone. Put `data-native` on a select (or a parent) to keep the browser's
  own list on phones too.
- After adding selects to a page with a script, call `window.rxKit.refresh()`.

### Menus that drop down: `<details class="pick">`

For a small menu that holds a form (such as **Columns** on a table page), use
`<details class="pick"><summary>Title</summary><form class="menu">…</form></details>`. On desktop it
drops down under the button; on a phone the same form opens in the slide-up panel, with its button
pinned at the bottom.

### Panels from your own script

`window.rxSheet.list(title, items, onPick)` shows a list (`items`: `{label, code, value, selected,
disabled, group}`); `window.rxSheet.sheet(title, fill, onClose)` shows any content.
`window.rxSheet.phone.matches` says whether the screen is a phone.

### Number, date and time boxes: `data-mask`

Use `<input type="text" data-mask="…">`, never `type="number"`, `type="date"` or `datetime-local`
(they look different in every browser and the date order is unclear to owners).

| `data-mask` | Shows (placeholder) | Keyboard | Notes |
| --- | --- | --- | --- |
| `int` | `0` | numbers | groups thousands while typing (`1,234,567`); the commas are removed before the form is sent |
| `dec` | `0.0` | numbers with a dot | one dot, thousands grouped, commas removed on send |
| `date` | `dd-mmm-yyyy` | text | types as `05-Jan-2027`; a month may be typed as `01` or `jan`; the calendar button opens the phone's date picker |
| `time` | `hh:mm` | numbers | 24 hours, `9` `3` `0` becomes `09:30` |

A placeholder you write yourself wins over the default. The server must still accept plain values and
strip commas (the script may not have run).

In the admin panel, a `datetime` column is two boxes, `<name>__date` and `<name>__time`;
`joinDateTime` reads them (it also accepts `2027-01-05`, `05/01/2027` and a few other ways) and
`splitDateTime` fills them. A date without a time is 00:00.

### Phone numbers: `phonefield`

Every box that asks for a phone number is the country picker plus the number, the same one as on the
sign-in page: `{{template "phonefield" .PhoneField}}` with a `phoneField` from
`s.phoneFieldFor(id, name, iso, value, own)`. The country list is searchable (a popover on desktop, the
slide-up panel on a phone). The form sends `country` (or `<name>__country`) and the number; join them
with `joinPhone(iso, number)`, which drops the leading 0 and gives `+9715…`. A stored `+…` number is
split back into its country with `splitPhone`.

In the admin panel a text column whose name holds `phone`, `mobile`, `whatsapp` or `msisdn` (or is
`tel`) gets this field automatically.

### Switches

Check boxes are drawn as switches on signed-in pages (`theme.go`). In the admin form a boolean column is a
big switch row with its help text beside it (`.rxswitch`).

## 3a. List pages: always `ListView`

Every list with search, sorting, pages or a column picker, in the console, the admin panel or the operator
pages, renders through `ListView` (`internal/web/listview.go`). A page passes columns, rows and config; it
has no table markup, pager, toolbar or responsive CSS of its own. New list pages must use it. How, with a
minimal and a full example: [listview.md](listview.md). Small static tables (a dashboard's last 10 rows, DNS
records) are not lists and keep a plain table.

## 4. The admin panel's row form

Each column gets a field from `widgetFor` (`internal/web/adminfields.go`): the column's `input` when the app
sets one, else a guess from its type and name. `fillWidget` prepares it, the `admin_form` template draws it,
and `readWidget` turns what it posts back into the column's value (and checks `min`, `max`, `max_length`).
The look and behaviour are in `uikit_fields.go` (template `uifields`).

| Field | Chosen when (name words are whole parts: `unit_price` has `price`) | Posts |
| --- | --- | --- |
| stepper (− / +) | integer: qty, quantity, stock, count, units, guests, pax, seats, rooms, nights… | the number |
| money (`AED` in front, 2 decimals) | integer/real: price, amount, cost, total, fee, salary, aed, deposit, balance… | the number |
| percent (`%` behind, 0–100) | integer/real: percent, pct, discount, margin, vat, tax, commission | the number |
| slider | `input: slider` (uses `min`/`max`, default 0–100, and `unit`) | the number |
| rating (5 stars) | integer: rating, stars, score | 1–5, empty to clear |
| duration (hours + minutes steppers) | integer: duration, minutes, mins | `<name>__h`, `<name>__m` → minutes |
| date + time, with calendar and time slots | datetime | `<name>__date`, `<name>__time` |
| date range | two datetime columns that are a pair: start/end, starts/ends, from/to, check_in/check_out, pickup/dropoff | the calendar picks both |
| chips (one tap) | text with 6 options or fewer | the option |
| select (slide-up list) | text with more than 6 options; ref columns (searchable past 10 rows) | the option / row id |
| tags (several chips) | `input: tags` with options | `<name>` many times + `<name>__tags` → `"a, b"` |
| email with a spelling hint | text: email, mail | lower-case address |
| link with `https://` in front | text: url, website, site, link, web | `https://` added if missing |
| Instagram with `@` in front | text: instagram, ig, insta | the name only, from `@name` or a profile link |
| barcode (Scan button with the camera) | text: barcode, sku, ean, upc, qr, asset, serial, imei | the code |
| colour (picker + hex) | text: color, colour | `#RRGGBB` |
| hidden text with Show | text: password, secret, pin, passcode | the text |
| phone (country + number) | text: phone, mobile, whatsapp, msisdn, tel | `+9715…` |
| location (two boxes, Use my location, map) | a real latitude/lat and longitude/lng/lon pair with the same prefix | both columns |
| photo (Take photo / Choose photo, preview, shrunk to 1600 px JPEG before upload) | image | `<name>__upload` |
| signature (draw on screen) | image: signature, sign, signed | a PNG in `<name>__upload` |
| growing text box, counter with `max_length` | long text names (description, notes…), json, long values | the text |

When the guess is wrong, the app sets `input` on the column (validated against `appdef.ColumnInputs`), and
`unit`, `min`, `max`, `max_length` to shape it.

**Form habits** (`form[data-rxform]`): a Save bar stays above the bottom menu on phones and tablets; the
keyboard's Enter key says Next and moves to the next box; each box is checked when you leave it and the page
jumps to the first problem on Save (the browser's own bubbles are off); leaving with unsaved changes asks
first; "Saved" shows as a short notice that fades; a form with a photo uploads with a progress bar.

**List pages**: on a phone a row swipes left for Edit and Delete (Delete asks first); pull to refresh works
in the installed app (the browser already has its own); grey placeholders show while the next page loads and
on images until they arrive.

**Code boxes**: any input with `data-mask="otp"` or `autocomplete="one-time-code"` shows as six boxes over one
real box, so paste and the phone's code fill still work.

## 4a. Text direction and help text

- Every box a person writes words in (`<input type="text">`, `type="search"`, `<textarea>`) has `dir="auto"`, so Arabic reads right to left as soon as it is typed, and its placeholder follows too. Don't hard-code `dir="ltr"` on them.
- A column for Arabic (name ends in `_ar`/`_arabic`, or its label says Arabic) gets `dir="rtl" lang="ar"` in the admin row form, so even the empty box starts on the right.
- Numbers, money, dates, times, phones, emails, links, passwords, codes, colours and JSON stay `dir="ltr"`.
- The kit's script (`dirs()` in uikit_fields.go) fills in `dir` for any console box that has none, and boxes the kit makes itself (slide-up search, country search) set `dir="auto"`. App sites get the same from the platform's head snippet (`dirJS` in internal/platform/serve.go), also for boxes a page adds later. A `dir` the app's HTML sets is kept.
- Help text (`p.help`) sits under its box with a 6 px gap and never overlaps it. When a `<script>` sits between the box and the help (phonefield), the CSS rule `.phone+script+.help` covers it; follow the same pattern for new parts.
- Check: `e2e/_audit/inputs.spec.mjs` visits every Renoxium page, every demo's admin panel and every demo site at 375 px and lists boxes without `dir`, Arabic shown left to right, and help text touching its box.

## 5. Messages and confirmations

**Message boxes**: `<p class="flash">` (or `<div class="flash">` with paragraphs and lists inside). Pick the kind by
what it means, not by the colour you want:

| Class | For | Icon |
| --- | --- | --- |
| `flash` | information | circled i |
| `flash ok` | something worked ("Saved.") | check |
| `flash warn` | a risk the owner should weigh: privacy, money, data going live or being lost | triangle |
| `flash bad` | an error, or something that cannot be undone | octagon |

The box brings its own padding, icon and colours (light and dark), so never add `style` padding or colours to it.
Put long technical lists (routes, codes) in a `<details>` inside the box, with the plain summary first.

**Confirmations**: never `onsubmit="return confirm(…)"`. Give the form `data-confirm="Delete Oud Gift Set?"`,
`data-confirm-detail="What happens and whether it can be undone."` and `data-confirm-ok="Delete Oud Gift Set"`.
The page opens one dialog (template `rxconfirm`, included with the console's bottom bar) with a red button that
names the action and a Cancel button that has the focus. Add `data-confirm-safe` when the action is not
destructive. A confirmation page (publish, delete app) says what changes in a `<ul class="facts">` list, and ends
with `<div class="actions">`: one main button with a specific label ("Publish version 21"), then a secondary
"Not now" or "Cancel" link.

**Titles**: a row's page is titled by the row's name (`rowName`), not "Products #4".

## 6. Writing

- Labels are short and in plain words; help text goes in `<p class="muted help">` under the box.
- Errors say what to type, with an example: "Write the date like 05-Jan-2027."

## 7. Tests

- Go tests render the real pages (`internal/web/*_test.go`). A form change usually needs the test that
  posts that form updated, such as `TestAdminPanel`.
- For screenshots, save a page's HTML from a Go test and open it with Playwright at 390 px
  (`isMobile`, `hasTouch`) and at 1280 px, then tap the dropdowns.
- `e2e/tests/16-dashboard-layout.spec.mjs` opens the main owner and operator screens at 375, 768 and 1280 px and
  fails when the page scrolls sideways, something sticks out of the window, or a message box has no padding.
  Add a new console screen to its list.
- Plain words on screens for owners: no routes, HTTP methods, table names, internal ids or raw codes. Technical
  screens (API, Connections, operator pages, logs) may show them.
