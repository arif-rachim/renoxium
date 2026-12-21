// Package sandbox runs tenant server scripts. Scripts get no filesystem and
// no network; they see only the request and the host API passed in.
package sandbox

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// Host is everything a script can reach outside itself. Implementations are
// bound to one app stage.
type Host interface {
	Query(ctx context.Context, sql string, args []any) ([]map[string]any, error)
	Exec(ctx context.Context, sql string, args []any) (rowsAffected, lastInsertID int64, err error)
	Log(level, message string)
	// Call runs a platform function such as "payments.checkout" with a
	// JSON-like argument and returns a JSON-like result.
	Call(ctx context.Context, fn string, arg any) (any, error)
}

// Functions scripts can call through Host.Call, by JavaScript name.
var platformFunctions = map[string][]string{
	"payments": {"checkout", "get", "refund", "capture", "release", "subscribe", "subscription", "cancel_subscription"},
	"email":    {"send"},
	"notify":   {"owner"},
	"whatsapp": {"send"},
	"realtime": {"publish", "token"},
	"http":     {"fetch"},
	"files":    {"get", "delete", "url", "publish"},
}

// Request is what a script's handle(req) receives.
type Request struct {
	Method string            `json:"method"`
	Path   string            `json:"path"`
	Params map[string]string `json:"params"`
	Query  map[string]string `json:"query"`
	Form   map[string]string `json:"form"`
	// FormAll holds every value of every form field, for repeated fields
	// such as several checkboxes with one name.
	FormAll map[string][]string `json:"form_all"`
	Body    any                 `json:"body"`
	// User is the signed-in visitor, or nil.
	User *Visitor `json:"user,omitempty"`
	// Origin is the app's own address, e.g. https://shop.renoxium.app, for
	// links in emails.
	Origin string `json:"origin,omitempty"`
	// Zone is the app's IANA time zone for dates.*; DefaultZone when empty.
	// Scripts read it as dates.zone.
	Zone string `json:"zone,omitempty"`
	// Headers are the few request headers scripts may read (lower-case
	// names; see platform.scriptHeaders), never cookies or Authorization.
	Headers map[string]string `json:"headers,omitempty"`
	// APIKey is the key that called a route with auth api_key, or nil.
	APIKey *APIKey `json:"api_key,omitempty"`
	// WhatsApp is the customer the WhatsApp agent is talking to when it
	// calls one of the app's tools, or nil (a call through /mcp).
	WhatsApp *WhatsAppCaller `json:"whatsapp,omitempty"`
}

// WhatsAppCaller is the customer of a WhatsApp conversation. The platform
// sets it from the conversation, never from the model's arguments.
type WhatsAppCaller struct {
	WaID string `json:"wa_id"` // the customer's number, digits only, e.g. 971501234567
	Name string `json:"name"`  // their WhatsApp profile name, may be empty
}

// Map is the customer as scripts see it (req.whatsapp), or nil.
func (c *WhatsAppCaller) Map() map[string]any {
	if c == nil {
		return nil
	}
	return map[string]any{"wa_id": c.WaID, "name": c.Name}
}

// APIKey names the API key a request came with; the key itself never
// reaches scripts.
type APIKey struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Map is the key as scripts see it (req.api_key), or nil.
func (k *APIKey) Map() map[string]any {
	if k == nil {
		return nil
	}
	return map[string]any{"id": k.ID, "name": k.Name}
}

// Visitor is a signed-in visitor of an app.
type Visitor struct {
	ID       int64  `json:"id"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
	Name     string `json:"name"`
	Verified bool   `json:"verified"`
}

// Map is the value scripts and templates see.
func (v *Visitor) Map() map[string]any {
	if v == nil {
		return nil
	}
	return map[string]any{"id": v.ID, "email": v.Email, "phone": v.Phone, "name": v.Name, "verified": v.Verified}
}

// Response is what a script returns. Exactly one of Template, JSON, Text or
// Redirect is used, in that order of precedence.
type Response struct {
	Status   int
	Template string
	Data     any
	JSON     any
	HasJSON  bool
	Text     string
	Redirect string
	// Message, with no template, json, text or redirect, is shown to a
	// person as a simple page with a Back link (an error such as 403).
	Message string
}

// Sandbox compiles and runs scripts.
type Sandbox interface {
	// Check reports whether src compiles and defines handle.
	Check(src string) error
	// CheckLib is Check with shared library code evaluated first (see Lib);
	// with an empty src it checks only that the libraries compile, run and
	// do not define handle.
	CheckLib(lib []Lib, src string) error
	// Run calls handle(req) in src. When host is a LibHost, its libraries
	// are evaluated before src.
	Run(ctx context.Context, src string, req Request, host Host) (Response, error)
}

// ScriptError is a failure inside tenant code (as opposed to a platform fault).
type ScriptError struct{ Message string }

func (e *ScriptError) Error() string { return e.Message }

// Goja is a Sandbox backed by the goja interpreter, in-process.
type Goja struct {
	// Timeout is the wall-clock limit for one handle call.
	Timeout time.Duration
	// Watch, if set, is started for every script run with a function that
	// stops the script; it returns a function that ends the watch. Workers use
	// it to stop scripts that use too much memory.
	Watch func(interrupt func(reason string)) (stop func())

	mu       sync.Mutex
	programs map[[32]byte]*goja.Program
}

// NewGoja returns a sandbox with a 2 second timeout.
func NewGoja() *Goja {
	return &Goja{Timeout: 2 * time.Second, programs: map[[32]byte]*goja.Program{}}
}

func (g *Goja) compile(name, src string) (*goja.Program, error) {
	key := sha256.Sum256([]byte(name + "\x00" + src))
	g.mu.Lock()
	p := g.programs[key]
	g.mu.Unlock()
	if p != nil {
		return p, nil
	}
	p, err := goja.Compile(name, src, true)
	if err != nil {
		return nil, &ScriptError{Message: err.Error()}
	}
	g.mu.Lock()
	if len(g.programs) > 4096 {
		g.programs = map[[32]byte]*goja.Program{}
	}
	g.programs[key] = p
	g.mu.Unlock()
	return p, nil
}

// Check implements Sandbox.
func (g *Goja) Check(src string) error { return g.CheckLib(nil, src) }

// CheckLib implements Sandbox.
func (g *Goja) CheckLib(lib []Lib, src string) error {
	vm := goja.New()
	stop := time.AfterFunc(g.Timeout, func() { vm.Interrupt("time limit exceeded") })
	defer stop.Stop()
	if g.Watch != nil {
		defer g.Watch(func(reason string) { vm.Interrupt(reason) })()
	}
	installCrypto(vm)
	installDates(vm, "")
	if err := g.runLib(vm, lib, true); err != nil {
		return err
	}
	if src == "" {
		return nil
	}
	p, err := g.compile("script", src)
	if err != nil {
		return err
	}
	if _, err := vm.RunProgram(p); err != nil {
		return &ScriptError{Message: describe(err)}
	}
	if _, ok := goja.AssertFunction(vm.Get("handle")); !ok {
		return &ScriptError{Message: "script must define function handle(req)"}
	}
	return nil
}

// Run implements Sandbox.
func (g *Goja) Run(ctx context.Context, src string, req Request, host Host) (Response, error) {
	st := statsFrom(ctx)
	if st == nil {
		return g.run(ctx, libOf(host), src, req, host)
	}
	// In process there is no worker of its own to measure CPU in: only
	// wall time is known.
	if st.Started != nil {
		st.Started()
	}
	began := time.Now()
	resp, err := g.run(ctx, libOf(host), src, req, host)
	st.Wall = time.Since(began)
	var se *ScriptError
	if errors.As(err, &se) {
		st.Stopped = stopReason(se.Message)
	}
	return resp, err
}

func (g *Goja) run(ctx context.Context, lib []Lib, src string, req Request, host Host) (Response, error) {
	p, err := g.compile("script", src)
	if err != nil {
		return Response{}, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	vm := goja.New()
	vm.SetMaxCallStackSize(256)
	// The time limit pauses while a slow host call (http.fetch) waits.
	limit := newBudget(g.Timeout, func() { vm.Interrupt("time limit exceeded"); cancel() })
	defer limit.stop()
	stop := context.AfterFunc(ctx, func() { vm.Interrupt("time limit exceeded") })
	defer stop()
	if g.Watch != nil {
		defer g.Watch(func(reason string) { vm.Interrupt(reason) })()
	}

	throw := func(err error) { panic(vm.NewGoError(err)) }
	db := vm.NewObject()
	db.Set("query", func(call goja.FunctionCall) goja.Value {
		rows, err := host.Query(ctx, call.Argument(0).String(), exportArgs(call))
		if err != nil {
			throw(err)
		}
		return vm.ToValue(rows)
	})
	db.Set("exec", func(call goja.FunctionCall) goja.Value {
		affected, lastID, err := host.Exec(ctx, call.Argument(0).String(), exportArgs(call))
		if err != nil {
			throw(err)
		}
		return vm.ToValue(map[string]any{"rowsAffected": affected, "lastInsertId": lastID})
	})
	vm.Set("db", db)

	for obj, fns := range platformFunctions {
		o := vm.NewObject()
		for _, fn := range fns {
			name := obj + "." + fn
			o.Set(fn, func(call goja.FunctionCall) goja.Value {
				if SlowFunctions[name] {
					limit.pause()
					defer limit.resume()
				}
				out, err := host.Call(ctx, name, call.Argument(0).Export())
				if err != nil {
					throw(err)
				}
				return vm.ToValue(out)
			})
		}
		vm.Set(obj, o)
	}

	console := vm.NewObject()
	for _, level := range []string{"log", "info", "warn", "error"} {
		lvl := level
		if lvl == "log" {
			lvl = "info"
		}
		console.Set(level, func(call goja.FunctionCall) goja.Value {
			parts := make([]string, len(call.Arguments))
			for i, a := range call.Arguments {
				parts[i] = a.String()
			}
			host.Log(lvl, strings.Join(parts, " "))
			return goja.Undefined()
		})
	}
	vm.Set("console", console)
	installCrypto(vm)
	installDates(vm, req.Zone)

	if err := g.runLib(vm, lib, false); err != nil {
		return Response{}, err
	}
	if _, err := vm.RunProgram(p); err != nil {
		return Response{}, &ScriptError{Message: describe(err)}
	}
	handle, ok := goja.AssertFunction(vm.Get("handle"))
	if !ok {
		return Response{}, &ScriptError{Message: "script must define function handle(req)"}
	}
	val, err := handle(goja.Undefined(), vm.ToValue(map[string]any{
		"method": req.Method, "path": req.Path, "params": strMap(req.Params),
		"query": strMap(req.Query), "form": strMap(req.Form), "formAll": strSliceMap(req.FormAll), "body": req.Body,
		"user": req.User.Map(), "origin": req.Origin, "headers": strMap(req.Headers), "api_key": req.APIKey.Map(), "whatsapp": req.WhatsApp.Map(),
	}))
	if err != nil {
		return Response{}, &ScriptError{Message: describe(err)}
	}
	return toResponse(val)
}

func exportArgs(call goja.FunctionCall) []any {
	if len(call.Arguments) < 2 {
		return nil
	}
	args := make([]any, 0, len(call.Arguments)-1)
	for _, a := range call.Arguments[1:] {
		args = append(args, a.Export())
	}
	return args
}

func strMap(m map[string]string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func strSliceMap(m map[string][]string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		vals := make([]any, len(v))
		for i, s := range v {
			vals[i] = s
		}
		out[k] = vals
	}
	return out
}

func toResponse(val goja.Value) (Response, error) {
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return Response{}, &ScriptError{Message: "handle(req) returned nothing; return {template, data}, {json}, {text}, {redirect} or {status, message}"}
	}
	m, ok := val.Export().(map[string]any)
	if !ok {
		return Response{}, &ScriptError{Message: "handle(req) must return an object: {template, data}, {json}, {text}, {redirect} or {status, message}"}
	}
	var r Response
	switch s := m["status"].(type) {
	case int64:
		r.Status = int(s)
	case float64:
		r.Status = int(s)
	}
	r.Template, _ = m["template"].(string)
	r.Data = m["data"]
	r.JSON, r.HasJSON = m["json"]
	r.Text, _ = m["text"].(string)
	r.Redirect, _ = m["redirect"].(string)
	r.Message, _ = m["message"].(string)
	_, hasText := m["text"]
	if r.Template == "" && !r.HasJSON && !hasText && r.Redirect == "" && r.Message == "" {
		return Response{}, &ScriptError{Message: "handle(req) returned an object without template, json, text, redirect or message"}
	}
	return r, nil
}

// describe turns a goja error into a message with a script stack trace.
func describe(err error) string {
	var ex *goja.Exception
	if errors.As(err, &ex) {
		return ex.String()
	}
	var in *goja.InterruptedError
	if errors.As(err, &in) {
		return fmt.Sprintf("script stopped: %v", in.Value())
	}
	return err.Error()
}
