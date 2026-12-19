import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { api, ApiError, unwrap, type Schemas } from '../api/client';
import { formatDateTime } from '../i18n';
import { useLoad } from '../lib/useLoad';
import { Badge, Banner, Button, Card, ErrorBox, Field, H2, Loading, P, Row, Tabs } from './ui';

type Source = Schemas['DocumentSource'];
type Plugin = Schemas['SourcePlugin'];

const statusTone = { never: 'neutral', running: 'info', ok: 'ok', failed: 'bad', budget: 'warn' } as const;

function SourceCard({ source, onChanged }: { source: Source; onChanged: () => void }) {
  const { t } = useTranslation();
  const [error, setError] = useState<string | undefined>();
  const path = { params: { path: { sourceId: source.id } } };
  async function run(action: () => Promise<unknown>) {
    setError(undefined);
    try {
      await action();
      onChanged();
    } catch (e) {
      setError(e instanceof ApiError ? e.code : 'error.generic');
    }
  }
  const c = source.counts;
  const st = source.settings;
  const where = {
    s3: `${st.bucket ?? ''}/${st.prefix ?? ''}`,
    sharepoint: st.siteUrl ?? '',
    nfs: `${st.host ?? ''}:${st.export ?? ''}/${st.folder ?? ''}`,
    smb: `\\\\${st.host ?? ''}\\${st.share ?? ''}\\${st.folder ?? ''}`,
  }[source.kind] ?? '';
  return (
    <Card>
      <Row>
        <P style={{ fontWeight: '600' }}>{source.name}</P>
        <Badge tone="neutral" label={t(`sources.kind.${source.kind}`, { defaultValue: source.kind })} />
        <Badge tone={source.enabled ? statusTone[source.status] : 'neutral'} label={source.enabled ? t(`sources.status.${source.status}`) : t('sources.paused')} />
      </Row>
      <P muted>{where}</P>
      {source.lastSyncAt && (
        <P muted>{t('sources.lastSync', { at: formatDateTime(source.lastSyncAt), imported: c.imported, unchanged: c.unchanged, skipped: c.skipped })}</P>
      )}
      {c.duplicates > 0 && <P muted>{t('sources.duplicates', { count: c.duplicates })}</P>}
      {c.deferred > 0 && <P muted>{t('sources.deferred', { count: c.deferred })}</P>}
      {c.failed > 0 && <P muted>{t('sources.failedFiles', { count: c.failed })}</P>}
      <P muted>{t('sources.documents', { count: source.documents })}</P>
      {source.status === 'failed' && source.lastError && <Banner tone="bad" text={source.lastError} />}
      {source.status === 'budget' && <Banner text={t('error.budget_exceeded')} />}
      {error && <Banner tone="bad" text={t(error, { defaultValue: t('error.generic') })} />}
      <Row>
        {source.enabled && (
          <Button small kind="secondary" label={t('sources.syncNow')} disabled={source.status === 'running'}
            onPress={() => void run(async () => unwrap(await api.POST('/document-sources/{sourceId}/sync', path)))} />
        )}
        <Button small kind="secondary" label={source.enabled ? t('sources.pause') : t('sources.resume')}
          onPress={() => void run(async () => unwrap(await api.PATCH('/document-sources/{sourceId}', { ...path, body: { enabled: !source.enabled } })))} />
        <Button small kind="danger" label={t('sources.disconnect')}
          onPress={() => void run(async () => unwrap(await api.DELETE('/document-sources/{sourceId}', path)))} />
      </Row>
    </Card>
  );
}

function ConnectForm({ plugins, onDone, onCancel }: { plugins: Plugin[]; onDone: () => void; onCancel: () => void }) {
  const { t } = useTranslation();
  const [kind, setKind] = useState(plugins[0]?.kind ?? '');
  const [name, setName] = useState('');
  const [interval, setInterval] = useState('60');
  const [values, setValues] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ code: string; detail?: string } | undefined>();
  const plugin = plugins.find((p) => p.kind === kind);
  async function connect() {
    setBusy(true);
    setError(undefined);
    const res = await api.POST('/document-sources', {
      body: { kind, name: name.trim() || t(`sources.kind.${kind}`, { defaultValue: kind }), settings: values, intervalMinutes: Number(interval) || 60 },
    });
    setBusy(false);
    if (res.response.ok) {
      onDone();
      return;
    }
    const e = res.error as { code?: string; params?: { detail?: string; field?: string } } | undefined;
    const field = e?.params?.field;
    setError({ code: e?.code ?? 'error.generic', detail: field ? t(`sources.field.${field}`, { defaultValue: field }) : e?.params?.detail });
  }
  return (
    <Card>
      <H2>{t('sources.connectTitle')}</H2>
      <Tabs tabs={plugins.map((p) => ({ key: p.kind, label: t(`sources.kind.${p.kind}`, { defaultValue: p.kind }) }))} value={kind}
        onChange={(k) => { setKind(k); setValues({}); setError(undefined); }} />
      <P muted>{t(`sources.help.${kind}`, { defaultValue: '' })}</P>
      <Field label={t('sources.name')} value={name} onChange={setName} placeholder={t(`sources.kind.${kind}`, { defaultValue: kind })} />
      {plugin?.fields.map((f) => (
        <Field key={f.key} secure={f.secret} value={values[f.key] ?? ''} placeholder={f.example}
          label={`${t(`sources.field.${f.key}`, { defaultValue: f.key })}${f.required ? ' *' : ''}`}
          onChange={(v) => setValues({ ...values, [f.key]: v })} />
      ))}
      <Field label={t('sources.interval')} value={interval} onChange={setInterval} />
      <P muted>{t('sources.secretHint')}</P>
      {error && <Banner tone="bad" text={[t(error.code, { defaultValue: t('error.generic') }), error.detail].filter(Boolean).join(' ')} />}
      <Row>
        <Button label={busy ? t('sources.testing') : t('sources.connect')} disabled={busy} onPress={() => void connect()} />
        <Button kind="secondary" label={t('common.cancel')} onPress={onCancel} />
      </Row>
    </Card>
  );
}

export function Sources({ onSynced }: { onSynced: () => void }) {
  const { t } = useTranslation();
  const plugins = useLoad(async () => unwrap(await api.GET('/document-sources/plugins')));
  const sources = useLoad(async () => unwrap(await api.GET('/document-sources')));
  const [adding, setAdding] = useState(false);
  const busy = useMemo(() => sources.data?.some((s) => s.enabled && (s.status === 'running' || s.status === 'never'
    || (s.nextSyncAt && new Date(s.nextSyncAt).getTime() <= Date.now()))), [sources.data]);
  useEffect(() => {
    if (!busy) return;
    const timer = setTimeout(() => { void sources.reload(); onSynced(); }, 3000);
    return () => clearTimeout(timer);
  }, [busy, sources.data, sources.reload, onSynced]);
  const changed = () => { void sources.reload(); onSynced(); };
  return (
    <>
      <H2>{t('sources.title')}</H2>
      <P muted style={{ marginBottom: 8, maxWidth: 720 }}>{t('sources.intro')}</P>
      {sources.loading && !sources.data && <Loading />}
      {sources.error && <ErrorBox code={sources.error} onRetry={sources.reload} />}
      {sources.data?.map((s) => <SourceCard key={s.id} source={s} onChanged={changed} />)}
      {adding && plugins.data
        ? <ConnectForm plugins={plugins.data} onCancel={() => setAdding(false)} onDone={() => { setAdding(false); changed(); }} />
        : <Button kind="secondary" label={t('sources.add')} onPress={() => setAdding(true)} />}
    </>
  );
}
