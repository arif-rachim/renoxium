package sandbox

import (
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the worker reads no files: time zones come with the binary

	"github.com/dop251/goja"
)

// DefaultZone is the time zone of dates.* when the app sets none.
const DefaultZone = "Asia/Dubai"

// isoLayout is how dates.toISO and dates.startOfToday write an instant:
// the same text as JavaScript's toISOString, so stored values compare as
// strings.
const isoLayout = "2006-01-02T15:04:05.000Z"

var zones sync.Map // name -> *time.Location

func loadZone(name string) (*time.Location, bool) {
	if l, ok := zones.Load(name); ok {
		return l.(*time.Location), true
	}
	l, err := time.LoadLocation(name)
	if err != nil || name == "" || strings.EqualFold(name, "local") {
		return nil, false
	}
	zones.Store(name, l)
	return l, true
}

// Layouts dates.parse reads: first with a zone or offset (an instant),
// then without one (a time on the clock of the zone given).
var (
	zonedLayouts = []string{time.RFC3339, "2006-01-02T15:04Z07:00", "2006-01-02 15:04:05Z07:00", "2006-01-02 15:04Z07:00"}
	localLayouts = []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02"}
)

// parseDate reads a script's date value: a number of milliseconds since
// 1970, a Date, or text such as "2026-12-04T23:47:51.511Z",
// "2026-12-05 14:30" or "2026-12-05". Text without a zone is read on
// loc's clock.
func parseDate(v any, loc *time.Location) (time.Time, bool) {
	switch x := v.(type) {
	case int64:
		return time.UnixMilli(x), true
	case float64:
		if x != x { // NaN
			return time.Time{}, false
		}
		return time.UnixMilli(int64(x)), true
	case time.Time:
		return x, !x.IsZero()
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return time.Time{}, false
		}
		for _, l := range zonedLayouts {
			if t, err := time.Parse(l, s); err == nil {
				return t, true
			}
		}
		for _, l := range localLayouts {
			if t, err := time.ParseInLocation(l, s, loc); err == nil {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

var monthNames = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
var dayNames = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}

// formatTokens are the parts of a dates.format layout, longest first.
var formatTokens = []string{"YYYY", "MMMM", "MMM", "MM", "M", "dddd", "ddd", "DD", "D", "HH", "H", "hh", "h", "mm", "ss", "A"}

func two(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// formatDate writes t with a layout such as "YYYY-MM-DD HH:mm" or
// "ddd D MMM, h:mm A"; text in [brackets] is written as it is.
func formatDate(t time.Time, layout string) string {
	var b strings.Builder
	for i := 0; i < len(layout); {
		if layout[i] == '[' {
			if end := strings.IndexByte(layout[i:], ']'); end > 0 {
				b.WriteString(layout[i+1 : i+end])
				i += end + 1
				continue
			}
		}
		tok := ""
		for _, k := range formatTokens {
			if strings.HasPrefix(layout[i:], k) {
				tok = k
				break
			}
		}
		h12 := t.Hour() % 12
		if h12 == 0 {
			h12 = 12
		}
		switch tok {
		case "YYYY":
			b.WriteString(strconv.Itoa(t.Year()))
		case "MMMM":
			b.WriteString(monthNames[t.Month()-1])
		case "MMM":
			b.WriteString(monthNames[t.Month()-1][:3])
		case "MM":
			b.WriteString(two(int(t.Month())))
		case "M":
			b.WriteString(strconv.Itoa(int(t.Month())))
		case "dddd":
			b.WriteString(dayNames[t.Weekday()])
		case "ddd":
			b.WriteString(dayNames[t.Weekday()][:3])
		case "DD":
			b.WriteString(two(t.Day()))
		case "D":
			b.WriteString(strconv.Itoa(t.Day()))
		case "HH":
			b.WriteString(two(t.Hour()))
		case "H":
			b.WriteString(strconv.Itoa(t.Hour()))
		case "hh":
			b.WriteString(two(h12))
		case "h":
			b.WriteString(strconv.Itoa(h12))
		case "mm":
			b.WriteString(two(t.Minute()))
		case "ss":
			b.WriteString(two(t.Second()))
		case "A":
			if t.Hour() < 12 {
				b.WriteString("AM")
			} else {
				b.WriteString("PM")
			}
		default:
			b.WriteByte(layout[i])
			i++
			continue
		}
		i += len(tok)
	}
	return b.String()
}

// installDates gives scripts dates.*, in the app's time zone (zone, an
// IANA name; DefaultZone when empty or unknown). The goja runtime has no
// Intl, and toLocaleString ignores its options, so this is how a script
// shows a stored instant on the business's clock.
func installDates(vm *goja.Runtime, zone string) {
	loc, ok := loadZone(zone)
	if !ok {
		zone = DefaultZone
		loc, _ = loadZone(zone)
	}
	arg := func(call goja.FunctionCall, i int) any {
		a := call.Argument(i)
		if goja.IsUndefined(a) || goja.IsNull(a) {
			return nil
		}
		return a.Export()
	}
	d := vm.NewObject()
	d.Set("zone", zone)
	d.Set("today", func(goja.FunctionCall) goja.Value {
		return vm.ToValue(time.Now().In(loc).Format(time.DateOnly))
	})
	d.Set("startOfToday", func(goja.FunctionCall) goja.Value {
		n := time.Now().In(loc)
		return vm.ToValue(time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc).UTC().Format(isoLayout))
	})
	d.Set("parse", func(call goja.FunctionCall) goja.Value {
		in := loc
		if z, ok := arg(call, 1).(string); ok {
			if in, ok = loadZone(z); !ok {
				panic(vm.NewTypeError("dates.parse(text, zone): unknown time zone %q (use an IANA name such as UTC or Asia/Dubai)", z))
			}
		}
		t, ok := parseDate(arg(call, 0), in)
		if !ok {
			return goja.Null()
		}
		return vm.ToValue(t.UnixMilli())
	})
	d.Set("toISO", func(call goja.FunctionCall) goja.Value {
		t, ok := parseDate(arg(call, 0), loc)
		if !ok {
			return goja.Null()
		}
		return vm.ToValue(t.UTC().Format(isoLayout))
	})
	d.Set("format", func(call goja.FunctionCall) goja.Value {
		v := arg(call, 0)
		layout := "YYYY-MM-DD HH:mm"
		if l, ok := arg(call, 1).(string); ok && l != "" {
			layout = l
		}
		t, ok := parseDate(v, loc)
		if !ok {
			// Unreadable text is shown as it is rather than failing the page.
			if s, isText := v.(string); isText {
				return vm.ToValue(s)
			}
			return vm.ToValue("")
		}
		return vm.ToValue(formatDate(t.In(loc), layout))
	})
	vm.Set("dates", d)
}
