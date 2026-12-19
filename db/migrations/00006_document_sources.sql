-- +goose Up

CREATE TABLE document_sources (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    kind             text NOT NULL,
    name             text NOT NULL,
    settings         jsonb NOT NULL DEFAULT '{}',
    secret           bytea,
    secret_keys      text[] NOT NULL DEFAULT '{}',
    enabled          boolean NOT NULL DEFAULT true,
    interval_minutes int NOT NULL DEFAULT 60 CHECK (interval_minutes >= 5),
    next_sync_at     timestamptz NOT NULL DEFAULT now(),
    last_sync_at     timestamptz,
    last_status      text NOT NULL DEFAULT 'never',
    last_error       text,
    last_counts      jsonb NOT NULL DEFAULT '{}',
    created_by       text NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX document_sources_due_idx ON document_sources (next_sync_at) WHERE enabled;

CREATE TABLE source_items (
    tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    source_id   uuid NOT NULL REFERENCES document_sources(id) ON DELETE CASCADE,
    path        text NOT NULL,
    version     text NOT NULL,
    size        bigint NOT NULL,
    document_id uuid REFERENCES documents(id) ON DELETE SET NULL,
    outcome     text NOT NULL,
    seen_at     timestamptz NOT NULL DEFAULT now(),
    gone_at     timestamptz,
    PRIMARY KEY (source_id, path)
);

ALTER TABLE documents ADD COLUMN source_id uuid REFERENCES document_sources(id) ON DELETE SET NULL;
ALTER TABLE documents ADD COLUMN source_path text;

ALTER TABLE document_sources ENABLE ROW LEVEL SECURITY;
ALTER TABLE document_sources FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON document_sources
    USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on')
    WITH CHECK (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on');
ALTER TABLE source_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE source_items FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON source_items
    USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on')
    WITH CHECK (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on');

-- +goose Down
ALTER TABLE documents DROP COLUMN source_path;
ALTER TABLE documents DROP COLUMN source_id;
DROP TABLE source_items;
DROP TABLE document_sources;
