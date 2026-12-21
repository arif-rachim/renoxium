package platform

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/arif-rachim/renoxium/internal/sandbox"
)

// API keys let the business's other software (its mobile app, a POS, an ERP,
// Zapier) call routes with auth "api_key". The owner makes keys on the app's
// API page; a key is shown once and only its hash is stored. A live key
// works on the live app, a test key on the preview.

const (
	// MaxAPIKeys is how many unrevoked keys an app may have.
	MaxAPIKeys = 20
	// APIKeyPerMinute is how many requests one key may make a minute.
	APIKeyPerMinute = 600
	// apiKeyCache is how long a checked key is trusted without reading the
	// table again, so a revoked key stops within this time on every path.
	apiKeyCache = 30 * time.Second
)

// APIKey is one key as the owner sees it, without the key itself.
type APIKey struct {
	ID        string
	Name      string
	Stage     string // live or preview
	Prefix    string // the first characters, to tell keys apart
	CreatedAt time.Time
	LastUsed  time.Time // zero: never used
}

// Test reports whether the key works on the preview instead of live.
func (k APIKey) Test() bool { return k.Stage == Preview }

func (p *Platform) ensureAPIKeyTable() error {
	_, err := p.db.Exec(`CREATE TABLE IF NOT EXISTS app_api_keys (id TEXT PRIMARY KEY, app TEXT NOT NULL, stage TEXT NOT NULL,
		name TEXT NOT NULL, prefix TEXT NOT NULL, hash TEXT NOT NULL UNIQUE, created_at INTEGER NOT NULL,
		last_used INTEGER NOT NULL DEFAULT 0, revoked_at INTEGER NOT NULL DEFAULT 0);
		CREATE INDEX IF NOT EXISTS app_api_keys_app ON app_api_keys (app)`)
	return err
}

type cachedKey struct {
	app, stage string
	key        sandbox.APIKey
	until      time.Time
}

// apiKeys caches checked keys by hash and when each was last recorded as used.
type apiKeyState struct {
	byHash sync.Map // hash -> cachedKey
	used   sync.Map // id -> time.Time last written to last_used
}

// CreateAPIKey makes a key for the app's live stage, or for its preview when
// test is true. The returned secret is shown to the owner once.
func (p *Platform) CreateAPIKey(app, name string, test bool) (APIKey, string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return APIKey{}, "", errors.New("give the key a name, such as the system that uses it")
	case utf8.RuneCountInString(name) > 60:
		return APIKey{}, "", errors.New("the name is too long; at most 60 characters")
	}
	if _, err := p.Info(app); err != nil {
		return APIKey{}, "", err
	}
	var n int
	p.db.QueryRow(`SELECT COUNT(*) FROM app_api_keys WHERE app = ? AND revoked_at = 0`, app).Scan(&n)
	if n >= MaxAPIKeys {
		return APIKey{}, "", errors.New("this app has the most keys it can have; revoke one first")
	}
	stage, kind := Live, "live"
	if test {
		stage, kind = Preview, "test"
	}
	secret := "rx_" + kind + "_" + strings.ReplaceAll(secretToken(), "-", "x")
	k := APIKey{ID: "key_" + secretToken()[:16], Name: name, Stage: stage, Prefix: secret[:12], CreatedAt: time.Now().UTC().Truncate(time.Second)}
	if _, err := p.db.Exec(`INSERT INTO app_api_keys (id, app, stage, name, prefix, hash, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		k.ID, app, stage, k.Name, k.Prefix, sha(secret), k.CreatedAt.Unix()); err != nil {
		return APIKey{}, "", err
	}
	return k, secret, nil
}

// APIKeys lists the app's keys that are not revoked, newest first.
func (p *Platform) APIKeys(app string) ([]APIKey, error) {
	rows, err := p.db.Query(`SELECT id, name, stage, prefix, created_at, last_used FROM app_api_keys
		WHERE app = ? AND revoked_at = 0 ORDER BY created_at DESC, id`, app)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIKey
	for rows.Next() {
		var k APIKey
		var created, used int64
		if err := rows.Scan(&k.ID, &k.Name, &k.Stage, &k.Prefix, &created, &used); err != nil {
			return nil, err
		}
		k.CreatedAt = time.Unix(created, 0).UTC()
		if used > 0 {
			k.LastUsed = time.Unix(used, 0).UTC()
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// RevokeAPIKey stops a key for good.
func (p *Platform) RevokeAPIKey(app, id string) error {
	res, err := p.db.Exec(`UPDATE app_api_keys SET revoked_at = ? WHERE app = ? AND id = ? AND revoked_at = 0`, time.Now().Unix(), app, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("no such key")
	}
	p.apiKeys.byHash.Range(func(h, v any) bool {
		if v.(cachedKey).key.ID == id {
			p.apiKeys.byHash.Delete(h)
		}
		return true
	})
	return nil
}

// testAPIKeyKey marks the platform's own requests to a preview (checks of a
// change, an assistant's test with api_key) as carrying a test key.
type testAPIKeyKey struct{}

func withTestAPIKey(ctx context.Context) context.Context {
	return context.WithValue(ctx, testAPIKeyKey{}, true)
}

// bearer is the token of an Authorization: Bearer header, or "".
func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

// apiKeyFor checks the key a request to a route with auth api_key carries.
// It returns the key, or why the request is refused.
func (p *Platform) apiKeyFor(st *stage, r *http.Request) (*sandbox.APIKey, string) {
	return p.keyFor(st.app, st.name, r)
}

func (p *Platform) keyFor(app, stageName string, r *http.Request) (*sandbox.APIKey, string) {
	if stageName == Preview {
		if v, _ := r.Context().Value(testAPIKeyKey{}).(bool); v {
			return &sandbox.APIKey{ID: "test", Name: "Renoxium test"}, ""
		}
	}
	secret := bearer(r)
	if secret == "" {
		return nil, "this API needs a key: send it as Authorization: Bearer <key>"
	}
	if !strings.HasPrefix(secret, "rx_live_") && !strings.HasPrefix(secret, "rx_test_") {
		return nil, "the API key is not valid"
	}
	h := sha(secret)
	var c cachedKey
	if v, ok := p.apiKeys.byHash.Load(h); ok && time.Now().Before(v.(cachedKey).until) {
		c = v.(cachedKey)
	} else {
		// Only keys not in the cache are limited: guessing reads the table.
		if !p.allow("api-key-check:"+p.clientIP(r), 120, time.Minute) {
			return nil, "too many requests with unknown keys from this address; wait a minute"
		}
		var id, name string
		err := p.rdb.QueryRow(`SELECT id, app, stage, name FROM app_api_keys WHERE hash = ? AND revoked_at = 0`, h).Scan(&id, &c.app, &c.stage, &name)
		if errors.Is(err, sql.ErrNoRows) {
			p.apiKeys.byHash.Delete(h)
			return nil, "the API key is not valid or was revoked"
		} else if err != nil {
			return nil, "the API key could not be checked; try again"
		}
		c.key, c.until = sandbox.APIKey{ID: id, Name: name}, time.Now().Add(apiKeyCache)
		p.apiKeys.byHash.Store(h, c)
	}
	switch {
	case c.app != app:
		return nil, "the API key is not valid"
	case c.stage != stageName && stageName == Preview:
		return nil, "this is a live key; the preview takes a test key (rx_test_...)"
	case c.stage != stageName:
		return nil, "this is a test key; it works only on the preview"
	}
	p.noteKeyUsed(c.key.ID)
	k := c.key
	return &k, ""
}

// noteKeyUsed records a key's last use, at most once a minute.
func (p *Platform) noteKeyUsed(id string) {
	now := time.Now()
	if v, ok := p.apiKeys.used.Load(id); ok && now.Sub(v.(time.Time)) < time.Minute {
		return
	}
	p.apiKeys.used.Store(id, now)
	p.db.Exec(`UPDATE app_api_keys SET last_used = ? WHERE id = ?`, now.Unix(), id)
}

// scriptHeaders are the request headers scripts may read as req.headers.
var scriptHeaders = []string{"Accept", "Accept-Language", "Content-Type", "Idempotency-Key", "User-Agent", "X-Request-Id"}

func requestHeaders(r *http.Request) map[string]string {
	out := map[string]string{}
	for _, h := range scriptHeaders {
		if v := r.Header.Get(h); v != "" {
			if len(v) > 500 {
				v = v[:500]
			}
			out[strings.ToLower(h)] = v
		}
	}
	return out
}
