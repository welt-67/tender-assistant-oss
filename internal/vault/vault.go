package vault

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/welt-67/tender-assistant/internal/api"
)

const ExpiringSoonDays = 90

func GetCompany(ctx context.Context, tx pgx.Tx) (api.Company, error) {
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT data FROM vault_company`).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return api.Company{}, nil
	}
	if err != nil {
		return api.Company{}, err
	}
	var c api.Company
	return c, json.Unmarshal(raw, &c)
}

func PutCompany(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, c api.Company) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO vault_company (tenant_id, data) VALUES ($1, $2)
		ON CONFLICT (tenant_id) DO UPDATE SET data = excluded.data, updated_at = now()`, tenantID, raw)
	return err
}

func toDate(d *time.Time) *openapi_types.Date {
	if d == nil {
		return nil
	}
	return &openapi_types.Date{Time: *d}
}

func fromDate(d *openapi_types.Date) *time.Time {
	if d == nil {
		return nil
	}
	t := d.Time
	return &t
}

func expiry(validTo *time.Time, now time.Time) api.CertificateExpiry {
	switch {
	case validTo == nil:
		return "no_expiry"
	case validTo.Before(now):
		return "expired"
	case validTo.Before(now.AddDate(0, 0, ExpiringSoonDays)):
		return "expiring_soon"
	}
	return "valid"
}

func ListCertificates(ctx context.Context, tx pgx.Tx) ([]api.Certificate, error) {
	rows, err := tx.Query(ctx, `SELECT id, type, issuer, valid_from, valid_to, note FROM vault_certificates ORDER BY type`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Certificate{}
	now := time.Now()
	for rows.Next() {
		var c api.Certificate
		var from, to *time.Time
		var note string
		if err := rows.Scan(&c.Id, &c.Type, &c.Issuer, &from, &to, &note); err != nil {
			return nil, err
		}
		c.ValidFrom, c.ValidTo, c.Note = toDate(from), toDate(to), &note
		c.Expiry = expiry(to, now)
		out = append(out, c)
	}
	return out, rows.Err()
}

func CreateCertificate(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, in api.CertificateInput) (api.Certificate, error) {
	note := ""
	if in.Note != nil {
		note = *in.Note
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, `INSERT INTO vault_certificates (tenant_id, type, issuer, valid_from, valid_to, note)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, tenantID, in.Type, in.Issuer, fromDate(in.ValidFrom), fromDate(in.ValidTo), note).Scan(&id)
	if err != nil {
		return api.Certificate{}, err
	}
	return api.Certificate{Id: id, Type: in.Type, Issuer: in.Issuer, ValidFrom: in.ValidFrom, ValidTo: in.ValidTo,
		Note: &note, Expiry: expiry(fromDate(in.ValidTo), time.Now())}, nil
}

func Delete(ctx context.Context, tx pgx.Tx, table string, id uuid.UUID) (bool, error) {
	var q string
	switch table {
	case "certificates":
		q = `DELETE FROM vault_certificates WHERE id = $1`
	case "references":
		q = `DELETE FROM vault_references WHERE id = $1`
	default:
		return false, errors.New("vault: unknown table")
	}
	tag, err := tx.Exec(ctx, q, id)
	return tag.RowsAffected() > 0, err
}

func ListReferences(ctx context.Context, tx pgx.Tx) ([]api.Reference, error) {
	rows, err := tx.Query(ctx, `SELECT id, project_name, client, trade, value_cents, started_on, finished_on, description,
		contact, approved_for_sharing FROM vault_references ORDER BY finished_on DESC NULLS LAST, project_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Reference{}
	for rows.Next() {
		var r api.Reference
		var from, to *time.Time
		var desc, contact string
		var approved bool
		if err := rows.Scan(&r.Id, &r.ProjectName, &r.Client, &r.Trade, &r.ValueCents, &from, &to, &desc, &contact, &approved); err != nil {
			return nil, err
		}
		r.StartedOn, r.FinishedOn, r.Description, r.Contact, r.ApprovedForSharing = toDate(from), toDate(to), &desc, &contact, &approved
		out = append(out, r)
	}
	return out, rows.Err()
}

func CreateReference(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, in api.ReferenceInput) (api.Reference, error) {
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	approved := in.ApprovedForSharing != nil && *in.ApprovedForSharing
	var id uuid.UUID
	err := tx.QueryRow(ctx, `INSERT INTO vault_references (tenant_id, project_name, client, trade, value_cents, started_on,
		finished_on, description, contact, approved_for_sharing) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
		tenantID, in.ProjectName, in.Client, in.Trade, in.ValueCents, fromDate(in.StartedOn), fromDate(in.FinishedOn),
		str(in.Description), str(in.Contact), approved).Scan(&id)
	if err != nil {
		return api.Reference{}, err
	}
	return api.Reference{Id: id, ProjectName: in.ProjectName, Client: in.Client, Trade: in.Trade, ValueCents: in.ValueCents,
		StartedOn: in.StartedOn, FinishedOn: in.FinishedOn, Description: in.Description, Contact: in.Contact,
		ApprovedForSharing: &approved}, nil
}

func Audit(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, actor, action, target string) error {
	_, err := tx.Exec(ctx, `INSERT INTO audit_log (tenant_id, actor, action, target) VALUES ($1, $2, $3, $4)`,
		tenantID, actor, action, target)
	return err
}
