package ingest

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

type nrwNotice struct {
	ID           string     `json:"id"`
	Host         string     `json:"host"`
	Format       string     `json:"format"`
	NoticeType   string     `json:"noticeType"`
	Version      int        `json:"version"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	Buyer        string     `json:"buyer"`
	Place        string     `json:"place"`
	NUTS         string     `json:"nuts"`
	CPV          []string   `json:"cpv"`
	Procedure    string     `json:"procedure"`
	ValueCents   *int64     `json:"valueCents,omitempty"`
	DeadlineAt   *time.Time `json:"deadlineAt,omitempty"`
	PublishedAt  *time.Time `json:"publishedAt,omitempty"`
	PortalURL    string     `json:"portalUrl"`
	DocumentsURL string     `json:"documentsUrl,omitempty"`
	XML          string     `json:"xml"`
}

type errNotACall struct{ kind string }

func (e errNotACall) Error() string { return "not a call for competition: " + e.kind }

func parseNRWNotice(data []byte, id, host string) (nrwNotice, error) {
	root, err := parseTree(bytes.NewReader(data))
	if err != nil {
		return nrwNotice{}, fmt.Errorf("xml: %w", err)
	}
	n := nrwNotice{ID: id, Host: host, XML: string(data), Version: 1}
	switch root.name {
	case "NOTICE_NAT":
		err = parseNAT(root, &n)
	case "ContractNotice", "PriorInformationNotice", "ContractAwardNotice", "VoluntaryExAnteTransparencyNotice":
		err = parseEForms(root, &n)
	default:
		err = errNotACall{kind: root.name}
	}
	if err != nil {
		return n, err
	}
	if n.ID == "" || n.Title == "" || n.Buyer == "" {
		return n, fmt.Errorf("missing id, title or buyer")
	}
	if n.PortalURL == "" {
		n.PortalURL = noticeURL(host, n.ID)
	}
	n.CPV = dedupe(n.CPV)
	return n, nil
}

func noticeURL(host, id string) string {
	path := "/VMPSatellite/notice/"
	if host == "evergabe.blb.nrw.de" {
		path = "/Vergabe/notice/"
	}
	return "https://" + host + path + id
}

func parseEForms(root *node, n *nrwNotice) error {
	n.Format = "eforms"
	typ := root.first("NoticeTypeCode")
	if typ == nil {
		return errNotACall{kind: "eforms without NoticeTypeCode"}
	}
	n.NoticeType = strings.TrimSpace(typ.text)
	// Only calls for competition ("competition" list: cn-standard, cn-social, cn-desg, qu-sy, ...) and PINs used as
	// a call for competition (pin-cfc-*). Results, modifications and pure planning notices are skipped.
	if typ.attrs["listName"] != "competition" && !strings.HasPrefix(n.NoticeType, "pin-cfc") {
		return errNotACall{kind: n.NoticeType}
	}
	if v, err := strconv.Atoi(root.str("VersionID")); err == nil && v > 0 {
		n.Version = v
	}
	if id := noticeIDFromNote(root.str("ProcurementProject", "Note")); id != "" && n.ID == "" {
		n.ID = id
	}

	proj := root.first("ProcurementProject")
	n.Title = proj.str("Name")
	n.Description = proj.str("Description")
	lots := root.all("ProcurementProjectLot")
	if n.Title == "" && len(lots) > 0 {
		n.Title = lots[0].str("ProcurementProject", "Name")
	}

	orgs := map[string]*node{}
	for _, o := range root.all("UBLExtensions", "UBLExtension", "ExtensionContent", "EformsExtension", "Organizations", "Organization") {
		c := o.first("Company")
		if c != nil {
			orgs[c.str("PartyIdentification", "ID")] = c
		}
	}
	buyerOrg := orgs[root.str("ContractingParty", "Party", "PartyIdentification", "ID")]
	if buyerOrg != nil {
		n.Buyer = buyerOrg.str("PartyName", "Name")
	}

	locs := proj.all("RealizedLocation", "Address")
	for _, l := range lots {
		locs = append(locs, l.all("ProcurementProject", "RealizedLocation", "Address")...)
	}
	for _, a := range locs {
		if n.Place == "" {
			n.Place = a.str("CityName")
		}
		if n.NUTS == "" {
			n.NUTS = a.str("CountrySubentityCode")
		}
	}
	if buyerOrg != nil {
		if n.Place == "" {
			n.Place = buyerOrg.str("PostalAddress", "CityName")
		}
		if n.NUTS == "" {
			n.NUTS = buyerOrg.str("PostalAddress", "CountrySubentityCode")
		}
	}

	projects := []*node{proj}
	for _, l := range lots {
		projects = append(projects, l.first("ProcurementProject"))
	}
	for _, p := range projects {
		for _, c := range p.all("MainCommodityClassification", "ItemClassificationCode") {
			n.CPV = append(n.CPV, normCPV(c.text))
		}
		for _, c := range p.all("AdditionalCommodityClassification", "ItemClassificationCode") {
			n.CPV = append(n.CPV, normCPV(c.text))
		}
	}

	// Value: procedure estimate, else the sum of lot estimates. Placeholders like 1.00 EUR are ignored.
	n.ValueCents = eurCents(proj.str("RequestedTenderTotal", "EstimatedOverallContractAmount"))
	if n.ValueCents == nil {
		var sum int64
		for _, l := range lots {
			if v := eurCents(l.str("ProcurementProject", "RequestedTenderTotal", "EstimatedOverallContractAmount")); v != nil {
				sum += *v
			}
		}
		if sum > 0 {
			n.ValueCents = &sum
		}
	}

	var deadlines, participation []time.Time
	for _, l := range lots {
		tp := l.first("TenderingProcess")
		if t, ok := eformsDateTime(tp.str("TenderSubmissionDeadlinePeriod", "EndDate"), tp.str("TenderSubmissionDeadlinePeriod", "EndTime")); ok {
			deadlines = append(deadlines, t)
		}
		if t, ok := eformsDateTime(tp.str("ParticipationRequestReceptionPeriod", "EndDate"), tp.str("ParticipationRequestReceptionPeriod", "EndTime")); ok {
			participation = append(participation, t)
		}
	}
	if len(participation) > 0 {
		deadlines = participation
	}
	n.DeadlineAt = earliest(deadlines)
	if t, ok := eformsDateTime(root.str("IssueDate"), root.str("IssueTime")); ok {
		n.PublishedAt = &t
	}

	n.Procedure = eformsProcedures[root.str("TenderingProcess", "ProcedureCode")]
	if n.Procedure == "" {
		n.Procedure = "procedure.other"
	}
	n.PortalURL = root.str("TenderingProcess", "AccessToolsURI")
	for _, l := range lots {
		if n.PortalURL == "" {
			n.PortalURL = l.str("TenderingProcess", "AccessToolsURI")
		}
		for _, ref := range l.all("TenderingTerms", "CallForTendersDocumentReference") {
			if u := ref.str("Attachment", "ExternalReference", "URI"); u != "" && n.DocumentsURL == "" {
				n.DocumentsURL = u
			}
		}
	}
	return nil
}

var eformsProcedures = map[string]string{
	"open": "procedure.open", "restricted": "procedure.restricted", "neg-w-call": "procedure.negotiated",
	"neg-wo-call": "procedure.negotiated", "comp-dial": "procedure.negotiated", "innovation": "procedure.negotiated",
}

func noticeIDFromNote(s string) string {
	const p = "#Bekanntmachungs-ID: "
	if i := strings.Index(s, p); i >= 0 {
		rest := s[i+len(p):]
		if j := strings.Index(rest, "#"); j > 0 {
			return strings.TrimSpace(rest[:j])
		}
	}
	return ""
}

// eformsDateTime combines eForms date ("2027-01-06+01:00") and time ("11:00:00+01:00"). Without a time the end
// of the day counts; without an offset Berlin time is assumed.
func eformsDateTime(date, clock string) (time.Time, bool) {
	date = strings.TrimSpace(date)
	if len(date) < 10 {
		return time.Time{}, false
	}
	d, err := time.ParseInLocation("2006-01-02", date[:10], berlin)
	if err != nil {
		return time.Time{}, false
	}
	off := date[10:]
	clock = strings.TrimSpace(clock)
	hms := "23:59:59"
	if len(clock) >= 8 {
		hms = clock[:8]
		if len(clock) > 8 {
			off = clock[8:]
		}
	}
	if off == "" {
		t, err := time.ParseInLocation("2006-01-02T15:04:05", d.Format("2006-01-02")+"T"+hms, berlin)
		return t, err == nil
	}
	if off == "Z" {
		off = "+00:00"
	}
	t, err := time.Parse(time.RFC3339, d.Format("2006-01-02")+"T"+hms+off)
	return t, err == nil
}

func parseNAT(root *node, n *nrwNotice) error {
	n.Format = "nat"
	proc := root.first("PROCEDURE")
	label := proc.str("PROCEDURE_TYPE_LABEL")
	n.NoticeType = label
	for _, skip := range []string{"Ex post", "Ex ante", "Bekanntmachung", "Vorinformation", "Vergebener"} {
		if strings.HasPrefix(label, skip) {
			return errNotACall{kind: label}
		}
	}
	if !root.first("AWARD_CONTRACT").empty() && proc.first("RECEIPT_TENDER").empty() {
		return errNotACall{kind: "award without deadline"}
	}
	if id := proc.str("PUBLICATION_ID"); id != "" {
		n.ID = id
	}
	body := root.first("CONTRACTING_BODY", "ADDRESS_CONTRACTING_BODY")
	if body.empty() {
		// Standing qualification systems and dynamic purchasing systems are exported without a buyer.
		return errNotACall{kind: "no contracting body: " + label}
	}
	obj := root.first("OBJECT_CONTRACT")
	n.Title = obj.str("TITLE")
	n.Description = obj.paragraphs("SHORT_DESC")
	n.Buyer = body.str("OFFICIALNAME")
	n.Place = obj.str("PLACE_OF_FULLFILMENT", "MAINPLACE", "TOWN")
	if n.Place == "" {
		n.Place = body.str("TOWN")
	}
	// NOTICE_NAT has no NUTS code. vergabe.NRW only serves NRW public buyers, so a German place gets the NRW
	// NUTS-1 code "DEA"; finer regions need a postcode lookup (not in the PoC).
	country := obj.str("PLACE_OF_FULLFILMENT", "MAINPLACE", "COUNTRY")
	if country == "" {
		country = body.str("COUNTRY")
	}
	if country == "" || country == "DE" {
		n.NUTS = "DEA"
	}
	for _, c := range obj.all("CPV_CODES", "CPV_CODE") {
		n.CPV = append(n.CPV, normCPV(c.text))
	}
	if t, ok := natDateTime(proc.first("RECEIPT_TENDER")); ok {
		n.DeadlineAt = &t
	}
	n.Procedure = natProcedure(label, proc.str("CONTRACTING_RULE"))
	n.PortalURL = root.str("CONTRACTING_BODY", "ADDRESS_TENDERS_REQUEST", "URL_PARTICIPATION")
	n.DocumentsURL = root.str("CONTRACTING_BODY", "ADDRESS_DOCUMENTS", "DOCUMENT_URL")
	return nil
}

func (n *node) empty() bool {
	if n == nil {
		return true
	}
	if strings.TrimSpace(n.text) != "" {
		return false
	}
	for _, c := range n.children {
		if !c.empty() {
			return false
		}
	}
	return true
}

func natDateTime(d *node) (time.Time, bool) {
	if d.empty() {
		return time.Time{}, false
	}
	num := func(k string, def int) int {
		v, err := strconv.Atoi(d.str(k))
		if err != nil {
			return def
		}
		return v
	}
	y, m, day := num("YEAR", 0), num("MONTH", 0), num("DAY", 0)
	// Some systems use 01.01.2099 as "no deadline".
	if y < 2000 || y >= 2090 || m < 1 || m > 12 || day < 1 || day > 31 {
		return time.Time{}, false
	}
	h, mi := num("HOUR", 23), num("MIN", 59)
	return time.Date(y, time.Month(m), day, h, mi, 0, 0, berlin), true
}

func natProcedure(label, rule string) string {
	l := strings.ToLower(label)
	vob := strings.EqualFold(rule, "VOB")
	switch {
	case strings.HasPrefix(l, "öffentliche ausschreibung"):
		if vob {
			return "procedure.public_vob"
		}
		return "procedure.public"
	case strings.HasPrefix(l, "beschränkte ausschreibung"):
		if vob {
			return "procedure.limited_vob"
		}
		return "procedure.limited"
	case strings.HasPrefix(l, "offenes verfahren"):
		return "procedure.open"
	case strings.HasPrefix(l, "nicht offenes"), strings.HasPrefix(l, "nichtoffenes"):
		return "procedure.restricted"
	case strings.Contains(l, "verhandlung"), strings.Contains(l, "freihändig"):
		return "procedure.negotiated"
	}
	return "procedure.other"
}

func normCPV(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '-'); i > 0 {
		s = s[:i]
	}
	return s
}

func eurCents(s string) *int64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f < 100 || math.IsInf(f, 0) || f > 1e13 {
		return nil
	}
	c := int64(math.Round(f * 100))
	return &c
}

func earliest(ts []time.Time) *time.Time {
	var e *time.Time
	for i := range ts {
		if e == nil || ts[i].Before(*e) {
			e = &ts[i]
		}
	}
	return e
}

func dedupe(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
