package evalflow

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/welt-67/tender-assistant/internal/fit"
)

var foldReplacer = strings.NewReplacer(" ", "", "-", "", "_", "", ".", "", ",", "", "(", "", ")", "",
	"ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")

func fold(s string) string { return foldReplacer.Replace(strings.ToLower(s)) }

func looseContains(have, want string) bool {
	h, w := fold(have), fold(want)
	if h == "" || w == "" {
		return false
	}
	if strings.Contains(h, w) || strings.Contains(w, h) {
		return true
	}
	words := strings.Fields(strings.ToLower(want))
	for _, word := range words {
		if !strings.Contains(h, fold(word)) {
			return false
		}
	}
	return len(words) > 1
}

var berlin = func() *time.Location {
	l, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return time.FixedZone("CET", 3600)
	}
	return l
}()

func parseWhen(s string) (time.Time, bool, bool) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true, true
	}
	if t, err := time.ParseInLocation("2006-01-02", s, berlin); err == nil {
		return t, false, true
	}
	return time.Time{}, false, false
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(n), ",", "."), 64)
		return f, err == nil
	}
	return 0, false
}

func matchValue(want, got any) bool {
	if got == nil {
		return false
	}
	switch w := want.(type) {
	case bool:
		g, ok := got.(bool)
		return ok && g == w
	case float64:
		g, ok := number(got)
		return ok && math.Abs(g-w) < 1e-6
	case string:
		if wt, withTime, ok := parseWhen(w); ok {
			gs, isStr := got.(string)
			if !isStr {
				return false
			}
			gt, _, ok := parseWhen(gs)
			if !ok {
				return false
			}
			if withTime {
				return gt.Truncate(time.Minute).Equal(wt.Truncate(time.Minute))
			}
			return gt.In(berlin).Format("2006-01-02") == wt.Format("2006-01-02")
		}
		if wn, ok := number(w); ok {
			if gn, ok := number(got); ok {
				return math.Abs(gn-wn) < 1e-6
			}
		}
		switch g := got.(type) {
		case string:
			return looseContains(g, w)
		case []any:
			for _, x := range g {
				if matchValue(w, x) {
					return true
				}
			}
		}
		return false
	}
	return fmt.Sprint(want) == fmt.Sprint(got)
}

func sameProof(want, got any) bool {
	w, ok1 := want.(string)
	g, ok2 := got.(string)
	return ok1 && ok2 && fit.Canonical(w) == fit.Canonical(g) && !strings.HasPrefix(string(fit.Canonical(w)), "name:")
}

func matchAll(want, got map[string]any) (bool, []string) {
	var diff []string
	for k, w := range want {
		if !matchValue(w, got[k]) && !(k == "type" && sameProof(w, got[k])) {
			diff = append(diff, k)
		}
	}
	return len(diff) == 0, diff
}
