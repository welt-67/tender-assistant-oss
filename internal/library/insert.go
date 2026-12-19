package library

import (
	"context"
	"errors"
	"mime"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Blobs interface {
	Put(tenantID uuid.UUID, data []byte) (ref, sum string, err error)
}

type Origin struct {
	SourceID uuid.UUID
	Path     string
}

type Inserted struct {
	ID        uuid.UUID
	SHA256    string
	Duplicate bool
}

func Mime(name string) string {
	if mt := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); mt != "" {
		return mt
	}
	return "application/octet-stream"
}

func Insert(ctx context.Context, tx pgx.Tx, blobs Blobs, tenantID uuid.UUID, name string, data []byte, origin *Origin) (Inserted, error) {
	ref, sum, err := blobs.Put(tenantID, data)
	if err != nil {
		return Inserted{}, err
	}
	var sourceID *uuid.UUID
	var sourcePath *string
	if origin != nil {
		sourceID, sourcePath = &origin.SourceID, &origin.Path
	}
	res := Inserted{SHA256: sum}
	err = tx.QueryRow(ctx, `INSERT INTO documents (tenant_id, filename, mime, sha256, storage_ref, category, source_id, source_path)
		VALUES ($1,$2,$3,$4,$5,'other',$6,$7) ON CONFLICT (tenant_id, sha256) WHERE tender_id IS NULL DO NOTHING RETURNING id`,
		tenantID, name, Mime(name), sum, ref, sourceID, sourcePath).Scan(&res.ID)
	if !errors.Is(err, pgx.ErrNoRows) {
		return res, err
	}
	res.Duplicate = true
	err = tx.QueryRow(ctx, `SELECT id FROM documents WHERE tender_id IS NULL AND sha256 = $1`, sum).Scan(&res.ID)
	return res, err
}
