package sources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/connectors"
	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/library"
	"github.com/welt-67/tender-assistant/internal/llm"
	"github.com/welt-67/tender-assistant/internal/parser"
	"github.com/welt-67/tender-assistant/internal/pipeline"
	"github.com/welt-67/tender-assistant/internal/signals"
)

type Service struct {
	Store          *db.Store
	Blobs          library.Blobs
	Sealer         *Sealer
	AllowPrivate   bool
	MaxFileBytes   int64
	MaxFilesPerRun int
}

func (s *Service) maxFileBytes() int64 {
	if s.MaxFileBytes > 0 {
		return s.MaxFileBytes
	}
	return 50 << 20
}

func (s *Service) maxFilesPerRun() int {
	if s.MaxFilesPerRun > 0 {
		return s.MaxFilesPerRun
	}
	return 200
}

type claimed struct {
	id, tenantID uuid.UUID
	kind, name   string
	settings     map[string]string
	sealed       []byte
}

var errBudget = errors.New("sources: token budget used up")

func (s *Service) Loop(ctx context.Context, idle time.Duration) {
	for {
		ran, err := s.RunOnce(ctx)
		if err != nil {
			slog.ErrorContext(ctx, "source sync failed", "error", err)
		}
		if ran {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(idle):
		}
	}
}

func (s *Service) RunOnce(ctx context.Context) (bool, error) {
	var c claimed
	err := s.Store.System(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `UPDATE document_sources SET last_status = 'running',
			next_sync_at = now() + make_interval(mins => interval_minutes)
			WHERE id = (SELECT id FROM document_sources WHERE enabled AND next_sync_at <= now()
				ORDER BY next_sync_at FOR UPDATE SKIP LOCKED LIMIT 1)
			RETURNING id, tenant_id, kind, name, settings, secret`).Scan(&c.id, &c.tenantID, &c.kind, &c.name, &c.settings, &c.sealed)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, s.sync(ctx, c)
}

func (s *Service) sync(ctx context.Context, c claimed) error {
	ctx = signals.Begin(ctx)
	start := time.Now()
	ctx, end := span(ctx, "source.sync", c.kind)
	counts, more, err := s.walk(ctx, c)
	end(err)
	status := api.SyncStatus("ok")
	var lastErr *string
	switch {
	case errors.Is(err, errBudget):
		status = "budget"
	case err != nil:
		status = "failed"
		msg := err.Error()
		lastErr = &msg
	}
	syncCount.Add(ctx, 1, outcome(c.kind, string(status)))
	syncDuration.Record(ctx, time.Since(start).Seconds(), outcome(c.kind, string(status)))
	countsJSON, _ := json.Marshal(counts)
	state, key := signals.Done, "signal.source.synced"
	if status != "ok" {
		state, key = signals.Failed, "signal.source.failed"
	}
	return s.Store.Tenant(ctx, c.tenantID, func(tx pgx.Tx) error {
		next := "next_sync_at"
		if more {
			next = "now()"
		}
		if _, err := tx.Exec(ctx, `UPDATE document_sources SET last_status = $2, last_error = $3, last_counts = $4,
			last_sync_at = now(), next_sync_at = `+next+` WHERE id = $1`, c.id, status, lastErr, countsJSON); err != nil {
			return err
		}
		_, err := signals.Emit(ctx, tx, signals.Signal{Actor: signals.ActorArchivist, Kind: "source.sync", State: state,
			Subject: "source:" + c.id.String(), Message: signals.Message{Key: key, Params: map[string]any{"name": c.name,
				"imported": counts.Imported}}, Data: map[string]any{"kind": c.kind, "status": status, "counts": counts,
				"durationMs": time.Since(start).Milliseconds()}})
		return err
	})
}

func (s *Service) walk(ctx context.Context, c claimed) (api.SyncCounts, bool, error) {
	var counts api.SyncCounts
	secrets, err := s.Sealer.Open(c.tenantID, c.id, c.sealed)
	if err != nil {
		return counts, false, err
	}
	conn, err := connectors.Open(ctx, c.kind, connectors.Config{Settings: c.settings, Secrets: secrets, AllowPrivate: s.AllowPrivate})
	if err != nil {
		return counts, false, err
	}
	defer conn.Close()

	unchangedVersion := map[string]string{}
	err = s.Store.Tenant(ctx, c.tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT path, version FROM source_items WHERE source_id = $1 AND outcome <> 'failed'`, c.id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p, version string
			if err := rows.Scan(&p, &version); err != nil {
				return err
			}
			unchangedVersion[p] = version
		}
		return rows.Err()
	})
	if err != nil {
		return counts, false, err
	}

	var items []connectors.Item
	wctx, wend := span(ctx, "source.walk", c.kind)
	err = conn.Walk(wctx, func(it connectors.Item) error {
		items = append(items, it)
		return nil
	})
	wend(err)
	if err != nil {
		return counts, false, err
	}

	runStart := time.Now()
	var unchanged []string
	more := false
	for _, it := range items {
		counts.Seen++
		prev, wasSeen := unchangedVersion[it.Path]
		switch {
		case !parser.Supported(it.Path):
			counts.Skipped++
			fileCount.Add(ctx, 1, outcome(c.kind, "unsupported"))
			continue
		case it.Size > s.maxFileBytes():
			counts.Skipped++
			fileCount.Add(ctx, 1, outcome(c.kind, "too_large"))
			if err := s.record(ctx, c, it, nil, "too_large"); err != nil {
				return counts, false, err
			}
			continue
		case wasSeen && it.Version != "" && prev == it.Version:
			counts.Unchanged++
			fileCount.Add(ctx, 1, outcome(c.kind, "unchanged"))
			unchanged = append(unchanged, it.Path)
			continue
		case counts.Imported+counts.Failed >= s.maxFilesPerRun():
			counts.Deferred++
			more = true
			fileCount.Add(ctx, 1, outcome(c.kind, "deferred"))
			continue
		}
		duplicate, err := s.importItem(ctx, conn, c, it)
		switch {
		case errors.Is(err, errBudget):
			return counts, false, err
		case err != nil:
			counts.Failed++
			fileCount.Add(ctx, 1, outcome(c.kind, "failed"))
			slog.WarnContext(ctx, "source file not imported", "source", c.id, "path", it.Path, "error", err)
			if rerr := s.record(ctx, c, it, nil, "failed"); rerr != nil {
				return counts, false, rerr
			}
		case duplicate:
			counts.Duplicates++
			fileCount.Add(ctx, 1, outcome(c.kind, "duplicate"))
		default:
			counts.Imported++
			fileCount.Add(ctx, 1, outcome(c.kind, "imported"))
		}
	}
	err = s.Store.Tenant(ctx, c.tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE source_items SET seen_at = now(), gone_at = NULL WHERE source_id = $1 AND path = ANY($2)`,
			c.id, unchanged); err != nil {
			return err
		}
		if more {
			return nil
		}
		_, err := tx.Exec(ctx, `UPDATE source_items SET gone_at = now() WHERE source_id = $1 AND seen_at < $2 AND gone_at IS NULL`,
			c.id, runStart)
		return err
	})
	return counts, more, err
}

func (s *Service) record(ctx context.Context, c claimed, it connectors.Item, docID *uuid.UUID, outcome string) error {
	return s.Store.Tenant(ctx, c.tenantID, func(tx pgx.Tx) error {
		return upsertItem(ctx, tx, c, it, docID, outcome)
	})
}

func upsertItem(ctx context.Context, tx pgx.Tx, c claimed, it connectors.Item, docID *uuid.UUID, outcome string) error {
	_, err := tx.Exec(ctx, `INSERT INTO source_items (tenant_id, source_id, path, version, size, document_id, outcome)
		VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (source_id, path) DO UPDATE SET version = EXCLUDED.version,
		size = EXCLUDED.size, document_id = coalesce(EXCLUDED.document_id, source_items.document_id), outcome = EXCLUDED.outcome,
		seen_at = now(), gone_at = NULL`, c.tenantID, c.id, it.Path, it.Version, it.Size, docID, outcome)
	return err
}

func (s *Service) download(ctx context.Context, conn connectors.Connector, kind, path string) ([]byte, error) {
	ctx, end := span(ctx, "source.download", kind)
	rc, err := conn.Open(ctx, path)
	if err != nil {
		end(err)
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, s.maxFileBytes()+1))
	if err == nil && int64(len(data)) > s.maxFileBytes() {
		err = fmt.Errorf("sources: %s is larger than %d bytes", path, s.maxFileBytes())
	}
	end(err)
	return data, err
}

func (s *Service) importItem(ctx context.Context, conn connectors.Connector, c claimed, it connectors.Item) (bool, error) {
	data, err := s.download(ctx, conn, c.kind, it.Path)
	if err != nil {
		return false, err
	}
	name := baseName(it.Path)
	duplicate := false
	err = s.Store.Tenant(ctx, c.tenantID, func(tx pgx.Tx) error {
		ok, err := llm.HasBudget(ctx, tx, c.tenantID)
		if err != nil {
			return err
		}
		if !ok {
			return errBudget
		}
		ins, err := library.Insert(ctx, tx, s.Blobs, c.tenantID, name, data, &library.Origin{SourceID: c.id, Path: it.Path})
		if err != nil {
			return err
		}
		duplicate = ins.Duplicate
		if !ins.Duplicate {
			if err := pipeline.EnqueueDocument(ctx, tx, c.tenantID, ins.ID); err != nil {
				return err
			}
		}
		if err := upsertItem(ctx, tx, c, it, &ins.ID, "imported"); err != nil {
			return err
		}
		_, err = signals.Emit(ctx, tx, signals.Signal{Actor: signals.ActorArchivist, Kind: "doc.uploaded", DocumentID: &ins.ID,
			Subject: "document:" + ins.ID.String(), Data: map[string]any{"filename": name, "bytes": len(data), "sha256": ins.SHA256,
				"scope": "source", "sourceId": c.id, "sourceKind": c.kind, "path": it.Path, "duplicate": ins.Duplicate}})
		return err
	})
	return duplicate, err
}

func baseName(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' || p[i] == '\\' {
			return p[i+1:]
		}
	}
	return p
}
