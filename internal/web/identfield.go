package web

import (
	"net/http"
	"sort"
	"strings"

	"github.com/arif-rachim/renoxium/internal/accounts"
)

// The sign-in forms ask for a WhatsApp number as a country (a searchable
// list of calling codes) plus the number without its leading 0, or for an
// email address. Both end up as the one identifier accounts.Identify reads.

// country is one entry of the calling-code list.
type country struct {
	ISO, Name, Code string // Code without "+"
}

// Flag is the country's flag emoji, made from its ISO code.
func (c country) Flag() string {
	if len(c.ISO) != 2 {
		return ""
	}
	return string([]rune{rune(c.ISO[0]) - 'A' + 0x1F1E6, rune(c.ISO[1]) - 'A' + 0x1F1E6})
}

// countryTable is ISO|name|calling code, one per line.
const countryTable = `AF|Afghanistan|93
AL|Albania|355
DZ|Algeria|213
AD|Andorra|376
AO|Angola|244
AG|Antigua and Barbuda|1
AR|Argentina|54
AM|Armenia|374
AU|Australia|61
AT|Austria|43
AZ|Azerbaijan|994
BS|Bahamas|1
BH|Bahrain|973
BD|Bangladesh|880
BB|Barbados|1
BY|Belarus|375
BE|Belgium|32
BZ|Belize|501
BJ|Benin|229
BT|Bhutan|975
BO|Bolivia|591
BA|Bosnia and Herzegovina|387
BW|Botswana|267
BR|Brazil|55
BN|Brunei|673
BG|Bulgaria|359
BF|Burkina Faso|226
BI|Burundi|257
KH|Cambodia|855
CM|Cameroon|237
CA|Canada|1
CV|Cape Verde|238
CF|Central African Republic|236
TD|Chad|235
CL|Chile|56
CN|China|86
CO|Colombia|57
KM|Comoros|269
CG|Congo|242
CD|Congo (DRC)|243
CR|Costa Rica|506
CI|Côte d'Ivoire|225
HR|Croatia|385
CU|Cuba|53
CY|Cyprus|357
CZ|Czechia|420
DK|Denmark|45
DJ|Djibouti|253
DM|Dominica|1
DO|Dominican Republic|1
EC|Ecuador|593
EG|Egypt|20
SV|El Salvador|503
GQ|Equatorial Guinea|240
ER|Eritrea|291
EE|Estonia|372
SZ|Eswatini|268
ET|Ethiopia|251
FJ|Fiji|679
FI|Finland|358
FR|France|33
GA|Gabon|241
GM|Gambia|220
GE|Georgia|995
DE|Germany|49
GH|Ghana|233
GR|Greece|30
GD|Grenada|1
GT|Guatemala|502
GN|Guinea|224
GW|Guinea-Bissau|245
GY|Guyana|592
HT|Haiti|509
HN|Honduras|504
HK|Hong Kong|852
HU|Hungary|36
IS|Iceland|354
IN|India|91
ID|Indonesia|62
IR|Iran|98
IQ|Iraq|964
IE|Ireland|353
IL|Israel|972
IT|Italy|39
JM|Jamaica|1
JP|Japan|81
JO|Jordan|962
KZ|Kazakhstan|7
KE|Kenya|254
KI|Kiribati|686
XK|Kosovo|383
KW|Kuwait|965
KG|Kyrgyzstan|996
LA|Laos|856
LV|Latvia|371
LB|Lebanon|961
LS|Lesotho|266
LR|Liberia|231
LY|Libya|218
LI|Liechtenstein|423
LT|Lithuania|370
LU|Luxembourg|352
MO|Macao|853
MG|Madagascar|261
MW|Malawi|265
MY|Malaysia|60
MV|Maldives|960
ML|Mali|223
MT|Malta|356
MH|Marshall Islands|692
MR|Mauritania|222
MU|Mauritius|230
MX|Mexico|52
FM|Micronesia|691
MD|Moldova|373
MC|Monaco|377
MN|Mongolia|976
ME|Montenegro|382
MA|Morocco|212
MZ|Mozambique|258
MM|Myanmar|95
NA|Namibia|264
NR|Nauru|674
NP|Nepal|977
NL|Netherlands|31
NZ|New Zealand|64
NI|Nicaragua|505
NE|Niger|227
NG|Nigeria|234
KP|North Korea|850
MK|North Macedonia|389
NO|Norway|47
OM|Oman|968
PK|Pakistan|92
PW|Palau|680
PS|Palestine|970
PA|Panama|507
PG|Papua New Guinea|675
PY|Paraguay|595
PE|Peru|51
PH|Philippines|63
PL|Poland|48
PT|Portugal|351
PR|Puerto Rico|1
QA|Qatar|974
RO|Romania|40
RU|Russia|7
RW|Rwanda|250
KN|Saint Kitts and Nevis|1
LC|Saint Lucia|1
VC|Saint Vincent and the Grenadines|1
WS|Samoa|685
SM|San Marino|378
ST|São Tomé and Príncipe|239
SA|Saudi Arabia|966
SN|Senegal|221
RS|Serbia|381
SC|Seychelles|248
SL|Sierra Leone|232
SG|Singapore|65
SK|Slovakia|421
SI|Slovenia|386
SB|Solomon Islands|677
SO|Somalia|252
ZA|South Africa|27
KR|South Korea|82
SS|South Sudan|211
ES|Spain|34
LK|Sri Lanka|94
SD|Sudan|249
SR|Suriname|597
SE|Sweden|46
CH|Switzerland|41
SY|Syria|963
TW|Taiwan|886
TJ|Tajikistan|992
TZ|Tanzania|255
TH|Thailand|66
TL|Timor-Leste|670
TG|Togo|228
TO|Tonga|676
TT|Trinidad and Tobago|1
TN|Tunisia|216
TR|Türkiye|90
TM|Turkmenistan|993
TV|Tuvalu|688
UG|Uganda|256
UA|Ukraine|380
AE|United Arab Emirates|971
GB|United Kingdom|44
US|United States|1
UY|Uruguay|598
UZ|Uzbekistan|998
VU|Vanuatu|678
VA|Vatican City|39
VE|Venezuela|58
VN|Vietnam|84
YE|Yemen|967
ZM|Zambia|260
ZW|Zimbabwe|263`

var allCountries = func() []country {
	var out []country
	for _, line := range strings.Split(countryTable, "\n") {
		f := strings.Split(line, "|")
		out = append(out, country{ISO: f[0], Name: f[1], Code: f[2]})
	}
	return out
}()

// signInCountries are the countries WhatsApp codes may go to, by name.
func (s *Site) signInCountries() []country {
	if len(s.SignIn.Countries) == 0 {
		return allCountries
	}
	var out []country
	for _, c := range allCountries {
		for _, code := range s.SignIn.Countries {
			if strings.TrimPrefix(code, "+") == c.Code {
				out = append(out, c)
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// defaultCountry is the first allowed calling code, else the UAE.
func (s *Site) defaultCountry() string {
	want := "971"
	if len(s.SignIn.Countries) > 0 {
		want = strings.TrimPrefix(s.SignIn.Countries[0], "+")
	}
	for _, c := range s.signInCountries() {
		if c.Code == want {
			return c.ISO
		}
	}
	if cs := s.signInCountries(); len(cs) > 0 {
		return cs[0].ISO
	}
	return "AE"
}

// identField fills the "identfield" template: a WhatsApp/email switch,
// a country list and the number, or an email address.
type identField struct {
	ID        string // prefix for element ids
	WhatsApp  bool   // WhatsApp codes are on
	Method    string // "whatsapp" or "email": the tab shown
	Country   string // ISO code of the chosen country
	Phone     string
	Email     string
	Countries []country
	Limited   bool // only some countries are listed
	// Group names the WhatsApp/email switch for screen readers ("Send the
	// code by" when empty); PhoneHelp and EmailHelp add a line under each.
	Group, PhoneHelp, EmailHelp string
}

// identField builds the field, keeping what r's form held. method is the
// tab shown when the form says nothing.
func (s *Site) identField(id string, r *http.Request, method string) identField {
	f := identField{ID: id, WhatsApp: s.SignIn.WhatsApp != nil, Method: method, Country: s.defaultCountry(),
		Countries: s.signInCountries(), Limited: len(s.SignIn.Countries) > 0}
	if r != nil {
		if m := r.PostFormValue("method"); m == "whatsapp" || m == "email" {
			f.Method = m
		}
		if c := r.PostFormValue("country"); c != "" {
			for _, x := range f.Countries {
				if x.ISO == c {
					f.Country = c
				}
			}
		}
		f.Phone, f.Email = r.PostFormValue("phone"), r.PostFormValue("email")
		if raw := strings.TrimSpace(r.PostFormValue("ident")); raw != "" && r.PostFormValue("method") == "" {
			if strings.Contains(raw, "@") {
				f.Method, f.Email = "email", raw
			} else {
				f.Method, f.Phone = "whatsapp", raw
			}
		}
	}
	if !f.WhatsApp {
		f.Method = "email"
	}
	if f.Method != "email" {
		f.Method = "whatsapp"
	}
	return f
}

// formIdent is what the person typed as one string for accounts.Identify:
// "+<code><number>" for WhatsApp (a leading 0 of the number dropped), the
// address for email, or the older single "ident" field.
func (s *Site) formIdent(r *http.Request) string {
	switch r.PostFormValue("method") {
	case "email":
		return strings.TrimSpace(r.PostFormValue("email"))
	case "whatsapp":
		return joinPhone(r.PostFormValue("country"), r.PostFormValue("phone"))
	}
	return strings.TrimSpace(r.PostFormValue("ident"))
}

// joinPhone puts the calling code of the country iso in front of number.
// A number typed in full (+... or 00...) is kept as it is.
func joinPhone(iso, number string) string {
	number = strings.TrimSpace(number)
	if number == "" {
		return ""
	}
	if strings.HasPrefix(number, "+") || strings.HasPrefix(number, "00") {
		return number
	}
	code := ""
	for _, c := range allCountries {
		if c.ISO == iso {
			code = c.Code
		}
	}
	if code == "" {
		return number // no country: let Identify judge the number alone
	}
	var digits strings.Builder
	for _, r := range number {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case r == ' ' || r == '-' || r == '(' || r == ')' || r == '.':
		default:
			return number // not a number; Identify refuses it
		}
	}
	n := strings.TrimLeft(digits.String(), "0") // the trunk prefix: 050... is 50... after +971
	if n == "" {
		return number
	}
	return "+" + code + n
}

// linkMethod is the tab the account page's "add" form opens on: whichever
// of the two the account lacks.
func linkMethod(u accounts.User) string {
	if u.Phone != "" && (u.Email == "" || !u.EmailConfirmed) {
		return "email"
	}
	return "whatsapp"
}
