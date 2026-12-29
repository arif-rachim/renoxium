package platform

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/applog"
	"github.com/arif-rachim/renoxium/internal/files"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// TestRequestInput is a request an agent sends to its own app.
type TestRequestInput struct {
	Stage  string              `json:"stage,omitempty" jsonschema:"preview (default) or live; live accepts only GET, run read-only, so tests never change the live app"`
	Method string              `json:"method,omitempty" jsonschema:"GET (default) or POST; PUT, PATCH and DELETE for API routes; anything but GET only to the preview"`
	Path   string              `json:"path,omitempty" jsonschema:"path with optional query string, e.g. /products/2 or /search?q=oud; required unless job or admin is set"`
	Form   map[string]string   `json:"form,omitempty" jsonschema:"form fields for a POST, sent as application/x-www-form-urlencoded"`
	JSON   any                 `json:"json,omitempty" jsonschema:"JSON body for a POST instead of form (sent as application/json)"`
	Files  map[string]TestFile `json:"files,omitempty" jsonschema:"files for a POST by field name, sent as multipart/form-data together with form; e.g. {\"file\": {...}} for POST /_rx/upload with user_email"`
	// UserEmail sends the request as a signed-in visitor (preview only).
	Job       string `json:"job,omitempty" jsonschema:"run this scheduled job once on preview instead of sending a request (path is then ignored); jobs never run on preview by themselves"`
	APIKey    bool   `json:"api_key,omitempty" jsonschema:"send the request with a test API key (preview only), for routes with auth api_key; without it such routes answer 401"`
	UserEmail string `json:"user_email,omitempty" jsonschema:"send the request signed in as the visitor with this email or WhatsApp number; preview only; the visitor must exist in preview (sign up through /_rx/auth/signup or /_rx/auth/phone first, or it may come from live data)"`

	// Session keeps cookies between calls (preview only), Follow follows
	// redirects within the preview's own hosts.
	Session string `json:"session,omitempty" jsonschema:"name of a cookie jar kept between calls, e.g. s1 (preview only, kept 1 hour): cookies the app or its sign-in pages set are sent again on later calls with the same session, so a real sign-up or sign-in can be followed through"`
	Follow  bool   `json:"follow_redirects,omitempty" jsonschema:"follow redirects (up to 8, as GET) within the preview and its sign-in host, keeping the session's cookies; the response is the last page, redirects lists the hops and logs has every hop's log"`

	// Admin makes an admin panel change on preview (see TestAdminInput).
	Admin   *TestAdminInput `json:"admin,omitempty" jsonschema:"instead of a request, add, change or delete a preview row as the owner would in the admin panel (same checks), then run on_admin_change; path is then ignored"`
	MaxBody int             `json:"-"` // where the body is cut; 0: maxTestBody
	// FromPage sends the form of this page that posts to Path, filled with
	// Form, as a browser would (submit_form {from_page}).
	FromPage string `json:"-"`
}

// liveTestKey marks the context of a test_request GET to live, whose
// script runs read-only (see scriptHost.liveTest).
type liveTestKey struct{}

func isLiveTest(ctx context.Context) bool { v, _ := ctx.Value(liveTestKey{}).(bool); return v }

// TestFile is a file sent with a test request.
type TestFile struct {
	Name   string `json:"name" jsonschema:"file name, e.g. photo.jpg"`
	Type   string `json:"type,omitempty" jsonschema:"Content-Type of the part; the platform ignores it and detects the type from the content"`
	Base64 string `json:"base64" jsonschema:"file content, base64-encoded; at most 10 MB"`
}

// TestResponse is what the app answered, with the log of that request.
type TestResponse struct {
	Status      int            `json:"status"`
	ContentType string         `json:"content_type,omitempty"`
	Location    string         `json:"location,omitempty" jsonschema:"redirect target, not followed"`
	Body        string         `json:"body" jsonschema:"response body without the platform's telemetry script; long <style> blocks shortened to a note of their size; cut at 20000 characters (view_page: 8000 unless max_chars asks for more); truncated tells when it was cut"`
	Truncated   bool           `json:"truncated,omitempty"`
	RequestID   string         `json:"request_id"`
	Logs        []applog.Event `json:"logs" jsonschema:"server log events of this request, including script console output and errors"`
	// Redirects lists the hops followed with follow_redirects.
	Redirects []string `json:"redirects,omitempty" jsonschema:"redirects followed, in order, as status and target"`
	// Admin is set for test_request {admin}: the row after the change.
	Admin *TestAdminResult `json:"admin,omitempty"`
	// Unsaved names rows changed only in the preview's data (set by the MCP tools).
	Unsaved string `json:"unsaved_preview_changes,omitempty" jsonschema:"rows changed only in the preview's data (for example what the owner added in the admin panel); put them in seed rows before saying they are kept"`
	// PageChecks are problems a visitor would see, found by this test.
	PageChecks []string `json:"page_checks,omitempty" jsonschema:"what a visitor would see as wrong after this test, for example a save that the page does not show"`
	// Note is a plain warning about what this test did.
	Note string `json:"note,omitempty"`
	// SentAs says how a POST test was sent.
	SentAs string `json:"sent_as,omitempty" jsonschema:"for a POST: through the page's own form (from_page), or directly; a direct send does not prove the page's form works"`
	// Reason is why the app answered 4xx or 5xx, as the log has it.
	Reason string `json:"reason,omitempty" jsonschema:"for a 4xx or 5xx answer: why, as get_logs has it (the script's error, or what the script answered)"`
	// TestRows are the preview rows this test added (table#id).
	TestRows     []string `json:"test_rows,omitempty" jsonschema:"rows this test added to the preview's data, as table#id; remove them with clear_test_rows when you are done testing"`
	TestRowsNote string   `json:"test_rows_note,omitempty"`
	// Payment is set when the request reached the preview's checkout.
	Payment string `json:"payment,omitempty" jsonschema:"set when this request went to a checkout: on preview it is always the platform's simulator (no money moves, Stripe is not used), so a paid preview order says nothing about live card payments. It says how to pay on the simulator, or what was recorded and what on_payment received, and separately whether the owner has connected Stripe for the live app"`
}

// maxTestBody is where a test response's body is cut; tests that run a page's
// last script raise it.
var maxTestBody = 20000

// maxBodyKey carries a smaller body limit asked for by the caller.
type maxBodyKey struct{}

// fullBodyKey asks for a page's whole body, to read its forms.
type fullBodyKey struct{}

// styleBlock matches an inline stylesheet. test_request leaves out the CSS of long ones (a design system's stylesheet can
// fill the whole body budget) so the agent still sees the page's content.
var styleBlock = regexp.MustCompile(`(?is)(<style[^>]*>)(.*?)(</style>)`)

const maxTestStyle = 1000

func shortenStyles(html string) string {
	return styleBlock.ReplaceAllStringFunc(html, func(m string) string {
		p := styleBlock.FindStringSubmatch(m)
		if len(p[2]) <= maxTestStyle {
			return m
		}
		return p[1] + fmt.Sprintf("/* %d bytes of CSS left out */", len(p[2])) + p[3]
	})
}

// TestRequest sends one request to an app stage, as a visitor would.
func (p *Platform) TestRequest(ctx context.Context, app string, in TestRequestInput) (TestResponse, error) {
	ctx = context.WithValue(ctx, testToolKey{}, true) // its rows are test rows, never the owner's
	if (in.Stage == "" || in.Stage == Preview) && in.Admin == nil {
		var res TestResponse
		tool := "view_page"
		switch {
		case in.Path == UploadPath:
			tool = "upload_as_visitor"
		case in.Job != "":
			tool = "try_scheduled_jobs"
		case in.Method == "POST":
			tool = "submit_form"
		}
		rows, err := p.recordTestRows(ctx, app, tool, func() (err error) { res, err = p.testRequest(ctx, app, in); return err })
		res.TestRows, res.TestRowsNote = rows, TestRowsNote(rows)
		return res, err
	}
	return p.testRequest(ctx, app, in)
}

func (p *Platform) testRequest(ctx context.Context, app string, in TestRequestInput) (TestResponse, error) {
	if _, err := p.Info(app); err != nil {
		return TestResponse{}, err
	}
	if in.MaxBody > 0 {
		ctx = context.WithValue(ctx, maxBodyKey{}, in.MaxBody)
	}
	stage := in.Stage
	if stage == "" {
		stage = Preview
	}
	if in.Job != "" {
		return p.testJob(ctx, app, stage, in.Job)
	}
	if in.Admin != nil {
		return p.testAdmin(ctx, app, stage, *in.Admin)
	}
	method := strings.ToUpper(in.Method)
	if method == "" {
		method = http.MethodGet
	}
	switch {
	case stage != Preview && stage != Live:
		return TestResponse{}, errors.New("stage must be preview or live")
	case method != http.MethodGet && method != http.MethodPost && method != http.MethodPut && method != http.MethodPatch && method != http.MethodDelete:
		return TestResponse{}, errors.New("method must be GET or POST (PUT, PATCH or DELETE for API routes)")
	case in.APIKey && stage != Preview:
		return TestResponse{}, errors.New("api_key works on the preview only; the live app takes the owner's live keys")
	case stage == Live && method != http.MethodGet:
		return TestResponse{}, errors.New("only GET requests may go to live; send POST and other requests to the preview (stage preview), so tests never change the live app")
	case stage == Live && (in.Session != "" || in.Follow):
		return TestResponse{}, errors.New("session and follow_redirects work only on preview")
	}
	if in.APIKey {
		ctx = withTestAPIKey(ctx)
	}
	host, path, err := p.testTarget(app, stage, in.Path)
	if err != nil {
		return TestResponse{}, err
	}
	if stage == Live && strings.HasPrefix(path, AuthPrefix) {
		// Sign-in links (email confirmation, password reset, sign-out) change visitor accounts even on GET.
		return TestResponse{}, errors.New("sign-in pages can only be tested on preview")
	}
	var jar *testJar
	if in.Session != "" {
		if jar, err = p.testSession(app, in.Session); err != nil {
			return TestResponse{}, err
		}
	}
	var visitorToken string
	if in.UserEmail != "" {
		if stage != Preview {
			return TestResponse{}, errors.New("as_visitor works only on preview")
		}
		st, err := p.loadStage(app, Preview)
		if err != nil || st == nil {
			return TestResponse{}, errors.New("preview has no version yet: call apply_change first")
		}
		addr, _ := normalizeEmail(in.UserEmail)
		phone, _ := whatsapp.Normalize(in.UserEmail)
		var id int64
		if err := st.admin.QueryRowContext(ctx, `SELECT id FROM rx_users WHERE email = ? OR phone = ?`, addr, phone).Scan(&id); err != nil {
			return TestResponse{}, fmt.Errorf("no visitor %q in preview: make one with create_test_visitor, or sign up with POST /_rx/auth/signup", in.UserEmail)
		}
		visitorToken = secretToken()
		if _, err := st.admin.ExecContext(ctx, `INSERT INTO rx_sessions (hash, user_id, expires_at) VALUES (?, ?, ?)`, sha(visitorToken), id, time.Now().Add(5*time.Minute).Unix()); err != nil {
			return TestResponse{}, err
		}
		defer st.admin.Exec(`DELETE FROM rx_sessions WHERE hash = ?`, sha(visitorToken))
	}

	var body []byte
	ctype := ""
	via := ""
	var beforeBody, beforePath string // the page the form was on, to tell whether the save shows
	if in.FromPage != "" {
		pageHost, pagePath, err := p.testTarget(app, stage, in.FromPage)
		if err != nil {
			return TestResponse{}, fmt.Errorf("from_page: %w", err)
		}
		page, _, err := p.testSend(context.WithValue(ctx, fullBodyKey{}, true), app, stage, testHop{method: http.MethodGet, host: pageHost, path: pagePath}, jar, visitorToken)
		if err != nil {
			return TestResponse{}, err
		}
		if page.Status != http.StatusOK {
			return page, fmt.Errorf("from_page %s answered %d, so there is no form to send (%s)", pagePath, page.Status, or(page.Reason, page.Location))
		}
		beforeBody, beforePath = page.Body, pagePath
		f, err := pickForm(parseForms(page.Body), pagePath, path, in.Form)
		if err != nil {
			return TestResponse{}, err
		}
		values, err := f.fill(in.Form)
		if err != nil {
			return TestResponse{}, err
		}
		method, path = f.method, f.action
		via = fmt.Sprintf("sent through the form on %s, as a browser does (%s, %d fields from the page)", pagePath, or(f.enctype, "application/x-www-form-urlencoded"), len(values))
		if len(f.files) > 0 {
			via += fmt.Sprintf("; file inputs (%s) were left empty", strings.Join(f.files, ", "))
		}
		if f.enctype == "multipart/form-data" {
			var buf bytes.Buffer
			mw := multipart.NewWriter(&buf)
			for k, vs := range values {
				for _, v := range vs {
					mw.WriteField(k, v)
				}
			}
			mw.Close()
			body, ctype = buf.Bytes(), mw.FormDataContentType()
		} else {
			body, ctype = []byte(values.Encode()), "application/x-www-form-urlencoded"
		}
		in.Form, in.Files, in.JSON = nil, nil, nil
	}
	switch {
	case in.FromPage != "":
	case len(in.Files) > 0:
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for k, v := range in.Form {
			mw.WriteField(k, v)
		}
		for field, f := range in.Files {
			data := strings.TrimRight(strings.Join(strings.Fields(f.Base64), ""), "=")
			if base64.RawStdEncoding.DecodedLen(len(data)) > files.MaxSize+1 {
				return TestResponse{}, fmt.Errorf("files.%s: %w", field, files.ErrTooLarge)
			}
			raw, err := base64.RawStdEncoding.DecodeString(data)
			if err != nil {
				return TestResponse{}, fmt.Errorf("files.%s: base64 is not valid", field)
			}
			h := textproto.MIMEHeader{}
			h.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": field, "filename": f.Name}))
			if f.Type != "" {
				h.Set("Content-Type", f.Type)
			} else {
				h.Set("Content-Type", "application/octet-stream")
			}
			part, err := mw.CreatePart(h)
			if err != nil {
				return TestResponse{}, err
			}
			part.Write(raw)
		}
		mw.Close()
		body, ctype = buf.Bytes(), mw.FormDataContentType()
	case in.JSON != nil:
		raw, err := json.Marshal(in.JSON)
		if err != nil {
			return TestResponse{}, err
		}
		body, ctype = raw, "application/json"
	case len(in.Form) > 0:
		ctype = "application/x-www-form-urlencoded"
	}
	if stage == Live {
		ctx = context.WithValue(ctx, liveTestKey{}, true)
	}
	// A form sent directly to a path that is also a page (GET and POST on
	// /my-page): that page is the one the form is on.
	if beforeBody == "" && method == http.MethodPost && stage == Preview && !strings.HasPrefix(path, "/_rx/") && p.hasPage(app, path) {
		if page, _, err := p.testSend(context.WithValue(ctx, fullBodyKey{}, true), app, stage, testHop{method: http.MethodGet, host: host, path: path}, jar, visitorToken); err == nil && page.Status == http.StatusOK {
			beforeBody, beforePath = page.Body, path
		}
	}
	one := testHop{method: method, host: host, path: path, body: body, ctype: ctype, form: in.Form, files: len(in.Files) > 0}
	out, at, err := p.testSend(ctx, app, stage, one, jar, visitorToken)
	if method == http.MethodPost && !strings.HasPrefix(path, "/_rx/") {
		if via != "" {
			out.SentAs = via
		} else {
			out.SentAs = "sent directly, not through the page's form: a page whose form sends other fields, a different encoding or hidden values can still fail; test with from_page to send it as the page does"
		}
	}
	if err != nil || !in.Follow {
		// Without follow_redirects the visitor still lands on the page the
		// redirect names: when that is the page the form was on, load it
		// to tell whether the save shows.
		if err == nil && beforeBody != "" && out.Status >= 300 && out.Status < 400 && out.Location != "" {
			if next, perr := url.Parse(out.Location); perr == nil {
				base, _ := url.Parse("http://" + at + strings.SplitN(one.path, "?", 2)[0])
				if h, pth, terr := p.testTarget(app, stage, base.ResolveReference(next).String()); terr == nil && samePage(pth, beforePath) {
					if back, _, berr := p.testSend(ctx, app, stage, testHop{method: http.MethodGet, host: h, path: pth}, jar, visitorToken); berr == nil && back.Status == http.StatusOK && silentSave(beforeBody, back.Body) {
						out.PageChecks = append(out.PageChecks, silentSaveCheck)
					}
				}
			}
		}
		p.notePayment(app, stage, &out, method, path)
		return out, err
	}
	lastPath := path
	for hops := 0; out.Location != "" && out.Status >= 300 && out.Status < 400; hops++ {
		if hops == maxTestRedirects {
			out.Redirects = append(out.Redirects, "stopped after too many redirects")
			break
		}
		next, err := url.Parse(out.Location)
		if err != nil {
			break
		}
		base, _ := url.Parse("http://" + at + strings.SplitN(one.path, "?", 2)[0])
		target := base.ResolveReference(next)
		h, pth, err := p.testTarget(app, stage, target.String())
		if err != nil {
			out.Redirects = append(out.Redirects, fmt.Sprintf("%d %s (not followed: another site)", out.Status, out.Location))
			break
		}
		chain := append(out.Redirects, fmt.Sprintf("%d %s", out.Status, out.Location))
		logs, sentAs := out.Logs, out.SentAs
		one = testHop{method: http.MethodGet, host: h, path: pth}
		if out, at, err = p.testSend(ctx, app, stage, one, jar, visitorToken); err != nil {
			return out, err
		}
		out.Redirects, out.Logs, out.SentAs = chain, append(logs, out.Logs...), sentAs // the log of every hop, in order
		lastPath = pth
	}
	// A save the page does not show: the visitor cannot tell it worked
	// (orders and new shops were saved, and My route looked the same).
	if beforeBody != "" && len(out.Redirects) > 0 && out.Status == http.StatusOK && samePage(lastPath, beforePath) && silentSave(beforeBody, out.Body) {
		out.PageChecks = append(out.PageChecks, silentSaveCheck)
	}
	p.notePayment(app, stage, &out, method, path)
	return out, nil
}

const silentSaveCheck = "the form saved, but the page it returns to shows nothing about it: a visitor cannot tell it worked. " +
	"Redirect with a query such as ?saved=1 and show a short confirmation for it"

// silentSave reports whether the page after a form reads the same as before.
func silentSave(before, after string) bool {
	return visibleText(before, len(after)) == visibleText(after, len(after))
}

// hasPage reports whether the preview has a GET page at exactly path.
func (p *Platform) hasPage(app, path string) bool {
	st, err := p.loadStage(app, Preview)
	if err != nil || st == nil || st.def == nil {
		return false
	}
	path = strings.SplitN(path, "?", 2)[0]
	for _, r := range st.def.Routes {
		if strings.EqualFold(r.Method, http.MethodGet) && r.Path == path {
			return true
		}
	}
	return false
}

// samePage reports whether two paths are the same page, queries aside.
func samePage(a, b string) bool {
	return strings.SplitN(a, "?", 2)[0] == strings.SplitN(b, "?", 2)[0]
}

var (
	invisibleRE = regexp.MustCompile(`(?is)<(script|style|template)\b.*?</(script|style|template)\s*>|<input\b[^>]*>|<!--.*?-->`)
	anyTagRE    = regexp.MustCompile(`(?s)<[^>]*>`)
)

// visibleText is what a visitor reads on a page (its first limit bytes):
// tags, scripts, styles and form values such as tokens left out.
func visibleText(page string, limit int) string {
	if len(page) > limit {
		page = page[:limit]
	}
	page = invisibleRE.ReplaceAllString(page, " ")
	return strings.Join(strings.Fields(anyTagRE.ReplaceAllString(page, " ")), " ")
}

// notePayment labels a test that went through the preview's checkout as
// simulated, so a paid test order is not taken for working card payments.
func (p *Platform) notePayment(app, stage string, out *TestResponse, method, path string) {
	if stage != Preview {
		return
	}
	at := []string{path, out.Location}
	for _, r := range out.Redirects {
		if f := strings.Fields(r); len(f) > 1 {
			at = append(at, f[1])
		}
	}
	for _, a := range at {
		if i := strings.Index(a, PayPrefix); i >= 0 {
			id := strings.SplitN(strings.SplitN(a[i+len(PayPrefix):], "?", 2)[0], "/", 2)[0]
			out.Payment = p.previewPaymentNote(app, id, method == http.MethodPost && strings.HasPrefix(path, PayPrefix))
			return
		}
	}
}

// previewPaymentNote says what a test did with the preview's simulated
// checkout id: opened it (with how to pay there, as the buyer would), or
// sent its decision (with what on_payment received). It is the platform's
// simulator, so a paid test order says nothing about live card payments.
func (p *Platform) previewPaymentNote(app, id string, decided bool) string {
	live := " For the live app (not this test): " + p.PaymentStatus(app).Note
	if !decided {
		button := "Pay (simulated)"
		if strings.HasPrefix(id, subscriptionPrefix) {
			button = "Subscribe (simulated)"
		}
		return fmt.Sprintf("simulated checkout: the preview's checkout is the platform's simulator at %s%s (no money moves, Stripe is not used). "+
			"To pay as the buyer would: submit_form {method: \"POST\", path: \"%s%s\", form: {decision: \"pay\"}, follow_redirects: true} "+
			"(decision \"fail\" simulates a declined card, \"cancel\" goes back), or a try_page step {click_text: \"%s\"} on that page; "+
			"on_payment then runs with the payment.", PayPrefix, id, PayPrefix, id, button) + live
	}
	st, err := p.loadStage(app, Preview)
	if err != nil || st == nil {
		return "simulated payment: no money moved and Stripe was not used." + live
	}
	list, _ := queryPayments(context.Background(), st, `WHERE id = ?`, id)
	if len(list) == 0 {
		return "simulated payment: no money moved and Stripe was not used." + live
	}
	pm := list[0]
	hook := "the app has no on_payment script, so nothing marked the order: add on_payment to record the payment"
	if st.def.OnPayment != "" {
		hook = fmt.Sprintf("on_payment ran (script %s) with req.body {event: %q, status: %q, reference: %q, id: %q, amount: %v, currency: %q, "+
			"customer_email: %q, customer_name: %q}; its log is in get_logs", st.def.OnPayment, pm.Status, pm.Status, pm.Reference, pm.ID, pm.Amount,
			pm.Currency, pm.CustomerEmail, pm.CustomerName)
	}
	if pm.Status == "pending" {
		hook = "the payment is still pending (cancelled on the simulator), so on_payment did not run"
	}
	return fmt.Sprintf("simulated payment: the preview's simulator recorded %s as %s (%.2f %s); %s. No money moved and Stripe was not used: this is "+
		"platform behaviour of the preview, not an app error.", pm.Reference, pm.Status, pm.Amount, strings.ToUpper(pm.Currency), hook) + live
}

// PaymentStatus says whether an app can take card payments live.
type PaymentStatus struct {
	StripeConnected bool   `json:"stripe_connected" jsonschema:"the owner has linked a Stripe account to this app"`
	ZiinaConnected  bool   `json:"ziina_connected" jsonschema:"the owner has linked an active Ziina account: one-off checkouts and refunds work, card holds and subscriptions still need Stripe"`
	CanCharge       bool   `json:"can_charge" jsonschema:"live checkouts work: Stripe is connected and allowed to charge cards"`
	SetupURL        string `json:"setup_url" jsonschema:"where the owner connects Stripe, signed in to Renoxium; give the user this full link"`
	Note            string `json:"note"`
}

// PaymentStatus reports the app's Stripe link for the agent.
func (p *Platform) PaymentStatus(app string) PaymentStatus {
	pa, _ := p.PaymentAccount(app)
	st := PaymentStatus{StripeConnected: pa.StripeAccount != "", CanCharge: pa.StripeConfigured && pa.StripeAccount != "" && pa.ChargesEnabled,
		SetupURL: p.cfg.SiteURL + "/apps/" + app + "/payments"}
	za, _ := p.ZiinaAccount(app)
	st.ZiinaConnected = za.Active()
	switch {
	case st.ZiinaConnected && st.CanCharge:
		st.Note = "Live card payments work: one-off checkouts go to the owner's Ziina account; card holds and subscriptions go to their Stripe account."
	case st.ZiinaConnected:
		st.CanCharge = true
		st.Note = "Live one-off card payments work through the owner's Ziina account. Card holds (hold: true) and payments.subscribe need Stripe, which is not connected: do not use them on the live app unless the owner connects Stripe at " + st.SetupURL + "."
	case st.CanCharge:
		st.Note = "Live card payments work: the owner's Stripe account is connected and can charge."
	case !pa.StripeConfigured:
		st.Note = "Live card payments are not available on this server; offer cash or bank transfer, and do not suggest turning card payments on."
	case st.StripeConnected:
		st.Note = "Live card payments do not work yet: the owner started connecting Stripe but has not finished; they finish at " + st.SetupURL + ". Until then live checkouts fail, so do not turn card payments on for the live app."
	default:
		st.Note = "Live card payments do not work yet: the owner has not connected Stripe; they connect it at " + st.SetupURL + ". Until then live checkouts fail, so do not turn card payments on for the live app."
	}
	return st
}

// testHop is one request of a test, after the input is checked.
type testHop struct {
	method, host, path, ctype string
	body                      []byte
	form                      map[string]string // urlencoded form fields, when body is empty
	files                     bool
}

// testSend sends one request to an app stage, as a visitor's browser would.
// host "" means the stage's own host, or its sign-in host for sign-in pages.
// It also returns the host the request went to.
func (p *Platform) testSend(ctx context.Context, app, stage string, hop testHop, jar *testJar, visitorToken string) (TestResponse, string, error) {
	host, path := hop.host, hop.path
	// Sign-in pages live on the stage's sign-in host; a test request goes
	// straight there, as a visitor's browser would after the redirect.
	authPath := strings.SplitN(path, "?", 2)[0]
	signIn := strings.HasPrefix(authPath, AuthPrefix) && authPath != AuthPrefix+"callback" && authPath != AuthPrefix+"logout"
	if host == "" {
		host = p.host(app, stage)
		// Without a session every sign-in request goes straight to the
		// sign-in host. In a session a GET starts on the app's host, as a
		// link would (it sets the hand-over state), and a POST goes to the
		// sign-in host, where the form is.
		if signIn && (jar == nil || hop.method == http.MethodPost) {
			host = p.idHost(app, stage)
		}
	}
	onID := host == p.idHost(app, stage)
	body := hop.body
	// Test requests carry a valid CSRF pair, so platform forms such as
	// /_rx/auth/signup can be exercised too. A session uses its own.
	csrfName := p.cookieName(visitorCSRFCookie)
	csrf := ""
	if hop.method == http.MethodPost && !hop.files && (strings.HasPrefix(path, AuthPrefix) || strings.HasPrefix(path, PayPrefix)) {
		if csrf = jar.get(host, csrfName); csrf == "" {
			csrf = secretToken()
		}
	}
	if len(body) == 0 && len(hop.form) > 0 {
		form := url.Values{}
		for k, v := range hop.form {
			form.Set(k, v)
		}
		if csrf != "" && form.Get("csrf") == "" {
			form.Set("csrf", csrf)
		}
		body = []byte(form.Encode())
	}
	// A page a test opens on preview is also rendered with the strict
	// templates, so a key its data lacks is named in page_checks.
	var templateWarns []string
	if hop.method == http.MethodGet && stage == Preview {
		if st, err := p.loadStage(app, Preview); err == nil && st != nil && st.def != nil {
			if strict := newStrictChecker(st.def); strict != nil {
				ctx = context.WithValue(context.WithValue(ctx, strictKey{}, strict), templateWarnKey{}, &templateWarns)
			}
		}
	}
	req := httptest.NewRequestWithContext(withToolRequest(ctx), hop.method, "http://"+host+path, bytes.NewReader(body))
	if hop.ctype != "" {
		req.Header.Set("Content-Type", hop.ctype)
	}
	if strings.SplitN(path, "?", 2)[0] == MCPPath {
		req.Header.Set("Accept", "application/json, text/event-stream")
	}
	if csrf != "" {
		req.AddCookie(&http.Cookie{Name: csrfName, Value: csrf})
	}
	// A GET carries the state in its query, as after the app host's redirect.
	if flow := p.cookieName(authFlowCookie); signIn && onID && jar.get(host, flow) == "" && (jar == nil || hop.method == http.MethodPost) {
		state := secretToken()
		req.AddCookie(&http.Cookie{Name: flow, Value: state})
		// A session that posts the form without opening the page first
		// gets the hand-over state a browser would hold, so the sign-in
		// finishes on the app host.
		jar.set(p.host(app, stage), p.cookieName(authStateCookie), state)
	}
	if visitorToken != "" && !onID {
		req.AddCookie(&http.Cookie{Name: p.cookieName(visitorSessionCookie), Value: visitorToken})
	}
	jar.add(req, host)
	if stage == Preview && len(p.cfg.PreviewKey) > 0 {
		if _, err := req.Cookie(p.cookieName("rx_preview")); err != nil {
			req.AddCookie(p.previewCookie(app))
		}
	}
	w := httptest.NewRecorder()
	p.ServeApp(w, req)
	jar.keep(host, w.Result().Cookies())

	rid := w.Header().Get("X-Request-Id")
	out := TestResponse{Status: w.Code, ContentType: w.Header().Get("Content-Type"), Location: w.Header().Get("Location"), RequestID: rid, PageChecks: templateWarns}
	text := w.Body.String()
	if rid != "" {
		text = strings.Replace(text, headSnippet(rid), "", 1)
	}
	if !utf8.ValidString(text) {
		text = fmt.Sprintf("(%d bytes of binary content)", w.Body.Len())
	} else if strings.HasPrefix(out.ContentType, "text/html") {
		if out.Status == http.StatusOK {
			out.PageChecks = append(out.PageChecks, escapedQueryWarnings(text)...)
		}
		text = shortenStyles(text)
	}
	limit := maxTestBody
	if n, ok := ctx.Value(maxBodyKey{}).(int); ok && n < limit {
		limit = n
	}
	if full, _ := ctx.Value(fullBodyKey{}).(bool); full {
		limit = maxPage
	}
	if len(text) > limit {
		cut := limit
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text, out.Truncated = text[:cut], true
	}
	out.Body = text
	if hop.method == http.MethodGet && out.Status == http.StatusOK && strings.HasPrefix(out.ContentType, "text/html") {
		out.PageChecks = append(out.PageChecks, quotedURLWarnings(text)...)
		out.PageChecks = append(out.PageChecks, shownValueChecks(strings.SplitN(path, "?", 2)[0], visibleText(text, len(text)))...)
	}
	out.Logs = []applog.Event{}
	if rid != "" {
		if l, err := p.log(app); err == nil {
			if events, err := l.Query(applog.Filter{RequestID: rid, Limit: 50}); err == nil {
				p.localTimes(app, events)
				out.Logs = events
			}
		}
	}
	if out.Status >= 400 {
		for _, e := range out.Logs {
			if e.Source == "server" && strings.Contains(e.Message, fmt.Sprintf(" -> %d in ", out.Status)) {
				if _, reason, ok := strings.Cut(e.Message, ": "); ok {
					out.Reason = reason
				}
			}
		}
	}
	return out, host, nil
}

// Patch changes parts of an app's newest definition. Unset fields are kept.
type Patch struct {
	BaseVersion     int                         `json:"base_version,omitempty" jsonschema:"the version this patch was written against; the patch is refused if a newer version exists. Omit to patch the newest version."`
	Templates       map[string]string           `json:"templates,omitempty" jsonschema:"templates to add or replace, by name"`
	Scripts         map[string]string           `json:"scripts,omitempty" jsonschema:"scripts to add or replace, by name"`
	DeleteTemplates []string                    `json:"delete_templates,omitempty" jsonschema:"names of templates to remove"`
	DeleteScripts   []string                    `json:"delete_scripts,omitempty" jsonschema:"names of scripts to remove"`
	Routes          []appdef.Route              `json:"routes,omitempty" jsonschema:"if set, replaces the whole route list"`
	Tools           []appdef.Tool               `json:"tools,omitempty" jsonschema:"if set, replaces the whole MCP tool list"`
	Jobs            []appdef.Job                `json:"jobs,omitempty" jsonschema:"if set, replaces the whole job list"`
	Hosts           []appdef.Host               `json:"hosts,omitempty" jsonschema:"if set, replaces the whole host list"`
	Secrets         []appdef.Secret             `json:"secrets,omitempty" jsonschema:"if set, replaces the whole secret list"`
	Tables          []appdef.Table              `json:"tables,omitempty" jsonschema:"tables to add, or columns to add to existing tables (matched by name); for an existing column, label, help, options and ref are changed, while a change of its type, required or unique cannot be applied to the data and is listed in warnings; a calendar given here replaces the table's calendar"`
	Seed            map[string][]map[string]any `json:"seed,omitempty" jsonschema:"seed rows for new tables, by table name"`
	Lib             map[string]string           `json:"lib,omitempty" jsonschema:"lib entries (shared script code) to add or replace, by name"`
	DeleteLib       []string                    `json:"delete_lib,omitempty" jsonschema:"names of lib entries to remove"`
	OnAdminChange   *string                     `json:"on_admin_change,omitempty" jsonschema:"if set, replaces on_admin_change; empty turns it off"`
	Brand           *appdef.Brand               `json:"brand,omitempty" jsonschema:"if set, replaces brand: the settings table and columns the sign-in pages read (name, colour, logo, background, mode, welcome text); add the columns in tables in the same patch"`
}

// ApplyPatch merges a patch into the newest version and applies the result
// to preview exactly like ApplyChange.
func (p *Platform) ApplyPatch(ctx context.Context, app string, patch Patch) (ApplyResult, error) {
	if _, err := p.Info(app); err != nil {
		return ApplyResult{}, err
	}
	def, n, err := p.Definition(app, 0)
	if errors.Is(err, ErrNotFound) {
		def, n = &appdef.App{}, 0
	} else if err != nil {
		return ApplyResult{}, err
	}
	if patch.BaseVersion != 0 && patch.BaseVersion != n {
		return ApplyResult{Problems: []string{fmt.Sprintf("version %d is the newest, not %d: read it with get_app and patch that", n, patch.BaseVersion)}}, nil
	}
	if def.Templates == nil {
		def.Templates = map[string]string{}
	}
	if def.Scripts == nil {
		def.Scripts = map[string]string{}
	}
	for k, v := range patch.Templates {
		def.Templates[k] = v
	}
	for k, v := range patch.Scripts {
		def.Scripts[k] = v
	}
	if len(patch.Lib) > 0 && def.Lib == nil {
		def.Lib = map[string]string{}
	}
	for k, v := range patch.Lib {
		def.Lib[k] = v
	}
	if patch.OnAdminChange != nil {
		def.OnAdminChange = *patch.OnAdminChange
	}
	if patch.Brand != nil {
		def.Brand = patch.Brand
	}
	var problems []string
	for _, k := range patch.DeleteTemplates {
		if _, ok := def.Templates[k]; !ok {
			problems = append(problems, fmt.Sprintf("delete_templates: %q does not exist", k))
		}
		delete(def.Templates, k)
	}
	for _, k := range patch.DeleteScripts {
		if _, ok := def.Scripts[k]; !ok {
			problems = append(problems, fmt.Sprintf("delete_scripts: %q does not exist", k))
		}
		delete(def.Scripts, k)
	}
	for _, k := range patch.DeleteLib {
		if _, ok := def.Lib[k]; !ok {
			problems = append(problems, fmt.Sprintf("delete_lib: %q does not exist", k))
		}
		delete(def.Lib, k)
	}
	if len(problems) > 0 {
		return ApplyResult{Problems: problems}, nil
	}
	if patch.Routes != nil {
		def.Routes = patch.Routes
	}
	if patch.Tools != nil {
		def.Tools = patch.Tools
	}
	if patch.Jobs != nil {
		def.Jobs = patch.Jobs
	}
	if patch.Hosts != nil {
		def.Hosts = patch.Hosts
	}
	if patch.Secrets != nil {
		def.Secrets = patch.Secrets
	}
	for _, t := range patch.Tables {
		merged := false
		for i := range def.Tables {
			if def.Tables[i].Name != t.Name {
				continue
			}
			merged = true
			if t.Calendar != nil {
				def.Tables[i].Calendar = t.Calendar
			}
			for _, c := range t.Columns {
				exists := false
				for j := range def.Tables[i].Columns {
					old := &def.Tables[i].Columns[j]
					if old.Name != c.Name {
						continue
					}
					exists = true
					// What the admin panel shows changes freely; the column's
					// type and constraints are checked by ApplyChange, which
					// says when they cannot change.
					if c.Label != "" {
						old.Label = c.Label
					}
					if c.Help != "" {
						old.Help = c.Help
					}
					if c.Options != nil {
						old.Options = c.Options
					}
					if c.Ref != "" {
						old.Ref = c.Ref
					}
					if c.RefLabel != "" {
						old.RefLabel = c.RefLabel
					}
					if c.Type != "" {
						old.Type = c.Type
					}
					old.Required, old.Unique = old.Required || c.Required, old.Unique || c.Unique
				}
				if !exists {
					def.Tables[i].Columns = append(def.Tables[i].Columns, c)
				}
			}
		}
		if !merged {
			def.Tables = append(def.Tables, t)
		}
	}
	if len(patch.Seed) > 0 && def.Seed == nil {
		def.Seed = map[string][]map[string]any{}
	}
	for k, v := range patch.Seed {
		def.Seed[k] = v
	}
	return p.ApplyChange(ctx, app, def)
}

// JobRun is the result of one scheduled job tried on preview.
type JobRun struct {
	Job      string `json:"job"`
	Schedule string `json:"schedule" jsonschema:"when it runs on the live site, e.g. every 15m or daily at 21:00 Asia/Dubai"`
	TestResponse
}

// JobMessagesNote is said when a tried job wrote an email or WhatsApp
// message: noor-distribution's assistant showed the morning email
// regrouped and shortened, and said "yes" when asked if it was word for
// word; the real one listed some shops 2-3 times.
const JobMessagesNote = "The emails and WhatsApp messages in logs are shown exactly as the job sent them. Quote them word for word, " +
	"without regrouping, shortening or fixing them; if something looks wrong (a line listed twice), say so and fix the job."

// JobsNote returns JobMessagesNote when a run wrote a message.
func JobsNote(runs []JobRun) string {
	for _, r := range runs {
		for _, e := range r.Logs {
			if strings.HasPrefix(e.Message, "not sent from preview: to ") || strings.HasPrefix(e.Message, "not sent from preview: WhatsApp") {
				return JobMessagesNote
			}
		}
	}
	return ""
}

// TryScheduledJobs runs every job of the preview's definition once, in the
// order listed, as their schedules would on live. It takes no job name:
// the jobs are whatever the saved definition lists.
func (p *Platform) TryScheduledJobs(ctx context.Context, app string) ([]JobRun, error) {
	if _, err := p.Info(app); err != nil {
		return nil, err
	}
	st, err := p.loadStage(app, Preview)
	if err != nil || st == nil {
		return nil, errors.New("preview has no version yet: call apply_change first")
	}
	if len(st.def.Jobs) == 0 {
		return nil, errors.New("the app's definition lists no scheduled jobs")
	}
	out := make([]JobRun, 0, len(st.def.Jobs))
	lastID := func() int64 {
		if ev, _ := p.Logs(app, applog.Filter{Stage: Preview, Limit: 1}); len(ev) > 0 {
			return ev[0].ID
		}
		return 0
	}
	for _, j := range st.def.Jobs {
		var res TestResponse
		before := lastID()
		rows, err := p.recordTestRows(ctx, app, "try_scheduled_jobs", func() (err error) { res, err = p.testJob(ctx, app, Preview, j.Name); return err })
		if err != nil {
			return out, err
		}
		// The emails and WhatsApp messages the job wrote are logged without
		// its request id: add them, as sent, to its logs.
		if ev, err := p.Logs(app, applog.Filter{Stage: Preview, Limit: 50}); err == nil {
			for i := len(ev) - 1; i >= 0; i-- {
				e := ev[i]
				if e.ID > before && e.RequestID == "" && strings.HasPrefix(e.Message, "not sent from preview:") {
					res.Logs = append(res.Logs, e)
				}
			}
		}
		res.TestRows, res.TestRowsNote = rows, TestRowsNote(rows)
		schedule := "every " + j.Every
		if j.DailyAt != "" {
			tz := j.Timezone
			if tz == "" {
				tz = "Asia/Dubai"
			}
			schedule = "daily at " + j.DailyAt + " " + tz
		}
		out = append(out, JobRun{Job: j.Name, Schedule: schedule, TestResponse: res})
	}
	return out, nil
}

// testJob runs one job on preview, as the scheduler would on live.
func (p *Platform) testJob(ctx context.Context, app, stage, name string) (TestResponse, error) {
	if stage != Preview {
		return TestResponse{}, errors.New("jobs can only be run by hand on preview; live runs them on their schedule")
	}
	st, err := p.loadStage(app, Preview)
	if err != nil || st == nil {
		return TestResponse{}, errors.New("preview has no version yet: call apply_change first")
	}
	for _, j := range st.def.Jobs {
		if j.Name != name {
			continue
		}
		rid := newRequestID()
		out := TestResponse{Status: http.StatusOK, ContentType: "text/plain; charset=utf-8", RequestID: rid}
		text, err := p.runJob(ctx, st, j, time.Now(), rid)
		if err != nil {
			out.Status, text = http.StatusInternalServerError, err.Error()
		}
		out.Body = text
		out.Logs = []applog.Event{}
		if l, err := p.log(app); err == nil {
			if events, err := l.Query(applog.Filter{RequestID: rid, Limit: 50}); err == nil {
				p.localTimes(app, events)
				out.Logs = events
			}
		}
		return out, nil
	}
	return TestResponse{}, fmt.Errorf("preview has no job %q", name)
}
