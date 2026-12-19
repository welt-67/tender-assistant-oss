package fit

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

type Scope string

const (
	ScopeFireAlarm    Scope = "fire_alarm"
	ScopeSprinkler    Scope = "sprinkler"
	ScopeSmokeVent    Scope = "smoke_vent"
	ScopeVoiceAlarm   Scope = "voice_alarm"
	ScopeGasExtinguis Scope = "gas_extinguishing"
	ScopeExtinguisher Scope = "extinguisher"
)

var scopePrefixes = []struct {
	prefix string
	scope  Scope
}{
	{"brandmelde", ScopeFireAlarm},
	{"sprinkler", ScopeSprinkler},
	{"rauchabzug", ScopeSmokeVent},
	{"wärmeabzug", ScopeSmokeVent},
	{"entrauchung", ScopeSmokeVent},
	{"sprachalarm", ScopeVoiceAlarm},
	{"gaslösch", ScopeGasExtinguis},
	{"feuerlöscher", ScopeExtinguisher},
}

var scopeWords = map[string]Scope{"bma": ScopeFireAlarm, "14675": ScopeFireAlarm, "rwa": ScopeSmokeVent, "saa": ScopeVoiceAlarm, "ela": ScopeVoiceAlarm}

var negations = map[string]bool{"nicht": true, "keine": true, "kein": true, "keinen": true, "ausgenommen": true, "ohne": true}

var reSentence = regexp.MustCompile(`[.;\n]+\s*`)

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func Scopes(text string) []Scope {
	seen := map[Scope]bool{}
	for _, sentence := range reSentence.Split(text, -1) {
		for _, w := range words(sentence) {
			if negations[w] {
				break
			}
			if s, ok := scopeWords[w]; ok {
				seen[s] = true
				continue
			}
			for _, p := range scopePrefixes {
				if strings.HasPrefix(w, p.prefix) {
					seen[p.scope] = true
				}
			}
		}
	}
	out := make([]Scope, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func overlap(a, b []Scope) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

func Join(s []Scope) string {
	parts := make([]string, len(s))
	for i, x := range s {
		parts[i] = string(x)
	}
	return strings.Join(parts, ",")
}
