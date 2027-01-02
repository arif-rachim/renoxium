package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Figures for the owner's dashboard, read from the stage the admin panel
// shows (live, or a demo's public preview). Days are UAE dates; stored
// times are UTC, so they are shifted by four hours before grouping.

// SalesDaily is the paid card payments of each of the last days days, in
// the app's main currency, with that currency.
func (p *Platform) SalesDaily(ctx context.Context, app string, days int) (string, []DayCount, error) {
	out := emptyDays(time.Now(), days)
	st, err := p.loadStage(app, p.AdminStage(app))
	if err != nil || st == nil {
		return "AED", out, err
	}
	currency := "aed"
	st.admin.QueryRowContext(ctx, `SELECT currency FROM rx_payments WHERE status = 'paid' GROUP BY currency ORDER BY count(*) DESC LIMIT 1`).Scan(&currency)
	idx := dayIndex(out)
	// Partly refunded payments stay "paid"; what was refunded is not a sale.
	rows, err := st.admin.QueryContext(ctx, `SELECT date(coalesce(updated_at, created_at), '+4 hours') AS d, count(*), coalesce(sum(amount - refunded), 0)
		FROM rx_payments WHERE status = 'paid' AND currency = ? AND date(coalesce(updated_at, created_at), '+4 hours') >= ? GROUP BY d`, currency, out[0].Day)
	if err != nil {
		return strings.ToUpper(currency), out, err
	}
	defer rows.Close()
	for rows.Next() {
		var d string
		var n int
		var minor int64
		if rows.Scan(&d, &n, &minor) == nil {
			if i, ok := idx[d]; ok {
				out[i].Count, out[i].Value = n, float64(minor)/100
			}
		}
	}
	return strings.ToUpper(currency), out, rows.Err()
}

// SignupsDaily is how many visitor accounts were created on each day.
func (p *Platform) SignupsDaily(ctx context.Context, app string, days int) ([]DayCount, error) {
	out := emptyDays(time.Now(), days)
	st, err := p.loadStage(app, p.AdminStage(app))
	if err != nil || st == nil {
		return out, err
	}
	idx := dayIndex(out)
	rows, err := st.admin.QueryContext(ctx, `SELECT date(created_at, '+4 hours') AS d, count(*) FROM rx_users WHERE date(created_at, '+4 hours') >= ? GROUP BY d`, out[0].Day)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var d string
		var n int
		if rows.Scan(&d, &n) == nil {
			if i, ok := idx[d]; ok {
				out[i].Count = n
			}
		}
	}
	return out, rows.Err()
}

func dayIndex(days []DayCount) map[string]int {
	m := make(map[string]int, len(days))
	for i, d := range days {
		m[d.Day] = i
	}
	return m
}

// TableStat is a table's size and how many rows were added in the last 7 days.
type TableStat struct {
	Name       string
	Rows, Week int
}

// TableStats counts the rows of every table the admin panel shows.
func (p *Platform) TableStats(ctx context.Context, app string) ([]TableStat, error) {
	st, err := p.loadStage(app, p.AdminStageFor(ctx, app))
	if err != nil || st == nil {
		return nil, err
	}
	week := time.Now().UTC().AddDate(0, 0, -7).Format("2006-01-02 15:04:05")
	var out []TableStat
	for _, t := range st.def.Tables {
		res, err := st.db.Query(ctx, "SELECT count(*) AS n, coalesce(sum(created_at >= ?), 0) AS w FROM "+quote(t.Name), []any{week})
		if err != nil {
			return nil, err
		}
		ts := TableStat{Name: t.Name}
		if len(res) == 1 {
			ts.Rows, ts.Week = toInt(res[0]["n"]), toInt(res[0]["w"])
		}
		out = append(out, ts)
	}
	return out, nil
}

func toInt(v any) int {
	switch n := v.(type) {
	case int64:
		return int(n)
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}

// PaymentsPage is one page of an app's payments, newest first, with the
// total. status narrows to one status ("" for all).
func (p *Platform) PaymentsPage(ctx context.Context, app, status string, page int) ([]Payment, int, error) {
	return p.PaymentsSearch(ctx, app, status, "", page, AdminPageSize)
}

// PaymentsSearch is PaymentsPage narrowed to payments whose reference,
// customer email or name holds search, with size rows on a page.
func (p *Platform) PaymentsSearch(ctx context.Context, app, status, search string, page, size int) ([]Payment, int, error) {
	if size < 1 {
		size = AdminPageSize
	}
	st, err := p.loadStage(app, p.AdminStageFor(ctx, app))
	if err != nil || st == nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	var conds []string
	var args []any
	if status != "" {
		conds, args = append(conds, "status = ?"), append(args, status)
	}
	if search = strings.TrimSpace(search); search != "" {
		like := "%" + likeEscape(search) + "%"
		conds = append(conds, `(reference LIKE ? ESCAPE '\' OR customer_email LIKE ? ESCAPE '\' OR customer_name LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ") + " "
	}
	var total int
	if err := st.admin.QueryRowContext(ctx, `SELECT count(*) FROM rx_payments `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	list, err := queryPayments(ctx, st, where+`ORDER BY created_at DESC, rowid DESC LIMIT ? OFFSET ?`, append(args, size, (page-1)*size)...)
	return list, total, err
}

// SubscriptionsPage is one page of an app's subscriptions, newest first.
func (p *Platform) SubscriptionsPage(ctx context.Context, app string, page int) ([]Subscription, int, error) {
	return p.SubscriptionsSearch(ctx, app, "", page, AdminPageSize)
}

// SubscriptionsSearch is SubscriptionsPage narrowed to subscriptions whose
// reference, customer email or name holds search, with size rows on a page.
func (p *Platform) SubscriptionsSearch(ctx context.Context, app, search string, page, size int) ([]Subscription, int, error) {
	if size < 1 {
		size = AdminPageSize
	}
	st, err := p.loadStage(app, p.AdminStageFor(ctx, app))
	if err != nil || st == nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	where := `WHERE status != 'pending' AND status != 'expired' `
	var args []any
	if search = strings.TrimSpace(search); search != "" {
		like := "%" + likeEscape(search) + "%"
		where += `AND (reference LIKE ? ESCAPE '\' OR customer_email LIKE ? ESCAPE '\' OR customer_name LIKE ? ESCAPE '\') `
		args = append(args, like, like, like)
	}
	var total int
	if err := st.admin.QueryRowContext(ctx, `SELECT count(*) FROM rx_subscriptions `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	list, err := querySubscriptions(ctx, st, where+`ORDER BY created_at DESC, rowid DESC LIMIT ? OFFSET ?`, append(args, size, (page-1)*size)...)
	return list, total, err
}

// PaymentCount is how many payments a stage of an app has recorded, e.g.
// the simulated payments of preview tests.
func (p *Platform) PaymentCount(ctx context.Context, app, stageName string) int {
	st, err := p.loadStage(app, stageName)
	if err != nil || st == nil {
		return 0
	}
	n := 0
	st.admin.QueryRowContext(ctx, `SELECT count(*) FROM rx_payments`).Scan(&n)
	return n
}

// PaidFor is what one payment was for, as the admin panel shows it: the
// items of the checkout and, when the payment's reference names a row of
// a table ("order-12", "booking_3", "invoice #7"), that row.
type PaidFor struct {
	Items string
	Table string
	RowID int64
}

var referenceRowRE = regexp.MustCompile(`^([A-Za-z][A-Za-z_]*?)[\s_#:-]*(\d+)$`)

// PaymentsPaidFor maps the payment ids of a list to what each paid for,
// read from the same stage as PaymentsPage.
func (p *Platform) PaymentsPaidFor(ctx context.Context, app string, list []Payment) map[string]PaidFor {
	out := map[string]PaidFor{}
	st, err := p.loadStage(app, p.AdminStageFor(ctx, app))
	if err != nil || st == nil {
		return out
	}
	for _, pm := range list {
		var pf PaidFor
		var raw string
		if st.admin.QueryRowContext(ctx, `SELECT items FROM rx_payments WHERE id = ?`, pm.ID).Scan(&raw) == nil {
			var items []checkoutItem
			if json.Unmarshal([]byte(raw), &items) == nil {
				var parts []string
				for _, it := range items {
					if it.Quantity > 1 {
						parts = append(parts, fmt.Sprintf("%d × %s", it.Quantity, it.Name))
					} else {
						parts = append(parts, it.Name)
					}
				}
				pf.Items = strings.Join(parts, ", ")
			}
		}
		if m := referenceRowRE.FindStringSubmatch(strings.TrimSpace(pm.Reference)); m != nil {
			word := strings.ToLower(strings.TrimRight(m[1], "_"))
			id, _ := strconv.ParseInt(m[2], 10, 64)
			for _, t := range st.def.Tables {
				name := strings.ToLower(t.Name)
				if name != word && name != word+"s" && name != word+"es" && strings.TrimSuffix(name, "s") != word {
					continue
				}
				var one int
				if st.admin.QueryRowContext(ctx, "SELECT 1 FROM "+quote(t.Name)+" WHERE id = ?", id).Scan(&one) == nil {
					pf.Table, pf.RowID = t.Name, id
					break
				}
			}
		}
		out[pm.ID] = pf
	}
	return out
}
