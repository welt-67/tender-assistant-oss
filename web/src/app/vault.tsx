import { useEffect, useState } from 'react';
import { Switch, View } from 'react-native';
import { useTranslation } from 'react-i18next';

import { api, unwrap, type Schemas } from '../api/client';
import { Badge, Banner, Button, Card, ErrorBox, Field, H1, H2, Loading, P, Row, Screen } from '../components/ui';
import { formatDate, formatMoney } from '../i18n';
import { useLoad } from '../lib/useLoad';

const expiryTone = { valid: 'ok', expiring_soon: 'warn', expired: 'bad', no_expiry: 'neutral' } as const;
const dateOrNull = (s: string) => (/^\d{4}-\d{2}-\d{2}$/.test(s.trim()) ? s.trim() : null);
const eurosToCents = (s: string) => {
  const n = Number(s.replace(/\./g, '').replace(',', '.'));
  return s.trim() && Number.isFinite(n) ? Math.round(n * 100) : null;
};

function CompanyForm() {
  const { t } = useTranslation();
  const company = useLoad(async () => unwrap(await api.GET('/vault/company')));
  const [c, setC] = useState<Schemas['Company']>({ name: '' });
  const [turnover, setTurnover] = useState('');
  const [msg, setMsg] = useState<string | undefined>();
  useEffect(() => {
    if (!company.data) return;
    setC(company.data);
    setTurnover((company.data.turnover ?? []).map((x) => `${x.year}: ${x.amountCents / 100}`).join('\n'));
  }, [company.data]);
  if (company.loading) return <Loading />;
  if (company.error) return <ErrorBox code={company.error} onRetry={company.reload} />;
  const f = (k: keyof Schemas['Company']) => ({
    label: t(`vault.company.${k}`),
    value: c[k] === undefined || c[k] === null ? '' : String(c[k]),
    onChange: (v: string) => setC({ ...c, [k]: k === 'employees' ? (v ? Number(v) || null : null) : v }),
  });
  async function save() {
    const rows = turnover.split('\n').map((l) => l.split(':')).filter((p) => p.length === 2);
    const body: Schemas['Company'] = {
      ...c,
      turnover: rows.map(([y, a]) => ({ year: Number(y.trim()), amountCents: eurosToCents(a) ?? 0 })).filter((x) => x.year > 1900),
    };
    try {
      unwrap(await api.PUT('/vault/company', { body }));
      setMsg(t('common.saved'));
    } catch {
      setMsg(t('error.bad_request'));
    }
  }
  return (
    <Card>
      <H2>{t('vault.company.title')}</H2>
      <Row>
        <Field {...f('name')} />
        <Field {...f('legalForm')} />
      </Row>
      <Row>
        <Field {...f('street')} />
        <Field {...f('zip')} />
        <Field {...f('city')} />
      </Row>
      <Row>
        <Field {...f('registerCourt')} />
        <Field {...f('registerNumber')} />
        <Field {...f('vatId')} />
        <Field {...f('employees')} />
      </Row>
      <Row>
        <Field {...f('contactName')} />
        <Field {...f('contactEmail')} />
        <Field {...f('contactPhone')} />
      </Row>
      <Field label={t('vault.company.turnover')} value={turnover} onChange={setTurnover} multiline />
      <Row>
        <Button label={t('common.save')} onPress={() => void save()} />
        {msg && <P muted>{msg}</P>}
      </Row>
    </Card>
  );
}

function Certificates() {
  const { t } = useTranslation();
  const list = useLoad(async () => unwrap(await api.GET('/vault/certificates')));
  const empty = { type: '', issuer: '', validFrom: '', validTo: '', note: '' };
  const [form, setForm] = useState(empty);
  const [err, setErr] = useState(false);
  async function add() {
    try {
      unwrap(await api.POST('/vault/certificates', {
        body: { type: form.type, issuer: form.issuer, validFrom: dateOrNull(form.validFrom), validTo: dateOrNull(form.validTo), note: form.note },
      }));
      setForm(empty);
      setErr(false);
      await list.reload();
    } catch {
      setErr(true);
    }
  }
  async function remove(id: string) {
    unwrap(await api.DELETE('/vault/certificates/{id}', { params: { path: { id } } }));
    await list.reload();
  }
  return (
    <Card>
      <H2>{t('vault.certificates.title')}</H2>
      {list.loading && <Loading />}
      {list.error && <ErrorBox code={list.error} onRetry={list.reload} />}
      {list.data?.map((c) => (
        <Row key={c.id} style={{ borderTopWidth: 1, borderColor: '#eee', paddingVertical: 6 }}>
          <P style={{ fontWeight: '600' }}>{c.type}</P>
          <P muted>{c.issuer}</P>
          <P muted>{c.validTo ? t('vault.certificates.until', { date: formatDate(c.validTo) }) : t('vault.certificates.noExpiry')}</P>
          <Badge tone={expiryTone[c.expiry]} label={t(`vault.certificates.expiry.${c.expiry}`)} />
          {c.note ? <P muted>{c.note}</P> : null}
          <Button kind="link" label={t('common.delete')} onPress={() => void remove(c.id)} />
        </Row>
      ))}
      <View style={{ marginTop: 10 }}>
        <Row>
          <Field label={t('vault.certificates.type')} value={form.type} onChange={(v) => setForm({ ...form, type: v })} />
          <Field label={t('vault.certificates.issuer')} value={form.issuer} onChange={(v) => setForm({ ...form, issuer: v })} />
        </Row>
        <Row>
          <Field label={t('vault.certificates.validFrom')} value={form.validFrom} onChange={(v) => setForm({ ...form, validFrom: v })} />
          <Field label={t('vault.certificates.validTo')} value={form.validTo} onChange={(v) => setForm({ ...form, validTo: v })} />
          <Field label={t('vault.certificates.note')} value={form.note} onChange={(v) => setForm({ ...form, note: v })} />
        </Row>
        {err && <Banner tone="bad" text={t('error.bad_request')} />}
        <Button kind="secondary" label={t('common.add')} onPress={() => void add()} disabled={!form.type.trim()} />
      </View>
    </Card>
  );
}

function References() {
  const { t } = useTranslation();
  const list = useLoad(async () => unwrap(await api.GET('/vault/references')));
  const empty = { projectName: '', client: '', trade: 'Brandschutz', value: '', startedOn: '', finishedOn: '', description: '', contact: '', approved: true };
  const [form, setForm] = useState(empty);
  const [err, setErr] = useState(false);
  async function add() {
    try {
      unwrap(await api.POST('/vault/references', {
        body: {
          projectName: form.projectName, client: form.client, trade: form.trade, valueCents: eurosToCents(form.value),
          startedOn: dateOrNull(form.startedOn), finishedOn: dateOrNull(form.finishedOn), description: form.description,
          contact: form.contact, approvedForSharing: form.approved,
        },
      }));
      setForm(empty);
      setErr(false);
      await list.reload();
    } catch {
      setErr(true);
    }
  }
  async function remove(id: string) {
    unwrap(await api.DELETE('/vault/references/{id}', { params: { path: { id } } }));
    await list.reload();
  }
  const set = (k: keyof typeof empty) => (v: string) => setForm({ ...form, [k]: v });
  return (
    <Card>
      <H2>{t('vault.references.title')}</H2>
      {list.loading && <Loading />}
      {list.error && <ErrorBox code={list.error} onRetry={list.reload} />}
      {list.data?.map((r) => (
        <View key={r.id} style={{ borderTopWidth: 1, borderColor: '#eee', paddingVertical: 6 }}>
          <Row>
            <P style={{ fontWeight: '600' }}>{r.projectName}</P>
            <Badge label={r.trade} />
            <Badge tone={r.approvedForSharing ? 'ok' : 'neutral'} label={r.approvedForSharing ? t('vault.references.shared') : t('vault.references.notShared')} />
          </Row>
          <P muted>{r.client} · {formatMoney(r.valueCents)} · {formatDate(r.startedOn)} – {formatDate(r.finishedOn)}</P>
          {r.description ? <P muted>{r.description}</P> : null}
          <Button kind="link" label={t('common.delete')} onPress={() => void remove(r.id)} />
        </View>
      ))}
      <View style={{ marginTop: 10 }}>
        <Row>
          <Field label={t('vault.references.projectName')} value={form.projectName} onChange={set('projectName')} />
          <Field label={t('vault.references.client')} value={form.client} onChange={set('client')} />
          <Field label={t('vault.references.trade')} value={form.trade} onChange={set('trade')} />
        </Row>
        <Row>
          <Field label={t('vault.references.value')} value={form.value} onChange={set('value')} />
          <Field label={t('vault.references.startedOn')} value={form.startedOn} onChange={set('startedOn')} />
          <Field label={t('vault.references.finishedOn')} value={form.finishedOn} onChange={set('finishedOn')} />
        </Row>
        <Field label={t('vault.references.description')} value={form.description} onChange={set('description')} multiline />
        <Field label={t('vault.references.contact')} value={form.contact} onChange={set('contact')} />
        <Row style={{ marginBottom: 10 }}>
          <Switch value={form.approved} onValueChange={(v) => setForm({ ...form, approved: v })} accessibilityLabel={t('vault.references.approved')} />
          <P>{t('vault.references.approved')}</P>
        </Row>
        {err && <Banner tone="bad" text={t('error.bad_request')} />}
        <Button kind="secondary" label={t('common.add')} onPress={() => void add()} disabled={!form.projectName.trim() || !form.client.trim()} />
      </View>
    </Card>
  );
}

export default function Vault() {
  const { t } = useTranslation();
  return (
    <Screen>
      <H1>{t('vault.title')}</H1>
      <CompanyForm />
      <Certificates />
      <References />
    </Screen>
  );
}
