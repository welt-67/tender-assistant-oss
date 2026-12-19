import { router } from 'expo-router';
import { useState } from 'react';
import { Pressable, Text, View, useWindowDimensions } from 'react-native';
import { useTranslation } from 'react-i18next';

import { api, unwrap, type Schemas } from '../api/client';
import { Banner, Button, colors, ErrorBox, fonts, H1, Loading, Num, P, Row, Screen } from '../components/ui';
import { daysUntil, formatDate, formatMoney } from '../i18n';
import { webConfig } from '../lib/auth';
import { useLoad } from '../lib/useLoad';

type Alert = Schemas['Alert'];
const fitRank = { high: 0, medium: 1, low: 2 } as const;

function Briefing({ alerts }: { alerts: Alert[] }) {
  const { t } = useTranslation();
  const open = alerts.filter((a) => a.feedback !== 'irrelevant');
  const soon = open.filter((a) => { const d = daysUntil(a.notice.deadlineAt); return d !== null && d >= 0 && d <= 14; }).length;
  const complete = open.filter((a) => a.scan.evidence.length > 0 && a.scan.evidence.every((e) => e.status === 'available')).length;
  const similar = open.filter((a) => a.scan.similar.length > 0).length;
  const parts = [t('briefing.count', { count: open.length })];
  if (soon) parts.push(t('briefing.soon', { count: soon }));
  if (complete) parts.push(t('briefing.complete', { count: complete }));
  if (similar) parts.push(t('briefing.similar', { count: similar }));
  return (
    <View style={{ borderLeftWidth: 3, borderColor: colors.agent, paddingLeft: 14, paddingVertical: 4, marginBottom: 22, maxWidth: 720 }}>
      <Text style={{ fontFamily: fonts.text, fontSize: 14, fontWeight: '700', color: colors.agent, marginBottom: 4 }}>{t('agent.scout')}</Text>
      <P style={{ fontSize: 19, lineHeight: 28 }}>{parts.join(' ')}</P>
    </View>
  );
}

function ProofLine({ a }: { a: Alert }) {
  const { t } = useTranslation();
  const ev = a.scan.evidence;
  const have = ev.filter((e) => e.status === 'available').length;
  const missing = ev.length - have;
  const bits: { text: string; color: string }[] = [];
  if (have) bits.push({ text: t('row.proofsHave', { count: have }), color: colors.ok });
  if (missing) bits.push({ text: t('row.proofsMissing', { count: missing }), color: colors.stop });
  if (a.scan.similar[0]) bits.push({ text: t('row.similar', { title: a.scan.similar[0].title }), color: colors.agent });
  if (!bits.length) return null;
  return (
    <Row style={{ gap: 14 }}>
      {bits.map((b, i) => (
        <Row key={i} style={{ gap: 6 }}>
          <View style={{ width: 7, height: 7, borderRadius: 4, backgroundColor: b.color }} />
          <P style={{ fontSize: 14, color: colors.muted }} numberOfLines={1}>{b.text}</P>
        </Row>
      ))}
    </Row>
  );
}

function AlertRow({ a, onOpen, onDismiss, narrow }: { a: Alert; onOpen: () => void; onDismiss: () => void; narrow: boolean }) {
  const { t } = useTranslation();
  const days = daysUntil(a.notice.deadlineAt);
  const urgent = days !== null && days <= 14;
  if (a.feedback === 'irrelevant') {
    return (
      <View style={{ paddingVertical: 8, borderTopWidth: 1, borderColor: colors.rule }}>
        <P muted numberOfLines={1} style={{ fontSize: 14, textDecorationLine: 'line-through' }}>{a.notice.title}</P>
      </View>
    );
  }
  return (
    <View style={{ flexDirection: 'row', gap: 18, paddingVertical: 16, borderTopWidth: 1, borderColor: colors.rule, alignItems: 'flex-start' }}>
      <View style={{ width: 62, alignItems: 'flex-start' }}>
        <Num color={urgent ? colors.stop : colors.ink}>{days === null ? '–' : Math.max(days, 0)}</Num>
        <P muted style={{ fontSize: 13 }}>{days !== null && days < 0 ? t('inbox.expired') : t('row.days', { count: Math.max(days ?? 0, 0) })}</P>
      </View>
      <Pressable accessibilityRole="link" onPress={onOpen} style={{ flex: 1, gap: 4 }}>
        <Text style={{ fontFamily: fonts.text, fontSize: 18, lineHeight: 24, fontWeight: '600', color: colors.ink }}>{a.notice.title}</Text>
        <P muted>{[a.notice.buyer, a.notice.valueCents ? formatMoney(a.notice.valueCents) : null, a.notice.deadlineAt ? formatDate(a.notice.deadlineAt) : null].filter(Boolean).join(', ')}</P>
        <ProofLine a={a} />
      </Pressable>
      <View style={{ gap: 6, alignItems: 'flex-end', flexDirection: narrow ? 'column' : 'row' }}>
        <Button small label={a.tenderId ? t('inbox.open') : t('inbox.save')} onPress={onOpen} />
        {!a.tenderId && (
          <Pressable accessibilityRole="button" accessibilityLabel={t('inbox.notRelevant')} onPress={onDismiss}
            style={{ paddingHorizontal: 10, paddingVertical: 5, borderRadius: 3, borderWidth: 1, borderColor: colors.rule }}>
            <Text style={{ fontFamily: fonts.text, color: colors.muted, fontSize: 14 }}>{t('row.dismiss')}</Text>
          </Pressable>
        )}
      </View>
    </View>
  );
}

export default function Inbox() {
  const { t } = useTranslation();
  const { width } = useWindowDimensions();
  const alerts = useLoad(async () => unwrap(await api.GET('/alerts')));
  const [notice, setNotice] = useState<string | undefined>();
  const admin = webConfig()?.adminEnabled;

  async function open(a: Alert) {
    const tender = a.tenderId ? { id: a.tenderId } : unwrap(await api.POST('/tenders', { body: { noticeId: a.notice.id } }));
    router.push(`/tenders/${tender.id}`);
  }
  async function dismiss(a: Alert) {
    unwrap(await api.POST('/alerts/{alertId}/feedback', { params: { path: { alertId: a.id } }, body: { feedback: 'irrelevant' } }));
    await alerts.reload();
  }
  async function ingest() {
    const r = unwrap(await api.POST('/admin/ingest'));
    setNotice(t('inbox.ingestResult', r));
    await alerts.reload();
  }
  async function digest() {
    const r = unwrap(await api.POST('/admin/digest'));
    setNotice(t('inbox.digestResult', r));
  }

  const list = [...(alerts.data ?? [])].sort((a, b) =>
    Number(a.feedback === 'irrelevant') - Number(b.feedback === 'irrelevant')
    || (a.notice.deadlineAt ?? '9').localeCompare(b.notice.deadlineAt ?? '9') || fitRank[a.fit] - fitRank[b.fit]);

  return (
    <Screen>
      <H1>{t('inbox.title')}</H1>
      {alerts.data && <Briefing alerts={alerts.data} />}
      {notice && <Banner tone="info" text={notice} />}
      {alerts.loading && !alerts.data && <Loading />}
      {alerts.error && <ErrorBox code={alerts.error} onRetry={alerts.reload} />}
      {alerts.data?.length === 0 && <P muted>{t('inbox.empty')}</P>}
      <View>
        {list.map((a) => (
          <AlertRow key={a.id} a={a} narrow={width < 640} onOpen={() => void open(a)} onDismiss={() => void dismiss(a)} />
        ))}
      </View>
      {admin && (
        <Row style={{ marginTop: 28 }}>
          <Button small kind="secondary" label={t('inbox.adminIngest')} onPress={() => void ingest()} />
          <Button small kind="secondary" label={t('inbox.adminDigest')} onPress={() => void digest()} />
        </Row>
      )}
    </Screen>
  );
}
