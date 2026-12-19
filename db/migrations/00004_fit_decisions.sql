-- +goose Up
CREATE TABLE fit_decisions (
    tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    tender_id        uuid NOT NULL REFERENCES tenders(id) ON DELETE CASCADE,
    requirement_id   uuid NOT NULL REFERENCES requirements(id) ON DELETE CASCADE,
    evidence_id      uuid NOT NULL,
    probability      double precision NOT NULL,
    refused          boolean NOT NULL DEFAULT false,
    model            text NOT NULL,
    question_version text NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (requirement_id, evidence_id)
);
CREATE INDEX fit_decisions_tender_idx ON fit_decisions (tender_id);
ALTER TABLE fit_decisions ENABLE ROW LEVEL SECURITY;
ALTER TABLE fit_decisions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON fit_decisions
    USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on')
    WITH CHECK (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on');

-- +goose Down
DROP TABLE fit_decisions;
