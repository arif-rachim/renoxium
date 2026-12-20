// Package watest is a fake WhatsApp Cloud API for tests: it records the
// texts sent and answers each call as it is told (a message ID, an HTTP
// error, a Meta error code, or after a pause).
package watest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// Answer is how the fake answers one send. The zero Answer is a success
// with a fresh wamid.
type Answer struct {
	Status int           // HTTP status; 0 means 200 (or 400 with Code)
	Code   int           // Meta error code, e.g. 131047 or 190
	Sleep  time.Duration // wait before answering
}

// Sent is one message the fake received.
type Sent struct {
	To, Text, Auth, PhoneNumberID string
}

// FakeMeta is a fake Graph API server. Point WhatsAppBaseURL (or
// CloudAPI.BaseURL) at URL.
type FakeMeta struct {
	URL string

	mu      sync.Mutex
	sent    []Sent
	answers []Answer // one per call, in order; then Default
	Default Answer
	n       int
}

// NewFakeMeta starts a fake closed when the test ends.
func NewFakeMeta(t testing.TB) *FakeMeta {
	f := &FakeMeta{}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	f.URL = srv.URL
	return f
}

// Then queues answers for the next calls, in order.
func (f *FakeMeta) Then(a ...Answer) *FakeMeta {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = append(f.answers, a...)
	return f
}

// SetDefault sets the answer once the queued ones are used.
func (f *FakeMeta) SetDefault(a Answer) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Default = a
}

// Sent returns the messages received so far (failed ones included).
func (f *FakeMeta) Sent() []Sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Sent(nil), f.sent...)
}

// Texts returns the texts received so far.
func (f *FakeMeta) Texts() []string {
	var out []string
	for _, s := range f.Sent() {
		out = append(out, s.Text)
	}
	return out
}

func (f *FakeMeta) serve(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To   string `json:"to"`
		Text struct {
			Body string `json:"body"`
		} `json:"text"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	var pnid string
	fmt.Sscanf(r.URL.Path, "/%s", &pnid)
	f.mu.Lock()
	a := f.Default
	if len(f.answers) > 0 {
		a, f.answers = f.answers[0], f.answers[1:]
	}
	f.n++
	n := f.n
	f.sent = append(f.sent, Sent{To: body.To, Text: body.Text.Body, Auth: r.Header.Get("Authorization"), PhoneNumberID: pnid})
	f.mu.Unlock()
	if a.Sleep > 0 {
		select {
		case <-time.After(a.Sleep):
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	switch {
	case a.Code != 0:
		status := a.Status
		if status == 0 {
			status = http.StatusBadRequest
		}
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"error":{"message":"(#%d) fake error","code":%d}}`, a.Code, a.Code)
	case a.Status >= 400:
		w.WriteHeader(a.Status)
		fmt.Fprint(w, `{"error":{"message":"fake server error","code":1}}`)
	default:
		fmt.Fprintf(w, `{"messages":[{"id":"wamid.fake%d"}]}`, n)
	}
}
