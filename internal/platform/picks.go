package platform

import (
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
	"strings"
	"time"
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
	PickKeep = 30 * 24 * time.Hour
	// PickRecent is how far back RecentPicks looks.
	PickRecent = 24 * time.Hour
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
	for attempt := 0; ; attempt++ {
		out.Code = newPickCode()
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

// RecentPicks lists the picks of app from the last 24 hours, newest first.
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
