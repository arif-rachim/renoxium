package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"github.com/arif-rachim/renoxium/internal/accounts"
	"github.com/arif-rachim/renoxium/internal/email"
	"github.com/arif-rachim/renoxium/internal/platform"
	"github.com/arif-rachim/renoxium/internal/whatsapp"
)

// seedWhatsAppAgent connects Renoxium's own number to the WhatsApp agent as
// tenant WHATSAPP_AGENT_TENANT (a Renoxium account ID). Nothing happens when
// that variable or WHATSAPP_TOKEN is empty. The token is never logged.
func seedWhatsAppAgent(p *platform.Platform) error {
	tenant, token := strings.TrimSpace(os.Getenv("WHATSAPP_AGENT_TENANT")), os.Getenv("WHATSAPP_TOKEN")
	if tenant == "" || token == "" {
		return nil
	}
	number := strings.TrimSpace(os.Getenv("WHATSAPP_AGENT_PHONE_NUMBER_ID"))
	if number == "" {
		number = strings.TrimSpace(os.Getenv("WHATSAPP_PHONE_NUMBER_ID"))
	}
	if number == "" {
		return fmt.Errorf("WHATSAPP_AGENT_TENANT is set but neither WHATSAPP_AGENT_PHONE_NUMBER_ID nor WHATSAPP_PHONE_NUMBER_ID is")
	}
	if err := p.UpsertWhatsAppAccount(platform.WAAccount{TenantID: tenant, WABAID: os.Getenv("WHATSAPP_WABA_ID"), PhoneNumberID: number,
		DisplayNumber: os.Getenv("RENOXIUM_WHATSAPP")}, token); err != nil {
		return err
	}
	slog.Info("whatsapp agent account", "tenant", tenant, "phone_number_id", number)
	seeded, err := p.SeedRenoxiumAgent(tenant)
	if err != nil {
		return fmt.Errorf("seed the agent's profile: %w", err)
	}
	if seeded {
		slog.Info("whatsapp agent profile and knowledge seeded", "tenant", tenant)
	}
	return nil
}

// whatsappFromEnv builds the WhatsApp sender from WHATSAPP_* variables, or
// returns nil when the three required ones are not all set.
func whatsappFromEnv() *whatsapp.CloudAPI {
	token, number, tmpl := os.Getenv("WHATSAPP_TOKEN"), os.Getenv("WHATSAPP_PHONE_NUMBER_ID"), os.Getenv("WHATSAPP_OTP_TEMPLATE")
	if token == "" || number == "" || tmpl == "" {
		return nil
	}
	lang := os.Getenv("WHATSAPP_OTP_LANGUAGE")
	if lang == "" {
		lang = os.Getenv("WHATSAPP_TEMPLATE_LANGUAGE") // older name
	}
	if lang == "" {
		lang = "en"
	}
	return &whatsapp.CloudAPI{Token: token, PhoneNumberID: number, WABAID: os.Getenv("WHATSAPP_WABA_ID"), Template: tmpl, Language: lang, Version: os.Getenv("WHATSAPP_API_VERSION"), BaseURL: os.Getenv("WHATSAPP_API_BASE"),
		NoticeTemplate: os.Getenv("WHATSAPP_NOTICE_TEMPLATE"), NoticeLanguage: os.Getenv("WHATSAPP_NOTICE_LANGUAGE")}
}

// whatsappTest sends one code to a number, to check the Meta setup without
// a live app.
func whatsappTest(args []string) int {
	if len(args) != 1 && (len(args) != 2 || args[1] != "notice") {
		fmt.Fprintln(os.Stderr, "usage: renoxium whatsapp-test +971501234567 [notice]")
		return 2
	}
	phone, ok := whatsapp.Normalize(args[0])
	if !ok {
		fmt.Fprintf(os.Stderr, "%q is not a phone number with a country code\n", args[0])
		return 2
	}
	wa := whatsappFromEnv()
	if wa == nil {
		fmt.Fprintln(os.Stderr, "WHATSAPP_TOKEN, WHATSAPP_PHONE_NUMBER_ID and WHATSAPP_OTP_TEMPLATE must all be set")
		return 2
	}
	version := wa.Version
	if version == "" {
		version = "v23.0 (default)"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if len(args) == 2 {
		if wa.NoticeTemplate == "" {
			fmt.Fprintln(os.Stderr, "WHATSAPP_NOTICE_TEMPLATE is not set")
			return 2
		}
		fmt.Printf("sending notice template %q from phone number ID %s, API %s, to %s\n", wa.NoticeTemplate, wa.PhoneNumberID, version, phone)
		if err := wa.SendNotice(ctx, phone, "test-shop", "New order #1: AED 100.00"); err != nil {
			fmt.Fprintln(os.Stderr, "FAILED:", err)
			return 1
		}
		fmt.Println("OK: Meta accepted the notice.")
		return 0
	}
	fmt.Printf("sending template %q, language %q, from phone number ID %s, API %s, to %s\n", wa.Template, wa.Language, wa.PhoneNumberID, version, phone)
	if err := wa.SendCode(ctx, phone, "123456"); err != nil {
		fmt.Fprintln(os.Stderr, "FAILED:", err)
		return 1
	}
	fmt.Println("OK: Meta accepted the message. The phone should receive code 123456 shortly.")
	return 0
}

// buildVersion is the git commit the binary was built from, as recorded by
// the Go toolchain when building inside a git checkout.
func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	rev, dirty := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return "unknown"
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if dirty {
		rev += "-modified"
	}
	return rev
}

// whatsAppOwnerNotify emails an account that one of its WhatsApp
// conversations needs it. Accounts without a confirmed email get nothing.
func whatsAppOwnerNotify(user func(id string) (accounts.User, error), mailer email.Sender) func(ctx context.Context, tenantID, subject, text string) {
	return func(ctx context.Context, tenantID, subject, text string) {
		u, err := user(tenantID)
		if err != nil || u.Email == "" || !u.EmailConfirmed {
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		if err := mailer.Send(ctx, email.Message{To: u.Email, Subject: subject, Text: text, Tag: "whatsapp_handover", FromName: "Renoxium"}); err != nil {
			slog.Error("whatsapp owner email", "tenant", tenantID, "err", err)
		}
	}
}

// whatsAppOnboardingFromEnv returns the Embedded Signup calls when the
// app ID, app secret and signup configuration ID are all set; nil leaves
// "Connect WhatsApp" off.
func whatsAppOnboardingFromEnv() *whatsapp.Onboarding {
	id, secret, config := strings.TrimSpace(os.Getenv("WHATSAPP_APP_ID")), os.Getenv("WHATSAPP_APP_SECRET"), strings.TrimSpace(os.Getenv("WHATSAPP_ES_CONFIG_ID"))
	if id == "" || secret == "" || config == "" {
		return nil
	}
	return &whatsapp.Onboarding{AppID: id, AppSecret: secret, BaseURL: os.Getenv("WHATSAPP_API_BASE"), Version: os.Getenv("WHATSAPP_SIGNUP_API_VERSION")}
}
