-- +goose Up

CREATE TABLE tenants (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name         text NOT NULL,
    external_id  text UNIQUE,
    budget_cents bigint NOT NULL DEFAULT 10000,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE users (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    subject    text NOT NULL UNIQUE,
    email      text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE notices (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    source       text NOT NULL,
    source_id    text NOT NULL,
    version      int NOT NULL DEFAULT 1,
    title        text NOT NULL,
    description  text NOT NULL DEFAULT '',
    buyer        text NOT NULL,
    place        text NOT NULL DEFAULT '',
    cpv          text[] NOT NULL DEFAULT '{}',
    nuts         text NOT NULL DEFAULT '',
    procedure    text NOT NULL DEFAULT 'procedure.open',
    value_cents  bigint,
    deadline_at  timestamptz,
    published_at timestamptz NOT NULL,
    portal_url   text NOT NULL DEFAULT '',
    lang         text NOT NULL DEFAULT 'de',
    raw          jsonb NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source, source_id)
);
CREATE INDEX notices_cpv_idx ON notices USING gin (cpv);

CREATE TABLE profiles (
    tenant_id      uuid PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    cpv_prefixes   text[] NOT NULL DEFAULT '{}',
    nuts_prefixes  text[] NOT NULL DEFAULT '{}',
    keywords       text[] NOT NULL DEFAULT '{}',
    value_min      bigint,
    value_max      bigint,
    digest_email   text,
    last_digest_at timestamptz
);

CREATE TABLE alerts (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    notice_id  uuid NOT NULL REFERENCES notices(id) ON DELETE CASCADE,
    score      double precision NOT NULL,
    fit        text NOT NULL,
    reasons    jsonb NOT NULL DEFAULT '[]',
    feedback   text,
    sent_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, notice_id)
);

CREATE TABLE tenders (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    notice_id  uuid NOT NULL REFERENCES notices(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, notice_id)
);

CREATE TABLE documents (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    tender_id   uuid NOT NULL REFERENCES tenders(id) ON DELETE CASCADE,
    filename    text NOT NULL,
    mime        text NOT NULL,
    sha256      text NOT NULL,
    storage_ref text NOT NULL,
    pages       jsonb NOT NULL DEFAULT '[]',
    status      text NOT NULL DEFAULT 'uploaded',
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tender_id, sha256)
);

CREATE TABLE pipeline_jobs (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    tender_id  uuid NOT NULL REFERENCES tenders(id) ON DELETE CASCADE,
    state      text NOT NULL DEFAULT 'queued',
    stage      text NOT NULL DEFAULT 'stage.queued',
    done       int NOT NULL DEFAULT 0,
    total      int NOT NULL DEFAULT 0,
    error      jsonb,
    attempts   int NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pipeline_jobs_queued_idx ON pipeline_jobs (created_at) WHERE state = 'queued';

CREATE TABLE tender_facts (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    tender_id         uuid NOT NULL REFERENCES tenders(id) ON DELETE CASCADE,
    kind              text NOT NULL,
    value             jsonb NOT NULL,
    doc_id            uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    page              int NOT NULL,
    quote             text NOT NULL,
    model             text NOT NULL,
    prompt_version    text NOT NULL,
    confidence        double precision NOT NULL,
    needs_review      boolean NOT NULL DEFAULT false,
    confirmed_by_user boolean NOT NULL DEFAULT false,
    created_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE requirements (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    tender_id uuid NOT NULL REFERENCES tenders(id) ON DELETE CASCADE,
    type      text NOT NULL,
    params    jsonb NOT NULL DEFAULT '{}',
    mandatory boolean NOT NULL DEFAULT true,
    fact_id   uuid NOT NULL REFERENCES tender_facts(id) ON DELETE CASCADE
);

CREATE TABLE vault_company (
    tenant_id  uuid PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    data       jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE vault_certificates (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    type       text NOT NULL,
    issuer     text NOT NULL DEFAULT '',
    valid_from date,
    valid_to   date,
    note       text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE vault_references (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id            uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    project_name         text NOT NULL,
    client               text NOT NULL,
    trade                text NOT NULL,
    value_cents          bigint,
    started_on           date,
    finished_on          date,
    description          text NOT NULL DEFAULT '',
    contact              text NOT NULL DEFAULT '',
    approved_for_sharing boolean NOT NULL DEFAULT false,
    created_at           timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE usage_events (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    tender_id  uuid,
    task       text NOT NULL,
    model      text NOT NULL,
    tokens_in  int NOT NULL,
    tokens_out int NOT NULL,
    cost_cents double precision NOT NULL,
    at         timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE audit_log (
    id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    actor     text NOT NULL,
    action    text NOT NULL,
    target    text NOT NULL DEFAULT '',
    at        timestamptz NOT NULL DEFAULT now()
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['users','profiles','alerts','tenders','documents','pipeline_jobs','tender_facts',
        'requirements','vault_company','vault_certificates','vault_references','usage_events','audit_log']
    LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format($p$CREATE POLICY tenant_isolation ON %I
            USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid
                   OR current_setting('app.system', true) = 'on')
            WITH CHECK (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid
                   OR current_setting('app.system', true) = 'on')$p$, t);
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE audit_log, usage_events, vault_references, vault_certificates, vault_company, requirements,
    tender_facts, pipeline_jobs, documents, tenders, alerts, profiles, notices, users, tenants;
