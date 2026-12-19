import { useEffect, useState } from 'react';
import { View } from 'react-native';
import { useTranslation } from 'react-i18next';

import { api, unwrap } from '../api/client';
import { Button, Card, colors, ErrorBox, Field, H1, H2, Loading, P, Row, Screen } from '../components/ui';
import { formatDateTime, formatMoney } from '../i18n';
import { useLoad } from '../lib/useLoad';

const list = (s: string) => s.split(',').map((x) => x.trim()).filter(Boolean);

export default function Settings() {
  const { t } = useTranslation();
  const profile = useLoad(async () => unwrap(await api.GET('/profile')));
  const usage = useLoad(async () => unwrap(await api.GET('/usage')));
  const [form, setForm] = useState({ cpv: '', nuts: '', keywords: '', min: '', max: '', email: '' });
  const [msg, setMsg] = useState<string | undefined>();
  useEffect(() => {
    const p = profile.data;
    if (!p) return;
    setForm({
      cpv: p.cpvPrefixes.join(', '), nuts: p.nutsPrefixes.join(', '), keywords: p.keywords.join(', '),
      min: p.valueMinCents ? String(p.valueMinCents / 100) : '', max: p.valueMaxCents ? String(p.valueMaxCents / 100) : '',
      email: p.digestEmail ?? '',
    });
  }, [profile.data]);
  async function save() {
    const cents = (s: string) => (s.trim() ? Math.round(Number(s) * 100) || null : null);
    try {
      unwrap(await api.PUT('/profile', {
        body: { cpvPrefixes: list(form.cpv), nutsPrefixes: list(form.nuts), keywords: list(form.keywords),
          valueMinCents: cents(form.min), valueMaxCents: cents(form.max), digestEmail: form.email.trim() || null },
      }));
      setMsg(t('common.saved'));
    } catch {
      setMsg(t('error.bad_request'));
    }
  }
  const set = (k: keyof typeof form) => (v: string) => setForm({ ...form, [k]: v });
  const u = usage.data;
  const pct = u && u.budgetCents > 0 ? Math.min(100, (u.usedCents / u.budgetCents) * 100) : 0;
  return (
    <Screen>
      <H1>{t('settings.title')}</H1>
      <Card>
        <H2>{t('settings.profile')}</H2>
        {profile.loading && <Loading />}
        {profile.error && <ErrorBox code={profile.error} onRetry={profile.reload} />}
        <Field label={t('settings.cpv')} value={form.cpv} onChange={set('cpv')} />
        <Field label={t('settings.nuts')} value={form.nuts} onChange={set('nuts')} />
        <Field label={t('settings.keywords')} value={form.keywords} onChange={set('keywords')} />
        <Row>
          <Field label={t('settings.valueMin')} value={form.min} onChange={set('min')} />
          <Field label={t('settings.valueMax')} value={form.max} onChange={set('max')} />
        </Row>
        <Field label={t('settings.digestEmail')} value={form.email} onChange={set('email')} />
        <Row>
          <Button label={t('common.save')} onPress={() => void save()} />
          {msg && <P muted>{msg}</P>}
        </Row>
      </Card>
      <Card>
        <H2>{t('settings.usage')}</H2>
        {usage.loading && <Loading />}
        {u && (
          <>
            <P>{t('settings.budget', { used: formatMoney(u.usedCents, true), budget: formatMoney(u.budgetCents) })}</P>
            <View style={{ height: 10, backgroundColor: '#EEF0F3', borderRadius: 5, overflow: 'hidden' }}>
              <View style={{ width: `${pct}%`, height: 10, backgroundColor: pct > 80 ? colors.bad : colors.primary }} />
            </View>
            <H2>{t('settings.events')}</H2>
            {u.events.map((e, i) => (
              <P key={i} muted>{t('settings.event', { at: formatDateTime(e.at), task: e.task, tokens: e.tokensIn + e.tokensOut, cost: formatMoney(e.costCents, true) })}</P>
            ))}
          </>
        )}
      </Card>
    </Screen>
  );
}
