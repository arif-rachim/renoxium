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

Check boxes are drawn as switches on signed-in pages (`theme.go`). Keep the `<label>` around or next to them.

## 4. Writing

- Labels are short and in plain words; help text goes in `<p class="muted help">` under the box.
- Errors say what to type, with an example: "Write the date like 05-Jan-2027."

## 5. Tests

- Go tests render the real pages (`internal/web/*_test.go`). A form change usually needs the test that
  posts that form updated, such as `TestAdminPanel`.
- For screenshots, save a page's HTML from a Go test and open it with Playwright at 390 px
  (`isMobile`, `hasTouch`) and at 1280 px, then tap the dropdowns.
