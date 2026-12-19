package fit

import (
	"regexp"
	"strings"
)

var reNorm = regexp.MustCompile(`DIN[\s-]*(EN[\s-]*)?(\d{3,5})`)

type Proof string

const (
	ProofTaxClearance      Proof = "tax_clearance"
	ProofSocialSecurity    Proof = "social_security"
	ProofAccidentInsurance Proof = "accident_insurance"
	ProofCraftsRegister    Proof = "crafts_register"
	ProofCommercialReg     Proof = "commercial_register"
	ProofPrequalification  Proof = "prequalification"
	ProofVdS               Proof = "vds"
	ProofLiability         Proof = "liability_insurance"
)

type proofRule struct {
	proof Proof
	any   []string
}

var proofRules = []proofRule{
	{ProofSocialSecurity, []string{"krankenkasse", "sozialversicherung", "einzugsstelle"}},
	{ProofAccidentInsurance, []string{"berufsgenossenschaft", "unfallversicherung"}},
	{ProofTaxClearance, []string{"finanzamt", "steuersachen", "steuerlicheunbedenklichkeit", "unbedenklichkeitsbescheinigungsteuer"}},
	{ProofCraftsRegister, []string{"handwerksrolle", "zulassungsfreierhandwerke", "handwerkskarte"}},
	{ProofCommercialReg, []string{"handelsregister"}},
	{ProofPrequalification, []string{"pqvob", "praequalifi", "präqualifi"}},
	{ProofVdS, []string{"vds"}},
	{ProofLiability, []string{"betriebshaftpflicht", "haftpflichtversicherung"}},
}

var foldReplacer = strings.NewReplacer(" ", "", "-", "", "ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", ".", "", "/", "")

func Fold(s string) string { return foldReplacer.Replace(strings.ToLower(s)) }

func Canonical(name string) Proof {
	f := Fold(name)
	if f == "" {
		return ""
	}
	if m := reNorm.FindStringSubmatch(strings.ToUpper(name)); m != nil {
		return Proof("din" + strings.ToLower(strings.Trim(m[1], " -")) + m[2])
	}
	for _, r := range proofRules {
		for _, s := range r.any {
			if strings.Contains(f, Fold(s)) {
				return r.proof
			}
		}
	}
	return Proof("name:" + f)
}

func SameProof(have, want string) bool {
	h, w := Canonical(have), Canonical(want)
	if h == "" || w == "" {
		return false
	}
	if h == w {
		return true
	}
	if strings.HasPrefix(string(h), "name:") && strings.HasPrefix(string(w), "name:") {
		hs, ws := strings.TrimPrefix(string(h), "name:"), strings.TrimPrefix(string(w), "name:")
		return strings.Contains(hs, ws) || strings.Contains(ws, hs)
	}
	return false
}

func Scoped(p Proof) bool { return p == ProofVdS || strings.HasPrefix(string(p), "name:") }
