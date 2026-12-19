import { Link } from 'expo-router';
import { useEffect } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';
import { useTranslation } from 'react-i18next';

import { api, unwrap } from '../api/client';
import type { components } from '../api/schema';
import { Badge, Card, colors, Dot, ErrorBox, fonts, H1, H2, Loading, Num, P, Screen } from '../components/ui';
import { formatDateTime, formatMoney, tMessage } from '../i18n';
import { useLoad } from '../lib/useLoad';

type AgentKey = components['schemas']['AgentKey'];
type Summary = components['schemas']['AgentSummary'];
type QueueItem = components['schemas']['AgentQueueItem'];

const tint: Record<AgentKey, string> = {
  scout: '#B37800',
  reader: colors.anthracite,
  analyst: colors.agent,
  checker: colors.ok,
  archivist: '#7E4B26',
  assistant: '#6C4675',
};

function Avatar({ agent, size = 44 }: { agent: AgentKey; size?: number }) {
  const { t } = useTranslation();
  const name = t(`agent.${agent}`);
  return (
    <View style={[st.avatar, { width: size, height: size, borderRadius: size / 2, backgroundColor: tint[agent] }]} accessibilityLabel={name}>
      <Text style={[st.avatarText, { fontSize: size * 0.42 }]}>{name.charAt(0)}</Text>
    </View>
  );
}

function Stat({ label, children, foot, wide }: { label: string; children: React.ReactNode; foot?: React.ReactNode; wide?: boolean }) {
  return (
    <Card style={[st.stat, wide ? st.statWide : {}]}>
      <Text style={st.statLabel}>{label}</Text>
      {children}
      {foot}
    </Card>
  );
}

function AgentCard({ a }: { a: Summary }) {
  const { t } = useTranslation();
  const status = a.running > 0
    ? <Badge tone="info" label={t('agents.stateRunning')} />
    : a.queued > 0
      ? <Badge tone="warn" label={t('agents.stateQueued', { count: a.queued })} />
      : <Badge label={t('agents.stateIdle')} />;
  return (
    <Card style={[st.agent, { borderTopColor: tint[a.key] }]}>
      <View style={st.agentHead}>
        <Avatar agent={a.key} />
        <View style={{ flex: 1 }}>
          <Text style={st.agentName}>{t(`agent.${a.key}`)}</Text>
          <View style={{ flexDirection: 'row', alignItems: 'center', gap: 6, marginTop: 4 }}>
            {a.running > 0 && <Dot tone="info" pulse />}
            {status}
            {a.running > 0 && a.queued > 0 && <Badge tone="warn" label={t('agents.stateQueued', { count: a.queued })} />}
          </View>
        </View>
      </View>
      <P>{t(`agents.persona.${a.key}.does`)}</P>
      <P muted style={{ fontStyle: 'italic' }}>„{t(`agents.persona.${a.key}.motto`)}“</P>
      <Text style={st.agentFoot}>
        {a.usesModel
          ? t('agents.usesModel', { cost: formatMoney(a.monthCents, true), calls: a.monthCalls })
          : t('agents.noModel')}
      </Text>
    </Card>
  );
}

function QueueRow({ q, n }: { q: QueueItem; n: number }) {
  const { t } = useTranslation();
  const href = q.tenderId ? `/tenders/${q.tenderId}` : '/documents';
  return (
    <Link href={href} asChild>
      <Pressable style={st.row}>
        <Text style={st.pos}>{t('agents.position', { n })}</Text>
        <Avatar agent={q.agent} size={32} />
        <View style={{ flex: 1, minWidth: 0, gap: 2 }}>
          <Text style={st.subject} numberOfLines={1}>{q.subject}</Text>
          <View style={st.metaRow}>
            {q.state === 'running'
              ? <><Dot tone="info" pulse /><Badge tone="info" label={t('agents.stateRunning')} /></>
              : <Badge tone="warn" label={t('agents.stateWaiting')} />}
            <Text style={st.meta}>
              {t(`agent.${q.agent}`)}{q.state === 'running' ? ` · ${tMessage({ key: q.stage, params: { done: q.done, total: q.total } })}` : ''} · {t('agents.since', { at: formatDateTime(q.queuedAt) })}
              {q.attempts > 1 ? ` · ${t('agents.attempt', { n: q.attempts })}` : ''}
            </Text>
          </View>
        </View>
      </Pressable>
    </Link>
  );
}

export default function Agents() {
  const { t } = useTranslation();
  const overview = useLoad(async () => unwrap(await api.GET('/agents')));
  useEffect(() => {
    const timer = setInterval(() => void overview.reload(), 4000);
    return () => clearInterval(timer);
  }, [overview.reload]);

  const o = overview.data;
  if (!o) return <Screen wide>{overview.error ? <ErrorBox code={overview.error} onRetry={overview.reload} /> : <Loading />}</Screen>;

  const working = o.queue.filter((q) => q.state === 'running');
  const waiting = o.queue.filter((q) => q.state === 'queued');
  const names = (qs: QueueItem[]) => [...new Set(qs.map((q) => t(`agent.${q.agent}`)))].join(', ');
  const c = o.cost;
  const pct = c.budgetCents > 0 ? Math.min(100, (c.usedCents / c.budgetCents) * 100) : 0;
  return (
    <Screen wide>
      <H1>{t('agents.title')}</H1>
      <P muted>{t('agents.lead')}</P>

      <View style={st.stats}>
        <Stat label={t('agents.working')} foot={<Text style={st.statFoot}>{working.length ? names(working) : t('agents.nobody')}</Text>}>
          <Num color={working.length ? colors.agent : colors.ink}>{working.length}</Num>
        </Stat>
        <Stat label={t('agents.waitingTitle')} foot={<Text style={st.statFoot}>{waiting.length ? t('agents.next', { name: t(`agent.${waiting[0].agent}`) }) : t('agents.nobody')}</Text>}>
          <Num color={waiting.length ? '#7A4E00' : colors.ink}>{waiting.length}</Num>
        </Stat>
        <Stat wide label={t('agents.spend')} foot={
          <>
            <Text style={st.statFoot}>
              {t('agents.today', { cost: formatMoney(c.todayCents, true) })}
              {c.tendersThisMonth > 0 ? ` · ${t('agents.perTender', { cost: formatMoney(c.monthCents / c.tendersThisMonth, true) })}` : ''}
            </Text>
            <View style={st.track} accessibilityLabel={t('agents.budget', { used: formatMoney(c.usedCents, true), budget: formatMoney(c.budgetCents) })}>
              <View style={[st.fill, { width: `${pct}%`, backgroundColor: pct > 80 ? colors.stop : colors.agent }]} />
            </View>
            <Text style={st.statFoot}>{t('agents.budget', { used: formatMoney(c.usedCents, true), budget: formatMoney(c.budgetCents) })}</Text>
          </>
        }>
          <Num>{formatMoney(c.monthCents, true)}</Num>
        </Stat>
      </View>

      <H2>{t('agents.queue')}</H2>
      <Card style={{ paddingVertical: 4 }}>
        {o.queue.length === 0
          ? <P muted>{t('agents.queueEmpty')}</P>
          : o.queue.map((q, i) => <QueueRow key={q.jobId} q={q} n={i + 1} />)}
      </Card>

      <H2>{t('agents.team')}</H2>
      <View style={st.grid}>
        {o.agents.map((a) => <AgentCard key={a.key} a={a} />)}
      </View>
    </Screen>
  );
}

const st = StyleSheet.create({
  stats: { flexDirection: 'row', flexWrap: 'wrap', gap: 12, marginVertical: 8 },
  stat: { flexGrow: 1, flexBasis: 150, gap: 6 },
  statWide: { flexBasis: 320 },
  statLabel: { fontFamily: fonts.text, fontSize: 14, fontWeight: '600', color: colors.muted },
  statFoot: { fontFamily: fonts.text, fontSize: 14, color: colors.muted },
  track: { height: 8, backgroundColor: '#E3E6E2', borderRadius: 4, overflow: 'hidden', marginTop: 4 },
  fill: { height: 8 },
  grid: { flexDirection: 'row', flexWrap: 'wrap', gap: 12 },
  agent: { flexGrow: 1, flexBasis: 300, maxWidth: 400, borderTopWidth: 4, gap: 4 },
  agentHead: { flexDirection: 'row', alignItems: 'center', gap: 12, marginBottom: 6 },
  agentName: { fontFamily: fonts.display, fontSize: 20, fontWeight: '600', color: colors.ink },
  agentFoot: { fontFamily: fonts.text, fontSize: 13, color: colors.muted, marginTop: 6, borderTopWidth: 1, borderColor: colors.rule, paddingTop: 8 },
  avatar: { alignItems: 'center', justifyContent: 'center' },
  avatarText: { color: '#FFFFFF', fontFamily: fonts.display, fontWeight: '700' },
  row: { flexDirection: 'row', alignItems: 'center', gap: 12, borderBottomWidth: 1, borderColor: colors.rule, paddingVertical: 10 },
  metaRow: { flexDirection: 'row', alignItems: 'center', gap: 6, flexWrap: 'wrap' },
  pos: { fontFamily: fonts.text, fontSize: 13, color: colors.muted, minWidth: 34, fontVariant: ['tabular-nums'] },
  subject: { fontFamily: fonts.text, fontSize: 16, fontWeight: '600', color: colors.ink },
  meta: { fontFamily: fonts.text, fontSize: 14, color: colors.muted, flexShrink: 1 },
});
