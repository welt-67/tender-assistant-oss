package httpapi

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/welt-67/tender-assistant/internal/api"
	"github.com/welt-67/tender-assistant/internal/connectors"
	"github.com/welt-67/tender-assistant/internal/signals"
	"github.com/welt-67/tender-assistant/internal/sources"
)

func (s *Server) sources() *sources.Service {
	if s.Sources != nil {
		return s.Sources
	}
	return &sources.Service{}
}

func (s *Server) ListSourcePlugins(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, sources.Plugins())
}

func (s *Server) ListDocumentSources(w http.ResponseWriter, r *http.Request) {
	var out []api.DocumentSource
	err := s.tenant(r, func(tx pgx.Tx) (err error) {
		out, err = sources.List(r.Context(), tx, nil)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) CreateDocumentSource(w http.ResponseWriter, r *http.Request) {
	var in api.NewDocumentSource
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "error.bad_request", nil)
		return
	}
	p := principal(r)
	prepared, err := s.sources().Prepare(r.Context(), p.TenantID, in)
	var missing connectors.MissingFieldError
	var check sources.CheckError
	switch {
	case errors.As(err, &missing):
		writeErr(w, http.StatusBadRequest, "error.source_field_missing", map[string]any{"field": missing.Field})
		return
	case errors.Is(err, connectors.ErrUnknownKind):
		writeErr(w, http.StatusBadRequest, "error.source_unknown_kind", map[string]any{"kind": in.Kind})
		return
	case errors.Is(err, sources.ErrNoKey):
		writeErr(w, http.StatusBadRequest, "error.source_key_missing", nil)
		return
	case errors.Is(err, sources.ErrInvalidInterval):
		writeErr(w, http.StatusBadRequest, "error.bad_request", map[string]any{"field": "intervalMinutes"})
		return
	case errors.As(err, &check):
		writeErr(w, http.StatusUnprocessableEntity, "error.source_unreachable", map[string]any{"detail": check.Error()})
		return
	case err != nil:
		s.fail(w, err)
		return
	}
	var out api.DocumentSource
	err = s.tenant(r, func(tx pgx.Tx) error {
		if err := sources.Insert(r.Context(), tx, p.TenantID, p.Subject, prepared); err != nil {
			return err
		}
		if err := record(r, tx, "source.connect", prepared.ID.String(), signals.Signal{Kind: "source.connected",
			Subject: "source:" + prepared.ID.String(), Data: map[string]any{"kind": prepared.Kind, "name": prepared.Name}}); err != nil {
			return err
		}
		out, err = sources.Get(r.Context(), tx, prepared.ID)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) UpdateDocumentSource(w http.ResponseWriter, r *http.Request, id api.SourceId) {
	var in api.DocumentSourcePatch
	if err := decode(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "error.bad_request", nil)
		return
	}
	var out api.DocumentSource
	err := s.tenant(r, func(tx pgx.Tx) error {
		if err := sources.Update(r.Context(), tx, id, in); err != nil {
			return err
		}
		if err := record(r, tx, "source.update", id.String(), signals.Signal{Kind: "source.updated",
			Subject: "source:" + id.String(), Data: map[string]any{"name": in.Name, "enabled": in.Enabled, "intervalMinutes": in.IntervalMinutes}}); err != nil {
			return err
		}
		var err error
		out, err = sources.Get(r.Context(), tx, id)
		return err
	})
	if errors.Is(err, sources.ErrInvalidInterval) {
		writeErr(w, http.StatusBadRequest, "error.bad_request", map[string]any{"field": "intervalMinutes"})
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) DeleteDocumentSource(w http.ResponseWriter, r *http.Request, id api.SourceId) {
	err := s.tenant(r, func(tx pgx.Tx) error {
		if err := sources.Delete(r.Context(), tx, id); err != nil {
			return err
		}
		return record(r, tx, "source.disconnect", id.String(), signals.Signal{Kind: "source.disconnected", Subject: "source:" + id.String()})
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) SyncDocumentSource(w http.ResponseWriter, r *http.Request, id api.SourceId) {
	var out api.DocumentSource
	err := s.tenant(r, func(tx pgx.Tx) error {
		if err := sources.RequestSync(r.Context(), tx, id); err != nil {
			return err
		}
		if err := record(r, tx, "source.sync", id.String(), signals.Signal{Kind: "source.sync_requested", Subject: "source:" + id.String()}); err != nil {
			return err
		}
		var err error
		out, err = sources.Get(r.Context(), tx, id)
		return err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, out)
}
