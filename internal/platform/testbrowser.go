package platform

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// What the test browser (screenshot_preview, try_page) does differently
// from a visitor's browser, and says so in the result:
//
//   - live updates: the browser never holds a stream open to the server.
//     A small stand-in for EventSource asks the shot, in this process, for
//     the channel's messages one short poll at a time; the shot subscribes
//     to the channel for the length of the shot, so a message published
//     while the page is open reaches it, as it would a visitor's.
//   - new tabs: window.open and links or forms with a target open in the
//     same tab, so a checkout or page opened in a new tab is followed.
//
// The stand-in reports through a binding (__rxTestBrowser) what it did.

// testBrowserJS runs in every page of the test browser before its own
// scripts.
const testBrowserJS = `(() => {
  const note = (m) => { try { window.__rxTestBrowser && window.__rxTestBrowser(String(m)); } catch (e) {} };
  const F = window.fetch.bind(window);
  let n = 0;
  class TestEventSource extends EventTarget {
    constructor(u, opts) {
      super();
      this.url = new URL(String(u), location.href).href;
      this.withCredentials = !!(opts && opts.withCredentials);
      this.readyState = 0;
      this.onopen = this.onmessage = this.onerror = null;
      this._id = 'es' + (++n) + '-' + Math.random().toString(36).slice(2);
      setTimeout(() => this._run(), 0);
    }
    _fire(type, ev) { const h = this['on' + type]; if (typeof h === 'function') { try { h.call(this, ev); } catch (e) { setTimeout(() => { throw e; }); } } this.dispatchEvent(ev); }
    async _run() {
      let first = true;
      while (this.readyState !== 2) {
        let r;
        try { r = await F(this.url, {headers: {'X-Rx-Test-Live': this._id + (first ? ':open' : '')}}); }
        catch (e) { return; } // the test is over and the page is closing: not the app's stream failing
        if (this.readyState === 2) return;
        if (!r.ok) { this.readyState = 2; this._fire('error', new Event('error')); return; }
        let list = [];
        try { list = await r.json(); } catch (e) { return; }
        if (first) { first = false; this.readyState = 1; this._fire('open', new Event('open')); }
        for (const d of list) { if (this.readyState === 2) return; this._fire('message', new MessageEvent('message', {data: d, origin: location.origin})); }
      }
    }
    close() { this.readyState = 2; }
  }
  TestEventSource.CONNECTING = 0; TestEventSource.OPEN = 1; TestEventSource.CLOSED = 2;
  window.EventSource = TestEventSource;
  window.open = function (u) { if (u !== undefined && u !== null && String(u) !== '') { note('newtab'); location.assign(String(u)); } return window; };
  const sameTab = (e) => {
    const el = e.target && e.target.closest ? e.target.closest('a[target], form[target]') : null;
    if (el && el.target && el.target !== '_self' && el.target !== '_top' && el.target !== '_parent') { el.removeAttribute('target'); note('newtab'); }
  };
  document.addEventListener('click', sameTab, true);
  document.addEventListener('submit', sameTab, true);
})()`

// browserDid records what the stand-ins in testBrowserJS reported.
func (s *previewShot) browserDid(what string) {
	switch what {
	case "newtab":
		s.platformNote("the page opened a new tab (window.open or a link or form with a target); the test browser opened it in the same tab instead, " +
			"so the steps went on there: platform behaviour, not an error of the app")
	}
}

func headerValue(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// livePoll is how long one poll of the test browser's live stand-in waits
// for a message.
const livePoll = 1500 * time.Millisecond

// answerLive answers one poll of a page's live stream in the test browser:
// the first opens it (and gives the channel's last message), each next one
// waits a moment for new messages.
func (s *previewShot) answerLive(ctx context.Context, b *browser, sid, reqID string, u *url.URL, stream string) {
	reply := func(status int, body []byte) {
		b.call(ctx, sid, "Fetch.fulfillRequest", map[string]any{"requestId": reqID, "responseCode": status,
			"responseHeaders": []map[string]string{{"name": "Content-Type", "value": "application/json"}, {"name": "Cache-Control", "value": "no-store"}},
			"body":            base64.StdEncoding.EncodeToString(body)})
	}
	id, open := strings.CutSuffix(stream, ":open")
	channel := strings.TrimPrefix(u.Path, LivePrefix)
	s.mu.Lock()
	sub := s.live[id]
	s.mu.Unlock()
	if open && sub == nil {
		st, err := s.p.loadStage(s.app, Preview)
		if err != nil || st == nil || !channelRE.MatchString(channel) {
			reply(http.StatusNotFound, []byte(`[]`))
			return
		}
		if !strings.HasPrefix(channel, "public:") && !s.p.liveTokenValid(st, channel, u.Query().Get("token")) {
			reply(http.StatusForbidden, []byte(`[]`))
			return
		}
		appStage, key := st.app+"/"+st.name, st.app+"/"+st.name+"/"+channel
		c, last, ok := s.p.live.subscribe(appStage, key, LiveSubscribersPerPlan[planMember])
		if !ok {
			reply(http.StatusServiceUnavailable, []byte(`[]`))
			return
		}
		sub = &shotLive{appStage: appStage, key: key, c: c}
		s.mu.Lock()
		if s.live == nil {
			s.live = map[string]*shotLive{}
		}
		if len(s.live) >= livePerVisitor {
			s.mu.Unlock()
			s.p.live.unsubscribe(appStage, key, c)
			reply(http.StatusTooManyRequests, []byte(`[]`))
			return
		}
		s.live[id] = sub
		s.mu.Unlock()
		list := []string{}
		if last != nil {
			list = append(list, string(last))
		}
		body, _ := json.Marshal(list)
		reply(http.StatusOK, body)
		return
	}
	if sub == nil {
		reply(http.StatusNotFound, []byte(`[]`))
		return
	}
	sub.busy.Lock()
	defer sub.busy.Unlock()
	list := []string{}
	t := time.NewTimer(livePoll)
	defer t.Stop()
	select {
	case data := <-sub.c:
		list = append(list, string(data))
	case <-t.C:
	case <-s.done:
	case <-ctx.Done():
	}
	for more := true; more; { // what else arrived meanwhile
		select {
		case data := <-sub.c:
			list = append(list, string(data))
		default:
			more = false
		}
	}
	body, _ := json.Marshal(list)
	reply(http.StatusOK, body)
}

// endLive closes the shot's live streams.
func (s *previewShot) endLive() {
	if s.done != nil {
		close(s.done)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.live {
		s.p.live.unsubscribe(l.appStage, l.key, l.c)
	}
}

// pageText is the page's visible text, as a visitor reads it.
func pageText(ctx context.Context, b *browser, sid string) string {
	raw, err := b.call(ctx, sid, "Runtime.evaluate", map[string]any{"expression": "document.body ? document.body.innerText : ''", "returnByValue": true})
	if err != nil {
		return ""
	}
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	json.Unmarshal(raw, &r)
	return r.Result.Value
}

// runElsewhere does a send or run_job step: the request or job runs while
// the page stays open, and the step says whether the page's text changed.
func (s *previewShot) runElsewhere(ctx context.Context, b *browser, sid string, step PageStep) string {
	before := pageText(ctx, b, sid)
	var did string
	if step.RunJob != "" {
		out, err := s.p.testJob(ctx, s.app, Preview, step.RunJob)
		if err != nil {
			return "the job did not run: " + err.Error()
		}
		did = fmt.Sprintf("ran job %s (%d)", step.RunJob, out.Status)
	} else {
		m := strings.ToUpper(step.Send.Method)
		if m == "" {
			m = http.MethodPost
		}
		out, err := s.p.testRequest(ctx, s.app, TestRequestInput{Method: m, Path: step.Send.Path, Form: step.Send.Form, JSON: step.Send.JSON, UserEmail: step.Send.AsVisitor})
		if err != nil {
			return "the request was not sent: " + err.Error()
		}
		did = fmt.Sprintf("sent %s %s (%d)", m, step.Send.Path, out.Status)
		if out.Reason != "" {
			did += ": " + out.Reason
		}
	}
	watch := 3 * time.Second
	if step.WaitMS > 0 {
		watch = min(time.Duration(step.WaitMS)*time.Millisecond, maxShotWait)
	}
	start := time.Now()
	for time.Since(start) < watch {
		time.Sleep(150 * time.Millisecond)
		after := pageText(ctx, b, sid)
		if after != before {
			time.Sleep(150 * time.Millisecond) // let the update finish
			after = pageText(ctx, b, sid)
			return fmt.Sprintf("ok: %s; the open page's text changed within %.1f s: %s", did, time.Since(start).Seconds(), textChange(before, after))
		}
	}
	return fmt.Sprintf("%s; the open page's text did not change within %.1f s: no update reached it, or the update did not change what it shows", did, watch.Seconds())
}

// textChange describes in a few words what lines a page gained and lost.
func textChange(before, after string) string {
	had, has := map[string]bool{}, map[string]bool{}
	for _, l := range strings.Split(before, "\n") {
		had[strings.TrimSpace(l)] = true
	}
	for _, l := range strings.Split(after, "\n") {
		has[strings.TrimSpace(l)] = true
	}
	quote := func(l string) string {
		if r := []rune(l); len(r) > 80 {
			l = string(r[:77]) + "..."
		}
		return fmt.Sprintf("%q", l)
	}
	var added, removed []string
	for _, l := range strings.Split(after, "\n") {
		if l = strings.TrimSpace(l); l != "" && !had[l] && len(added) < 3 {
			added, had[l] = append(added, quote(l)), true
		}
	}
	for _, l := range strings.Split(before, "\n") {
		if l = strings.TrimSpace(l); l != "" && !has[l] && len(removed) < 3 {
			removed, has[l] = append(removed, quote(l)), true
		}
	}
	var parts []string
	if len(added) > 0 {
		parts = append(parts, "now shows "+strings.Join(added, ", "))
	}
	if len(removed) > 0 {
		parts = append(parts, "no longer shows "+strings.Join(removed, ", "))
	}
	if len(parts) == 0 {
		return "the same lines in another order or spacing"
	}
	return strings.Join(parts, "; ")
}
