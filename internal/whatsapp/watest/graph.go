package watest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Graph is a fake of the Graph API calls Embedded Signup makes: the code
// exchange, debug_token, a WhatsApp Business Account's numbers and owner,
// subscribed_apps, register and smb_app_data. It checks the app secret,
// the business token and the PIN like Meta does, and records each call
// as "METHOD /path" (the version left out).
type Graph struct {
	URL       string
	AppID     string
	AppSecret string

	mu     sync.Mutex
	calls  []string
	Codes  map[string]string     // code -> business token; a code works once
	Tokens map[string]GraphToken // business token -> what debug_token says
	WABAs  map[string]GraphWABA
	PINs   map[string]string // phone number ID -> its two-step PIN, once set
	// Fail makes a call fail: "METHOD /path" -> Meta error code (HTTP 400).
	Fail   map[string]int
	synced map[string]bool // phone number ID + sync type
}

// GraphToken is a business token as debug_token describes it.
type GraphToken struct {
	AppID     string
	Invalid   bool
	ExpiresAt int64
	WABAs     []string
}

// GraphWABA is a WhatsApp Business Account and its numbers.
type GraphWABA struct {
	Business string
	Numbers  []GraphNumber
}

// GraphNumber is one number of a WhatsApp Business Account.
type GraphNumber struct {
	ID, Display, Name string
	OnBizApp          bool
}

// NewGraph starts a fake with app 4242 (secret app-secret), code good-code
// for token biz-token, and that token's WhatsApp Business Account 90001
// (business 7770001) with one number, 22222 (+971 50 000 0222, Cake Corner).
func NewGraph(t testing.TB) *Graph {
	g := &Graph{AppID: "4242", AppSecret: "app-secret",
		Codes:  map[string]string{"good-code": "biz-token"},
		Tokens: map[string]GraphToken{"biz-token": {AppID: "4242", WABAs: []string{"90001"}}},
		WABAs:  map[string]GraphWABA{"90001": {Business: "7770001", Numbers: []GraphNumber{{ID: "22222", Display: "+971 50 000 0222", Name: "Cake Corner"}}}},
		PINs:   map[string]string{}, Fail: map[string]int{}, synced: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(srv.Close)
	g.URL = srv.URL
	return g
}

// Calls returns the calls so far.
func (g *Graph) Calls() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.calls...)
}

// Count is how many calls so far end with suffix.
func (g *Graph) Count(suffix string) int {
	n := 0
	for _, c := range g.Calls() {
		if strings.HasSuffix(c, suffix) {
			n++
		}
	}
	return n
}

// Edit changes the fake's data while no call runs.
func (g *Graph) Edit(f func(g *Graph)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	f(g)
}

func graphError(w http.ResponseWriter, status, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": msg, "code": code}})
}

func (g *Graph) serve(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if i := strings.Index(path[1:], "/"); i >= 0 && strings.HasPrefix(path, "/v") {
		path = path[i+1:] // drop the version
	}
	key := r.Method + " " + path
	body, _ := io.ReadAll(r.Body)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, key)
	if code := g.Fail[key]; code != 0 {
		graphError(w, http.StatusBadRequest, code, "fake failure")
		return
	}
	q := r.URL.Query()
	w.Header().Set("Content-Type", "application/json")
	if path == "/oauth/access_token" {
		tok, ok := g.Codes[q.Get("code")]
		if q.Get("client_id") != g.AppID || q.Get("client_secret") != g.AppSecret || !ok {
			graphError(w, http.StatusBadRequest, 100, "This authorization code has expired.")
			return
		}
		delete(g.Codes, q.Get("code"))
		fmt.Fprintf(w, `{"access_token":%q,"token_type":"bearer"}`, tok)
		return
	}
	if path == "/debug_token" {
		if q.Get("access_token") != g.AppID+"|"+g.AppSecret {
			graphError(w, http.StatusBadRequest, 190, "Invalid app token")
			return
		}
		info, ok := g.Tokens[q.Get("input_token")]
		scopes := []map[string]any{{"scope": "whatsapp_business_management", "target_ids": info.WABAs},
			{"scope": "whatsapp_business_messaging", "target_ids": info.WABAs}}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"app_id": info.AppID, "is_valid": ok && !info.Invalid,
			"expires_at": info.ExpiresAt, "granular_scopes": scopes}})
		return
	}
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	info, ok := g.Tokens[token]
	if !ok || info.Invalid {
		graphError(w, http.StatusUnauthorized, 190, "Invalid OAuth access token")
		return
	}
	allowed := func(waba string) bool {
		for _, id := range info.WABAs {
			if id == waba {
				return true
			}
		}
		return false
	}
	numberWABA := func(id string) (string, GraphNumber, bool) {
		for wid, waba := range g.WABAs {
			for _, n := range waba.Numbers {
				if n.ID == id && allowed(wid) {
					return wid, n, true
				}
			}
		}
		return "", GraphNumber{}, false
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case len(parts) == 2 && parts[1] == "phone_numbers":
		waba, ok := g.WABAs[parts[0]]
		if !ok || !allowed(parts[0]) {
			graphError(w, http.StatusBadRequest, 100, "Unsupported get request")
			return
		}
		var data []map[string]any
		for _, n := range waba.Numbers {
			data = append(data, map[string]any{"id": n.ID, "display_phone_number": n.Display, "verified_name": n.Name,
				"is_on_biz_app": n.OnBizApp, "platform_type": "CLOUD_API"})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	case len(parts) == 2 && parts[1] == "subscribed_apps":
		if !allowed(parts[0]) {
			graphError(w, http.StatusForbidden, 200, "Permissions error")
			return
		}
		fmt.Fprint(w, `{"success":true}`)
	case len(parts) == 2 && parts[1] == "register":
		if _, _, ok := numberWABA(parts[0]); !ok {
			graphError(w, http.StatusBadRequest, 100, "Unsupported post request")
			return
		}
		var b struct {
			MessagingProduct string `json:"messaging_product"`
			Pin              string `json:"pin"`
		}
		json.Unmarshal(body, &b)
		if b.MessagingProduct != "whatsapp" || len(b.Pin) != 6 {
			graphError(w, http.StatusBadRequest, 100, "Invalid parameter")
			return
		}
		if old, ok := g.PINs[parts[0]]; ok && old != b.Pin {
			graphError(w, http.StatusBadRequest, 133005, "Two step verification PIN Mismatch")
			return
		}
		g.PINs[parts[0]] = b.Pin
		fmt.Fprint(w, `{"success":true}`)
	case len(parts) == 2 && parts[1] == "smb_app_data":
		if _, _, ok := numberWABA(parts[0]); !ok {
			graphError(w, http.StatusBadRequest, 100, "Unsupported post request")
			return
		}
		var b struct {
			MessagingProduct string `json:"messaging_product"`
			SyncType         string `json:"sync_type"`
		}
		json.Unmarshal(body, &b)
		if b.MessagingProduct != "whatsapp" || (b.SyncType != "smb_app_state_sync" && b.SyncType != "history") {
			graphError(w, http.StatusBadRequest, 100, "Invalid parameter")
			return
		}
		if g.synced[parts[0]+" "+b.SyncType] {
			graphError(w, http.StatusBadRequest, 100, "Sync already requested")
			return
		}
		g.synced[parts[0]+" "+b.SyncType] = true
		fmt.Fprintf(w, `{"messaging_product":"whatsapp","request_id":"req-%s-%s"}`, parts[0], b.SyncType)
	case len(parts) == 1:
		if waba, ok := g.WABAs[parts[0]]; ok && allowed(parts[0]) {
			json.NewEncoder(w).Encode(map[string]any{"id": parts[0], "owner_business_info": map[string]string{"id": waba.Business}})
			return
		}
		if _, n, ok := numberWABA(parts[0]); ok {
			json.NewEncoder(w).Encode(map[string]any{"id": n.ID, "display_phone_number": n.Display, "verified_name": n.Name})
			return
		}
		graphError(w, http.StatusBadRequest, 100, "Unsupported get request")
	default:
		graphError(w, http.StatusBadRequest, 100, "Unknown path "+path)
	}
}
