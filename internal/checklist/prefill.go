package checklist

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/api"
)

const referenzlisteMax = 5

type Prefill struct {
	Company    api.Company
	Fields     []api.PrefilledField
	References []api.Reference
	Evidence   []api.Evidence
}

func blank(p *string) bool { return p == nil || strings.TrimSpace(*p) == "" }

func (v Vault) mergedCompany() (api.Company, []api.PrefilledField) {
	c, lib := v.Company, v.Library.Company
	var fields []api.PrefilledField
	add := func(key, value string) {
		if src, ok := v.Library.CompanySources[key]; ok {
			fields = append(fields, api.PrefilledField{Field: key, Value: value, Source: src})
		}
	}
	if strings.TrimSpace(c.Name) == "" && lib.Name != "" {
		c.Name = lib.Name
		add("vault.company.name", lib.Name)
	}
	if blank(c.LegalForm) && !blank(lib.LegalForm) {
		c.LegalForm = lib.LegalForm
		add("vault.company.legalForm", *lib.LegalForm)
	}
	if (blank(c.Street) || blank(c.Zip) || blank(c.City)) && !blank(lib.Street) {
		c.Street, c.Zip, c.City = lib.Street, lib.Zip, lib.City
		add("vault.company.address", *lib.Street+", "+*lib.Zip+" "+*lib.City)
	}
	if blank(c.RegisterNumber) && !blank(lib.RegisterNumber) {
		c.RegisterNumber, c.RegisterCourt = lib.RegisterNumber, lib.RegisterCourt
		value := *lib.RegisterNumber
		if !blank(lib.RegisterCourt) {
			value = *lib.RegisterCourt + " " + value
		}
		add("vault.company.registerNumber", value)
	}
	if blank(c.VatId) && !blank(lib.VatId) {
		c.VatId = lib.VatId
		add("vault.company.vatId", *lib.VatId)
	}
	if c.Employees == nil && lib.Employees != nil {
		c.Employees = lib.Employees
		add("vault.company.employees", strconv.Itoa(*lib.Employees))
	}
	if blank(c.ContactName) && blank(c.ContactEmail) && (!blank(lib.ContactName) || !blank(lib.ContactEmail)) {
		c.ContactName, c.ContactEmail, c.ContactPhone = lib.ContactName, lib.ContactEmail, lib.ContactPhone
		parts := []string{}
		for _, p := range []*string{lib.ContactName, lib.ContactPhone, lib.ContactEmail} {
			if !blank(p) {
				parts = append(parts, *p)
			}
		}
		add("vault.company.contact", strings.Join(parts, ", "))
	}
	if c.Turnover == nil || len(*c.Turnover) == 0 {
		if ts := v.Library.Turnover; len(ts) > 0 {
			c.Turnover = &ts
			for _, t := range ts {
				if src, ok := v.Library.TurnoverSources[t.Year]; ok {
					fields = append(fields, api.PrefilledField{Field: "vault.company.turnover", Value: strconv.Itoa(t.Year), Source: src})
				}
			}
		}
	}
	return c, fields
}

func (v Vault) referencesFor(items []api.ChecklistItem) ([]api.Reference, []api.Evidence) {
	byID := map[string]api.Reference{}
	for _, r := range v.references() {
		byID[r.Id.String()] = r
	}
	var refs []api.Reference
	var evs []api.Evidence
	seen := map[string]bool{}
	asked := false
	for _, it := range items {
		if it.Type != "reference" {
			continue
		}
		asked = true
		if it.Evidence == nil {
			continue
		}
		for _, e := range *it.Evidence {
			if r, ok := byID[e.Id]; ok && !seen[e.Id] {
				seen[e.Id] = true
				refs, evs = append(refs, r), append(evs, e)
			}
		}
	}
	if asked {
		return refs, evs
	}
	all := v.references()
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i].FinishedOn, all[j].FinishedOn
		return a != nil && (b == nil || a.Time.After(b.Time))
	})
	for _, r := range all {
		if len(refs) == referenzlisteMax {
			break
		}
		if r.ApprovedForSharing == nil || !*r.ApprovedForSharing {
			continue
		}
		refs = append(refs, r)
		evs = append(evs, v.evidence("reference", r.Id, r.ProjectName+" ("+r.Client+")"))
	}
	return refs, evs
}

func LoadPrefill(ctx context.Context, tx pgx.Tx, tenderID uuid.UUID) (Prefill, error) {
	in, err := load(ctx, tx, tenderID)
	if err != nil {
		return Prefill{}, err
	}
	cl := Evaluate(in.reqs, in.vault, in.deadline, in.now)
	var p Prefill
	p.Company, p.Fields = in.vault.mergedCompany()
	p.References, p.Evidence = in.vault.referencesFor(cl.Items)
	return p, nil
}
