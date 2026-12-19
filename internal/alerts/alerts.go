package alerts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/smtp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/i18n"
	"github.com/welt-67/tender-assistant/internal/signals"
)

type Profile struct {
	TenantID     uuid.UUID
	CPVPrefixes  []string
	NUTSPrefixes []string
	Keywords     []string
	ValueMin     *int64
	ValueMax     *int64
}

type Notice struct {
	ID          uuid.UUID
	Title       string
	Description string
	CPV         []string
	NUTS        string
	ValueCents  *int64
	DeadlineAt  *time.Time
}

type Reason struct {
	Key    string         `json:"key"`
	Params map[string]any `json:"params,omitempty"`
}

type Match struct {
	Score   float64
	Fit     string
	Reasons []Reason
}

func Score(p Profile, n Notice, now time.Time) (Match, bool) {
	if n.DeadlineAt != nil && n.DeadlineAt.Before(now) {
		return Match{}, false
	}
	var reasons []Reason
	if len(p.NUTSPrefixes) > 0 {
		ok := false
		for _, pre := range p.NUTSPrefixes {
			if strings.HasPrefix(n.NUTS, pre) {
				ok = true
				reasons = append(reasons, Reason{"reason.region", map[string]any{"nuts": n.NUTS}})
				break
			}
		}
		if !ok {
			return Match{}, false
		}
	}
	if n.ValueCents != nil {
		if (p.ValueMin != nil && *n.ValueCents < *p.ValueMin) || (p.ValueMax != nil && *n.ValueCents > *p.ValueMax) {
			return Match{}, false
		}
	}
	score := 0.2
	cpvHit := false
	for _, code := range n.CPV {
		for _, pre := range p.CPVPrefixes {
			if strings.HasPrefix(code, pre) {
				cpvHit = true
				reasons = append(reasons, Reason{"reason.cpv", map[string]any{"code": code}})
				break
			}
		}
		if cpvHit {
			break
		}
	}
	if cpvHit {
		score += 0.45
	}
	text := strings.ToLower(n.Title + " " + n.Description)
	kw := 0
	for _, k := range p.Keywords {
		if k != "" && strings.Contains(text, strings.ToLower(k)) {
			kw++
			if kw <= 3 {
				reasons = append(reasons, Reason{"reason.keyword", map[string]any{"keyword": k}})
			}
		}
	}
	if !cpvHit && kw == 0 {
		return Match{}, false
	}
	score += min(0.35, 0.15*float64(kw))
	if score > 1 {
		score = 1
	}
	fit := "low"
	switch {
	case score >= 0.7:
		fit = "high"
	case score >= 0.45:
		fit = "medium"
	}
	return Match{Score: score, Fit: fit, Reasons: reasons}, true
}

func MatchNotices(ctx context.Context, store *db.Store, noticeIDs []uuid.UUID) (int, error) {
	if len(noticeIDs) == 0 {
		return 0, nil
	}
	created := 0
	err := store.System(ctx, func(tx pgx.Tx) error {
		profiles, err := loadProfiles(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, title, description, cpv, nuts, value_cents, deadline_at FROM notices WHERE id = ANY($1)`, noticeIDs)
		if err != nil {
			return err
		}
		notices, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Notice, error) {
			var n Notice
			err := r.Scan(&n.ID, &n.Title, &n.Description, &n.CPV, &n.NUTS, &n.ValueCents, &n.DeadlineAt)
			return n, err
		})
		if err != nil {
			return err
		}
		now := time.Now()
		for _, p := range profiles {
			for _, n := range notices {
				m, ok := Score(p, n, now)
				if !ok {
					continue
				}
				reasons, _ := json.Marshal(m.Reasons)
				var alertID uuid.UUID
				var inserted bool
				err := tx.QueryRow(ctx, `INSERT INTO alerts (tenant_id, notice_id, score, fit, reasons) VALUES ($1,$2,$3,$4,$5)
					ON CONFLICT (tenant_id, notice_id) DO UPDATE SET score = excluded.score, fit = excluded.fit, reasons = excluded.reasons
					RETURNING id, (xmax = 0)`,
					p.TenantID, n.ID, m.Score, m.Fit, reasons).Scan(&alertID, &inserted)
				if err != nil {
					return err
				}
				created++
				if !inserted {
					continue
				}
				alertCount.Add(ctx, 1, metric.WithAttributes(attribute.String("fit", m.Fit)))
				tenantID := p.TenantID
				if _, err := signals.Emit(ctx, tx, signals.Signal{TenantID: &tenantID, Actor: signals.ActorScout, Kind: "alert.created",
					Subject: "alert:" + alertID.String(), Data: map[string]any{"notice_id": n.ID.String(), "score": m.Score,
						"fit": m.Fit}}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return created, err
}

func Rematch(ctx context.Context, store *db.Store) (int, error) {
	var ids []uuid.UUID
	err := store.System(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM notices WHERE deadline_at IS NULL OR deadline_at > now()`)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	if err != nil {
		return 0, err
	}
	return MatchNotices(ctx, store, ids)
}

func loadProfiles(ctx context.Context, tx pgx.Tx) ([]Profile, error) {
	rows, err := tx.Query(ctx, `SELECT tenant_id, cpv_prefixes, nuts_prefixes, keywords, value_min, value_max FROM profiles`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Profile, error) {
		var p Profile
		err := r.Scan(&p.TenantID, &p.CPVPrefixes, &p.NUTSPrefixes, &p.Keywords, &p.ValueMin, &p.ValueMax)
		return p, err
	})
}

type Mailer struct {
	Addr string
	From string
}

func (m Mailer) Send(to, subject, body string) error {
	msg := "From: " + m.From + "\r\nTo: " + to + "\r\nSubject: " + mimeHeader(subject) +
		"\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n" +
		strings.ReplaceAll(body, "\n", "\r\n")
	return smtp.SendMail(m.Addr, nil, m.From, []string{to}, []byte(msg))
}

func mimeHeader(s string) string {
	for _, r := range s {
		if r > 127 {
			return "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
		}
	}
	return s
}

var (
	alertCount, _  = otel.Meter("tender-assistant/alerts").Int64Counter("alerts.created", metric.WithDescription("New alerts by fit"), metric.WithUnit("{alert}"))
	digestCount, _ = otel.Meter("tender-assistant/alerts").Int64Counter("digest.emails", metric.WithDescription("Digest emails by outcome"), metric.WithUnit("{email}"))
)

func Digest(ctx context.Context, store *db.Store, mailer Mailer, appURL string) (int, error) {
	ctx = signals.Begin(ctx)
	ctx, span := otel.Tracer("tender-assistant/alerts").Start(ctx, "digest.run")
	defer span.End()
	type item struct {
		tenant            uuid.UUID
		email             string
		alertID           uuid.UUID
		title, buyer, fit string
		deadline          *time.Time
	}
	var items []item
	err := store.System(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT a.tenant_id, p.digest_email, a.id, n.title, n.buyer, a.fit, n.deadline_at
			FROM alerts a JOIN profiles p ON p.tenant_id = a.tenant_id JOIN notices n ON n.id = a.notice_id
			WHERE a.sent_at IS NULL AND a.feedback IS DISTINCT FROM 'irrelevant' AND coalesce(p.digest_email, '') <> ''
			ORDER BY a.tenant_id, a.score DESC`)
		if err != nil {
			return err
		}
		items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (item, error) {
			var it item
			err := r.Scan(&it.tenant, &it.email, &it.alertID, &it.title, &it.buyer, &it.fit, &it.deadline)
			return it, err
		})
		return err
	})
	if err != nil {
		return 0, err
	}
	byTenant := map[uuid.UUID][]item{}
	var order []uuid.UUID
	for _, it := range items {
		if _, ok := byTenant[it.tenant]; !ok {
			order = append(order, it.tenant)
		}
		byTenant[it.tenant] = append(byTenant[it.tenant], it)
	}
	sent := 0
	loc := "de"
	for _, tid := range order {
		list := byTenant[tid]
		var b strings.Builder
		b.WriteString(i18n.T(loc, "digest.greeting", nil) + "\n\n" + i18n.T(loc, "digest.intro", nil) + "\n\n")
		ids := make([]uuid.UUID, 0, len(list))
		for _, it := range list {
			deadline := i18n.T(loc, "deadline.none", nil)
			if it.deadline != nil {
				deadline = it.deadline.In(berlin).Format("02.01.2006 15:04")
			}
			b.WriteString(i18n.T(loc, "digest.item", map[string]any{"title": it.title, "buyer": it.buyer,
				"deadline": deadline, "fit": i18n.T(loc, "fit."+it.fit, nil)}) + "\n")
			b.WriteString(i18n.T(loc, "digest.link", map[string]any{"url": appURL + "/"}) + "\n\n")
			ids = append(ids, it.alertID)
		}
		b.WriteString("--\n" + i18n.T(loc, "digest.footer", nil) + "\n")
		subject := i18n.T(loc, "digest.subject", map[string]any{"count": len(list)})
		_, send := otel.Tracer("tender-assistant/alerts").Start(ctx, "smtp.send")
		err := mailer.Send(list[0].email, subject, b.String())
		if err != nil {
			send.RecordError(err)
		}
		send.End()
		if err != nil {
			slog.ErrorContext(ctx, "digest send failed", "tenant", tid, "error", err)
			digestCount.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", "failed")))
			tenantID := tid
			signals.EmitNow(ctx, store, signals.Signal{TenantID: &tenantID, Actor: signals.ActorDigest, Kind: "digest.sent",
				State: signals.Failed, Subject: "tenant:" + tid.String(), Data: map[string]any{"alerts": len(list), "error": err.Error()}})
			continue
		}
		digestCount.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", "sent")))
		err = store.System(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE alerts SET sent_at = now() WHERE id = ANY($1)`, ids); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE profiles SET last_digest_at = now() WHERE tenant_id = $1`, tid); err != nil {
				return err
			}
			tenantID := tid
			_, err := signals.Emit(ctx, tx, signals.Signal{TenantID: &tenantID, Actor: signals.ActorDigest, Kind: "digest.sent",
				Subject: "tenant:" + tid.String(), Data: map[string]any{"alerts": len(list)}})
			return err
		})
		if err != nil {
			return sent, fmt.Errorf("digest: mark sent: %w", err)
		}
		sent++
	}
	return sent, nil
}

var berlin = func() *time.Location {
	l, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return time.FixedZone("CET", 3600)
	}
	return l
}()
