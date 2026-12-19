import { router, useLocalSearchParams } from 'expo-router';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { Linking, Platform, Pressable, Text, useWindowDimensions, View } from 'react-native';
import { useTranslation } from 'react-i18next';

import { api, ApiError, download, unwrap, uploadFiles, type Schemas } from '../../api/client';
import { AgentTrail } from '../../components/AgentTrail';
import { Candidates, Prefilled } from '../../components/Candidates';
import { PageView, type Mark } from '../../components/PageView';
import { SourceModal } from '../../components/Source';
import { DropZone, FileSheet, type PickedFile, type SheetStage } from '../../components/Upload';
import { Banner, Button, colors, ErrorBox, fonts, H1, Loading, Num, P, Row, Screen, Tabs } from '../../components/ui';
import { daysUntil, formatDate, formatDateTime, tMessage } from '../../i18n';
import { factValue, itemLabel } from '../../lib/facts';
import { buildQueue, type Place } from '../../lib/review';
import { deriveTenderSignals } from '../../lib/signals';
import { useLoad } from '../../lib/useLoad';

type Fact = Schemas['Fact'];
type Tab = 'overview' | 'review' | 'files';
type Detail = Schemas['TenderDetail'];

const running = (d?: Detail) => d?.job.state === 'queued' || d?.job.state === 'running';

const meterColor = { ok: colors.ok, missing: colors.stop, expiring: colors.attention, unclear: '#B9BFBB' } as const;

function Readiness({ checklist }: { checklist?: Schemas['Checklist'] }) {
  const { t } = useTranslation();
  if (!checklist || checklist.items.length === 0) return null;
  return (
    <View style={{ gap: 6, minWidth: 220, flexShrink: 1 }}>
      <View style={{ flexDirection: 'row', gap: 2 }} accessibilityLabel={t(`checklist.overall.${checklist.overall}`)}>
        {checklist.items.map((it) => (
          <View key={it.requirementId} style={{ flex: 1, height: 8, backgroundColor: meterColor[it.status], borderRadius: 1, opacity: it.mandatory ? 1 : 0.35 }} />
        ))}
      </View>
      <P style={{ fontSize: 15 }}>{t(`readiness.${checklist.overall}`, { count: checklist.items.filter((it) => it.status !== 'ok' && it.mandatory).length })}</P>
    </View>
  );
}

const statuses: Schemas['TenderStatus'][] = ['preparing', 'submitted', 'won', 'lost', 'dropped'];

function StatusMenu({ tender, onChanged }: { tender: Schemas['Tender']; onChanged: () => void }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  async function set(status: Schemas['TenderStatus']) {
    unwrap(await api.PUT('/tenders/{tenderId}/status', { params: { path: { tenderId: tender.id } }, body: { status } }));
    setOpen(false);
    onChanged();
  }
  return (
    <View style={{ gap: 6 }}>
      <Pressable accessibilityRole="button" onPress={() => setOpen(!open)}>
        <P muted>{t('tender.statusLabel')} <Text style={{ color: colors.ink, fontWeight: '600' }}>{t(`tenderStatus.${tender.status}`)} {open ? '▴' : '▾'}</Text></P>
      </Pressable>
      {open && (
        <View style={{ gap: 6 }}>
          <Row>
            {statuses.map((st) => (
              <Button key={st} small kind={st === tender.status ? 'primary' : 'secondary'} label={t(`tenderStatus.${st}`)} onPress={() => void set(st)} />
            ))}
          </Row>
          <P muted style={{ fontSize: 14 }}>{t('tender.statusHint')}</P>
        </View>
      )}
      {tender.submittedAt && <P muted style={{ fontSize: 14 }}>{t('tender.submittedAt', { date: formatDate(tender.submittedAt) })}</P>}
    </View>
  );
}

function Header({ d, deadline, checklist, open, onReview, onChanged, onSource, offer }: {
  d: Detail; deadline?: string | null; checklist?: Schemas['Checklist']; open: number; onReview: () => void; onChanged: () => void;
  onSource: (s: Schemas['Source']) => void; offer?: Fact;
}) {
  const { t } = useTranslation();
  const n = d.tender.notice;
  const days = daysUntil(deadline);
  const urgent = days !== null && days <= 7;
  return (
    <View style={{ gap: 14, marginBottom: 18 }}>
      <View style={{ gap: 2 }}>
        <H1 style={{ marginBottom: 0 }}>{n.title}</H1>
        <P muted>{n.buyer}</P>
      </View>
      <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 28, alignItems: 'flex-end' }}>
        <View>
          <Row style={{ alignItems: 'baseline', gap: 6 }}>
            <Num color={urgent ? colors.stop : colors.ink}>{days === null ? '–' : days < 0 ? '0' : days}</Num>
            <P style={{ fontWeight: '600' }}>{days !== null && days < 0 ? t('inbox.expired') : t('tender.daysToSubmit', { count: Math.max(days ?? 0, 0) })}</P>
          </Row>
          <Pressable disabled={!offer} onPress={() => offer && onSource(offer.source)} accessibilityRole={offer ? 'button' : undefined}>
            <P muted style={{ fontSize: 14 }}>{formatDateTime(deadline)}{offer ? `  ·  ${t('tender.sourceShort', { page: offer.source.page })}` : ''}</P>
          </Pressable>
        </View>
        <Readiness checklist={checklist} />
        {open > 0 ? (
          <Pressable accessibilityRole="button" onPress={onReview} style={{ backgroundColor: colors.highlight, paddingHorizontal: 14, paddingVertical: 8, borderRadius: 3, flexDirection: 'row', alignItems: 'baseline', gap: 8 }}>
            <Num size={24}>{open}</Num>
            <Text style={{ fontFamily: fonts.text, fontWeight: '600', fontSize: 16, color: colors.ink }}>{t('review.needsYou', { count: open })}</Text>
          </Pressable>
        ) : d.facts.length > 0 ? (
          <P style={{ color: colors.ok, fontWeight: '600' }}>{t('review.allClear')}</P>
        ) : null}
        <View style={{ flexGrow: 1 }} />
        <StatusMenu tender={d.tender} onChanged={onChanged} />
      </View>
    </View>
  );
}

function Line({ label, value, source, onSource, needs }: { label: string; value: string; source?: Schemas['Source']; onSource: (s: Schemas['Source']) => void; needs?: boolean }) {
  const { t } = useTranslation();
  return (
    <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 12, paddingVertical: 10, borderTopWidth: 1, borderColor: colors.rule }}>
      <P muted style={{ width: 170 }}>{label}</P>
      <P style={[{ flex: 1, minWidth: 200, fontWeight: '600' }, needs ? { backgroundColor: colors.attentionBg } : {}]}>{value}</P>
      {source && (
        <Pressable accessibilityRole="button" onPress={() => onSource(source)}>
          <Text style={{ fontFamily: fonts.text, color: colors.agent, fontSize: 14 }}>{t('tender.sourceShort', { page: source.page })}</Text>
        </Pressable>
      )}
    </View>
  );
}

function Overview({ d, onSource, uploads, onUpload, similar }: {
  d: Detail; onSource: (s: Schemas['Source']) => void; uploads: PickedFile[]; onUpload: (f: PickedFile[]) => void; similar?: Schemas['SimilarBid'][];
}) {
  const { t } = useTranslation();
  const by = (k: Schemas['FactKind']) => d.facts.filter((f) => f.kind === k);
  if (d.documents.length === 0 && uploads.length === 0) {
    return (
      <View style={{ gap: 8 }}>
        <P style={{ fontSize: 18 }}>{t('overview.emptyLead')}</P>
        <DropZone label={t('documents.upload')} hint={t('documents.uploadHint')} onFiles={onUpload} />
      </View>
    );
  }
  if (d.facts.length === 0) {
    return <Sheets d={d} uploads={uploads} />;
  }
  const one = (k: Schemas['FactKind']) => by(k)[0];
  const award = by('award_criterion');
  const eligibility = [...by('reference_requirement'), ...by('certificate_requirement'), ...by('insurance_requirement'), ...by('turnover_requirement')]
    .filter((f) => f.value.mandatory !== false);
  const lines: { label: string; fact?: Fact; value?: string }[] = [
    { label: t('fact.kind.deadline_offer'), fact: one('deadline_offer') },
    { label: t('fact.kind.deadline_questions'), fact: one('deadline_questions') },
    { label: t('fact.kind.deadline_binding'), fact: one('deadline_binding') },
    { label: t('fact.kind.execution_period'), fact: one('execution_period') },
    { label: t('fact.group.award'), fact: award[0], value: award.map(factValue).join(', ') },
    { label: t('overview.eligibility'), fact: eligibility[0], value: eligibility.map(factValue).join(', ') },
  ];
  return (
    <View>
      {lines.filter((l) => l.fact).map((l) => (
        <Line key={l.label} label={l.label} value={l.value ?? factValue(l.fact!)} source={l.fact!.source} onSource={onSource}
          needs={l.fact!.needsReview} />
      ))}
      {similar && similar.length > 0 && (
        <View style={{ borderTopWidth: 1, borderColor: colors.rule, paddingTop: 12, marginTop: 4, gap: 4 }}>
          <P muted>{t('overview.similar')}</P>
          {similar.slice(0, 2).map((b) => (
            <Pressable key={b.id} accessibilityRole="link" onPress={() => router.push(b.kind === 'tender' ? `/tenders/${b.id}` : '/documents')}>
              <P style={{ color: colors.agent }}>{b.title}{b.at ? `, ${formatDate(b.at)}` : ''}</P>
            </Pressable>
          ))}
        </View>
      )}
      <P muted style={{ fontSize: 14, marginTop: 14 }}>{t('overview.more', { count: d.facts.length })}</P>
    </View>
  );
}

function sheetStage(doc: Schemas['Document'], d: Detail): { stage: SheetStage; detail?: string } {
  const { t } = { t: (k: string, o?: Record<string, unknown>) => tMessage({ key: k, params: o }) };
  if (doc.status === 'failed') return { stage: 'failed', detail: t('upload.unreadable') };
  if (doc.status === 'uploaded') return { stage: 'reading' };
  if (running(d)) return { stage: 'analysing', detail: d.job.stage === 'stage.extract' ? tMessage({ key: 'stage.extract', params: { done: d.job.done, total: d.job.total } }) : undefined };
  const found = d.facts.filter((f) => f.source.documentId === doc.id).length;
  return { stage: 'done', detail: t('upload.doneDetail', { pages: doc.pages, count: found }) };
}

function Sheets({ d, uploads }: { d: Detail; uploads: PickedFile[] }) {
  const known = new Set(d.documents.map((x) => x.filename));
  return (
    <View>
      {uploads.filter((u) => !known.has(u.name)).map((u) => <FileSheet key={`u-${u.name}`} name={u.name} stage="uploading" />)}
      {d.documents.map((doc) => {
        const s = sheetStage(doc, d);
        return <FileSheet key={doc.id} name={doc.filename} stage={s.stage} detail={s.detail} />;
      })}
    </View>
  );
}

function Files({ d, uploads, onUpload, error }: { d: Detail; uploads: PickedFile[]; onUpload: (f: PickedFile[]) => void; error?: string }) {
  const { t } = useTranslation();
  const tenderId = d.tender.id;
  const forms = useLoad(async () => unwrap(await api.GET('/tenders/{tenderId}/forms', { params: { path: { tenderId } } })), [tenderId, d.job.state]);
  return (
    <View style={{ gap: 6 }}>
      <DropZone compact label={t('documents.uploadMore')} hint={t('documents.uploadHint')} onFiles={onUpload} />
      {error && <Banner tone="bad" text={t(error, { defaultValue: t('error.generic') })} />}
      <Sheets d={d} uploads={uploads} />
      <P muted style={{ fontSize: 14 }}>{t('documents.keptHint')}</P>
      <Text style={{ fontFamily: fonts.text, fontSize: 18, fontWeight: '600', color: colors.ink, marginTop: 18 }}>{t('package.title')}</Text>
      <P muted>{t('package.intro')}</P>
      {forms.data?.map((f) => (
        <View key={f.kind} style={{ flexDirection: 'row', flexWrap: 'wrap', alignItems: 'center', gap: 12, paddingVertical: 10, borderTopWidth: 1, borderColor: colors.rule }}>
          <View style={{ flex: 1, minWidth: 220 }}>
            <P style={{ fontWeight: '600' }}>{t(`package.kind.${f.kind}`)}</P>
            <P muted style={{ fontSize: 14 }}>{f.requested ? t('package.requested') : t('package.notRequested')}</P>
            {f.missingFields.length > 0 && (
              <P style={{ fontSize: 14, backgroundColor: colors.attentionBg, alignSelf: 'flex-start' }}>{t('package.missing', { fields: f.missingFields.map((k) => t(k)).join(', ') })}</P>
            )}
            <Prefilled fields={f.prefilled} references={f.references} />
          </View>
          <Button kind="secondary" small label={t('package.download')} onPress={() => void download(`/tenders/${tenderId}/forms/${f.kind}`, `${f.kind}-entwurf.docx`)} />
        </View>
      ))}
      {d.tender.notice.portalUrl ? (
        <Button kind="link" label={t('package.portal')} onPress={() => void Linking.openURL(d.tender.notice.portalUrl)} />
      ) : null}
    </View>
  );
}

function placeTitle(p: Place, t: (k: string) => string): string {
  return p.type === 'fact' ? t(`fact.kind.${p.fact.kind}`) : itemLabel(p.item);
}

function placeValue(p: Place): string {
  return p.type === 'fact' ? factValue(p.fact) : tMessage(p.item.detail);
}

function Review({ d, queue, index, setIndex, checklist, onConfirm, tenderId, wide }: {
  d: Detail; queue: Place[]; index: number; setIndex: (i: number) => void; checklist?: Schemas['Checklist'];
  onConfirm: (f: Fact) => Promise<void>; tenderId: string; wide: boolean;
}) {
  const { t } = useTranslation();
  const [showAll, setShowAll] = useState(false);
  const place = queue[index];

  const next = useCallback(() => setIndex(Math.min(index + 1, queue.length - 1)), [index, queue.length, setIndex]);
  const prev = useCallback(() => setIndex(Math.max(index - 1, 0)), [index, setIndex]);

  useEffect(() => {
    if (Platform.OS !== 'web') return;
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null;
      if (el?.tagName === 'INPUT' || el?.tagName === 'TEXTAREA') return;
      if (e.key === 'Enter' && el?.getAttribute('role') === 'button') return;
      if (e.key === 'ArrowRight' || e.key === 'j') { e.preventDefault(); next(); }
      if (e.key === 'ArrowLeft' || e.key === 'k') { e.preventDefault(); prev(); }
      if (e.key === 'Enter' && place?.type === 'fact') { e.preventDefault(); void onConfirm(place.fact); }
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [next, prev, place, onConfirm]);

  const marks: Mark[] = useMemo(() => {
    if (!place) return [];
    const onPage = d.facts.filter((f) => f.source.documentId === place.source.documentId && f.source.page === place.source.page);
    const queued = (f: Fact) => queue.some((q) => q.id === `f-${f.id}` || (q.type === 'requirement' && q.source.quote === f.source.quote));
    const ms: Mark[] = onPage.map((f) => ({ id: `f-${f.id}`, quote: f.source.quote, state: f.confirmed ? 'confirmed' : queued(f) ? 'needs' : 'found' }));
    if (place.type === 'requirement') ms.unshift({ id: place.id, quote: place.source.quote, state: 'needs' });
    return ms;
  }, [d.facts, place, queue]);

  async function fix(it: Schemas['ChecklistItem']) {
    if (it.fix === 'download_form') {
      const form = String(it.label.params?.form);
      await download(`/tenders/${tenderId}/forms/${form}`, `${form}-entwurf.docx`);
    } else if (it.fix === 'add_certificate' || it.fix === 'add_reference') {
      router.push('/documents');
    } else {
      router.push('/vault');
    }
  }

  return (
    <View style={{ gap: 14 }}>
      {!place ? (
        <View style={{ paddingVertical: 24, gap: 6 }}>
          <Num color={colors.ok} size={28}>✓</Num>
          <P style={{ fontSize: 18 }}>{t('review.empty')}</P>
        </View>
      ) : (
        <>
          <View style={{ flexDirection: 'row', alignItems: 'center', gap: 10 }}>
            <Pressable accessibilityRole="button" accessibilityLabel={t('review.prev')} onPress={prev} disabled={index === 0}
              style={[jump, index === 0 && { opacity: 0.35 }]}><Text style={jumpText}>‹</Text></Pressable>
            <Num size={22}>{`${index + 1} / ${queue.length}`}</Num>
            <Pressable accessibilityRole="button" accessibilityLabel={t('review.next')} onPress={next} disabled={index >= queue.length - 1}
              style={[jump, index >= queue.length - 1 && { opacity: 0.35 }]}><Text style={jumpText}>›</Text></Pressable>
            {Platform.OS === 'web' && wide && <P muted style={{ fontSize: 14 }}>{t('review.keys')}</P>}
          </View>
          <View style={{ flexDirection: wide ? 'row' : 'column', gap: 14, alignItems: 'stretch' }}>
            <View key={place.id} style={{ width: wide ? 300 : '100%', backgroundColor: colors.sheet, borderWidth: 1, borderColor: colors.rule, borderTopWidth: 4, borderTopColor: colors.attention, borderRadius: 3, padding: 16, gap: 10, alignSelf: 'flex-start' }}>
              <P style={{ fontSize: 14, color: '#7A4E00' }}>{t(place.reason)}</P>
              <P muted style={{ fontSize: 14 }}>{placeTitle(place, t)}</P>
              <Text style={{ fontFamily: fonts.display, fontSize: placeValue(place).length > 34 ? 20 : 24, lineHeight: placeValue(place).length > 34 ? 25 : 28, fontWeight: '600', color: colors.ink }}>{placeValue(place)}</Text>
              {place.type === 'fact' && <P muted style={{ fontSize: 14 }}>{t('review.readBy', { confidence: Math.round(place.fact.confidence * 100) })}</P>}
              {place.type === 'requirement' && <Candidates items={place.item.candidates} />}
              <Row style={{ marginTop: 6 }}>
                {place.type === 'fact' && <Button kind="ok" label={t('review.confirm')} onPress={() => void onConfirm(place.fact)} />}
                {place.type === 'requirement' && place.item.fix && <Button label={t(`checklist.fix.${place.item.fix}`)} onPress={() => void fix(place.item)} />}
                <Button kind="secondary" label={t('review.later')} onPress={next} />
              </Row>
            </View>
            <View style={{ flex: 1, minWidth: 0 }}>
              <PageView source={place.source} marks={marks} currentId={place.id} />
            </View>
          </View>
        </>
      )}
      {checklist && checklist.items.length > 0 && (
        <View style={{ marginTop: 8 }}>
          <Button kind="link" label={showAll ? t('review.hideAll') : t('review.showAll', { count: checklist.items.length })} onPress={() => setShowAll(!showAll)} />
          {showAll && checklist.items.map((it) => (
            <View key={it.requirementId} style={{ flexDirection: 'row', gap: 10, paddingVertical: 8, borderTopWidth: 1, borderColor: colors.rule, alignItems: 'flex-start' }}>
              <View style={{ width: 10, height: 10, marginTop: 6, borderRadius: 1, backgroundColor: meterColor[it.status] }} />
              <View style={{ flex: 1 }}>
                <P style={{ fontWeight: '600' }}>{itemLabel(it)}{it.mandatory ? '' : ` (${t('common.optional')})`}</P>
                <P muted style={{ fontSize: 14 }}>{tMessage(it.detail)}</P>
                <Candidates items={it.candidates} />
              </View>
            </View>
          ))}
        </View>
      )}
    </View>
  );
}

const jump = { width: 36, height: 36, borderRadius: 3, borderWidth: 1, borderColor: colors.rule, backgroundColor: colors.sheet, alignItems: 'center' as const, justifyContent: 'center' as const };
const jumpText = { fontSize: 22, lineHeight: 24, color: colors.ink, fontFamily: fonts.text };

export default function TenderPage() {
  const { t } = useTranslation();
  const { id } = useLocalSearchParams<{ id: string }>();
  const { width } = useWindowDimensions();
  const wide = width >= 1020;
  const [tab, setTab] = useState<Tab>('overview');
  const [source, setSource] = useState<Schemas['Source'] | null>(null);
  const [uploads, setUploads] = useState<PickedFile[]>([]);
  const [uploadError, setUploadError] = useState<string | undefined>();
  const [index, setIndex] = useState(0);
  const detail = useLoad(async () => unwrap(await api.GET('/tenders/{tenderId}', { params: { path: { tenderId: id } } })), [id]);
  const d = detail.data;
  const version = d ? `${d.job.state}-${d.facts.length}-${d.facts.filter((f) => f.confirmed).length}-${d.tender.status}` : '';
  const checklist = useLoad(async () => (d && d.facts.length ? unwrap(await api.GET('/tenders/{tenderId}/checklist', { params: { path: { tenderId: id } } })) : undefined), [id, version]);
  const similar = useLoad(async () => unwrap(await api.GET('/tenders/{tenderId}/similar', { params: { path: { tenderId: id } } })), [id, d?.tender.status]);

  const busy = running(d) || uploads.length > 0;
  useEffect(() => {
    if (!busy) return;
    const timer = setInterval(() => void detail.reload(), 1200);
    return () => clearInterval(timer);
  }, [busy, detail.reload]);

  const queue = useMemo(() => (d ? buildQueue(d.facts, checklist.data) : []), [d, checklist.data]);
  useEffect(() => { if (index > 0 && index >= queue.length) setIndex(Math.max(queue.length - 1, 0)); }, [index, queue.length]);
  const signals = useMemo(() => (d ? deriveTenderSignals(d, checklist.data, similar.data) : []), [d, checklist.data, similar.data]);

  const upload = useCallback(async (files: PickedFile[]) => {
    setUploadError(undefined);
    setUploads(files);
    try {
      await uploadFiles(`/tenders/${id}/documents`, files);
      await detail.reload();
    } catch (e) {
      setUploadError(e instanceof ApiError ? e.code : 'error.generic');
    } finally {
      setUploads([]);
    }
  }, [id, detail.reload]);

  const confirm = useCallback(async (f: Fact) => {
    unwrap(await api.POST('/facts/{factId}/confirm', { params: { path: { factId: f.id } } }));
    await detail.reload();
  }, [detail.reload]);

  if (detail.loading && !d) return <Loading />;
  if (detail.error || !d) return <Screen><ErrorBox code={detail.error ?? 'error.generic'} onRetry={detail.reload} /></Screen>;
  const offer = d.facts.find((f) => f.kind === 'deadline_offer');
  const deadline = (offer?.value.at as string | undefined) ?? d.tender.notice.deadlineAt;

  const rail = (
    <View style={{ width: wide ? 290 : '100%', paddingLeft: wide ? 22 : 0, borderLeftWidth: wide ? 1 : 0, borderColor: colors.rule, marginTop: wide ? 0 : 24 }}>
      <AgentTrail signals={signals} />
    </View>
  );

  return (
    <Screen wide>
      <Header d={d} deadline={deadline} checklist={checklist.data} open={queue.length} offer={offer} onSource={setSource}
        onReview={() => { setIndex(0); setTab('review'); }} onChanged={() => void detail.reload()} />
      <View style={{ flexDirection: wide ? 'row' : 'column', alignItems: 'flex-start' }}>
        <View style={{ flex: 1, minWidth: 0, width: wide ? undefined : '100%', paddingRight: wide ? 22 : 0 }}>
          <Tabs<Tab> value={tab} onChange={setTab} tabs={[
            { key: 'overview', label: t('tender.tabs.overview') },
            { key: 'review', label: t('tender.tabs.review'), count: queue.length },
            { key: 'files', label: t('tender.tabs.files'), count: 0 },
          ]} />
          {uploadError && tab !== 'files' && <Banner tone="bad" text={t(uploadError, { defaultValue: t('error.generic') })} />}
          {tab === 'overview' && <Overview d={d} onSource={setSource} uploads={uploads} onUpload={(f) => void upload(f)} similar={similar.data} />}
          {tab === 'review' && <Review d={d} queue={queue} index={index} setIndex={setIndex} checklist={checklist.data} onConfirm={confirm} tenderId={d.tender.id} wide={wide} />}
          {tab === 'files' && <Files d={d} uploads={uploads} onUpload={(f) => void upload(f)} error={uploadError} />}
        </View>
        {rail}
      </View>
      <SourceModal source={source} onClose={() => setSource(null)} />
    </Screen>
  );
}
