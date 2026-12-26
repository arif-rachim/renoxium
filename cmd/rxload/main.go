// Command rxload seeds a data directory with many live apps and load-tests a
// local Renoxium server. Never point it at production. Results and the exact
// steps are in docs/loadtest-2026-12-24.md.
//
//	rxload seed -data DIR -n 1000      live apps, owners and WhatsApp numbers
//	rxload fakes                       Meta Graph API and Anthropic stand-ins on :9090
//	rxload http -c 50 -d 60s           visitors over every app's home page
//	rxload wa -rate 100 -d 30s         signed WhatsApp webhook deliveries
//	rxload token DIR N > tokens.txt    MCP access tokens for the first N owners
//	rxload build -n 30 -k 3            N agents saving edit_app changes at once
package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/arif-rachim/renoxium/examples"
	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

func main() {
	sandbox.ServeWorkerIfRequested()
	switch os.Args[1] {
	case "seed":
		seed(os.Args[2:])
	case "http":
		httpLoad(os.Args[2:])
	case "wa":
		waLoad(os.Args[2:])
	case "token":
		token(os.Args[2:])
	case "build":
		build(os.Args[2:])
	case "fakes":
		fakes(os.Args[2:])
	}
}

func seed(args []string) {
	fs := flag.NewFlagSet("seed", flag.ExitOnError)
	data := fs.String("data", "/tmp/rxdata", "")
	n := fs.Int("n", 1000, "")
	from := fs.Int("from", 0, "")
	fs.Parse(args)
	os.MkdirAll(*data, 0o700)
	// The server seals WhatsApp tokens with preview.key: make it now so the
	// tokens stored here open there.
	keyPath := filepath.Join(*data, "preview.key")
	key, err := os.ReadFile(keyPath)
	if err != nil || len(key) != 32 {
		key = make([]byte, 32)
		rand.Read(key)
		must(os.WriteFile(keyPath, key, 0o600))
	}
	pool, err := sandbox.NewPool(sandbox.PoolConfig{Workers: 4})
	must(err)
	acc, err := accounts.Open(filepath.Join(*data, "accounts.db"))
	must(err)
	p, err := platform.New(platform.Config{DataDir: *data, AppsDomain: "localhost", PublicScheme: "http", PublicPort: ":8080",
		OwnerPlan: acc.OwnerPlan, PreviewKey: key}, pool)
	must(err)
	gallery := examples.Gallery()
	var durs []time.Duration
	f, _ := os.OpenFile(filepath.Join(*data, "apps.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	for i := *from; i < *from+*n; i++ {
		u, err := acc.CreateUser(fmt.Sprintf("owner%04d@load.test", i), "load-test-password-123")
		must(err)
		ex := gallery[i%len(gallery)].Name
		name := fmt.Sprintf("shop%04d", i)
		t0 := time.Now()
		info, res, err := p.CreateFromExample(context.Background(), u.ID, name, ex)
		must(err)
		if !res.OK {
			panic(fmt.Sprint(name, res.Problems))
		}
		d := time.Since(t0)
		durs = append(durs, d)
		must(p.SetAppKind(name, "shop"))
		_, err = p.Publish(name, info.PreviewVersion)
		must(err)
		must(p.UpsertWhatsAppAccount(platform.WAAccount{TenantID: u.ID, WABAID: fmt.Sprintf("waba%04d", i),
			PhoneNumberID: fmt.Sprintf("pn%04d", i), DisplayNumber: fmt.Sprintf("97150%07d", i)}, "fake-token"))
		a, ok, err := p.WhatsAppAccountByNumber(fmt.Sprintf("pn%04d", i))
		must(err)
		if ok {
			must(p.SetWhatsAppAgentEnabled(u.ID, a.ID, true))
		}
		must(p.SaveAgentProfile(platform.AgentProfile{TenantID: u.ID, BusinessName: name, Tone: "friendly", Rules: "Answer briefly.",
			Languages: "en,ar", Fallback: "Our team will reply soon."}))
		_, err = p.SaveKnowledge(u.ID, platform.KnowledgeEntry{Title: "Hours", Body: "Open 9am to 10pm daily. Delivery all over Dubai, AED 15."})
		must(err)
		fmt.Fprintf(f, "%s %s\n", name, ex)
		if i%50 == 0 {
			fmt.Printf("%d apps, last create %v (%s)\n", i, d.Round(time.Millisecond), ex)
		}
	}
	sort.Slice(durs, func(i, j int) bool { return durs[i] < durs[j] })
	fmt.Printf("create_app+apply: p50 %v p95 %v max %v\n", durs[len(durs)/2], durs[len(durs)*95/100], durs[len(durs)-1])
	p.Close()
	pool.Close()
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

type stats struct {
	mu    sync.Mutex
	lat   []time.Duration
	codes map[int]int
	bytes int64
	errs  int64
}

func (s *stats) add(d time.Duration, code int, n int64) {
	s.mu.Lock()
	s.lat = append(s.lat, d)
	s.codes[code]++
	s.bytes += n
	s.mu.Unlock()
}

func (s *stats) report(label string, wall time.Duration) {
	sort.Slice(s.lat, func(i, j int) bool { return s.lat[i] < s.lat[j] })
	n := len(s.lat)
	if n == 0 {
		fmt.Println(label, "no requests", "errors", s.errs)
		return
	}
	q := func(f float64) time.Duration { return s.lat[min(n-1, int(float64(n)*f))].Round(time.Millisecond) }
	fmt.Printf("%s: %d req in %v = %.0f req/s, p50 %v p95 %v p99 %v max %v, codes %v, net errors %d, %.1f MB = %.1f Mbit/s\n",
		label, n, wall.Round(time.Second), float64(n)/wall.Seconds(), q(.5), q(.95), q(.99), s.lat[n-1].Round(time.Millisecond),
		s.codes, s.errs, float64(s.bytes)/1e6, float64(s.bytes)*8/1e6/wall.Seconds())
}

func readApps(data string) []string {
	b, err := os.ReadFile(filepath.Join(data, "apps.txt"))
	must(err)
	var apps []string
	for _, l := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		apps = append(apps, string(bytes.Fields(l)[0]))
	}
	return apps
}

func client(conc int) *http.Client {
	return &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: conc, MaxIdleConns: conc,
		DialContext: (&net.Dialer{}).DialContext, DisableCompression: false}}
}

// httpLoad: concurrent visitors over all apps' pages, for a duration.
func httpLoad(args []string) {
	fs := flag.NewFlagSet("http", flag.ExitOnError)
	data := fs.String("data", "/tmp/rxdata", "")
	addr := fs.String("addr", "127.0.0.1:8080", "")
	conc := fs.Int("c", 50, "")
	dur := fs.Duration("d", 30*time.Second, "")
	paths := fs.String("paths", "/", "comma separated")
	napps := fs.Int("apps", 0, "use only the first n apps")
	fs.Parse(args)
	apps := readApps(*data)
	if *napps > 0 {
		apps = apps[:*napps]
	}
	ps := bytes.Split([]byte(*paths), []byte(","))
	cl := client(*conc)
	st := &stats{codes: map[int]int{}}
	var ctr atomic.Int64
	end := time.Now().Add(*dur)
	t0 := time.Now()
	var wg sync.WaitGroup
	for w := 0; w < *conc; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(end) {
				i := ctr.Add(1)
				app := apps[int(i)%len(apps)]
				path := string(ps[int(i/int64(len(apps)))%len(ps)])
				req, _ := http.NewRequest("GET", "http://"+*addr+path, nil)
				req.Host = app + ".localhost:8080"
				req.Header.Set("Accept-Encoding", "gzip")
				s := time.Now()
				resp, err := cl.Do(req)
				if err != nil {
					atomic.AddInt64(&st.errs, 1)
					continue
				}
				nb, _ := io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				st.add(time.Since(s), resp.StatusCode, nb)
			}
		}()
	}
	wg.Wait()
	st.report(fmt.Sprintf("http c=%d apps=%d paths=%s", *conc, len(apps), *paths), time.Since(t0))
}

// waLoad: signed WhatsApp webhook deliveries at a fixed rate, one new
// customer message each, spread over all tenants' numbers.
func waLoad(args []string) {
	fs := flag.NewFlagSet("wa", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "")
	rate := fs.Int("rate", 50, "messages per second")
	dur := fs.Duration("d", 30*time.Second, "")
	tenants := fs.Int("tenants", 1000, "")
	secret := fs.String("secret", "load-secret", "")
	fs.Parse(args)
	cl := client(200)
	st := &stats{codes: map[int]int{}}
	tick := time.NewTicker(time.Second / time.Duration(*rate))
	end := time.Now().Add(*dur)
	t0 := time.Now()
	var wg sync.WaitGroup
	i := int(time.Now().Unix()%100000) * 10000
	for time.Now().Before(end) {
		<-tick.C
		i++
		n := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			t := n % *tenants
			body, _ := json.Marshal(map[string]any{"object": "whatsapp_business_account", "entry": []any{map[string]any{
				"id": fmt.Sprintf("waba%04d", t), "changes": []any{map[string]any{"field": "messages", "value": map[string]any{
					"messaging_product": "whatsapp", "metadata": map[string]any{"phone_number_id": fmt.Sprintf("pn%04d", t)},
					"contacts": []any{map[string]any{"wa_id": fmt.Sprintf("9715%08d", n), "profile": map[string]any{"name": "Load"}}},
					"messages": []any{map[string]any{"from": fmt.Sprintf("9715%08d", n), "id": fmt.Sprintf("wamid.load%09d", n),
						"timestamp": fmt.Sprint(time.Now().Unix()), "type": "text", "text": map[string]any{"body": "Hi, what are your opening hours and do you deliver to Marina?"}}},
				}}}}}})
			mac := hmac.New(sha256.New, []byte(*secret))
			mac.Write(body)
			req, _ := http.NewRequest("POST", "http://"+*addr+"/whatsapp/webhook", bytes.NewReader(body))
			req.Host = "localhost:8080"
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
			s := time.Now()
			resp, err := cl.Do(req)
			if err != nil {
				atomic.AddInt64(&st.errs, 1)
				return
			}
			nb, _ := io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			st.add(time.Since(s), resp.StatusCode, nb)
		}()
	}
	wg.Wait()
	st.report(fmt.Sprintf("whatsapp webhook rate=%d/s", *rate), time.Since(t0))
}

// fakes: a stand-in for Meta's Graph API and Anthropic's Messages API.
func fakes(args []string) {
	fs := flag.NewFlagSet("fakes", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:9090", "")
	llmDelay := fs.Duration("llm-delay", 2*time.Second, "")
	fs.Parse(args)
	var llmCalls, sends atomic.Int64
	var ids atomic.Int64
	ids.Store(time.Now().UnixNano()) // ids stay unique across restarts of the stand-in
	go func() {
		for range time.Tick(5 * time.Second) {
			fmt.Printf("%s llm_calls=%d whatsapp_sends=%d\n", time.Now().Format("15:04:05"), llmCalls.Load(), sends.Load())
		}
	}()
	http.ListenAndServe(*addr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/messages" {
			llmCalls.Add(1)
			time.Sleep(*llmDelay)
			fmt.Fprintf(w, `{"id":"msg_%d","type":"message","role":"assistant","model":"claude-haiku-5-5","content":[{"type":"text","text":"We are open 9am to 10pm every day and yes, we deliver to Dubai Marina."}],"stop_reason":"end_turn","stop_sequence":null,"usage":{"input_tokens":3000,"output_tokens":30,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}`, ids.Add(1))
			return
		}
		sends.Add(1)
		fmt.Fprintf(w, `{"messaging_product":"whatsapp","contacts":[{"input":"x","wa_id":"x"}],"messages":[{"id":"wamid.out%d"}]}`, ids.Add(1))
	}))
}

// token prints an MCP access token for each of the first n owners.
func token(args []string) {
	data := args[0]
	var n int
	fmt.Sscan(args[1], &n)
	acc, err := accounts.Open(filepath.Join(data, "accounts.db"))
	must(err)
	c, err := acc.RegisterClient("load", []string{"http://127.0.0.1/cb"})
	must(err)
	verifier := "load-test-verifier-load-test-verifier-load-test"
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	for i := 0; i < n; i++ {
		u, err := acc.UserByEmail(fmt.Sprintf("owner%04d@load.test", i))
		must(err)
		code, err := acc.CreateCode(c.ID, u.ID, "http://127.0.0.1/cb", challenge, "apps")
		must(err)
		t, err := acc.ExchangeCode(code, c.ID, "http://127.0.0.1/cb", verifier)
		must(err)
		fmt.Printf("shop%04d %s\n", i, t.AccessToken)
	}
}

// build: n agents at once, each saving k small edits to its own app.
func build(args []string) {
	fs := flag.NewFlagSet("build", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "")
	tokens := fs.String("tokens", "/tmp/tokens.txt", "")
	n := fs.Int("n", 10, "")
	k := fs.Int("k", 3, "")
	fs.Parse(args)
	b, err := os.ReadFile(*tokens)
	must(err)
	lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
	cl := &http.Client{Timeout: 10 * time.Minute}
	st := &stats{codes: map[int]int{}}
	t0 := time.Now()
	target := fmt.Sprintf("templates.load%d", time.Now().Unix())
	var wg sync.WaitGroup
	for a := 0; a < *n; a++ {
		f := bytes.Fields(lines[a])
		app, tok := string(f[0]), string(f[1])
		wg.Add(1)
		go func() {
			defer wg.Done()
			version, old := 0, ""
			for j := 0; j < *k; j++ {
				if version == 0 {
					body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_app","arguments":{"app":%q}}}`, app)
					out := mcpCall(cl, *addr, tok, body)
					var r struct {
						PreviewVersion int `json:"preview_version"`
					}
					json.Unmarshal(out, &r)
					version = r.PreviewVersion
					old = ""
				}
				marker := fmt.Sprintf("/* load %d %d */", time.Now().UnixNano(), j)
				edit := map[string]any{"target": target, "old_text": old, "new_text": marker}
				args, _ := json.Marshal(map[string]any{"app": app, "base_version": version, "edits": []any{edit}})
				body := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"edit_app","arguments":%s}}`, args)
				s := time.Now()
				out := mcpCall(cl, *addr, tok, body)
				d := time.Since(s)
				var r struct {
					Version int `json:"version"`
				}
				json.Unmarshal(out, &r)
				code := 200
				if r.Version == 0 {
					code = 500
					fmt.Println(app, "edit failed:", string(out[:min(300, len(out))]))
					version = 0
				} else {
					version, old = r.Version, marker
				}
				st.add(d, code, 0)
			}
		}()
	}
	wg.Wait()
	st.report(fmt.Sprintf("edit_app %d agents x %d edits", *n, *k), time.Since(t0))
}

func mcpCall(cl *http.Client, addr, tok, body string) []byte {
	req, _ := http.NewRequest("POST", "http://"+addr+"/mcp", bytes.NewReader([]byte(body)))
	req.Host = "localhost:8080"
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := cl.Do(req)
	if err != nil {
		return []byte(err.Error())
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var env struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if json.Unmarshal(b, &env) == nil && len(env.Result.Content) > 0 {
		return []byte(env.Result.Content[0].Text)
	}
	return b
}
