package platform

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// A page's form, as a browser would send it. submit_form {from_page} loads
// the page and sends its form from there, so the test matches a real
// visitor: hidden fields, selected options and the form's encoding come
// from the page. Tests that send fields directly passed while the real
// form (multipart, with a hidden shop_id) failed.

type pageForm struct {
	action, method, enctype string
	fields                  []formField // in page order
	files                   []string    // names of file inputs
}

type formField struct {
	name, value string
	hidden      bool // type=hidden: the page sets it, a visitor does not type it
}

var (
	formBlockRE = regexp.MustCompile(`(?is)<form\b([^>]*)>(.*?)</form\s*>`)
	controlRE   = regexp.MustCompile(`(?is)<input\b[^>]*>|<select\b([^>]*)>(.*?)</select\s*>|<textarea\b([^>]*)>(.*?)</textarea\s*>`)
	optionRE    = regexp.MustCompile(`(?is)<option\b([^>]*)>([^<]*)`)
	attrValueRE = regexp.MustCompile(`(?is)([a-zA-Z_:][-a-zA-Z0-9_:.]*)(?:\s*=\s*("[^"]*"|'[^']*'|[^\s"'>]+))?`)
	tagTextRE   = regexp.MustCompile(`(?s)<[^>]*>`)
)

// attrs reads a tag's attributes (names lower-cased, values unescaped).
func attrs(tag string) map[string]string {
	tag = strings.TrimPrefix(strings.TrimSpace(tag), "<")
	if i := strings.IndexAny(tag, " \t\r\n/>"); i >= 0 {
		tag = tag[i:]
	} else {
		tag = ""
	}
	out := map[string]string{}
	for _, m := range attrValueRE.FindAllStringSubmatch(tag, -1) {
		v := strings.Trim(m[2], `"'`)
		out[strings.ToLower(m[1])] = html.UnescapeString(v)
	}
	return out
}

func parseForms(page string) []pageForm {
	var out []pageForm
	for _, m := range formBlockRE.FindAllStringSubmatch(page, -1) {
		fa := attrs("<form " + m[1] + ">")
		f := pageForm{action: fa["action"], method: strings.ToUpper(fa["method"]), enctype: strings.ToLower(fa["enctype"])}
		if f.method == "" {
			f.method = "GET"
		}
		for _, c := range controlRE.FindAllStringSubmatch(m[2], -1) {
			switch {
			case strings.HasPrefix(strings.ToLower(c[0]), "<input"):
				a := attrs(c[0])
				name, typ := a["name"], strings.ToLower(a["type"])
				_, checked := a["checked"]
				_, disabled := a["disabled"]
				switch {
				case name == "" || disabled:
				case typ == "file":
					f.files = append(f.files, name)
				case typ == "submit" || typ == "button" || typ == "reset" || typ == "image":
				case (typ == "checkbox" || typ == "radio") && !checked:
				case typ == "checkbox" || typ == "radio":
					v, ok := a["value"]
					if !ok {
						v = "on"
					}
					f.fields = append(f.fields, formField{name: name, value: v})
				default:
					f.fields = append(f.fields, formField{name, a["value"], typ == "hidden"})
				}
			case strings.HasPrefix(strings.ToLower(c[0]), "<select"):
				a := attrs("<select " + c[1] + ">")
				if a["name"] == "" {
					continue
				}
				value, first, picked := "", "", false
				for i, o := range optionRE.FindAllStringSubmatch(c[2], -1) {
					oa := attrs("<option " + o[1] + ">")
					v, ok := oa["value"]
					if !ok {
						v = strings.TrimSpace(html.UnescapeString(tagTextRE.ReplaceAllString(o[2], "")))
					}
					if i == 0 {
						first = v
					}
					if _, sel := oa["selected"]; sel && !picked {
						value, picked = v, true
					}
				}
				if !picked {
					value = first
				}
				f.fields = append(f.fields, formField{name: a["name"], value: value})
			default:
				a := attrs("<textarea " + c[3] + ">")
				if a["name"] != "" {
					f.fields = append(f.fields, formField{name: a["name"], value: html.UnescapeString(c[4])})
				}
			}
		}
		out = append(out, f)
	}
	return out
}

// pickForm finds the page's form that is sent to path (its action, or the
// page itself for a form without one). Several forms can post to the same
// path, told apart by a hidden field (intent=add, intent=remove): the form
// whose hidden fields agree with values and that has all their names wins,
// then one that has all the names, then the first.
func pickForm(forms []pageForm, pagePath, path string, values map[string]string) (pageForm, error) {
	target := strings.SplitN(path, "?", 2)[0]
	var seen []string
	var matching []pageForm
	for _, f := range forms {
		action := f.action
		if action == "" {
			action = pagePath
		}
		u, err := url.Parse(action)
		if err != nil {
			continue
		}
		if u.Path == "" {
			u.Path = strings.SplitN(pagePath, "?", 2)[0]
		}
		seen = append(seen, f.method+" "+u.Path)
		if u.Path == target && f.method == "POST" {
			f.action = u.RequestURI()
			matching = append(matching, f)
		}
	}
	for _, strict := range []bool{true, false} {
		for _, f := range matching {
			if f.accepts(values, strict) {
				return f, nil
			}
		}
	}
	if len(matching) > 0 {
		return matching[0], nil
	}
	if len(seen) == 0 {
		return pageForm{}, fmt.Errorf("the page %s has no form", pagePath)
	}
	return pageForm{}, fmt.Errorf("no form on %s posts to %s; its forms: %s", pagePath, target, strings.Join(seen, ", "))
}

// accepts reports whether f has every field of values and, when strict,
// whether its hidden fields hold the values given for them.
func (f pageForm) accepts(values map[string]string, strict bool) bool {
	for k, v := range values {
		found, agrees := false, false
		for _, fl := range f.fields {
			if fl.name == k {
				found = true
				agrees = agrees || !fl.hidden || fl.value == v
			}
		}
		if !found || strict && !agrees {
			return false
		}
	}
	return true
}

// fill sets the named fields of f (replacing what the page put there) and
// reports names the form does not have.
func (f pageForm) fill(values map[string]string) (url.Values, error) {
	out := url.Values{}
	have := map[string]bool{}
	for _, fl := range f.fields {
		have[fl.name] = true
	}
	var unknown []string
	for k := range values {
		if !have[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		var names []string
		for _, fl := range f.fields {
			if !contains(names, fl.name) {
				names = append(names, fl.name)
			}
		}
		return nil, fmt.Errorf("the form has no field %s (a visitor cannot send it); its fields: %s",
			strings.Join(unknown, ", "), strings.Join(names, ", "))
	}
	done := map[string]bool{}
	for _, fl := range f.fields {
		if v, ok := values[fl.name]; ok {
			if !done[fl.name] {
				out.Add(fl.name, v)
				done[fl.name] = true
			}
			continue
		}
		out.Add(fl.name, fl.value)
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
