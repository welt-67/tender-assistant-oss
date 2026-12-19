package similar

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/library"
)

const Threshold = 0.35

const MaxResults = 3

type Item struct {
	Kind   api.SimilarBidKind
	ID     uuid.UUID
	Title  string
	Text   string
	Buyer  string
	CPV    []string
	Status *api.TenderStatus
	At     *time.Time
}

var stop = map[string]bool{
	"und": true, "der": true, "die": true, "das": true, "des": true, "den": true, "dem": true, "für": true, "von": true,
	"inkl": true, "sowie": true, "einer": true, "eines": true, "einem": true, "nach": true, "über": true, "beim": true,
	"arbeiten": true, "leistungen": true, "lieferung": true, "montage": true, "städtischen": true, "gebäuden": true,
	"gebäude": true, "stadt": true, "gemeinde": true, "kreis": true, "fiktiv": true, "neubau": true, "erweiterung": true,
}

func terms(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len([]rune(w)) < 5 || stop[w] {
			continue
		}
		r := []rune(w)
		if len(r) > 8 {
			r = r[:8]
		}
		out[string(r)] = true
	}
	return out
}

func fold(s string) string {
	s = strings.ToLower(s)
	if i := strings.Index(s, "("); i > 0 {
		s = s[:i]
	}
	return strings.Join(strings.Fields(s), " ")
}

func msg(key string, params map[string]any) api.Message {
	return api.Message{Key: key, Params: &params}
}

func Score(n, past Item) (float64, []api.Message) {
	score := 0.0
	var reasons []api.Message
	best, code := 0.0, ""
	for _, a := range n.CPV {
		for _, b := range past.CPV {
			s := 0.0
			switch {
			case len(a) >= 8 && len(b) >= 8 && a[:8] == b[:8]:
				s = 0.4
			case len(a) >= 5 && len(b) >= 5 && a[:5] == b[:5]:
				s = 0.3
			case len(a) >= 4 && len(b) >= 4 && a[:4] == b[:4] && !strings.HasSuffix(a[:4], "00"):
				s = 0.15
			}
			if s > best {
				best, code = s, a
			}
		}
	}
	if best > 0 {
		score += best
		reasons = append(reasons, msg("similar.cpv", map[string]any{"code": code}))
	}
	tn, tp := terms(n.Text), terms(past.Text)
	var shared []string
	for t := range tn {
		if tp[t] {
			shared = append(shared, t)
		}
	}
	if len(shared) > 0 {
		sort.Strings(shared)
		smaller := min(len(tn), len(tp))
		score += 0.45 * float64(len(shared)) / float64(smaller)

		reasons = append(reasons, msg("similar.terms", map[string]any{"terms": display(shared, past.Text)}))
	}
	if n.Buyer != "" && fold(n.Buyer) == fold(past.Buyer) {
		score += 0.2
		reasons = append(reasons, msg("similar.buyer", map[string]any{"buyer": past.Buyer}))
	}
	return min(score, 1), reasons
}

func display(stems []string, text string) string {
	words := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && r != '-' })
	var out []string
	for _, s := range stems {
		label := s
		for _, w := range words {
			if strings.HasPrefix(strings.ToLower(w), s) {
				label = w
				break
			}
		}
		out = append(out, label)
		if len(out) == 3 {
			break
		}
	}
	return strings.Join(out, ", ")
}

func Rank(n Item, past []Item) []api.SimilarBid {
	out := []api.SimilarBid{}
	for _, p := range past {
		if p.Kind == "tender" && p.ID == n.ID {
			continue
		}
		s, reasons := Score(n, p)
		if s < Threshold {
			continue
		}
		out = append(out, api.SimilarBid{Kind: p.Kind, Id: p.ID, Title: p.Title, Buyer: p.Buyer, Status: p.Status, At: p.At,
			Score: s, Reasons: reasons})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > MaxResults {
		out = out[:MaxResults]
	}
	return out
}

func PastBids(ctx context.Context, tx pgx.Tx) ([]Item, error) {
	rows, err := tx.Query(ctx, `SELECT t.id, n.title, n.description, n.buyer, n.cpv, t.status, t.submitted_at
		FROM tenders t JOIN notices n ON n.id = t.notice_id WHERE t.status IN ('submitted', 'won', 'lost')`)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Item, error) {
		it := Item{Kind: "tender"}
		var desc string
		var status api.TenderStatus
		err := r.Scan(&it.ID, &it.Title, &desc, &it.Buyer, &it.CPV, &status, &it.At)
		it.Text, it.Status = it.Title+" "+desc, &status
		return it, err
	})
	if err != nil {
		return nil, err
	}
	bids, err := library.LoadPastBids(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, b := range bids {
		items = append(items, Item{Kind: "document", ID: b.DocID, Title: b.Title, Text: b.Title, Buyer: b.Buyer, CPV: b.CPV, At: b.At})
	}
	return items, nil
}

func NoticeItem(ctx context.Context, tx pgx.Tx, noticeID uuid.UUID) (Item, error) {
	it := Item{Kind: "tender"}
	var desc string
	err := tx.QueryRow(ctx, `SELECT n.title, n.description, n.buyer, n.cpv, coalesce(t.id, n.id) FROM notices n
		LEFT JOIN tenders t ON t.notice_id = n.id WHERE n.id = $1`, noticeID).Scan(&it.Title, &desc, &it.Buyer, &it.CPV, &it.ID)
	it.Text = it.Title + " " + desc
	return it, err
}
