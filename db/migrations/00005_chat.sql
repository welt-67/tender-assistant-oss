-- +goose Up

CREATE TABLE chat_threads (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    user_subject text NOT NULL,
    tender_id    uuid REFERENCES tenders(id) ON DELETE SET NULL,
    title        text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX chat_threads_user_idx ON chat_threads (tenant_id, user_subject, updated_at DESC);

CREATE TABLE chat_events (
    tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    thread_id uuid NOT NULL REFERENCES chat_threads(id) ON DELETE CASCADE,
    seq       bigint NOT NULL,
    kind      text NOT NULL,
    turn      int NOT NULL,
    at        timestamptz NOT NULL DEFAULT now(),
    body      jsonb NOT NULL,
    PRIMARY KEY (thread_id, seq)
);

ALTER TABLE chat_threads ENABLE ROW LEVEL SECURITY;
ALTER TABLE chat_threads FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON chat_threads
    USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on')
    WITH CHECK (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on');
ALTER TABLE chat_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE chat_events FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON chat_events
    USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on')
    WITH CHECK (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid OR current_setting('app.system', true) = 'on');

-- +goose Down
DROP TABLE chat_events;
DROP TABLE chat_threads;
