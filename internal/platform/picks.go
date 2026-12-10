package platform

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/arif-rachim/renoxium/internal/appdef"
)

// Picks: what the owner tapped on the preview, saved with a short code so
// the building agent (and the owner's pick page) can read it back. A pick
// is a copy of what the owner saw, and the preview's data is a copy of live
// data, so SavePick removes tokens and secret input values before it stores
// anything.

// PickNode is one element named for the agent: its source mark, tag and a
// short text that tells it apart from its neighbours.
type PickNode struct {
	Src   string `json:"src,omitempty"` // data-rx value, e.g. "product:42"
	Tag   string `json:"tag"`
	Label string `json:"label,omitempty"` // text, aria-label or alt, at most 80 chars
}

// PickStep is one page the owner tapped through in Browse mode.
type PickStep struct {
	URL  string `json:"url"` // path?query#hash
	Src  string `json:"src,omitempty"`
	Text string `json:"text,omitempty"` // at most 60 chars
}

// PickState is what had to be open or scrolled for the element to be seen.
type PickState struct {
	Overlay  *PickNode  `json:"overlay,omitempty"`  // dialog / role=dialog / aria-modal / popover / fixed layer holding the element
	Details  []PickNode `json:"details,omitempty"`  // open <details> ancestors, at most 5
	Expanded []PickNode `json:"expanded,omitempty"` // elements with aria-expanded=true, at most 5
	ScrollY  int        `json:"scroll_y"`
}

// PickElement is the element the owner tapped.
type PickElement struct {
	Src        string     `json:"src,omitempty"`         // the element's own data-rx; empty when drawn by browser JavaScript
	NearestSrc string     `json:"nearest_src,omitempty"` // closest marked ancestor when Src is empty
	Tag        string     `json:"tag"`
	Text       string     `json:"text,omitempty"` // innerText, at most 200 chars
	HTML       string     `json:"html"`           // outerHTML without data-rx attributes, at most 2000 chars
	Path       []PickNode `json:"path,omitempty"` // ancestors, nearest first, at most 6
	Rect       [4]int     `json:"rect"`           // x, y, width, height in CSS pixels
}

// Pick is one saved pick.
type Pick struct {
	Code         string            `json:"code"`
	App          string            `json:"app"`
	Version      int               `json:"version"` // preview version picked on
	URL          string            `json:"url"`
	Route        string            `json:"route,omitempty"`  // set by the server from URL
	Params       map[string]string `json:"params,omitempty"` // set by the server from URL
	Viewport     [3]float64        `json:"viewport"`         // width, height, devicePixelRatio
	Element      PickElement       `json:"element"`
	State        PickState         `json:"state"`
	Trail        []PickStep        `json:"trail,omitempty"`         // last 5 taps in Browse mode, oldest first
	Note         string            `json:"note,omitempty"`          // the owner's words, at most 500 chars
	NeedsVisitor bool              `json:"needs_visitor,omitempty"` // set by the server: the route has auth "user"
	Redacted     bool              `json:"redacted,omitempty"`      // set by the server: a token was removed from URL or trail
	CreatedAt    time.Time         `json:"created_at"`
	Link         string            `json:"link"` // SiteURL + "/pick/" + Code
}

var (
	// ErrPickNotFound is returned for a code that no pick has.
	ErrPickNotFound = errors.New("pick not found")
	// ErrPickExpired is returned for a pick older than PickKeep.
	ErrPickExpired = errors.New("pick expired")
)

const (
	// PickKeep is how long a pick can be read; older ones are removed when
	// the next pick is saved.
	PickKeep = time.Hour
	// PickRecent is how far back RecentPicks looks.
	PickRecent = time.Hour
	// PickNoteWindow is how long after saving the owner's note can still be added.
	PickNoteWindow = time.Hour
	// MaxPicksPerApp is how many picks an app keeps.
	MaxPicksPerApp = 200
	// MaxPickBody is the largest JSON a browser can send for a pick.
	MaxPickBody = 32 << 10

	pickAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	// pickTime sorts as text and keeps fractions of a second, so picks
	// saved together keep their order.
	pickTime = "2006-01-02T15:04:05.000000Z"
)

var errBadPick = errors.New("a pick's url must start with /")

func (p *Platform) initPicks() error {
	if _, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS picks (code TEXT PRIMARY KEY, app TEXT NOT NULL, created_at TEXT NOT NULL, data TEXT NOT NULL)`); err != nil {
		return err
	}
	_, err := p.db.Exec(`CREATE INDEX IF NOT EXISTS picks_app ON picks(app, created_at)`)
	return err
}

// cutRunes cuts s to at most n characters without splitting one.
func cutRunes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func cutNode(n PickNode) PickNode {
	return PickNode{Src: cutRunes(n.Src, 100), Tag: cutRunes(n.Tag, 30), Label: cutRunes(n.Label, 80)}
}

func cutNodes(in []PickNode, max int) []PickNode {
	if len(in) > max {
		in = in[:max]
	}
	var out []PickNode
	for _, n := range in {
		out = append(out, cutNode(n))
	}
	return out
}

var (
	reDataRx  = regexp.MustCompile(` data-rx="[^"]*"`)
	reInput   = regexp.MustCompile(`(?i)<input(?:"[^"]*"|'[^']*'|[^'">])*>`)
	reSecret  = regexp.MustCompile(`(?i)\stype\s*=\s*["']?(hidden|password)["'\s/>]`)
	reValue   = regexp.MustCompile(`(?i)\svalue\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	pickQuery = []string{"token", "t", "pv", "code", "key"}
)

// cleanPickHTML drops the source marks, which mean nothing outside the
// preview, and the value of hidden and password inputs, which can hold a
// customer's token or secret.
func cleanPickHTML(h string) string {
	h = reDataRx.ReplaceAllString(h, "")
	return reInput.ReplaceAllStringFunc(h, func(tag string) string {
		if reSecret.MatchString(tag) {
			return reValue.ReplaceAllString(tag, "")
		}
		return tag
	})
}

// redactPickURL removes what could let someone open a visitor's private
// page from a path?query#hash: the parameters of a token route and the
// query parameters that carry tokens. It reports whether it removed
// anything.
func (st *stage) redactPickURL(u string) (string, bool) {
	rest, _, _ := strings.Cut(u, "#")
	path, query, hasQuery := strings.Cut(rest, "?")
	redacted := false
	if route, _ := st.def.Match("GET", path); route != nil && route.Access == "token" {
		// The route's own path names each parameter as :name.
		return route.Path, true
	}
	if hasQuery {
		pairs := strings.Split(query, "&")
		for i, pair := range pairs {
			name, _, _ := strings.Cut(pair, "=")
			if n, err := url.QueryUnescape(name); err == nil {
				name = n
			}
			if slices.Contains(pickQuery, strings.ToLower(name)) {
				pairs[i] = name + "=:" + name
				redacted = true
			}
		}
		query = strings.Join(pairs, "&")
	}
	out := path
	if hasQuery {
		out += "?" + query
	}
	if _, hash, ok := strings.Cut(u, "#"); ok {
		out += "#" + hash
	}
	return out, redacted
}

// SavePick stores what the owner picked on the preview of st's app and
// returns it as saved, with its code and link.
func (p *Platform) SavePick(st *stage, in Pick) (Pick, error) {
	if !strings.HasPrefix(in.URL, "/") {
		return Pick{}, errBadPick
	}
	out := Pick{
		App:      st.app,
		Version:  st.version,
		Viewport: in.Viewport,
		Note:     cutRunes(in.Note, 500),
		Element: PickElement{
			Src:        cutRunes(in.Element.Src, 100),
			NearestSrc: cutRunes(in.Element.NearestSrc, 100),
			Tag:        cutRunes(in.Element.Tag, 30),
			Text:       cutRunes(in.Element.Text, 200),
			HTML:       cutRunes(cleanPickHTML(in.Element.HTML), 2000),
			Path:       cutNodes(in.Element.Path, 6),
			Rect:       in.Element.Rect,
		},
		State: PickState{
			Details:  cutNodes(in.State.Details, 5),
			Expanded: cutNodes(in.State.Expanded, 5),
			ScrollY:  in.State.ScrollY,
		},
	}
	if in.State.Overlay != nil {
		n := cutNode(*in.State.Overlay)
		out.State.Overlay = &n
	}
	var redacted bool
	out.URL, redacted = st.redactPickURL(in.URL)
	out.Redacted = redacted
	out.URL = cutRunes(out.URL, 500)
	steps := in.Trail
	if len(steps) > 5 {
		steps = steps[len(steps)-5:]
	}
	for _, s := range steps {
		if !strings.HasPrefix(s.URL, "/") {
			continue
		}
		u, r := st.redactPickURL(s.URL)
		out.Redacted = out.Redacted || r
		out.Trail = append(out.Trail, PickStep{URL: cutRunes(u, 500), Src: cutRunes(s.Src, 100), Text: cutRunes(s.Text, 60)})
	}
	// The route is found from the redacted path, so a token route's
	// parameter holds ":token" and not the token.
	path, _, _ := strings.Cut(out.URL, "#")
	path, _, _ = strings.Cut(path, "?")
	if route, params := st.def.Match("GET", path); route != nil {
		out.Route = route.Path
		if len(params) > 0 {
			out.Params = params
		}
		out.NeedsVisitor = route.Auth == "user"
	}
	created := time.Now().UTC()
	out.CreatedAt = created
	// The picker makes the code itself, to copy it in the owner's tap before
	// the pick is saved; a code in another form, or one that is taken, is
	// replaced and the answer tells the picker which one counts.
	wanted := strings.ToUpper(strings.TrimSpace(in.Code))
	if !validPickCode(wanted) {
		wanted = ""
	}
	for attempt := 0; ; attempt++ {
		if attempt == 0 && wanted != "" {
			out.Code = wanted
		} else {
			out.Code = newPickCode()
		}
		out.Link = p.cfg.SiteURL + "/pick/" + out.Code
		data, err := json.Marshal(out)
		if err != nil {
			return Pick{}, err
		}
		_, err = p.db.Exec(`INSERT INTO picks (code, app, created_at, data) VALUES (?, ?, ?, ?)`,
			out.Code, st.app, created.Format(pickTime), string(data))
		if err == nil {
			break
		}
		// A code that is taken is the only expected failure: try another.
		if attempt >= 10 || !strings.Contains(err.Error(), "UNIQUE") {
			return Pick{}, err
		}
	}
	p.prunePicks(st.app)
	return out, nil
}

// validPickCode reports whether code is 8 characters of the pick alphabet.
func validPickCode(code string) bool {
	if len(code) != 8 {
		return false
	}
	for i := 0; i < len(code); i++ {
		if !strings.ContainsRune(pickAlphabet, rune(code[i])) {
			return false
		}
	}
	return true
}

// newPickCode is 8 characters that are easy to read aloud and type.
func newPickCode() string {
	out := make([]byte, 0, 8)
	buf := make([]byte, 16)
	for len(out) < 8 {
		if _, err := rand.Read(buf); err != nil {
			panic(err)
		}
		for _, b := range buf {
			// 248 is the largest multiple of the alphabet's length that fits
			// in a byte; higher values would make some letters likelier.
			if b < 248 && len(out) < 8 {
				out = append(out, pickAlphabet[int(b)%len(pickAlphabet)])
			}
		}
	}
	return string(out)
}

// prunePicks removes picks past their keeping time and the oldest picks of
// app beyond its limit. Failing to prune is not worth failing a save for.
func (p *Platform) prunePicks(app string) {
	p.db.Exec(`DELETE FROM picks WHERE created_at < ?`, time.Now().UTC().Add(-PickKeep).Format(pickTime))
	p.db.Exec(`DELETE FROM picks WHERE app = ? AND code NOT IN
		(SELECT code FROM picks WHERE app = ? ORDER BY created_at DESC, rowid DESC LIMIT ?)`, app, app, MaxPicksPerApp)
}

// SavePickFor saves a pick on the preview of app, as the picker's request
// does. It lets other packages' tests make picks.
func (p *Platform) SavePickFor(app string, in Pick) (Pick, error) {
	st, err := p.loadStage(app, Preview)
	if err != nil {
		return Pick{}, err
	}
	if st == nil {
		return Pick{}, ErrPickNotFound
	}
	return p.SavePick(st, in)
}

// AgePick makes a pick look d older than it is. It lets other packages'
// tests reach the expiry without waiting an hour.
func (p *Platform) AgePick(code string, d time.Duration) error {
	var created string
	if err := p.db.QueryRow(`SELECT created_at FROM picks WHERE code = ?`, code).Scan(&created); err != nil {
		return err
	}
	at, err := time.Parse(pickTime, created)
	if err != nil {
		return err
	}
	_, err = p.db.Exec(`UPDATE picks SET created_at = ? WHERE code = ?`, at.Add(-d).Format(pickTime), code)
	return err
}

// scanPick turns a stored row back into a Pick. The columns are the truth
// for app (a rename moves them) and time.
func scanPick(app, created, data string) (Pick, error) {
	var pk Pick
	if err := json.Unmarshal([]byte(data), &pk); err != nil {
		return Pick{}, err
	}
	pk.App = app
	if t, err := time.Parse(pickTime, created); err == nil {
		pk.CreatedAt = t
	}
	return pk, nil
}

// GetPick reads a pick by its code (any letter case).
func (p *Platform) GetPick(code string) (Pick, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	var app, created, data string
	err := p.db.QueryRow(`SELECT app, created_at, data FROM picks WHERE code = ?`, code).Scan(&app, &created, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return Pick{}, ErrPickNotFound
	}
	if err != nil {
		return Pick{}, err
	}
	// Removing old picks happens only when one is saved, so an old row can
	// still be here.
	if created < time.Now().UTC().Add(-PickKeep).Format(pickTime) {
		return Pick{}, ErrPickExpired
	}
	return scanPick(app, created, data)
}

// RecentPicks lists the picks of app from the last hour, newest first.
func (p *Platform) RecentPicks(app string, limit int) ([]Pick, error) {
	limit = min(max(limit, 1), 10)
	rows, err := p.db.Query(`SELECT app, created_at, data FROM picks WHERE app = ? AND created_at >= ?
		ORDER BY created_at DESC, rowid DESC LIMIT ?`, app, time.Now().UTC().Add(-PickRecent).Format(pickTime), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pick
	for rows.Next() {
		var a, created, data string
		if err := rows.Scan(&a, &created, &data); err != nil {
			return nil, err
		}
		pk, err := scanPick(a, created, data)
		if err != nil {
			return nil, err
		}
		out = append(out, pk)
	}
	return out, rows.Err()
}

// setPickNote adds the owner's words to a pick of app saved in the last
// hour. It reports whether there was one.
func (p *Platform) setPickNote(app, code, note string) (bool, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	var created, data string
	err := p.db.QueryRow(`SELECT created_at, data FROM picks WHERE code = ? AND app = ? AND created_at >= ?`,
		code, app, time.Now().UTC().Add(-PickNoteWindow).Format(pickTime)).Scan(&created, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	pk, err := scanPick(app, created, data)
	if err != nil {
		return false, err
	}
	pk.Note = cutRunes(note, 500)
	out, err := json.Marshal(pk)
	if err != nil {
		return false, err
	}
	_, err = p.db.Exec(`UPDATE picks SET data = ? WHERE code = ? AND app = ?`, string(out), code, app)
	return err == nil, err
}

// sameOriginPost reports whether a browser says this request comes from the
// page's own origin. Unlike CrossSite, a request that says nothing is not
// accepted: only the picker on the preview's own pages sends these.
func (p *Platform) sameOriginPost(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "same-origin" {
		return true
	}
	o := r.Header.Get("Origin")
	return o != "" && strings.EqualFold(o, p.cfg.PublicScheme+"://"+r.Host)
}

// servePick handles POST /_rx/pick and POST /_rx/pick/note on a preview.
func (p *Platform) servePick(w http.ResponseWriter, r *http.Request, st *stage, note bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	if !p.sameOriginPost(r) {
		http.Error(w, "picks are saved from the preview's own pages", http.StatusForbidden)
		return
	}
	if !p.allow("pick:"+st.app+":"+p.clientIP(r), 30, time.Minute) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "too many picks; try again in a minute", http.StatusTooManyRequests)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxPickBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "that pick is too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "could not read the pick", http.StatusBadRequest)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if note {
		var in struct {
			Code string `json:"code"`
			Note string `json:"note"`
		}
		if json.Unmarshal(data, &in) != nil || in.Code == "" {
			http.Error(w, "send {code, note}", http.StatusBadRequest)
			return
		}
		ok, err := p.setPickNote(st.app, in.Code, in.Note)
		if err != nil {
			http.Error(w, "could not save the note", http.StatusInternalServerError)
			return
		}
		if !ok {
			http.Error(w, "no such pick", http.StatusNotFound)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"code": strings.ToUpper(strings.TrimSpace(in.Code))})
		return
	}
	var in Pick
	if json.Unmarshal(data, &in) != nil {
		http.Error(w, "send the pick as JSON", http.StatusBadRequest)
		return
	}
	saved, err := p.SavePick(st, in)
	if errors.Is(err, errBadPick) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, fmt.Sprintf("could not save the pick: %v", err), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"code": saved.Code, "link": saved.Link})
}

// PickResolved is a pick together with what the building agent needs to
// change it: where it is in the preview's source and where its text lives.
type PickResolved struct {
	Pick
	Template       string        `json:"template,omitempty"` // name from element.src (or nearest_src)
	Line           int           `json:"line,omitempty"`     // line of the start tag in the current preview source
	Column         int           `json:"column,omitempty" jsonschema:"1-based character column of the start tag on that line; templates written on one line need it"`
	Excerpt        string        `json:"excerpt,omitempty"`                                                                                                                                                                                          // current preview source, lines line-3..line+8, each prefixed "N: "
	StartTag       string        `json:"start_tag,omitempty"`                                                                                                                                                                                        // exact source text of the start tag at that line, usable as old_text
	StartTagUses   int           `json:"start_tag_uses,omitempty"`                                                                                                                                                                                   // how often StartTag occurs in the template
	FromBrowser    bool          `json:"from_browser,omitempty"`                                                                                                                                                                                     // element had no src: drawn by browser JavaScript
	DataRows       []PickDataRow `json:"data_rows,omitempty" jsonschema:"rows whose text column holds the picked text; change those rows (seed rows), not the template. Empty with text_in_template false: ask the owner where the text comes from"` // where the element's text is stored
	Changed        bool          `json:"changed,omitempty"`                                                                                                                                                                                          // preview version differs from the pick's
	TemplateGone   bool          `json:"template_gone,omitempty" jsonschema:"the template no longer exists in the preview; ask the owner to pick the element again"`                                                                                 // the template no longer exists in the current preview
	MovedFrom      int           `json:"moved_from,omitempty" jsonschema:"the start tag was picked at this line and is at line now"`                                                                                                                 // the start tag was found at Line now; it was picked at MovedFrom
	NotFound       bool          `json:"not_found,omitempty" jsonschema:"the picked tag is gone from the template (or was changed); ask the owner to pick the element again"`                                                                        // the start tag is no longer in the template: ask the owner to pick again
	TextInTemplate bool          `json:"text_in_template" jsonschema:"false means the text comes from data (see data_rows), not from the template"`                                                                                                  // the element's text is written in the template source
	UsedBy         []string      `json:"used_by,omitempty" jsonschema:"routes whose pages use this template; a change shows on all of them"`                                                                                                         // route paths whose pages use this template (directly or via {{template}}), at most 10
	HowToReach     string        `json:"how_to_reach"`                                                                                                                                                                                               // plain steps: open URL, taps of the trail, overlay
}

// PickDataRow names a row whose text column holds the picked text.
type PickDataRow struct {
	Table  string `json:"table"`
	Column string `json:"column"`
	Row    int64  `json:"row"`
}

const (
	pickTagMax       = 400
	pickMaxDataRows  = 10
	pickMaxTableRows = 20000
	pickMaxTextCols  = 30
	pickDataTimeout  = 2 * time.Second
)

// splitSrc reads "<name>:<line>:<column>" (or "<name>:<line>", the form of
// marks before they had a column; the column is then 0).
func splitSrc(src string) (name string, line, col int) {
	i := strings.LastIndex(src, ":")
	if i <= 0 {
		return "", 0, 0
	}
	n, err := strconv.Atoi(src[i+1:])
	if err != nil || n < 1 {
		return "", 0, 0
	}
	if j := strings.LastIndex(src[:i], ":"); j > 0 {
		if l, err := strconv.Atoi(src[j+1 : i]); err == nil && l >= 1 {
			return src[:j], l, n
		}
	}
	return src[:i], n, 0
}

// colOffset is the byte offset in line of its 1-based character column.
func colOffset(line string, col int) int {
	for i := range line {
		if col <= 1 {
			return i
		}
		col--
	}
	return len(line)
}

// colOf is the 1-based character column that byte offset i of src is at.
func colOf(src string, i int) int {
	return utf8.RuneCountInString(src[strings.LastIndexByte(src[:i], '\n')+1:i]) + 1
}

// startTagAt returns the source text of the first start tag that begins on
// the given line (1-based), at or after the given column (0: anywhere). Quoted values and actions may hold a ">", and
// the tag may span lines. tag is the lower-case name to look for; when it is
// empty any tag counts.
func startTagAt(src string, line, col int, tag string) string {
	lines := strings.Split(src, "\n")
	if line < 1 || line > len(lines) {
		return ""
	}
	offset := 0
	for _, l := range lines[:line-1] {
		offset += len(l) + 1
	}
	text := src[offset:]
	first := lines[line-1]
	from := 0
	if col > 0 {
		from = colOffset(first, col)
	}
	for i := from; i < len(first); i++ {
		if first[i] != '<' || i+1 >= len(first) || !isTagLetter(first[i+1]) {
			continue
		}
		j := i + 1
		for j < len(text) && (isTagLetter(text[j]) || text[j] >= '0' && text[j] <= '9' || text[j] == '-') {
			j++
		}
		if tag != "" && !strings.EqualFold(text[i+1:j], tag) {
			continue
		}
		if j < len(text) && !strings.ContainsRune(" \t\r\n/>", rune(text[j])) {
			continue
		}
		var quote byte
		for k := j; k < len(text) && k-i < pickTagMax; k++ {
			c := text[k]
			switch {
			case quote != 0:
				if c == quote {
					quote = 0
				}
			case c == '"' || c == '\'':
				quote = c
			case c == '>':
				return text[i : k+1]
			}
		}
		return text[i:min(len(text), i+pickTagMax)]
	}
	return ""
}

func isTagLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// pickExcerpt shows lines line-3..line+8 of src, each prefixed "N: ".
func pickExcerpt(src string, line, col int) string {
	lines := strings.Split(src, "\n")
	var b strings.Builder
	for n := max(line-3, 1); n <= min(line+8, len(lines)); n++ {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(strconv.Itoa(n) + ": " + cutAround(strings.TrimRight(lines[n-1], "\r"), n == line, col))
	}
	return b.String()
}

// pickLineMax is where a long source line is cut in an excerpt: assistants
// often write a whole template on one line.
const pickLineMax = 600

// cutAround shortens a long line: the picked line around its column, other
// lines from their start.
func cutAround(l string, picked bool, col int) string {
	if len(l) <= pickLineMax {
		return l
	}
	from := 0
	if picked && col > 0 {
		from = max(colOffset(l, col)-pickLineMax/4, 0)
		for from > 0 && !utf8.RuneStart(l[from]) {
			from--
		}
	}
	to := min(from+pickLineMax, len(l))
	for to < len(l) && !utf8.RuneStart(l[to]) {
		to++
	}
	out := l[from:to]
	if from > 0 {
		out = "…" + out
	}
	if to < len(l) {
		out += "…"
	}
	return out
}

// lineOf is the 1-based line that byte offset i of src is on.
func lineOf(src string, i int) int { return 1 + strings.Count(src[:i], "\n") }

// ResolvePick adds to a pick what the agent needs to change it, read from
// the app's current preview. It never fails because a pick is out of date:
// it says so in the result instead.
func (p *Platform) ResolvePick(ctx context.Context, pk Pick) (PickResolved, error) {
	out := PickResolved{Pick: pk}
	info, err := p.Info(pk.App)
	if err != nil {
		return out, err
	}
	var def *appdef.App
	if info.PreviewVersion != 0 {
		if def, _, err = p.Definition(pk.App, info.PreviewVersion); err != nil {
			return out, err
		}
	} else {
		def = &appdef.App{}
	}
	out.Changed = pk.Version != info.PreviewVersion
	out.HowToReach = pickHowToReach(pk)

	src := pk.Element.Src
	tag := strings.ToLower(pk.Element.Tag)
	if src == "" {
		out.FromBrowser = true
		src = pk.Element.NearestSrc
		tag = ""
		for _, n := range pk.Element.Path {
			if n.Src == src {
				tag = strings.ToLower(n.Tag)
				break
			}
		}
	}
	name, line, col := splitSrc(src)
	text := strings.TrimSpace(pk.Element.Text)
	if name == "" {
		// Nothing points into a template, but the text may still be data.
		out.DataRows = p.pickDataRows(ctx, pk.App, def, text, "")
		return out, nil
	}
	out.Template, out.Line, out.Column = name, line, col
	source, ok := def.Templates[name]
	if !ok {
		out.TemplateGone = true
		out.UsedBy = pickUsedBy(def, name)
		return out, nil
	}
	if out.Changed {
		out.moveLine(p, pk, name, line, col, tag, source)
	}
	out.TextInTemplate = text != "" && strings.Contains(source, text)
	out.Excerpt = pickExcerpt(source, out.Line, out.Column)
	if !out.NotFound {
		out.StartTag = startTagAt(source, out.Line, out.Column, tag)
		if out.StartTag != "" {
			out.StartTagUses = strings.Count(source, out.StartTag)
		}
	}
	out.UsedBy = pickUsedBy(def, name)
	if !out.TextInTemplate {
		out.DataRows = p.pickDataRows(ctx, pk.App, def, text, source)
	}
	return out, nil
}

// moveLine finds where the start tag that was picked on an older version is
// now. It must be found exactly once, or the pick is not trusted.
func (r *PickResolved) moveLine(p *Platform, pk Pick, name string, line, col int, tag, source string) {
	old, _, err := p.Definition(pk.App, pk.Version)
	if err != nil {
		r.NotFound = true
		return
	}
	oldTag := startTagAt(old.Templates[name], line, col, tag)
	if oldTag == "" || strings.Count(source, oldTag) != 1 {
		r.NotFound = true
		return
	}
	at := strings.Index(source, oldTag)
	if now := lineOf(source, at); now != line {
		r.Line, r.MovedFrom = now, line
	}
	if col > 0 {
		r.Column = colOf(source, at)
	}
}

// pickUsedBy lists the routes whose page is the template or includes it.
func pickUsedBy(def *appdef.App, name string) []string {
	var includes []string
	for t, src := range def.Templates {
		if t != name && (strings.Contains(src, `{{template "`+name+`"`) || strings.Contains(src, `{{ template "`+name+`"`)) {
			includes = append(includes, t)
		}
	}
	var out []string
	for _, r := range def.Routes {
		if r.Template == "" || r.Method != "GET" && r.Method != "" {
			continue
		}
		if (r.Template == name || slices.Contains(includes, r.Template)) && !slices.Contains(out, r.Path) {
			out = append(out, r.Path)
		}
	}
	slices.Sort(out)
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

// pickDataRows looks for the rows whose text column holds the picked text.
// It reads the preview's database only, skips big tables, and stops at its
// time limit, returning what it has found.
func (p *Platform) pickDataRows(ctx context.Context, app string, def *appdef.App, text, source string) []PickDataRow {
	if n := len([]rune(text)); n < 3 || n > 200 {
		return nil
	}
	st, err := p.loadStage(app, Preview)
	if err != nil || st == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, pickDataTimeout)
	defer cancel()
	var out []PickDataRow
	cols := 0
	for _, t := range def.Tables {
		var textCols []string
		for _, c := range t.Columns {
			if c.Type == "text" {
				textCols = append(textCols, c.Name)
			}
		}
		if len(textCols) == 0 || cols+len(textCols) > pickMaxTextCols {
			continue
		}
		count, err := st.db.QueryReadOnly(ctx, `SELECT count(*) AS n FROM `+quote(t.Name), nil)
		if err != nil {
			if ctx.Err() != nil {
				return out
			}
			continue
		}
		if len(count) == 1 {
			if n, _ := count[0]["n"].(int64); n > pickMaxTableRows {
				continue
			}
		}
		for _, col := range textCols {
			cols++
			rows, err := st.db.QueryReadOnly(ctx, `SELECT id FROM `+quote(t.Name)+` WHERE `+quote(col)+` = ? LIMIT 5`, []any{text})
			if err != nil {
				if ctx.Err() != nil {
					return out
				}
				continue
			}
			for _, r := range rows {
				if id, ok := r["id"].(int64); ok && len(out) < pickMaxDataRows {
					out = append(out, PickDataRow{Table: t.Name, Column: col, Row: id})
				}
			}
		}
	}
	return out
}

// pickHowToReach says in plain steps how to see the picked element again.
func pickHowToReach(pk Pick) string {
	var b strings.Builder
	if pk.NeedsVisitor {
		b.WriteString("Sign in as a test visitor (create_test_visitor), then ")
	}
	if pk.Redacted {
		b.WriteString("The page address held a private token; open the matching page of a test row instead.")
	} else {
		start := pk.URL
		if len(pk.Trail) > 0 {
			start = pk.Trail[0].URL
		}
		if pk.NeedsVisitor {
			b.WriteString("open " + start + ".")
		} else {
			b.WriteString("Open " + start + ".")
		}
	}
	last := pk.URL
	for _, s := range pk.Trail {
		if s.Text != "" {
			b.WriteString(` Then tap "` + s.Text + `" (` + s.URL + `).`)
		}
		last = s.URL
	}
	if len(pk.Trail) > 0 && last != pk.URL && !pk.Redacted {
		b.WriteString(" That leads to " + pk.URL + ".")
	}
	if o := pk.State.Overlay; o != nil {
		what := o.Label
		if what == "" {
			what = o.Tag
		}
		b.WriteString(` The element is inside the dialog "` + what + `".`)
	}
	return b.String()
}
