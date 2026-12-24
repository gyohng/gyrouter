package quota

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// span writes the length of a window in words: 5 hours, 1 week.
func span(n int, unit string) string {
	if n != 1 {
		unit += "s"
	}

	return fmt.Sprintf("%d %s", n, unit)
}

// number is a figure that some vendors write as 12.5 and others as "12.50".
type number float64

func (n *number) UnmarshalJSON(b []byte) error {
	f, err := strconv.ParseFloat(strings.Trim(string(b), `"`), 64)
	*n = number(f)

	return err
}

var openrouterUnits = map[string]string{"daily": "day", "weekly": "week", "monthly": "month"}

func openrouter(body []byte) (Reading, error) {
	var got struct {
		Data struct {
			Limit     *float64 `json:"limit"`
			Remaining float64  `json:"limit_remaining"`
			Daily     float64  `json:"usage_daily"`
			Weekly    float64  `json:"usage_weekly"`
			Monthly   float64  `json:"usage_monthly"`
			Free      bool     `json:"is_free_tier"`

			Budgets []struct {
				Scope string    `json:"scope"`
				Every string    `json:"reset_interval"`
				Reset time.Time `json:"resets_at"`
			} `json:"budgets"`
		} `json:"data"`
	}

	if err := parse(body, &got); err != nil {
		return Reading{}, err
	}

	d, r := got.Data, Reading{}

	if d.Free {
		r.Plan = "Free tier"
	}

	if d.Limit != nil {
		q := Quota{Name: "Key limit", Amount: *d.Limit - d.Remaining, Limit: *d.Limit, Unit: "USD"}

		for _, b := range d.Budgets {
			if unit := openrouterUnits[b.Every]; b.Scope == "key_limit" && unit != "" {
				q.Name, q.ResetAt = "Key limit, "+span(1, unit), stamp(b.Reset)
			}
		}

		r.Quotas = append(r.Quotas, q)
	}

	r.Quotas = append(r.Quotas,
		Quota{Name: "Today, UTC", Amount: d.Daily, Unit: "USD"},
		Quota{Name: "This week", Amount: d.Weekly, Unit: "USD"},
		Quota{Name: "This month", Amount: d.Monthly, Unit: "USD"})

	return r, nil
}

var (
	zaiUnits = map[int]string{1: "day", 3: "hour", 5: "month", 6: "week"}
	zaiKinds = map[string]string{"TIME_LIMIT": "Tools", "CREDIT_LIMIT": "Credits"}
)

func zai(body []byte) (Reading, error) {
	var got struct {
		Success bool   `json:"success"`
		Msg     string `json:"msg"`
		Data    struct {
			Level  string `json:"level"`
			Limits []struct {
				Type       string  `json:"type"`
				Unit       int     `json:"unit"`
				Number     int     `json:"number"`
				Percentage float64 `json:"percentage"`
				Reset      int64   `json:"nextResetTime"`
			} `json:"limits"`
		} `json:"data"`
	}

	if err := parse(body, &got); err != nil {
		return Reading{}, err
	}

	if !got.Success {
		return Reading{}, errors.New(got.Msg)
	}

	r := Reading{Plan: got.Data.Level}

	for _, l := range got.Data.Limits {
		name := span(l.Number, zaiUnits[l.Unit])
		if what := zaiKinds[l.Type]; what != "" {
			name = what + ", " + name
		}

		r.Quotas = append(r.Quotas, Quota{name, l.Percentage, 100, "%", l.Reset})
	}

	return r, nil
}

const tooLittle = "The balance is not enough to make a call"

func deepseek(body []byte) (Reading, error) {
	var got struct {
		Available bool `json:"is_available"`
		Balances  []struct {
			Currency string `json:"currency"`
			Total    number `json:"total_balance"`
		} `json:"balance_infos"`
	}

	if err := parse(body, &got); err != nil {
		return Reading{}, err
	}

	var r Reading

	if !got.Available {
		r.Refused = tooLittle
	}

	for _, b := range got.Balances {
		r.Quotas = append(r.Quotas, Quota{Name: "Balance", Amount: float64(b.Total), Unit: b.Currency})
	}

	return r, nil
}

func moonshot(body []byte) (Reading, error) {
	var got struct {
		Data struct {
			Available *float64 `json:"available_balance"`
		} `json:"data"`
	}

	if err := parse(body, &got); err != nil {
		return Reading{}, err
	}

	var r Reading

	if left := got.Data.Available; left != nil {
		r.Quotas = []Quota{{Name: "Balance", Amount: *left, Unit: "USD"}}

		if *left <= 0 {
			r.Refused = tooLittle
		}
	}

	return r, nil
}

// credits reads what was bought and what was spent of it.
func credits(body []byte) (Reading, error) {
	var got struct {
		Data struct {
			Total *float64 `json:"total_credits"`
			Used  float64  `json:"total_usage"`
		} `json:"data"`
	}

	if err := parse(body, &got); err != nil {
		return Reading{}, err
	}

	var r Reading

	if d := got.Data; d.Total != nil {
		r.Quotas = []Quota{{Name: "Balance", Amount: max(*d.Total-d.Used, 0), Unit: "USD"}}
	}

	return r, nil
}

var (
	kimiUnits  = map[string]string{"m": "minute", "h": "hour", "d": "day", "w": "week"}
	kimiMonths = map[string]string{"limit_month_total": "Month", "limit_month_code": "Month, code"}
)

func kimi(body []byte) (Reading, error) {
	var got struct {
		Usages map[string]struct {
			Used  float64   `json:"used_ratio"`
			Reset time.Time `json:"reset_time"`
		} `json:"usages"`
	}

	if err := parse(body, &got); err != nil {
		return Reading{}, err
	}

	var r Reading

	for name, u := range got.Usages {
		var (
			n    int
			unit string
		)

		// The windows are named limit_5h, limit_7d.
		if _, err := fmt.Sscanf(name, "limit_%d%s", &n, &unit); err == nil && kimiUnits[unit] != "" {
			name = span(n, kimiUnits[unit])
		}

		name = cmp.Or(kimiMonths[name], name)

		r.Quotas = append(r.Quotas, Quota{name, u.Used * 100, 100, "%", u.Reset.UnixMilli()})
	}

	slices.SortFunc(r.Quotas, func(a, b Quota) int {
		return cmp.Or(cmp.Compare(a.ResetAt, b.ResetAt), cmp.Compare(a.Name, b.Name))
	})

	return r, nil
}

func minimax(body []byte) (Reading, error) {
	var got struct {
		Base struct {
			Code int    `json:"status_code"`
			Msg  string `json:"status_msg"`
		} `json:"base_resp"`
		Models []struct {
			Name string `json:"model_name"`

			// What these call usage is what is left of the total.
			Total      float64 `json:"current_interval_total_count"`
			Left       float64 `json:"current_interval_usage_count"`
			End        int64   `json:"end_time"`
			WeekTotal  float64 `json:"current_weekly_total_count"`
			WeekLeft   float64 `json:"current_weekly_usage_count"`
			WeeklyEnds int64   `json:"weekly_end_time"`
		} `json:"model_remains"`
	}

	if err := parse(body, &got); err != nil {
		return Reading{}, err
	}

	if got.Base.Code != 0 {
		return Reading{}, errors.New(got.Base.Msg)
	}

	var r Reading

	for _, m := range got.Models {
		if m.Total > 0 {
			name := m.Name + ", 5 hours"
			r.Quotas = append(r.Quotas, Quota{name, m.Total - m.Left, m.Total, "requests", millis(m.End)})
		}

		if m.WeekTotal > 0 {
			name, used := m.Name+", 7 days", m.WeekTotal-m.WeekLeft
			r.Quotas = append(r.Quotas, Quota{name, used, m.WeekTotal, "requests", millis(m.WeeklyEnds)})
		}
	}

	return r, nil
}

// cents is money as xAI writes it: {"val": 1250} is twelve dollars and a half.
type cents struct {
	Val number `json:"val"`
}

func (c cents) dollars() float64 { return float64(c.Val) / 100 }

func grok(body []byte) (Reading, error) {
	var got struct {
		Tier   string `json:"subscription_tier"`
		Config struct {
			Used   *float64 `json:"creditUsagePercent"`
			Period struct {
				Type string    `json:"type"` // USAGE_PERIOD_TYPE_WEEKLY
				End  time.Time `json:"end"`
			} `json:"currentPeriod"`

			Cap     cents     `json:"onDemandCap"`
			Spent   cents     `json:"onDemandUsed"`
			Prepaid *cents    `json:"prepaidBalance"`
			Ends    time.Time `json:"billingPeriodEnd"`
		} `json:"config"`
	}

	if err := parse(body, &got); err != nil {
		return Reading{}, err
	}

	c, r := got.Config, Reading{Plan: got.Tier}

	if c.Used != nil {
		name := "1 month"
		if strings.HasSuffix(c.Period.Type, "WEEKLY") {
			name = "1 week"
		}

		r.Quotas = append(r.Quotas, Quota{name, *c.Used, 100, "%", stamp(c.Period.End)})
	}

	if c.Cap.Val > 0 {
		spent := Quota{"On demand", c.Spent.dollars(), c.Cap.dollars(), "USD", stamp(c.Ends)}
		r.Quotas = append(r.Quotas, spent)
	}

	if c.Prepaid != nil {
		r.Quotas = append(r.Quotas, Quota{Name: "Prepaid", Amount: c.Prepaid.dollars(), Unit: "USD"})
	}

	return r, nil
}

// stamp is a time in unix ms. One the answer leaves out is no time, not the year 1.
func stamp(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}

	return t.UnixMilli()
}

// millis is a unix time that some answers give in seconds and others in milliseconds.
func millis(t int64) int64 {
	if t < 1e12 {
		return t * 1000
	}

	return t
}
