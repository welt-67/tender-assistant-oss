-- +goose Up

ALTER TABLE documents ALTER COLUMN tender_id DROP NOT NULL;
ALTER TABLE documents ADD COLUMN category text NOT NULL DEFAULT 'tender';
CREATE UNIQUE INDEX documents_library_sha_idx ON documents (tenant_id, sha256) WHERE tender_id IS NULL;

CREATE TABLE document_facts (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    doc_id         uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    kind           text NOT NULL,
    value          jsonb NOT NULL,
    page           int NOT NULL,
    quote          text NOT NULL,
    model          text NOT NULL,
    prompt_version text NOT NULL,
    confidence     double precision NOT NULL,
    needs_review   boolean NOT NULL DEFAULT false,
    adopted_id     uuid,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX document_facts_doc_idx ON document_facts (doc_id);
ALTER TABLE document_facts ENABLE ROW LEVEL SECURITY;
ALTER TABLE document_facts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON document_facts
    USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on')
    WITH CHECK (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on');

ALTER TABLE tenders ADD COLUMN status text NOT NULL DEFAULT 'preparing';
ALTER TABLE tenders ADD COLUMN submitted_at timestamptz;

ALTER TABLE pipeline_jobs ALTER COLUMN tender_id DROP NOT NULL;
ALTER TABLE pipeline_jobs ADD COLUMN document_id uuid REFERENCES documents(id) ON DELETE CASCADE;

ALTER TABLE alerts ADD COLUMN scan jsonb NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE alerts DROP COLUMN scan;
DELETE FROM pipeline_jobs WHERE tender_id IS NULL;
ALTER TABLE pipeline_jobs DROP COLUMN document_id;
ALTER TABLE pipeline_jobs ALTER COLUMN tender_id SET NOT NULL;
ALTER TABLE tenders DROP COLUMN submitted_at;
ALTER TABLE tenders DROP COLUMN status;
DROP TABLE document_facts;
DELETE FROM documents WHERE tender_id IS NULL;
DROP INDEX documents_library_sha_idx;
ALTER TABLE documents DROP COLUMN category;
ALTER TABLE documents ALTER COLUMN tender_id SET NOT NULL;
