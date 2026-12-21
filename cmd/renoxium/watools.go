package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/llm"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/platform/waeval"
)

// waReplayCommand posts a webhook fixture (internal/whatsapp/testdata) to a
// server, signed like Meta signs it, to try the webhook and the agent by
// hand. The app secret is read from an environment variable and never
// printed.
func waReplayCommand(args []string, out io.Writer) int {
	fs := flag.NewFlagSet("wa-replay", flag.ContinueOnError)
	fs.SetOutput(out)
	base := fs.String("url", "http://localhost:8080", "the server's address")
	secretEnv := fs.String("secret-env", "WHATSAPP_APP_SECRET", "the environment variable holding the Meta app secret")
	number := fs.String("phone-number-id", os.Getenv("WHATSAPP_PHONE_NUMBER_ID"), "replaces {{phone_number_id}}")
	from := fs.String("from", "971500000001", "replaces {{from}}: the customer's number, digits only")
	display := fs.String("display", "", "replaces {{display}}: the business number's digits")
	waba := fs.String("waba", os.Getenv("WHATSAPP_WABA_ID"), "replaces {{waba}}")
	sameID := fs.Bool("same-id", false, "keep {{wamid}} the same on every run (to test deduplication)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(out, "usage: renoxium wa-replay [-url http://localhost:8080] [-secret-env WHATSAPP_APP_SECRET] FIXTURE.json")
		return 2
	}
	secret := os.Getenv(*secretEnv)
	if secret == "" {
		fmt.Fprintf(out, "%s is not set\n", *secretEnv)
		return 2
	}
	raw, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	wamid := "wamid.replay"
	if !*sameID {
		b := make([]byte, 8)
		rand.Read(b)
		wamid = "wamid.replay" + hex.EncodeToString(b)
	}
	payload := []byte(strings.NewReplacer("{{now}}", strconv.FormatInt(time.Now().Unix(), 10), "{{wamid}}", wamid,
		"{{phone_number_id}}", *number, "{{from}}", *from, "{{display}}", *display, "{{waba}}", *waba).Replace(string(raw)))
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(*base, "/")+"/whatsapp/webhook", bytes.NewReader(payload))
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintln(out, "FAILED:", err)
		return 1
	}
	resp.Body.Close()
	fmt.Fprintf(out, "%d %s (message ID %s)\n", resp.StatusCode, http.StatusText(resp.StatusCode), wamid)
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

// waEvalCommand runs the agent's answer checks (internal/platform/waeval)
// with the tenant's real profile and knowledge and the real model, sending
// nothing to WhatsApp. It exits 1 when a case fails.
func waEvalCommand(dataDir string, args []string, out io.Writer, newModel func(model string) (llm.Model, error)) int {
	fs := flag.NewFlagSet("wa-eval", flag.ContinueOnError)
	fs.SetOutput(out)
	tenant := fs.String("tenant", os.Getenv("WHATSAPP_AGENT_TENANT"), "the account whose agent is checked")
	model := fs.String("model", "", "the model; default WA_AGENT_MODEL or claude-haiku-5-5")
	casesFile := fs.String("cases", "", "a JSON file of cases instead of the built-in ones")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *tenant == "" {
		fmt.Fprintln(out, "usage: renoxium [-data DIR] wa-eval -tenant ACCOUNT_ID [-model NAME] [-cases FILE.json]")
		return 2
	}
	var custom []byte
	if *casesFile != "" {
		b, err := os.ReadFile(*casesFile)
		if err != nil {
			fmt.Fprintln(out, err)
			return 2
		}
		custom = b
	}
	cases, err := waeval.Cases(custom)
	if err != nil {
		fmt.Fprintln(out, err)
		return 2
	}
	m, err := newModel(*model)
	if err != nil {
		fmt.Fprintln(out, err)
		return 2
	}
	p, err := platform.New(platform.Config{DataDir: dataDir}, nil)
	if err != nil {
		fmt.Fprintln(out, "open the data directory:", err)
		return 1
	}
	defer p.Close()
	fmt.Fprintf(out, "checking the agent of account %s with %s, %d cases (nothing is sent to WhatsApp)\n\n", *tenant, m.Name(), len(cases))
	results := waeval.Run(context.Background(), cases, func(ctx context.Context, msg string) (string, []string, error) {
		ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		return p.AgentEvalReply(ctx, *tenant, m, msg)
	})
	if !waeval.Print(out, results) {
		return 1
	}
	return 0
}

// waReseedCommand replaces the agent's profile and knowledge with the
// ones built into this version of renoxium. The server seeds them only
// once, so this is how a changed seed reaches production.
func waReseedCommand(dataDir string, args []string, out io.Writer) int {
	fs := flag.NewFlagSet("wa-reseed", flag.ContinueOnError)
	fs.SetOutput(out)
	tenant := fs.String("tenant", os.Getenv("WHATSAPP_AGENT_TENANT"), "the account whose agent is reset")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *tenant == "" {
		fmt.Fprintln(out, "usage: renoxium [-data DIR] wa-reseed -tenant ACCOUNT_ID")
		return 2
	}
	p, err := platform.New(platform.Config{DataDir: dataDir}, nil)
	if err != nil {
		fmt.Fprintln(out, "open the data directory:", err)
		return 1
	}
	defer p.Close()
	if err := p.ResetRenoxiumAgent(*tenant); err != nil {
		fmt.Fprintln(out, "reset the agent:", err)
		return 1
	}
	k, err := p.Knowledge(*tenant)
	if err != nil {
		fmt.Fprintln(out, err)
		return 1
	}
	fmt.Fprintf(out, "the agent of account %s now has the built-in profile and %d knowledge entries; earlier edits were replaced\n", *tenant, len(k))
	return 0
}

// anthropicModel is the real model for wa-eval: the agent's settings from
// the environment, with an optional other model name.
func anthropicModel(model string) (llm.Model, error) {
	if model != "" {
		os.Setenv("WA_AGENT_MODEL", model)
	}
	return llm.NewAnthropicFromEnv()
}

// restoreCheckCommand opens a restored copy of a backup and reads every live
// app's data, to prove the backup can serve them (deploy/restore-check.sh).
func restoreCheckCommand(dataDir string, out io.Writer) int {
	p, err := platform.New(platform.Config{DataDir: dataDir}, nil)
	if err != nil {
		fmt.Fprintln(out, "open the data directory:", err)
		return 1
	}
	defer p.Close()
	r, err := p.CheckRestore()
	if err != nil {
		fmt.Fprintln(out, "read the apps:", err)
		return 1
	}
	for _, problem := range r.Problems {
		fmt.Fprintln(out, "problem:", problem)
	}
	fmt.Fprintf(out, "%d live apps read, %d rows\n", r.Apps, r.Rows)
	if len(r.Problems) > 0 {
		return 1
	}
	return 0
}
