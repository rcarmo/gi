package inference

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The response is a projection for Piclaw's workbench panel. Never include
// provider headers, raw payloads or account identifiers in this projection.
type allowanceUsage struct {
	Plan         *string             `json:"plan"`
	CheckedAt    time.Time           `json:"checkedAt"`
	Allowed      *bool               `json:"allowed"`
	LimitReached *bool               `json:"limitReached"`
	Windows      []allowanceWindow   `json:"windows"`
	Allowances   []reportedAllowance `json:"allowances,omitempty"`
	Balance      *allowanceBalance   `json:"balance,omitempty"`
	Credits      *allowanceCredits   `json:"credits,omitempty"`
	Details      []allowanceDetail   `json:"details,omitempty"`
}

type allowanceDetail struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type allowanceWindow struct {
	LimitName       string     `json:"limitName"`
	MeteredFeature  *string    `json:"meteredFeature"`
	Kind            string     `json:"kind"`
	UsedPercent     float64    `json:"usedPercent"`
	DurationSeconds *int64     `json:"durationSeconds"`
	ResetsAt        *time.Time `json:"resetsAt"`
	PeriodBasis     string     `json:"periodBasis,omitempty"`
	LimitReached    bool       `json:"limitReached,omitempty"`
}

type allowanceBalance struct {
	Currency   string   `json:"currency"`
	Available  float64  `json:"available"`
	MonthSpend *float64 `json:"monthSpend"`
}

type allowanceCredits struct {
	Unlimited bool    `json:"unlimited"`
	Balance   *string `json:"balance"`
}

type reportedAllowance struct {
	QuotaID                string     `json:"quotaId"`
	Label                  string     `json:"label"`
	Unit                   string     `json:"unit"`
	Entitlement            *float64   `json:"entitlement"`
	Remaining              *float64   `json:"remaining"`
	RemainingPercent       *float64   `json:"remainingPercent"`
	RemainingPercentSource string     `json:"remainingPercentSource"`
	Unlimited              bool       `json:"unlimited"`
	OverageCount           *float64   `json:"overageCount"`
	OveragePermitted       *bool      `json:"overagePermitted"`
	CreditsUsed            *float64   `json:"creditsUsed"`
	ResetsAt               *time.Time `json:"resetsAt"`
}

type quotaObject = map[string]any

func normalizeAllowance(provider string, payload quotaObject, now time.Time) *allowanceUsage {
	u := &allowanceUsage{CheckedAt: now, Windows: []allowanceWindow{}}
	switch provider {
	case "openai", "openai-codex":
		u.Plan = quotaText(payload["plan_type"])
		limits := quotaMap(payload["rate_limit"])
		u.Allowed, u.LimitReached = quotaBool(limits["allowed"]), quotaBool(limits["limit_reached"])
		appendCodexWindows(u, limits, "Codex", nil)
		appendCodexWindows(u, quotaMap(payload["code_review_rate_limit"]), "Code Review", new("code_review"))
		if limits, ok := payload["additional_rate_limits"].([]any); ok {
			for _, v := range limits[:min(len(limits), 20)] {
				item := quotaMap(v)
				if name := quotaText(item["limit_name"]); name != nil {
					appendCodexWindows(u, quotaMap(item["rate_limit"]), *name, quotaText(item["metered_feature"]))
				}
			}
		}
		for _, source := range []quotaObject{payload, limits, quotaMap(payload["spend_control"]), quotaMap(payload["spendControl"])} {
			limit := quotaMap(source["individual_limit"])
			if limit == nil {
				limit = quotaMap(source["individualLimit"])
			}
			if limit != nil {
				appendCodexCreditWindow(u, limit)
				break
			}
		}
		if credits := quotaMap(payload["credits"]); credits != nil {
			var balance *string
			if value := quotaNumber(credits["balance"]); value != nil {
				balance = new(strconv.FormatFloat(*value, 'f', -1, 64))
			}
			u.Credits = &allowanceCredits{Unlimited: quotaTrue(credits["unlimited"]), Balance: balance}
		}
	case "anthropic":
		for k, v := range payload {
			part := strings.SplitN(k, "_", 3)
			if len(part) < 2 {
				continue
			}
			n := map[string]int64{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10}[part[0]]
			if n == 0 {
				continue
			}
			seconds := n * 3600
			if part[1] == "day" {
				seconds *= 24
			} else if part[1] != "hour" {
				continue
			}
			window := quotaMap(v)
			share := quotaPositive(window["utilization"])
			if share == nil {
				continue
			}
			name := strconv.FormatInt(n, 10) + " " + part[1]
			if n != 1 {
				name += "s"
			}
			var feature *string
			if len(part) == 3 && part[2] != "" {
				feature = &part[2]
				name += " · " + strings.ReplaceAll(*feature, "_", " ")
			}
			u.Windows = append(u.Windows, allowanceWindow{LimitName: name, MeteredFeature: feature, Kind: "secondary", UsedPercent: *share, DurationSeconds: &seconds, ResetsAt: quotaDate(window["resets_at"])})
		}
		slices.SortFunc(u.Windows, func(a, b allowanceWindow) int {
			if *a.DurationSeconds != *b.DurationSeconds {
				return int(*a.DurationSeconds - *b.DurationSeconds)
			}
			return strings.Compare(a.LimitName, b.LimitName)
		})
		if len(u.Windows) > 0 {
			u.Windows[0].Kind = "primary"
		}
		if limits, ok := payload["limits"].([]any); ok {
			for _, value := range limits[:min(len(limits), 20)] {
				limit := quotaMap(value)
				if limit["kind"] != "weekly_scoped" || limit["group"] != "weekly" {
					continue
				}
				model := quotaMap(quotaMap(limit["scope"])["model"])
				name, feature, used := quotaText(model["display_name"]), quotaText(model["id"]), quotaPositive(limit["percent"])
				if name == nil || used == nil || strings.EqualFold(*name, "All models") {
					continue
				}
				if feature == nil {
					feature = name
				}
				if strings.HasSuffix(*feature, "all_models") {
					continue
				}
				u.Windows = append(u.Windows, allowanceWindow{LimitName: *name, MeteredFeature: feature, Kind: "secondary", UsedPercent: *used, DurationSeconds: new(int64(7 * 86400)), ResetsAt: quotaDate(limit["resets_at"]), LimitReached: *used >= 100})
			}
		}
		if extra := quotaBool(quotaMap(payload["extra_usage"])["is_enabled"]); extra != nil {
			value := "Off"
			if *extra {
				value = "On"
			}
			u.Details = []allowanceDetail{{Label: "Extra usage", Value: value}}
		}
	case "github-copilot":
		u.Plan = quotaText(payload["copilot_plan"])
		reset := firstQuotaDate(payload["quota_reset_date_utc"], payload["quota_reset_date"], payload["limited_user_reset_date"])
		quotas := quotaMap(payload["quota_snapshots"])
		for _, item := range []struct{ id, label, unit string }{{"premium_models", "AI credits", "credits"}, {"premium_interactions", "Premium requests", "requests"}, {"chat", "Chat", "requests"}, {"completions", "Completions", "requests"}} {
			q := quotaMap(quotas[item.id])
			if q == nil {
				continue
			}
			allowance := reportedAllowance{QuotaID: item.id, Label: item.label, Unit: item.unit,
				Entitlement: quotaPositive(q["entitlement"]), Remaining: firstQuotaNumber(q["quota_remaining"], q["remaining"]),
				RemainingPercent: quotaPositive(q["percent_remaining"]), Unlimited: quotaTrue(q["unlimited"]),
				OverageCount: quotaPositive(q["overage_count"]), OveragePermitted: quotaBool(q["overage_permitted"]),
				CreditsUsed: quotaPositive(q["credits_used"]), ResetsAt: firstQuotaDate(q["reset_at"], q["quota_reset_at"], reset), RemainingPercentSource: "unknown"}
			if allowance.RemainingPercent != nil {
				allowance.RemainingPercentSource = "reported"
			} else if entitlement := allowance.Entitlement; entitlement != nil && *entitlement > 0 {
				if allowance.Remaining != nil {
					allowance.RemainingPercent = new(100 * *allowance.Remaining / *entitlement)
				} else if allowance.CreditsUsed != nil {
					allowance.RemainingPercent = new(100 - 100**allowance.CreditsUsed / *entitlement)
				}
				if allowance.RemainingPercent != nil {
					allowance.RemainingPercentSource = "quantity-estimate"
				}
			}
			if allowance.RemainingPercent != nil {
				*allowance.RemainingPercent = min(100, max(0, *allowance.RemainingPercent))
			}
			u.Allowances = append(u.Allowances, allowance)
		}
		for _, a := range u.Allowances {
			if a.Unlimited || a.RemainingPercent == nil || a.QuotaID == "completions" {
				continue
			}
			w := allowanceWindow{LimitName: a.Label, MeteredFeature: &a.QuotaID, Kind: "primary", UsedPercent: 100 - *a.RemainingPercent, ResetsAt: a.ResetsAt}
			if a.ResetsAt != nil {
				w.DurationSeconds = new(int64(a.ResetsAt.Sub(a.ResetsAt.AddDate(0, -1, 0)).Seconds()))
				w.PeriodBasis = "calendar-month-estimate"
			}
			u.Windows = append(u.Windows, w)
			break
		}
	case "opencode-go":
		usage := quotaMap(payload["usage"])
		exhausted := false
		for _, item := range []struct {
			id, label, kind string
			seconds         int64
		}{{"rolling", "Rolling", "primary", 5 * 3600}, {"weekly", "Weekly", "secondary", 7 * 86400}, {"monthly", "Monthly", "secondary", 0}} {
			w := quotaMap(usage[item.id])
			used := quotaPositive(w["percent"])
			reset := quotaDate(w["resetsAt"])
			status, _ := w["status"].(string)
			if used == nil || *used > 100 || reset == nil || (status != "ok" && status != "rate-limited") {
				return nil
			}
			window := allowanceWindow{LimitName: item.label, Kind: item.kind, UsedPercent: *used, ResetsAt: reset, LimitReached: status == "rate-limited"}
			if item.seconds > 0 {
				window.DurationSeconds = &item.seconds
			}
			exhausted = exhausted || window.LimitReached
			u.Windows = append(u.Windows, window)
		}
		u.Allowed, u.LimitReached = new(!exhausted), &exhausted
	case "radius":
		currency := quotaText(payload["currency"])
		available := quotaNumber(quotaMap(payload["balance"])["available"])
		if available == nil || currency == nil || len(*currency) != 3 {
			return nil
		}
		u.Balance = &allowanceBalance{Currency: strings.ToUpper(*currency), Available: *available, MonthSpend: quotaPositive(quotaMap(payload["current_period"])["actual_charged"])}
	case "xai":
		cfg := quotaMap(payload["config"])
		u.Plan = quotaText(cfg["subscriptionTier"])
		if u.Plan == nil {
			u.Plan = quotaText(payload["subscriptionTier"])
		}
		current := quotaMap(cfg["currentPeriod"])
		reset := quotaDate(current["end"])
		start := quotaDate(current["start"])
		if reset == nil {
			start, reset = quotaDate(cfg["billingPeriodStart"]), quotaDate(cfg["billingPeriodEnd"])
		}
		used := quotaPositive(cfg["creditUsagePercent"])
		if used == nil {
			if cap, amount := quotaAmount(cfg["onDemandCap"]), quotaAmount(cfg["onDemandUsed"]); cap != nil && *cap > 0 && amount != nil {
				used = quotaPositive(100 * *amount / *cap)
			}
		}
		if used != nil {
			w := allowanceWindow{LimitName: "Grok", Kind: "primary", UsedPercent: *used, ResetsAt: reset}
			if start != nil && reset != nil && reset.After(*start) {
				w.DurationSeconds = new(int64(reset.Sub(*start).Seconds()))
			}
			u.Windows = append(u.Windows, w)
			u.LimitReached = new(*used >= 100)
		}
		if cents := quotaAmount(cfg["prepaidBalance"]); cents != nil && math.Trunc(*cents) == *cents {
			u.Balance = &allowanceBalance{Currency: "USD", Available: *cents / 100}
		}
	}
	if len(u.Windows) == 0 && len(u.Allowances) == 0 && len(u.Details) == 0 && u.Balance == nil && u.Credits == nil && u.Allowed == nil && u.LimitReached == nil {
		return nil
	}
	return u
}

func appendCodexCreditWindow(usage *allowanceUsage, limit quotaObject) {
	cap := quotaPositive(limit["limit"])
	if cap == nil || *cap <= 0 {
		return
	}
	remaining := firstQuotaNumber(limit["remaining_percent"], limit["remainingPercent"])
	var usedPercent float64
	if remaining != nil {
		usedPercent = 100 - *remaining
	} else if used := quotaPositive(limit["used"]); used != nil {
		usedPercent = *used / *cap * 100
	} else {
		return
	}
	if math.IsInf(usedPercent, 0) || math.IsNaN(usedPercent) {
		return
	}
	reset := firstQuotaDate(limit["resets_at"], limit["reset_at"], limit["resetsAt"])
	window := allowanceWindow{LimitName: "Monthly credits", MeteredFeature: new("credits"), Kind: "primary", UsedPercent: max(0, usedPercent), ResetsAt: reset}
	if reset != nil {
		window.DurationSeconds = new(int64(reset.Sub(reset.AddDate(0, -1, 0)).Seconds()))
		window.PeriodBasis = "calendar-month-estimate"
	}
	usage.Windows = append(usage.Windows, window)
}

func appendCodexWindows(usage *allowanceUsage, limits quotaObject, name string, feature *string) {
	for _, kind := range []string{"primary", "secondary"} {
		entry := quotaMap(limits[kind+"_window"])
		used := quotaPositive(entry["used_percent"])
		if used == nil {
			continue
		}
		w := allowanceWindow{LimitName: name, MeteredFeature: feature, Kind: kind, UsedPercent: *used, ResetsAt: quotaDate(entry["reset_at"])}
		if v := quotaPositive(entry["limit_window_seconds"]); v != nil && *v >= 1 && *v <= 8640000000000 {
			w.DurationSeconds = new(int64(*v))
		}
		usage.Windows = append(usage.Windows, w)
	}
}

func quotaMap(v any) quotaObject { x, _ := v.(map[string]any); return x }
func quotaText(v any) *string {
	x, ok := v.(string)
	if !ok || x == "" || len(x) > 120 {
		return nil
	}
	return &x
}
func quotaBool(v any) *bool {
	x, ok := v.(bool)
	if !ok {
		return nil
	}
	return &x
}
func quotaTrue(v any) bool { x, _ := v.(bool); return x }
func quotaNumber(v any) *float64 {
	var n float64
	switch v := v.(type) {
	case float64:
		n = v
	case string:
		var err error
		n, err = strconv.ParseFloat(v, 64)
		if err != nil {
			return nil
		}
	default:
		return nil
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return nil
	}
	return &n
}
func quotaPositive(v any) *float64 {
	n := quotaNumber(v)
	if n != nil && *n < 0 {
		return nil
	}
	return n
}
func firstQuotaNumber(values ...any) *float64 {
	for _, v := range values {
		if n := quotaPositive(v); n != nil {
			return n
		}
	}
	return nil
}
func quotaAmount(v any) *float64 {
	a := quotaMap(v)
	if a == nil {
		return nil
	}
	if n, ok := a["val"]; ok {
		return quotaPositive(n)
	}
	return new(0.0)
}
func quotaDate(v any) *time.Time {
	if t, ok := v.(*time.Time); ok {
		return t
	}
	if str, ok := v.(string); ok {
		for _, layout := range []string{time.RFC3339Nano, time.DateOnly} {
			if t, err := time.Parse(layout, str); err == nil {
				return &t
			}
		}
	}
	if n := quotaPositive(v); n != nil && *n > 0 && *n < 253402300800 {
		t := time.Unix(int64(*n), 0).UTC()
		return &t
	}
	return nil
}
func firstQuotaDate(values ...any) *time.Time {
	for _, v := range values {
		if t := quotaDate(v); t != nil {
			return t
		}
	}
	return nil
}
