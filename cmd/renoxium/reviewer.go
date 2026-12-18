package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/arif-rachim/renoxium/examples"
	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/appdef"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/sandbox"
)

// reviewerCommand prepares an account for a directory's reviewers (ChatGPT,
// Claude, Muse): confirmed, a member by grant so every tool works, signing
// in with an email and password (no codes, links or MFA), with a new
// password printed once. It has a shop (store-uae) and a work app
// (clinic-queue-uae), each live and with a newer version on its preview, so
// every tool has something to act on. Running it again gives a new
// password, which disconnects the assistants signed in to the account, and
// adds whichever of the two apps is missing.
func reviewerCommand(dataDir, appsDomain string, args []string) int {
	if len(args) < 1 || len(args) > 3 {
		fmt.Fprintln(os.Stderr, "usage: renoxium -data DIR -apps-domain DOMAIN reviewer EMAIL [SHOP_APP [WORK_APP]]\n"+
			"  creates or resets a reviewer account (member by grant, confirmed, password sign-in) and adds what is missing of:\n"+
			"  the store-uae example as SHOP_APP (default reviewer-shop) and clinic-queue-uae as WORK_APP (default reviewer-clinic),\n"+
			"  each published, with a newer version on its preview")
		return 2
	}
	email, shop, work := strings.ToLower(strings.TrimSpace(args[0])), "reviewer-shop", "reviewer-clinic"
	if len(args) >= 2 {
		shop = args[1]
	}
	if len(args) == 3 {
		work = args[2]
	}
	acc, err := accounts.Open(filepath.Join(dataDir, "accounts.db"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer acc.Close()
	password := randomPassword()
	u, err := acc.UserByEmail(email)
	switch {
	case err == nil:
		tok, terr := acc.CreateEmailToken(u.ID, "reset")
		if terr == nil {
			_, terr = acc.ResetPassword(tok, password)
		}
		if terr != nil {
			fmt.Fprintln(os.Stderr, "reset password:", terr)
			return 1
		}
	default:
		if u, err = acc.CreateUser(email, password); err != nil {
			fmt.Fprintln(os.Stderr, "create account:", err)
			return 1
		}
	}
	if !u.Verified {
		if tok, err := acc.CreateEmailToken(u.ID, "verify"); err == nil {
			acc.VerifyEmail(tok)
		}
	}
	if u.FirstName == "" { // so signing in goes straight on, without the name step
		if _, err := acc.SetName(u.ID, "App", "Reviewer"); err != nil {
			fmt.Fprintln(os.Stderr, "name:", err)
			return 1
		}
	}
	if err := acc.GrantPlan(u.ID, accounts.PlanMember); err != nil {
		fmt.Fprintln(os.Stderr, "plan:", err)
		return 1
	}

	p, err := platform.New(platform.Config{DataDir: dataDir, AppsDomain: appsDomain, PublicScheme: "https"}, sandbox.NewGoja())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer p.Close()
	apps, err := p.Apps(u.ID)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	has := map[string]bool{}
	for _, a := range apps {
		has[a.App] = true
	}
	for _, want := range []struct{ app, example, kind string }{{shop, "store-uae", platform.KindShop}, {work, "clinic-queue-uae", platform.KindWork}} {
		if has[want.app] {
			continue
		}
		if err := publishExample(p, u.ID, want.app, want.example, want.kind); err != nil {
			fmt.Fprintf(os.Stderr, "%s (%s): %v\n", want.app, want.example, err)
			return 1
		}
	}
	apps, _ = p.Apps(u.ID)
	fmt.Printf("Reviewer account ready (member by grant, email confirmed, password sign-in)\n  email:    %s\n  password: %s\n", u.Email, password)
	for _, a := range apps {
		fmt.Printf("  app:      %s  live v%d %s  preview v%d\n", a.App, a.LiveVersion, a.LiveURL, a.PreviewVersion)
	}
	fmt.Println("The password is shown only now; run the command again for a new one (that disconnects the assistants signed in to it).")
	return 0
}

// publishExample creates app from an example, publishes it as a shop or a
// work app, and applies the example again so the preview is one version
// ahead of the live site, as it is while an owner works on a change.
func publishExample(p *platform.Platform, owner, app, example, kind string) error {
	ex, ok := examples.Get(example)
	if !ok {
		return fmt.Errorf("no example %q", example)
	}
	def, problems := appdef.Parse(ex.JSON)
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	if _, err := p.CreateApp(owner, app); err != nil {
		return err
	}
	res, err := p.ApplyChange(context.Background(), app, def)
	if err != nil {
		return err
	}
	if !res.OK {
		return errors.New(strings.Join(res.Problems, "; "))
	}
	if err := p.SetAppKind(app, kind); err != nil {
		return err
	}
	if _, err := p.Publish(app, 0); err != nil {
		return err
	}
	res, err = p.ApplyChange(context.Background(), app, def)
	if err == nil && !res.OK {
		err = errors.New(strings.Join(res.Problems, "; "))
	}
	return err
}

func randomPassword() string {
	b := make([]byte, 15)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
