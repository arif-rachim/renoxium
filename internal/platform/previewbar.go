package platform

import (
	"bytes"
	"context"
	"html/template"
	"net/http"
	"strings"
)

// Preview sign-ins: a visitor signs in on the preview's sign-in host and
// the session lives on the preview's own host (see idhost.go; one host
// would let the app's scripts read what visitors type). A person trying
// the preview as several test visitors could not tell which one the
// browser was signed in as, and met 403s meant for another. Preview pages
// therefore show, to a signed-in browser, a small bar with who it is and a
// sign-out button. Live pages never show it, and neither do the pages the
// test tools fetch, which show what the app itself makes.

// toolRequestKey marks a request the platform's test tools send.
type toolRequestKey struct{}

func withToolRequest(ctx context.Context) context.Context {
	return context.WithValue(ctx, toolRequestKey{}, true)
}

var visitorBar = template.Must(template.New("bar").Parse(`<div id="rx-preview-visitor" style="all:initial;display:block;box-sizing:border-box;width:100%;` +
	`padding:6px 12px;background:#13203a;color:#fff;font:13px/1.5 system-ui,-apple-system,sans-serif;text-align:center">` +
	`Preview · Signed in as <b style="font-weight:600">{{.who}}</b> · <form method="post" action="/_rx/auth/logout" style="display:inline;margin:0">` +
	`<button type="submit" style="all:unset;cursor:pointer;text-decoration:underline;color:#fff;font:inherit">Sign out</button></form> · ` +
	`<form method="post" action="/_rx/auth/logout" style="display:inline;margin:0"><input type="hidden" name="switch" value="1">` +
	`<input type="hidden" name="next" value="{{.next}}">` +
	`<button type="submit" style="all:unset;cursor:pointer;text-decoration:underline;color:#fff;font:inherit">Switch account</button></form></div>`))

// withVisitorBar adds the signed-in bar to a preview page a browser asked
// for.
func (p *Platform) withVisitorBar(st *stage, r *http.Request, out result) result {
	if r.Method != http.MethodGet || !strings.HasPrefix(out.contentType, "text/html") || r.Context().Value(toolRequestKey{}) != nil {
		return out
	}
	v := p.visitor(st, r)
	if v == nil {
		return out
	}
	who := v.Email
	if who == "" {
		who = v.Phone
	}
	if v.Name != "" && v.Name != who {
		who = v.Name + " (" + who + ")"
	}
	lower := bytes.ToLower(out.body)
	at := bytes.Index(lower, []byte("<body"))
	if at < 0 {
		return out
	}
	end := bytes.IndexByte(lower[at:], '>')
	if end < 0 {
		return out
	}
	at += end + 1
	var bar bytes.Buffer
	if visitorBar.Execute(&bar, map[string]string{"who": who, "next": localPath(r.URL.RequestURI())}) != nil {
		return out
	}
	body := make([]byte, 0, len(out.body)+bar.Len())
	body = append(append(append(body, out.body[:at]...), bar.Bytes()...), out.body[at:]...)
	out.body = body
	return out
}
