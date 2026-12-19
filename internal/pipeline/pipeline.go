package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/welt-67/tender-assistant/internal/checklist"
	"github.com/welt-67/tender-assistant/internal/db"
	"github.com/welt-67/tender-assistant/internal/extract"
	"github.com/welt-67/tender-assistant/internal/library"
	"github.com/welt-67/tender-assistant/internal/llm"
	"github.com/welt-67/tender-assistant/internal/parser"
	"github.com/welt-67/tender-assistant/internal/scan"
	"github.com/welt-67/tender-assistant/internal/signals"
	"github.com/welt-67/tender-assistant/internal/storage"
)

type Worker struct {
	Store   *db.Store
	Gateway *llm.Gateway
	Parser  parser.Client
	Files   storage.FS
}

type job struct {
	id, tenantID uuid.UUID
	tenderID     uuid.UUID
	documentID   *uuid.UUID
	queuedFor    time.Duration
}

func (j job) kind() string {
	if j.documentID != nil {
		return "document"
	}
	return "tender"
}

func (j job) tender() *uuid.UUID {
	if j.documentID != nil {
		return nil
	}
	return &j.tenderID
}

func Enqueue(ctx context.Context, tx pgx.Tx, tenantID, tenderID uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO pipeline_jobs (tenant_id, tender_id)
		SELECT $1, $2 WHERE NOT EXISTS (SELECT 1 FROM pipeline_jobs WHERE tender_id = $2 AND state = 'queued')`, tenantID, tenderID)
	return err
}

func EnqueueDocument(ctx context.Context, tx pgx.Tx, tenantID, docID uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO pipeline_jobs (tenant_id, document_id) SELECT $1, $2
		WHERE NOT EXISTS (SELECT 1 FROM pipeline_jobs WHERE document_id = $2 AND state = 'queued')`, tenantID, docID)
	return err
}

func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	var j job
	var waited float64
	err := w.Store.System(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `UPDATE pipeline_jobs SET state = 'running', stage = 'stage.parse', attempts = attempts + 1,
				updated_at = now()
			WHERE id = (SELECT id FROM pipeline_jobs WHERE state = 'queued' ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1)
			RETURNING id, tenant_id, coalesce(tender_id, '00000000-0000-0000-0000-000000000000'), document_id,
				extract(epoch FROM now() - created_at)`).
			Scan(&j.id, &j.tenantID, &j.tenderID, &j.documentID, &waited)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	j.queuedFor = time.Duration(waited * float64(time.Second))
	kindAttr := metric.WithAttributes(attribute.String("job.kind", j.kind()))
	queueWait.Record(ctx, waited, kindAttr)
	ctx = signals.Begin(ctx)
	ctx, span := tracer.Start(ctx, "pipeline.job", trace.WithAttributes(attribute.String("tenant.id", j.tenantID.String()),
		attribute.String("job.id", j.id.String()), attribute.String("job.kind", j.kind()), attribute.Float64("job.queue_wait_s", waited)))
	if j.documentID != nil {
		span.SetAttributes(attribute.String("document.id", j.documentID.String()))
	} else {
		span.SetAttributes(attribute.String("tender.id", j.tenderID.String()))
	}
	defer span.End()
	start := time.Now()
	run := w.process
	if j.documentID != nil {
		run = w.processDocument
	}
	err = run(ctx, j)
	outcome := "done"
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		slog.ErrorContext(ctx, "pipeline job failed", "job", j.id, "error", err)
		key := "error.pipeline"
		outcome = "failed"
		if errors.Is(err, llm.ErrBudgetExceeded) {
			key, outcome = "error.budget_exceeded", "budget_exceeded"
			signals.EmitNow(ctx, w.Store, signals.Signal{TenantID: &j.tenantID, Actor: signals.ActorGateway, Kind: "budget.warning",
				State: signals.NeedsInput, TenderID: j.tender(), DocumentID: j.documentID, Subject: "tenant:" + j.tenantID.String()})
		}
		msg, _ := json.Marshal(map[string]any{"key": key})
		_ = w.Store.Tenant(ctx, j.tenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE pipeline_jobs SET state = 'failed', error = $2, updated_at = now() WHERE id = $1`, j.id, msg)
			return err
		})
	}
	elapsed := time.Since(start)
	jobCount.Add(ctx, 1, metric.WithAttributes(attribute.String("job.kind", j.kind()), attribute.String("outcome", outcome)))
	jobLatency.Record(ctx, elapsed.Seconds(), kindAttr)
	state := signals.Done
	if err != nil {
		state = signals.Failed
	}
	signals.EmitNow(ctx, w.Store, signals.Signal{TenantID: &j.tenantID, Actor: signals.ActorAnalyst, Kind: "pipeline.job", State: state,
		TenderID: j.tender(), DocumentID: j.documentID, Subject: "job:" + j.id.String(),
		Data: map[string]any{"job_kind": j.kind(), "outcome": outcome, "duration_ms": elapsed.Milliseconds(),
			"queue_wait_ms": j.queuedFor.Milliseconds()}})
	return true, nil
}

func (w *Worker) stage(ctx context.Context, name string) (context.Context, func(error)) {
	ctx, span := tracer.Start(ctx, "pipeline."+name)
	start := time.Now()
	return ctx, func(err error) {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
		stageLatency.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(attribute.String("stage", name)))
		span.End()
	}
}

func (w *Worker) progress(ctx context.Context, j job, stage string, done, total int) error {
	return w.Store.Tenant(ctx, j.tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE pipeline_jobs SET stage = $2, done = $3, total = $4, updated_at = now() WHERE id = $1`,
			j.id, stage, done, total)
		return err
	})
}

type docRow struct {
	id                    uuid.UUID
	filename, ref, status string
	pages                 []extract.Page
}

func (w *Worker) process(ctx context.Context, j job) error {
	var docs []docRow
	err := w.Store.Tenant(ctx, j.tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, filename, storage_ref, status, pages FROM documents WHERE tender_id = $1 ORDER BY created_at`, j.tenderID)
		if err != nil {
			return err
		}
		docs, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (docRow, error) {
			var d docRow
			err := r.Scan(&d.id, &d.filename, &d.ref, &d.status, &d.pages)
			return d, err
		})
		return err
	})
	if err != nil {
		return err
	}

	for i := range docs {
		d := &docs[i]
		if err := w.progress(ctx, j, "stage.parse", i, len(docs)); err != nil {
			return err
		}
		if err := w.parse(ctx, j.tenantID, d); err != nil {
			return err
		}
	}

	if err := w.progress(ctx, j, "stage.extract", 0, len(docs)); err != nil {
		return err
	}
	ctx, end := w.stage(ctx, "extract")
	err = w.Store.Tenant(ctx, j.tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM tender_facts WHERE tender_id = $1`, j.tenderID); err != nil {
			return err
		}
		if _, err := signals.Withdraw(ctx, tx, j.tenderID, signals.ActorAnalyst, "fact.found", "requirement.gap"); err != nil {
			return err
		}
		for i, d := range docs {
			if d.status != "parsed" || len(d.pages) == 0 {
				continue
			}
			docID := d.id
			started := time.Now()
			res, err := extract.Document(ctx, w.Gateway, tx, j.tenantID, j.tenderID, d.filename, d.pages)
			if err != nil {
				return err
			}
			needsReview := 0
			for _, f := range res.Facts {
				value, _ := json.Marshal(f.Value)
				var factID uuid.UUID
				err := tx.QueryRow(ctx, `INSERT INTO tender_facts (tenant_id, tender_id, kind, value, doc_id, page, quote, model,
					prompt_version, confidence, needs_review) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
					j.tenantID, j.tenderID, f.Kind, value, d.id, f.Page, f.Quote, res.Model, extract.PromptVersion,
					f.Confidence, f.NeedsReview).Scan(&factID)
				if err != nil {
					return err
				}
				if f.NeedsReview {
					needsReview++
				}
				if err := emitFact(ctx, tx, &j.tenderID, &docID, factID, f, res.Model, extract.PromptVersion); err != nil {
					return err
				}
				if r, ok := extract.RequirementFor(f); ok {
					params, _ := json.Marshal(r.Params)
					if _, err := tx.Exec(ctx, `INSERT INTO requirements (tenant_id, tender_id, type, params, mandatory, fact_id)
						VALUES ($1,$2,$3,$4,$5,$6)`, j.tenantID, j.tenderID, r.Type, params, r.Mandatory, factID); err != nil {
						return err
					}
				}
			}
			if _, err := signals.Emit(ctx, tx, signals.Signal{Actor: signals.ActorAnalyst, Kind: "extract.run", TenderID: &j.tenderID,
				DocumentID: &docID, Subject: "document:" + docID.String(), Data: map[string]any{"model": res.Model,
					"prompt_version": extract.PromptVersion, "facts": len(res.Facts), "needs_review": needsReview,
					"pages": len(d.pages), "duration_ms": time.Since(started).Milliseconds()}}); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE pipeline_jobs SET done = $2, updated_at = now() WHERE id = $1`, j.id, i+1); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE pipeline_jobs SET stage = 'stage.match', updated_at = now() WHERE id = $1`, j.id); err != nil {
			return err
		}
		if err := w.match(ctx, tx, j.tenantID, j.tenderID); err != nil {
			return err
		}
		if err := emitChecklist(ctx, tx, j.tenderID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE pipeline_jobs SET state = 'done', stage = 'stage.done', done = total, updated_at = now() WHERE id = $1`, j.id)
		return err
	})
	end(err)
	return err
}

func emitFact(ctx context.Context, tx pgx.Tx, tenderID, docID *uuid.UUID, factID uuid.UUID, f extract.Fact, model, promptVersion string) error {
	state, actor := signals.Done, signals.ActorAnalyst
	if tenderID == nil {
		actor = signals.ActorArchivist
	}
	if f.NeedsReview {
		state = signals.NeedsInput
	}
	attrs := metric.WithAttributes(attribute.String("fact.kind", f.Kind), attribute.Bool("needs_review", f.NeedsReview),
		attribute.String("scope", actor))
	factCount.Add(ctx, 1, attrs)
	confidence.Record(ctx, f.Confidence, metric.WithAttributes(attribute.String("fact.kind", f.Kind), attribute.String("scope", actor)))
	subject := "fact:" + factID.String()
	if factID == uuid.Nil {
		subject = "document:" + docID.String() + ":" + f.Kind
	}
	data := map[string]any{"kind": f.Kind, "confidence": f.Confidence, "page": f.Page, "model": model, "prompt_version": promptVersion}
	if factID != uuid.Nil {
		data["fact_id"] = factID.String()
	}
	if f.NeedsReview {
		data["reason"] = "low_confidence"
	}
	_, err := signals.Emit(ctx, tx, signals.Signal{Actor: actor, Kind: "fact.found", State: state, TenderID: tenderID, DocumentID: docID,
		Subject: subject, Data: data})
	return err
}

func emitChecklist(ctx context.Context, tx pgx.Tx, tenderID uuid.UUID) error {
	cl, err := checklist.Load(ctx, tx, tenderID)
	if err != nil {
		return err
	}
	for status, n := range cl.Counts {
		checklistItems.Add(ctx, int64(n), metric.WithAttributes(attribute.String("status", status)))
	}
	data := map[string]any{"overall": string(cl.Overall), "items": len(cl.Items)}
	for k, v := range cl.Counts {
		data[k] = v
	}
	if _, err := signals.Emit(ctx, tx, signals.Signal{Actor: signals.ActorChecker, Kind: "checklist.evaluated", TenderID: &tenderID,
		Subject: "tender:" + tenderID.String(), Data: data}); err != nil {
		return err
	}
	for _, it := range cl.Items {
		if it.Status == "ok" {
			continue
		}
		state := signals.Done
		if it.Mandatory {
			state = signals.NeedsInput
		}
		docID := it.Source.DocumentId
		if _, err := signals.Emit(ctx, tx, signals.Signal{Actor: signals.ActorChecker, Kind: "requirement.gap", State: state,
			TenderID: &tenderID, DocumentID: &docID, Subject: "requirement:" + it.RequirementId.String(), Message: signals.KeyParams(it.Label.Key, it.Label.Params),
			Data: map[string]any{"requirement_id": it.RequirementId.String(), "type": string(it.Type), "status": string(it.Status),
				"mandatory": it.Mandatory}}); err != nil {
			return err
		}
	}
	return nil
}

func (w *Worker) parse(ctx context.Context, tenantID uuid.UUID, d *docRow) error {
	if d.status == "parsed" {
		return nil
	}
	ctx, end := w.stage(ctx, "parse")
	data, err := w.Files.Get(d.ref)
	if err != nil {
		end(err)
		return err
	}
	started := time.Now()
	pages, perr := w.Parser.Parse(ctx, d.filename, data)
	status, state := "parsed", signals.Done
	sigData := map[string]any{"filename": d.filename, "bytes": len(data)}
	if perr != nil {
		slog.WarnContext(ctx, "parse failed", "doc", d.id, "error", perr)
		status, state, pages = "failed", signals.Failed, []extract.Page{}
		sigData["error"] = perr.Error()
	}
	sigData["pages"] = len(pages)
	sigData["duration_ms"] = time.Since(started).Milliseconds()
	parseCount.Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", status)))
	pageCount.Add(ctx, int64(len(pages)))
	raw, _ := json.Marshal(pages)
	err = w.Store.Tenant(ctx, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE documents SET pages = $2, status = $3 WHERE id = $1`, d.id, raw, status); err != nil {
			return err
		}
		var tenderID *uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT tender_id FROM documents WHERE id = $1`, d.id).Scan(&tenderID); err != nil {
			return err
		}
		docID := d.id
		_, err := signals.Emit(ctx, tx, signals.Signal{Actor: signals.ActorReader, Kind: "doc.parse", State: state, TenderID: tenderID,
			DocumentID: &docID, Subject: "document:" + docID.String(), Data: sigData})
		return err
	})
	end(err)
	if err != nil {
		return err
	}
	d.pages, d.status = pages, status
	return nil
}

func (w *Worker) processDocument(ctx context.Context, j job) error {
	var d docRow
	err := w.Store.Tenant(ctx, j.tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id, filename, storage_ref, status, pages FROM documents WHERE id = $1`, *j.documentID).
			Scan(&d.id, &d.filename, &d.ref, &d.status, &d.pages)
	})
	if err != nil {
		return err
	}
	if err := w.progress(ctx, j, "stage.parse", 0, 1); err != nil {
		return err
	}
	if err := w.parse(ctx, j.tenantID, &d); err != nil {
		return err
	}
	if err := w.progress(ctx, j, "stage.extract", 0, 1); err != nil {
		return err
	}
	ectx, end := w.stage(ctx, "extract")
	err = w.Store.Tenant(ectx, j.tenantID, func(tx pgx.Tx) error {
		if d.status == "parsed" && len(d.pages) > 0 {
			started := time.Now()
			facts, model, err := library.Extract(ectx, w.Gateway, tx, j.tenantID, d.filename, d.pages)
			if err != nil {
				return err
			}
			if err := library.Store(ectx, tx, j.tenantID, d.id, facts, model); err != nil {
				return err
			}
			needsReview := 0
			for _, f := range facts {
				if f.NeedsReview {
					needsReview++
				}
				if err := emitFact(ectx, tx, nil, &d.id, uuid.Nil, f, model, library.PromptVersion); err != nil {
					return err
				}
			}
			if _, err := signals.Emit(ectx, tx, signals.Signal{Actor: signals.ActorArchivist, Kind: "extract.run", DocumentID: &d.id,
				Subject: "document:" + d.id.String(), Data: map[string]any{"model": model, "prompt_version": library.PromptVersion,
					"facts": len(facts), "needs_review": needsReview, "pages": len(d.pages), "category": library.Category(facts),
					"duration_ms": time.Since(started).Milliseconds()}}); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ectx, `UPDATE pipeline_jobs SET state = 'done', stage = 'stage.done', done = 1, total = 1, updated_at = now() WHERE id = $1`, j.id)
		return err
	})
	end(err)
	if err != nil {
		return err
	}
	sctx, end := w.stage(ctx, "rescan")
	err = scan.Tenant(sctx, w.Store, j.tenantID)
	end(err)
	if err != nil {
		slog.ErrorContext(ctx, "rescan after library document failed", "doc", d.id, "error", err)
	}
	if err := w.rematch(ctx, j.tenantID); err != nil {
		slog.Error("rematch after library document failed", "doc", d.id, "error", err)
	}
	return nil
}

func (w *Worker) match(ctx context.Context, tx pgx.Tx, tenantID, tenderID uuid.UUID) error {
	n, err := checklist.Match(ctx, w.Gateway, tx, tenantID, tenderID)
	if errors.Is(err, llm.ErrBudgetExceeded) {
		return err
	}
	if err != nil {
		slog.Warn("decision model could not judge evidence; the pairs stay open for the expert", "tender", tenderID, "error", err)
		return nil
	}
	if n > 0 {
		slog.Info("evidence judged by the decision model", "tender", tenderID, "pairs", n)
	}
	return nil
}

func (w *Worker) rematch(ctx context.Context, tenantID uuid.UUID) error {
	return w.Store.Tenant(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM tenders WHERE status = 'preparing'`)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := w.match(ctx, tx, tenantID, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *Worker) Loop(ctx context.Context, idle time.Duration) {
	for ctx.Err() == nil {
		worked, err := w.RunOnce(ctx)
		if err != nil {
			slog.ErrorContext(ctx, "pipeline: claim failed", "error", err)
		}
		if !worked || err != nil {
			select {
			case <-ctx.Done():
			case <-time.After(idle):
			}
		}
	}
}
