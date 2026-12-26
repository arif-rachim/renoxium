package platform

import (
	"context"
	"html/template"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// The visitor sign-in pages are the platform's own (see idhost.go): nothing
// of the app runs there. They still look like the business: its name and
// brand colour come from the row the app's definition points to (Brand),
// and they speak Arabic when the visitor came from the Arabic site.

// authLang is "ar" when the visitor came from the app's Arabic pages
// (?lang=ar on the page or in the page to return to) or their browser asks
// for Arabic, else "en".
func authLang(r *http.Request, next string) string {
	q := r.URL.Query()
	switch {
	case q.Get("lang") == "ar", r.PostFormValue("lang") == "ar", strings.Contains(next, "lang=ar"):
		return "ar"
	case q.Get("lang") == "en", r.PostFormValue("lang") == "en", strings.Contains(next, "lang=en"):
		return "en"
	}
	if al := strings.ToLower(r.Header.Get("Accept-Language")); strings.HasPrefix(al, "ar") {
		return "ar"
	}
	return "en"
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// brandOf reads the business's name and colour for the platform's pages.
// Anything missing or malformed falls back to the app's address and navy.
func (p *Platform) brandOf(ctx context.Context, st *stage, lang string) (name, color string) {
	color = "#13203a"
	b := st.def.Brand
	if b == nil {
		return "", color
	}
	cols := []string{quote(b.Name)}
	if b.NameAr != "" {
		cols = append(cols, quote(b.NameAr)+" AS name_ar")
	}
	if b.Color != "" {
		cols = append(cols, quote(b.Color)+" AS color")
	}
	rows, err := st.db.Query(ctx, "SELECT "+strings.Join(cols, ", ")+" FROM "+quote(b.Table)+" ORDER BY id LIMIT 1", nil)
	if err != nil || len(rows) == 0 {
		return "", color
	}
	name, _ = rows[0][b.Name].(string)
	if ar, _ := rows[0]["name_ar"].(string); lang == "ar" && strings.TrimSpace(ar) != "" {
		name = ar
	}
	if c, _ := rows[0]["color"].(string); hexColor.MatchString(c) {
		color = c
	}
	if r := []rune(strings.TrimSpace(name)); len(r) > 60 {
		name = string(r[:60])
	}
	return strings.TrimSpace(name), color
}

// darkVariant keeps a brand colour that would vanish on the dark theme's
// background (near black) readable: such colours become a light neutral.
func darkVariant(hex string) string {
	if luminance(hex) < 0.03 {
		return "#e7ecf4"
	}
	return hex
}

func luminance(hex string) float64 {
	v, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	if err != nil {
		return 0
	}
	lin := func(c uint64) float64 {
		x := float64(c) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(v>>16&255) + 0.7152*lin(v>>8&255) + 0.0722*lin(v&255)
}

// inkOn is the text colour that reads on a background colour: white on
// dark colours, near-black on light ones.
func inkOn(hex string) string {
	if luminance(hex) > 0.4 {
		return "#111827"
	}
	return "#ffffff"
}

// authText is every word of the sign-in pages, English then Arabic.
var authText = map[string][2]string{
	"sign_in":         {"Sign in", "تسجيل الدخول"},
	"email":           {"Email", "البريد الإلكتروني"},
	"password":        {"Password", "كلمة المرور"},
	"forgot_q":        {"Forgot your password?", "نسيت كلمة المرور؟"},
	"new_here":        {"New here?", "جديد هنا؟"},
	"create_account":  {"Create an account", "إنشاء حساب"},
	"create_btn":      {"Create account", "إنشاء الحساب"},
	"or":              {"or", "أو"},
	"with_whatsapp":   {"Sign in with WhatsApp", "الدخول عبر واتساب"},
	"with_email":      {"Use email and password", "استخدم البريد الإلكتروني وكلمة المرور"},
	"wa_intro":        {"We send a 6-digit code to your WhatsApp. No password needed.", "نرسل رمزًا من 6 أرقام إلى واتساب. لا حاجة إلى كلمة مرور."},
	"wa_number":       {"WhatsApp number", "رقم واتساب"},
	"send_code":       {"Send code", "إرسال الرمز"},
	"enter_code":      {"Enter the code", "أدخل الرمز"},
	"code_sent":       {"We sent a code to %s on WhatsApp. It works for 10 minutes.", "أرسلنا رمزًا إلى %s عبر واتساب. صالح لمدة 10 دقائق."},
	"code_preview":    {"Preview: no WhatsApp message is sent to %s. Ask your assistant for the code: it is in the app's logs. It works for 10 minutes.", "معاينة: لا تُرسل رسالة واتساب إلى %s. اطلب الرمز من مساعدك: إنه في سجلات التطبيق. صالح لمدة 10 دقائق."},
	"code":            {"Code", "الرمز"},
	"your_name_first": {"Your name (first time only)", "اسمك (أول مرة فقط)"},
	"new_code":        {"Send a new code", "إرسال رمز جديد"},
	"name":            {"Name", "الاسم"},
	"pw_new":          {"Password (at least 10 characters)", "كلمة المرور (10 أحرف على الأقل)"},
	"have_account":    {"Already have an account?", "لديك حساب؟"},
	"forgot_title":    {"Forgot your password?", "نسيت كلمة المرور؟"},
	"forgot_intro":    {"Enter your email and we will send you a link to choose a new one.", "أدخل بريدك الإلكتروني وسنرسل لك رابطًا لاختيار كلمة مرور جديدة."},
	"send_link":       {"Send me a link", "أرسل لي الرابط"},
	"back_sign_in":    {"Back to sign in", "العودة إلى تسجيل الدخول"},
	"new_password":    {"Choose a new password", "اختر كلمة مرور جديدة"},
	"pw_new_field":    {"New password (at least 10 characters)", "كلمة المرور الجديدة (10 أحرف على الأقل)"},
	"save_sign_in":    {"Save and sign in", "حفظ وتسجيل الدخول"},
	"sign_out_q":      {"Sign out?", "تسجيل الخروج؟"},
	"sign_out":        {"Sign out", "تسجيل الخروج"},
	"continue":        {"Continue", "متابعة"},
	"back_to":         {"Back to", "العودة إلى"},
	"secured":         {"Secure sign-in by Renoxium. %s never sees your password.", "تسجيل دخول آمن عبر Renoxium. لا يرى %s كلمة المرور الخاصة بك."},
	"this_site":       {"This site", "هذا الموقع"},
	"show":            {"Show", "إظهار"},
	"signin_title":    {"Sign in or create an account", "سجّل الدخول أو أنشئ حسابًا"},
	"signin_lead":     {"Send us one WhatsApp message, or get a 6-digit code. No password needed.", "أرسل رسالة واتساب واحدة، أو احصل على رمز من 6 أرقام. لا حاجة إلى كلمة مرور."},
	"continue_wa":     {"Continue with WhatsApp", "المتابعة عبر واتساب"},
	"or_code":         {"or get a code", "أو احصل على رمز"},
	"tab_wa":          {"WhatsApp", "واتساب"},
	"tab_email":       {"Email", "البريد"},
	"country":         {"Country code", "رمز الدولة"},
	"no_zero":         {"Without the 0 at the start.", "بدون الصفر في البداية."},
	"with_password":   {"Sign in with email and password", "الدخول بالبريد الإلكتروني وكلمة المرور"},
	"email_sent":      {"We sent a code to %s. It works for 10 minutes.", "أرسلنا رمزًا إلى %s. صالح لمدة 10 دقائق."},
	"email_preview":   {"Preview: no email is sent to %s. Ask your assistant for the code: it is in the app's logs. It works for 10 minutes.", "معاينة: لا تُرسل رسالة إلى %s. اطلب الرمز من مساعدك: إنه في سجلات التطبيق. صالح لمدة 10 دقائق."},
	"other_way":       {"Use another way", "استخدم طريقة أخرى"},
	"wa_send_title":   {"Send the message on WhatsApp", "أرسل الرسالة عبر واتساب"},
	"wa_send_lead":    {"WhatsApp opens with the message already written. Just tap send.", "يفتح واتساب والرسالة مكتوبة. فقط اضغط إرسال."},
	"wa_to":           {"It goes to Renoxium (%s), the secure sign-in this site uses.", "تصل إلى Renoxium ‏(%s)، خدمة الدخول الآمن لهذا الموقع."},
	"open_wa":         {"Open WhatsApp", "افتح واتساب"},
	"wa_waiting":      {"Waiting for your message. This page signs you in by itself.", "بانتظار رسالتك. ستسجّل هذه الصفحة دخولك تلقائيًا."},
	"wa_signing":      {"Message received. Signing you in…", "وصلت الرسالة. جارٍ تسجيل الدخول…"},
	"wa_expired":      {"This sign-in expired. Go back and tap Continue with WhatsApp again.", "انتهت صلاحية هذا الطلب. ارجع واضغط المتابعة عبر واتساب مرة أخرى."},
	"wa_code_note":    {"Code %s works once, for 5 minutes. Never send it for someone else.", "الرمز %s يعمل مرة واحدة لمدة 5 دقائق. لا ترسله لأي شخص آخر."},
	"wa_got":          {"Your WhatsApp message arrived.", "وصلت رسالتك عبر واتساب."},
	"finish":          {"Finish signing in", "إكمال تسجيل الدخول"},
	"i_sent":          {"I sent it", "أرسلتها"},
	"name_title":      {"What's your name?", "ما اسمك؟"},
	"name_lead":       {"So %s knows who you are. We ask only once.", "حتى يعرفك %s. نسأل مرة واحدة فقط."},
}

// authArabic translates the messages the handlers write in English.
var authArabic = map[string]string{
	"Too many new WhatsApp sign-ups right now. Please sign up with your email instead.":                              "عدد كبير من التسجيلات عبر واتساب الآن. يرجى التسجيل بالبريد الإلكتروني.",
	"We could not send a WhatsApp code just now. Check the number and try again, or continue with your email below.": "تعذر إرسال رمز واتساب الآن. تحقق من الرقم وحاول مرة أخرى، أو تابع باستخدام بريدك الإلكتروني أدناه.",
	"Too many attempts. Try again in an hour.":                                                                       "محاولات كثيرة. حاول مرة أخرى بعد ساعة.",
	"The form expired. Go back, reload the page and try again.":                                                      "انتهت صلاحية النموذج. ارجع وأعد تحميل الصفحة ثم حاول مرة أخرى.",
	"Please try again":                                                  "يرجى المحاولة مرة أخرى",
	"This code has expired. Ask for a new one.":                         "انتهت صلاحية هذا الرمز. اطلب رمزًا جديدًا.",
	"That code is not right. Check the WhatsApp message and try again.": "الرمز غير صحيح. تحقق من رسالة واتساب وحاول مرة أخرى.",
	"This link has expired or was already used. Ask for a new one.":     "انتهت صلاحية هذا الرابط أو استُخدم من قبل. اطلب رابطًا جديدًا.",
	"Link expired": "انتهت صلاحية الرابط",
	"Too many attempts. Try again in a few minutes.":              "محاولات كثيرة. حاول مرة أخرى بعد بضع دقائق.",
	"Enter a valid email address.":                                "أدخل بريدًا إلكترونيًا صحيحًا.",
	"The password must be at least 10 characters.":                "يجب أن تتكون كلمة المرور من 10 أحرف على الأقل.",
	"An account with this email already exists. Sign in instead.": "يوجد حساب بهذا البريد الإلكتروني. سجّل الدخول بدلًا من ذلك.",
	"Too many attempts. Try again in 15 minutes.":                 "محاولات كثيرة. حاول مرة أخرى بعد 15 دقيقة.",
	"Wrong email or password.":                                    "البريد الإلكتروني أو كلمة المرور غير صحيحة.",
	"Try again later.":                                            "حاول مرة أخرى لاحقًا.",
	"Too many attempts":                                           "محاولات كثيرة",
	"Check your email":                                            "تحقق من بريدك الإلكتروني",
	"This confirmation link has expired or was already used.":     "انتهت صلاحية رابط التأكيد أو استُخدم من قبل.",
	"Thank you. Your email address is confirmed.":                 "شكرًا. تم تأكيد بريدك الإلكتروني.",
	"Email confirmed":                                             "تم تأكيد البريد الإلكتروني",
	"Not available":                                               "غير متاح",
	"Sign-in with WhatsApp is not available right now. Please sign in with your email instead.": "تسجيل الدخول عبر واتساب غير متاح الآن. يرجى تسجيل الدخول بالبريد الإلكتروني.",
	"Enter your WhatsApp number with the country code, for example +971 50 123 4567.":           "أدخل رقم واتساب مع رمز الدولة، مثل ‎+971 50 123 4567.",
	"Too many codes requested. Try again in 15 minutes.":                                        "طلبت رموزًا كثيرة. حاول مرة أخرى بعد 15 دقيقة.",
	"That sign-in took too long or was stopped. Tap Continue with WhatsApp again.":              "استغرق تسجيل الدخول وقتًا طويلًا أو أُلغي. اضغط المتابعة عبر واتساب مرة أخرى.",
	"That code is not right. Check the email and try again.":                                    "الرمز غير صحيح. تحقق من البريد وحاول مرة أخرى.",
	"Please enter your name.": "يرجى إدخال اسمك.",
	"We could not send the email just now. Check the address and try again.": "تعذر إرسال البريد الآن. تحقق من العنوان وحاول مرة أخرى.",
}

// signInCountry is one choice of the sign-in page's country picker.
type signInCountry struct{ Code, Flag string }

// signInCountries: the Gulf first, then the countries most of its
// residents come from. Any other number can be typed with its "+".
var signInCountries = []signInCountry{
	{"971", "🇦🇪"}, {"966", "🇸🇦"}, {"974", "🇶🇦"}, {"965", "🇰🇼"}, {"973", "🇧🇭"}, {"968", "🇴🇲"},
	{"20", "🇪🇬"}, {"962", "🇯🇴"}, {"961", "🇱🇧"}, {"91", "🇮🇳"}, {"92", "🇵🇰"}, {"880", "🇧🇩"},
	{"63", "🇵🇭"}, {"62", "🇮🇩"}, {"94", "🇱🇰"}, {"977", "🇳🇵"}, {"44", "🇬🇧"}, {"1", "🇺🇸"},
}

var checkEmailRE = regexp.MustCompile(`^If an account exists for (.+), we sent it a link to choose a new password\.$`)

func translateAuth(s, lang string) string {
	if lang != "ar" || s == "" {
		return s
	}
	if t, ok := authArabic[s]; ok {
		return t
	}
	if m := checkEmailRE.FindStringSubmatch(s); m != nil {
		return "إذا كان هناك حساب لـ " + m[1] + "، فقد أرسلنا إليه رابطًا لاختيار كلمة مرور جديدة."
	}
	return s
}

// authWords is the page's dictionary in one language.
func authWords(lang string) map[string]string {
	i := 0
	if lang == "ar" {
		i = 1
	}
	out := make(map[string]string, len(authText))
	for k, v := range authText {
		out[k] = v[i]
	}
	return out
}

var authFuncs = template.FuncMap{
	"fill": func(format, value string) string { return strings.Replace(format, "%s", value, 1) },
}

var defaultAuthPages = template.Must(template.New("").Funcs(authFuncs).Parse(`
{{define "top"}}<!doctype html><html lang="{{.lang}}" dir="{{.dir}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex"><meta name="theme-color" content="{{.color}}"><title>{{.pageTitle}}{{with .brand}} · {{.}}{{end}}</title>
<style>
:root{color-scheme:light dark;--brand:{{.color}};--on-brand:{{.ink}};--fg:#141a26;--muted:#5b6474;--bg:#f6f4f1;--card:#fff;--line:#e2ddd6;--field:#faf8f5;--bad:#b42318;--ok:#167a43;--wa:#25d366;--wa-ink:#06301a}
@media (prefers-color-scheme:dark){:root{--brand:{{.colorDark}};--on-brand:{{.inkDark}};--fg:#eef0f4;--muted:#a3abb9;--bg:#0f1218;--card:#181c24;--line:#2c3240;--field:#11151c;--bad:#ff8a80;--ok:#5fd394}}
*{box-sizing:border-box}html{-webkit-text-size-adjust:100%}
body{margin:0;min-height:100vh;display:flex;flex-direction:column;align-items:center;background:var(--bg);color:var(--fg);overflow-x:hidden;position:relative;
font:16px/1.55 system-ui,-apple-system,"Segoe UI",Roboto,"Noto Sans Arabic","Geeza Pro",Tahoma,sans-serif;padding:28px 16px 36px}
.blob{position:fixed;z-index:0;pointer-events:none;border-radius:58% 42% 63% 37% / 45% 55% 45% 55%;background:var(--brand);opacity:.13;filter:blur(2px)}
.blob.b1{width:520px;height:480px;top:-210px;inset-inline-end:-180px;transform:rotate(-18deg)}
.blob.b2{width:340px;height:300px;bottom:-130px;inset-inline-start:-140px;opacity:.09;border-radius:41% 59% 38% 62% / 60% 40% 60% 40%}
.blob.b3{width:120px;height:110px;top:46%;inset-inline-start:6%;opacity:.07}
main{position:relative;z-index:1;width:100%;max-width:440px;margin-top:34px;background:var(--card);border-radius:30px 30px 30px 30px;box-shadow:0 1px 2px rgb(0 0 0 / .05),0 28px 60px -30px color-mix(in srgb,var(--brand) 55%,#000)}
.hero{position:relative;background:var(--brand);color:var(--on-brand);border-radius:30px 30px 0 0;padding:26px 26px 56px;padding-inline-start:104px;min-height:112px}
.hero::after{content:"";position:absolute;inset-inline-end:-26px;top:-24px;width:92px;height:92px;border-radius:50% 44% 56% 48%;background:var(--brand);filter:brightness(1.15);opacity:.85;z-index:-1}
.hero strong{display:block;font-size:19px;line-height:1.25;letter-spacing:-.01em}.hero .addr{display:block;font-size:13px;opacity:.82;overflow-wrap:anywhere}
.mono{position:absolute;inset-inline-start:22px;top:-26px;width:70px;height:70px;border-radius:24px 24px 24px 8px;background:var(--card);color:var(--brand);display:flex;align-items:center;justify-content:center;font-weight:800;font-size:30px;box-shadow:0 12px 26px -10px rgb(0 0 0 / .35);transform:rotate(-6deg)}
[dir=rtl] .mono{border-radius:24px 24px 8px 24px;transform:rotate(6deg)}
.wave{position:absolute;left:0;right:0;bottom:-1px;width:100%;height:46px;display:block;color:var(--card)}
[dir=rtl] .wave{transform:scaleX(-1)}[dir=rtl] .hero .addr{text-align:right}
.body{padding:6px 26px 28px}
h1{font-size:26px;line-height:1.2;margin:0 0 8px;letter-spacing:-.02em}.lead{color:var(--muted);margin:0 0 20px;font-size:15px}
label{display:block;font-size:14px;font-weight:600;margin:16px 0 6px}
input,select{width:100%;padding:13px 14px;border:1.5px solid var(--line);border-radius:14px;background:var(--field);color:var(--fg);font:inherit;font-size:16px}
input:focus,select:focus{outline:none;border-color:var(--brand);box-shadow:0 0 0 4px color-mix(in srgb,var(--brand) 20%,transparent)}
input[dir=ltr]{text-align:start}
.code{letter-spacing:.45em;font-size:24px;text-align:center;font-variant-numeric:tabular-nums}
button,.btn{display:flex;width:100%;align-items:center;justify-content:center;gap:10px;margin-top:22px;min-height:52px;padding:12px 18px;border:0;border-radius:16px;background:var(--brand);color:var(--on-brand);font:inherit;font-weight:650;cursor:pointer;text-decoration:none;transition:transform .15s,filter .15s}
button:hover,.btn:hover{filter:brightness(1.07)}button:active,.btn:active{transform:scale(.985)}
.btn.alt{background:transparent;color:var(--fg);border:1.5px solid var(--line);margin-top:0}
.wabtn{background:var(--wa);color:#fff;font-size:17px;min-height:58px;border-radius:999px;margin-top:4px;box-shadow:0 14px 28px -14px #128c4b}
.wabtn svg{width:24px;height:24px;flex:none}
.wa{display:inline-block;width:20px;height:20px;border-radius:50%;background:var(--wa);flex:none}
:focus-visible{outline:3px solid var(--brand);outline-offset:2px}
.links{display:flex;flex-wrap:wrap;justify-content:space-between;gap:8px;margin-top:16px;font-size:14px}
a{color:var(--fg);text-decoration-color:var(--muted);text-underline-offset:3px}a:hover{text-decoration-color:var(--brand)}
.or{display:flex;align-items:center;gap:12px;color:var(--muted);font-size:13px;margin:22px 0 14px}.or::before,.or::after{content:"";flex:1;height:1px;background:var(--line)}
.alert{border-radius:14px;padding:10px 14px;font-size:14px;margin:0 0 14px;background:color-mix(in srgb,var(--bad) 10%,transparent);color:var(--bad);border:1px solid color-mix(in srgb,var(--bad) 30%,transparent)}
.okmsg{font-size:15px;margin:0 0 6px}.okmsg.ok{color:var(--ok)}
.tabs{position:relative;display:grid;grid-template-columns:1fr 1fr;gap:4px;padding:4px;border-radius:999px;background:color-mix(in srgb,var(--brand) 8%,var(--field));border:1px solid var(--line)}
.tabs input{position:absolute;opacity:0;width:1px;height:1px;pointer-events:none}
.tabs label{margin:0;text-align:center;padding:9px 8px;border-radius:999px;cursor:pointer;color:var(--muted);font-weight:600;font-size:15px}
#t-wa:checked~.tl-wa,#t-email:checked~.tl-email{background:var(--card);color:var(--fg);box-shadow:0 2px 8px -3px rgb(0 0 0 / .25)}
#t-wa:focus-visible~.tl-wa,#t-email:focus-visible~.tl-email{outline:3px solid var(--brand)}
.panel{display:none}
.choose:has(#t-wa:checked) .p-wa,.choose:has(#t-email:checked) .p-email{display:block}
.phone{display:grid;grid-template-columns:minmax(104px,auto) 1fr;gap:8px}
.phone select{padding-inline-end:6px}
.hint{font-size:13px;color:var(--muted);margin:6px 0 0}
details{margin-top:22px;border-top:1px dashed var(--line);padding-top:14px}
summary{cursor:pointer;color:var(--muted);font-size:15px;list-style-position:inside}
details[open] summary{color:var(--fg);font-weight:600}
.wait{display:flex;align-items:center;gap:10px;color:var(--muted);font-size:15px;margin:18px 0 0}
.dot{width:12px;height:12px;border-radius:50%;background:var(--wa);flex:none;animation:pulse 1.4s ease-in-out infinite}
@keyframes pulse{0%,100%{transform:scale(.8);opacity:.6}50%{transform:scale(1.15);opacity:1}}
@media (prefers-reduced-motion:reduce){.dot{animation:none}}
.note{font-size:13px;color:var(--muted)}.note strong{color:var(--fg);letter-spacing:.04em}
.foot{position:relative;z-index:1;max-width:440px;width:100%;margin-top:20px;font-size:13px;color:var(--muted);text-align:center}.foot a{color:var(--muted)}
.foot p{margin:4px 0}
@media (max-width:380px){.body{padding:4px 20px 24px}.hero{padding-inline-start:96px;padding-inline-end:20px}h1{font-size:23px}}
</style></head><body><span class="blob b1" aria-hidden="true"></span><span class="blob b2" aria-hidden="true"></span><span class="blob b3" aria-hidden="true"></span>
<main><header class="hero"><span class="mono" aria-hidden="true">{{.initial}}</span><strong>{{if .brand}}{{.brand}}{{else}}{{.t.this_site}}{{end}}</strong><span class="addr" dir="ltr">{{.host}}</span>
<svg class="wave" viewBox="0 0 440 46" preserveAspectRatio="none" aria-hidden="true"><path fill="currentColor" d="M0 30 C70 4 128 46 214 26 C300 6 352 2 440 22 L440 46 L0 46 Z"/></svg></header><div class="body">{{end}}

{{define "end"}}</div></main>{{with .demo}}{{.}}{{end}}{{if .home}}<footer class="foot"><p>{{fill .t.secured (or .brand .host)}}</p><p><a href="{{.home}}">{{.t.back_to}} {{.host}}</a></p></footer>{{end}}</body></html>{{end}}

{{define "error"}}{{with .error}}<p class="alert error" role="alert">{{.}}</p>{{end}}{{end}}
{{define "hidden"}}<input type="hidden" name="csrf" value="{{.csrf}}"><input type="hidden" name="next" value="{{.next}}"><input type="hidden" name="lang" value="{{.lang}}">{{end}}
{{define "waglyph"}}<svg viewBox="0 0 32 32" aria-hidden="true" focusable="false"><path fill="currentColor" d="M16 3C8.8 3 3 8.7 3 15.8c0 2.3.6 4.5 1.8 6.5L3 29l6.9-1.8c1.9 1 4 1.6 6.1 1.6 7.2 0 13-5.7 13-12.8S23.2 3 16 3zm0 23.4c-1.9 0-3.8-.5-5.4-1.5l-.4-.2-4.1 1.1 1.1-4-.3-.4c-1.1-1.7-1.6-3.6-1.6-5.6C5.3 10 10.1 5.3 16 5.3S26.7 10 26.7 15.8 21.9 26.4 16 26.4zm5.9-7.9c-.3-.2-1.9-.9-2.2-1-.3-.1-.5-.2-.7.2-.2.3-.8 1-1 1.2-.2.2-.4.2-.7.1-.3-.2-1.4-.5-2.6-1.6-1-.9-1.6-1.9-1.8-2.2-.2-.3 0-.5.1-.7l.5-.6c.2-.2.2-.3.3-.6.1-.2 0-.4 0-.6l-1-2.4c-.3-.6-.5-.5-.7-.5h-.6c-.2 0-.6.1-.9.4-.3.3-1.2 1.1-1.2 2.8s1.2 3.2 1.4 3.5c.2.2 2.4 3.6 5.8 5 .8.3 1.4.5 1.9.7.8.3 1.5.2 2.1.1.6-.1 1.9-.8 2.2-1.5.3-.7.3-1.4.2-1.5-.1-.1-.3-.2-.6-.4z"/></svg>{{end}}

{{define "login"}}{{template "top" .}}<h1>{{.t.signin_title}}</h1><p class="lead">{{.t.signin_lead}}</p>{{template "error" .}}
{{if .waButton}}<form method="post" action="/_rx/auth/whatsapp">{{template "hidden" .}}<button class="wabtn">{{template "waglyph"}}{{.t.continue_wa}}</button></form>
<div class="or">{{.t.or_code}}</div>{{end}}
<div class="choose">{{if .whatsapp}}<div class="tabs" role="radiogroup">
<input type="radio" name="tab" id="t-wa" value="wa"{{if ne .tab "email"}} checked{{end}}><input type="radio" name="tab" id="t-email" value="email"{{if eq .tab "email"}} checked{{end}}>
<label for="t-wa" class="tl-wa">{{.t.tab_wa}}</label><label for="t-email" class="tl-email">{{.t.tab_email}}</label></div>
<form method="post" action="/_rx/auth/phone" class="panel p-wa">{{template "hidden" .}}
<label for="phone">{{.t.wa_number}}</label><div class="phone"><select name="cc" aria-label="{{.t.country}}">{{$cc := or .cc "971"}}{{range .countries}}<option value="{{.Code}}"{{if eq .Code $cc}} selected{{end}}>{{.Flag}} +{{.Code}}</option>{{end}}</select>
<input id="phone" name="phone" type="tel" dir="ltr" autocomplete="tel-national" inputmode="tel" placeholder="50 123 4567" required value="{{.phone}}"></div>
<p class="hint">{{.t.no_zero}}</p><button>{{.t.send_code}}</button></form>{{else}}<input type="radio" id="t-email" checked hidden>{{end}}
<form method="post" action="/_rx/auth/email" class="panel p-email">{{template "hidden" .}}
<label for="code-email">{{.t.email}}</label><input id="code-email" name="email" type="email" dir="ltr" autocomplete="email" required value="{{if ne .tab "password"}}{{.email}}{{end}}">
<button>{{.t.send_code}}</button></form></div>
<details{{if eq .tab "password"}} open{{end}}><summary>{{.t.with_password}}</summary>
<form method="post" action="/_rx/auth/login">{{template "hidden" .}}
<label for="email">{{.t.email}}</label><input id="email" name="email" type="email" dir="ltr" autocomplete="email" required value="{{if eq .tab "password"}}{{.email}}{{end}}">
<label for="password">{{.t.password}}</label><input id="password" name="password" type="password" dir="ltr" autocomplete="current-password" required>
<button>{{.t.sign_in}}</button></form>
<div class="links"><a href="/_rx/auth/forgot?lang={{.lang}}">{{.t.forgot_q}}</a><span>{{.t.new_here}} <a href="/_rx/auth/signup?next={{.next}}&amp;lang={{.lang}}">{{.t.create_account}}</a></span></div></details>
{{template "end" .}}{{end}}

{{define "wa_wait"}}{{template "top" .}}{{if .ready}}<h1>{{.t.continue_wa}}</h1><p class="okmsg ok">{{.t.wa_got}}</p>
{{else if .code}}<h1>{{.t.wa_send_title}}</h1><p class="lead">{{.t.wa_send_lead}}</p>
<a class="btn wabtn" id="waopen" href="{{.waLink}}" rel="noopener">{{template "waglyph"}}{{.t.open_wa}}</a>
<p class="wait" id="wastate" role="status" aria-live="polite"><span class="dot" aria-hidden="true"></span><span>{{.t.wa_waiting}}</span></p>
<p class="note">{{fill .t.wa_code_note .code}}</p><p class="note">{{fill .t.wa_to .number}}</p>
{{else}}<h1>{{.t.continue_wa}}</h1><p class="okmsg">{{.t.wa_expired}}</p>{{end}}
{{if or .ready .code}}<form method="post" action="/_rx/auth/whatsapp/finish" id="wafinish">{{template "hidden" .}}{{if .ready}}<button>{{.t.finish}}</button>{{else}}<noscript><button class="btn alt">{{.t.i_sent}}</button></noscript>{{end}}</form>{{end}}
<div class="links"><a href="/_rx/auth/login?next={{.next}}&amp;lang={{.lang}}">{{.t.other_way}}</a></div>
{{if and .code (not .ready)}}<script nonce="{{.nonce}}">(function(){var f=document.getElementById("wafinish"),s=document.getElementById("wastate"),done=false,busy=false;
function say(t){s.lastChild.textContent=t}
function tick(){if(done||busy)return;busy=true;fetch("/_rx/auth/whatsapp/status",{credentials:"same-origin",cache:"no-store"}).then(function(r){return r.json()}).then(function(j){busy=false;
if(j.state==="ready"){done=true;say({{.t.wa_signing}});f.submit();return}
if(j.state==="expired"){done=true;s.firstChild.style.animation="none";say({{.t.wa_expired}});return}
setTimeout(tick,2000)}).catch(function(){busy=false;setTimeout(tick,4000)})}
setTimeout(tick,2000);document.addEventListener("visibilitychange",function(){if(!document.hidden)tick()})})()</script>{{end}}
{{template "end" .}}{{end}}

{{define "phone_code"}}{{template "top" .}}<h1>{{.t.enter_code}}</h1><p class="lead">{{if .preview}}{{fill .t.code_preview .phone}}{{else}}{{fill .t.code_sent .phone}}{{end}}</p>{{template "error" .}}
<form method="post" action="/_rx/auth/phone/verify">{{template "hidden" .}}<input type="hidden" name="phone" value="{{.phone}}">
<label for="code">{{.t.code}}</label><input id="code" class="code" name="code" dir="ltr" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" maxlength="6" required autofocus>
<button>{{.t.sign_in}}</button></form><div class="links"><a href="/_rx/auth/login?next={{.next}}&amp;lang={{.lang}}&amp;tab=wa">{{.t.new_code}}</a></div>{{template "end" .}}{{end}}

{{define "email_code"}}{{template "top" .}}<h1>{{.t.enter_code}}</h1><p class="lead">{{if .preview}}{{fill .t.email_preview .email}}{{else}}{{fill .t.email_sent .email}}{{end}}</p>{{template "error" .}}
<form method="post" action="/_rx/auth/email/verify">{{template "hidden" .}}<input type="hidden" name="email" value="{{.email}}">
<label for="code">{{.t.code}}</label><input id="code" class="code" name="code" dir="ltr" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" maxlength="6" required autofocus>
<button>{{.t.sign_in}}</button></form><div class="links"><a href="/_rx/auth/login?next={{.next}}&amp;lang={{.lang}}&amp;tab=email">{{.t.new_code}}</a></div>{{template "end" .}}{{end}}

{{define "signup"}}{{template "top" .}}<h1>{{.t.create_account}}</h1>{{template "error" .}}
{{if .waButton}}<form method="post" action="/_rx/auth/whatsapp">{{template "hidden" .}}<button class="wabtn">{{template "waglyph"}}{{.t.continue_wa}}</button></form><div class="or">{{.t.or}}</div>{{end}}
<form method="post" action="/_rx/auth/signup">{{template "hidden" .}}
<label for="name">{{.t.name}}</label><input id="name" name="name" autocomplete="name" value="{{.name}}">
<label for="email">{{.t.email}}</label><input id="email" name="email" type="email" dir="ltr" autocomplete="email" required value="{{.email}}">
<label for="password">{{.t.pw_new}}</label><input id="password" name="password" type="password" dir="ltr" autocomplete="new-password" minlength="10" required>
<button>{{.t.create_btn}}</button></form>
<div class="links"><span>{{.t.have_account}} <a href="/_rx/auth/login?next={{.next}}&amp;lang={{.lang}}">{{.t.sign_in}}</a></span></div>{{template "end" .}}{{end}}

{{define "forgot"}}{{template "top" .}}<h1>{{.t.forgot_title}}</h1><p class="lead">{{.t.forgot_intro}}</p>
<form method="post" action="/_rx/auth/forgot">{{template "hidden" .}}
<label for="email">{{.t.email}}</label><input id="email" name="email" type="email" dir="ltr" autocomplete="email" required><button>{{.t.send_link}}</button></form>
<div class="links"><a href="/_rx/auth/login?lang={{.lang}}&amp;tab=password">{{.t.back_sign_in}}</a></div>{{template "end" .}}{{end}}

{{define "reset"}}{{template "top" .}}<h1>{{.t.new_password}}</h1>{{template "error" .}}
<form method="post" action="/_rx/auth/reset">{{template "hidden" .}}<input type="hidden" name="token" value="{{.token}}">
<label for="password">{{.t.pw_new_field}}</label><input id="password" name="password" type="password" dir="ltr" autocomplete="new-password" minlength="10" required>
<button>{{.t.save_sign_in}}</button></form>{{template "end" .}}{{end}}

{{define "name"}}{{template "top" .}}<h1>{{.t.name_title}}</h1><p class="lead">{{fill .t.name_lead .brand}}</p>{{template "error" .}}
<form method="post" action="/_rx/auth/name"><input type="hidden" name="next" value="{{.next}}"><input type="hidden" name="lang" value="{{.lang}}">
<label for="name">{{.t.name}}</label><input id="name" name="name" autocomplete="name" maxlength="80" required autofocus>
<button>{{.t.continue}}</button></form>{{template "end" .}}{{end}}

{{define "logout"}}{{template "top" .}}<h1>{{.t.sign_out_q}}</h1>
<form method="post" action="/_rx/auth/logout"><button>{{.t.sign_out}}</button></form>{{template "end" .}}{{end}}

{{define "message"}}{{template "top" .}}<h1>{{.title}}</h1><p class="okmsg">{{.message}}</p>{{with .link}}<a class="btn" href="{{.}}">{{$.t.continue}}</a>{{end}}{{template "end" .}}{{end}}
`))
