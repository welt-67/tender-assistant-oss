-- +goose Up

CREATE TABLE signals (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id   uuid REFERENCES tenants(id) ON DELETE CASCADE,
    at          timestamptz NOT NULL DEFAULT now(),
    actor       text NOT NULL,
    kind        text NOT NULL,
    tender_id   uuid,
    document_id uuid,
    subject     text NOT NULL DEFAULT '',
    run_id      uuid,
    state       text NOT NULL DEFAULT 'done' CHECK (state IN ('started', 'progress', 'done', 'failed', 'needs_input')),
    message     jsonb NOT NULL DEFAULT '{}',
    data        jsonb NOT NULL DEFAULT '{}',
    trace_id    text NOT NULL DEFAULT '',
    supersedes  bigint REFERENCES signals(id) ON DELETE SET NULL
);
CREATE INDEX signals_tender_idx ON signals (tenant_id, tender_id, id);
CREATE INDEX signals_kind_idx ON signals (tenant_id, kind, at);
CREATE INDEX signals_run_idx ON signals (run_id) WHERE run_id IS NOT NULL;
CREATE INDEX signals_open_idx ON signals (tenant_id, id) WHERE state = 'needs_input';

ALTER TABLE signals ENABLE ROW LEVEL SECURITY;
ALTER TABLE signals FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON signals
    USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on')
    WITH CHECK (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on');

-- +goose StatementBegin
CREATE FUNCTION signals_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.supersedes IS DISTINCT FROM OLD.supersedes AND NEW.supersedes IS NULL
        AND (NEW.id, NEW.tenant_id, NEW.at, NEW.actor, NEW.kind, NEW.state, NEW.data)
            IS NOT DISTINCT FROM (OLD.id, OLD.tenant_id, OLD.at, OLD.actor, OLD.kind, OLD.state, OLD.data) THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'signals are append-only';
END $$;
-- +goose StatementEnd
CREATE TRIGGER signals_append_only BEFORE UPDATE ON signals FOR EACH ROW EXECUTE FUNCTION signals_append_only();

CREATE VIEW v_signal_runs WITH (security_invoker = true) AS
SELECT run_id,
       tenant_id,
       (array_agg(actor ORDER BY id))[1]                AS actor,
       (array_agg(tender_id ORDER BY id))[1]            AS tender_id,
       (array_agg(document_id ORDER BY id))[1]          AS document_id,
       array_agg(DISTINCT kind)                         AS kinds,
       min(at)                                          AS started_at,
       max(at)                                          AS ended_at,
       extract(epoch FROM max(at) - min(at)) * 1000     AS duration_ms,
       bool_or(state = 'failed')                        AS failed,
       count(*) FILTER (WHERE state = 'needs_input')    AS needs_input,
       count(*)                                         AS signals
FROM signals
WHERE run_id IS NOT NULL
GROUP BY run_id, tenant_id;

CREATE VIEW v_extraction_runs WITH (security_invoker = true) AS
SELECT tenant_id, tender_id, document_id, run_id, at,
       data->>'task'                          AS task,
       data->>'model'                         AS model,
       data->>'prompt_version'                AS prompt_version,
       (data->>'tokens_in')::int              AS tokens_in,
       (data->>'tokens_out')::int             AS tokens_out,
       (data->>'cost_cents')::double precision AS cost_cents,
       (data->>'duration_ms')::double precision AS duration_ms,
       state
FROM signals
WHERE kind = 'llm.call';

CREATE VIEW v_cost_daily WITH (security_invoker = true) AS
SELECT tenant_id, date_trunc('day', at) AS day, kind, data->>'task' AS task, data->>'model' AS model,
       count(*) AS calls,
       sum((data->>'tokens_in')::bigint) AS tokens_in,
       sum(coalesce((data->>'tokens_out')::bigint, 0)) AS tokens_out,
       sum((data->>'cost_cents')::double precision) AS cost_cents
FROM signals
WHERE kind IN ('llm.call', 'decision.batch') AND state = 'done'
GROUP BY 1, 2, 3, 4, 5;

CREATE VIEW v_fact_quality WITH (security_invoker = true) AS
SELECT tenant_id, data->>'kind' AS fact_kind, data->>'prompt_version' AS prompt_version,
       count(*) AS facts,
       count(*) FILTER (WHERE state = 'needs_input') AS needs_review,
       avg((data->>'confidence')::double precision) AS avg_confidence
FROM signals
WHERE kind = 'fact.found'
GROUP BY 1, 2, 3;

CREATE VIEW v_review_load WITH (security_invoker = true) AS
SELECT s.tenant_id, s.tender_id, s.kind, s.id, s.at AS raised_at,
       r.at AS resolved_at,
       extract(epoch FROM r.at - s.at) AS seconds_to_resolve
FROM signals s
LEFT JOIN signals r ON r.supersedes = s.id
WHERE s.state = 'needs_input';

CREATE VIEW v_corrections WITH (security_invoker = true) AS
SELECT c.tenant_id, c.tender_id, c.kind AS action, c.subject, f.data->>'kind' AS fact_kind,
       f.data->>'prompt_version' AS prompt_version, f.data->>'model' AS model,
       (f.data->>'confidence')::double precision AS confidence, f.state = 'needs_input' AS was_flagged, c.at
FROM signals c
LEFT JOIN LATERAL (
    SELECT s.data, s.state FROM signals s
    WHERE s.kind = 'fact.found' AND s.subject = c.subject AND s.id < c.id
    ORDER BY s.id DESC LIMIT 1
) f ON true
WHERE c.kind IN ('fact.confirmed', 'fact.corrected', 'requirement.overridden');

-- +goose Down
DROP VIEW v_corrections, v_review_load, v_fact_quality, v_cost_daily, v_extraction_runs, v_signal_runs;
DROP TABLE signals;
DROP FUNCTION signals_append_only();
