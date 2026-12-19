package sources

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/connectors"
)

const DefaultIntervalMinutes = 60

var ErrInvalidInterval = errors.New("sources: interval below 5 minutes")

type Prepared struct {
	ID       uuid.UUID
	Kind     string
	Name     string
	Settings map[string]string
	Sealed   []byte
	Secrets  []string
	Interval int
}

func Plugins() []api.SourcePlugin {
	out := []api.SourcePlugin{}
	for _, p := range connectors.Plugins() {
		sp := api.SourcePlugin{Kind: p.Kind, Fields: []api.SourceField{}}
		for _, f := range p.Fields {
			field := api.SourceField{Key: f.Key, Secret: f.Secret, Required: f.Required}
			if f.Example != "" {
				ex := f.Example
				field.Example = &ex
			}
			sp.Fields = append(sp.Fields, field)
		}
		out = append(out, sp)
	}
	return out
}

func (s *Service) Prepare(ctx context.Context, tenantID uuid.UUID, in api.NewDocumentSource) (Prepared, error) {
	p, ok := connectors.Lookup(in.Kind)
	if !ok {
		return Prepared{}, connectors.ErrUnknownKind
	}
	plain, secret := connectors.Split(in.Settings, p.Fields)
	cfg := connectors.Config{Settings: plain, Secrets: secret, AllowPrivate: s.AllowPrivate}
	if _, err := connectors.Validate(in.Kind, cfg); err != nil {
		return Prepared{}, err
	}
	out := Prepared{ID: uuid.New(), Kind: in.Kind, Name: strings.TrimSpace(in.Name), Settings: plain, Secrets: []string{}, Interval: DefaultIntervalMinutes}
	if in.IntervalMinutes != nil {
		out.Interval = *in.IntervalMinutes
	}
	if out.Interval < 5 {
		return out, ErrInvalidInterval
	}
	if out.Name == "" {
		out.Name = in.Kind
	}
	for k := range secret {
		out.Secrets = append(out.Secrets, k)
	}
	slices.Sort(out.Secrets)
	var err error
	if out.Sealed, err = s.Sealer.Seal(tenantID, out.ID, secret); err != nil {
		return out, err
	}
	if err := s.check(ctx, in.Kind, cfg); err != nil {
		return out, CheckError{Err: err}
	}
	return out, nil
}

type CheckError struct{ Err error }

func (e CheckError) Error() string { return e.Err.Error() }
func (e CheckError) Unwrap() error { return e.Err }

func (s *Service) check(ctx context.Context, kind string, cfg connectors.Config) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ctx, end := span(ctx, "source.check", kind)
	c, err := connectors.Open(ctx, kind, cfg)
	if err == nil {
		err = c.Check(ctx)
		_ = c.Close()
	}
	end(err)
	return err
}

func Insert(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, actor string, p Prepared) error {
	settings, _ := json.Marshal(p.Settings)
	_, err := tx.Exec(ctx, `INSERT INTO document_sources (id, tenant_id, kind, name, settings, secret, secret_keys, interval_minutes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, p.ID, tenantID, p.Kind, p.Name, settings, p.Sealed, p.Secrets, p.Interval, actor)
	return err
}

const selectSources = `SELECT s.id, s.kind, s.name, s.settings, s.secret_keys, s.enabled, s.interval_minutes, s.last_status,
	s.last_sync_at, s.next_sync_at, s.last_error, s.last_counts, s.created_at,
	(SELECT count(*) FROM documents d WHERE d.source_id = s.id)
	FROM document_sources s`

func List(ctx context.Context, tx pgx.Tx, only *uuid.UUID) ([]api.DocumentSource, error) {
	q, args := selectSources, []any{}
	if only != nil {
		q += ` WHERE s.id = $1`
		args = append(args, *only)
	}
	rows, err := tx.Query(ctx, q+` ORDER BY s.created_at, s.name`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (api.DocumentSource, error) {
		var d api.DocumentSource
		var counts []byte
		err := r.Scan(&d.Id, &d.Kind, &d.Name, &d.Settings, &d.SecretKeys, &d.Enabled, &d.IntervalMinutes, &d.Status,
			&d.LastSyncAt, &d.NextSyncAt, &d.LastError, &counts, &d.CreatedAt, &d.Documents)
		if err == nil {
			_ = json.Unmarshal(counts, &d.Counts)
		}
		if !d.Enabled {
			d.NextSyncAt = nil
		}
		return d, err
	})
}

func Get(ctx context.Context, tx pgx.Tx, id uuid.UUID) (api.DocumentSource, error) {
	list, err := List(ctx, tx, &id)
	if err != nil {
		return api.DocumentSource{}, err
	}
	if len(list) == 0 {
		return api.DocumentSource{}, pgx.ErrNoRows
	}
	return list[0], nil
}

func Update(ctx context.Context, tx pgx.Tx, id uuid.UUID, p api.DocumentSourcePatch) error {
	if p.IntervalMinutes != nil && *p.IntervalMinutes < 5 {
		return ErrInvalidInterval
	}
	var name *string
	if p.Name != nil {
		if n := strings.TrimSpace(*p.Name); n != "" {
			name = &n
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE document_sources SET name = coalesce($2, name), enabled = coalesce($3, enabled),
		interval_minutes = coalesce($4, interval_minutes) WHERE id = $1`, id, name, p.Enabled, p.IntervalMinutes)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

func Delete(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	tag, err := tx.Exec(ctx, `DELETE FROM document_sources WHERE id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

func RequestSync(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	tag, err := tx.Exec(ctx, `UPDATE document_sources SET next_sync_at = now() WHERE id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}
