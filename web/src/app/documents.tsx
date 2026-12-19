import { router } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
import { Text, View } from 'react-native';
import { useTranslation } from 'react-i18next';

import { api, ApiError, unwrap, uploadFiles, type Schemas } from '../api/client';
import { SourceChip, SourceModal } from '../components/Source';
import { Sources } from '../components/Sources';
import { DropZone, FileSheet, type PickedFile } from '../components/Upload';
import { Badge, Banner, Button, Card, colors, ErrorBox, fonts, H1, H2, Loading, P, Row, Screen } from '../components/ui';
import { tMessage } from '../i18n';
import { libraryDocSignals } from '../lib/signals';
import i18n, { formatDate, formatParams } from '../i18n';
import { useLoad } from '../lib/useLoad';

type Doc = Schemas['LibraryDocument'];
type DocFact = Schemas['DocumentFact'];

const categoryTone = { tender: 'neutral', certificate: 'ok', insurance: 'ok', reference: 'info', past_bid: 'info', other: 'neutral' } as const;

function factText(f: DocFact): string {
  const t = i18n.t.bind(i18n);
  const v = formatParams(f.value as Record<string, unknown>);
  const parts: string[] = [];
  switch (f.kind) {
    case 'certificate':
      parts.push(String(v.type ?? ''), v.issuer ? String(v.issuer) : '');
      break;
    case 'insurance':
      parts.push(String(v.kind ?? ''), v.insurer ? String(v.insurer) : '', v.coverage ? t('library.value.coverage', v) : '');
      break;
    case 'reference':
      parts.push(String(v.projectName ?? ''), v.client ? String(v.client) : '', v.value ? String(v.value) : '',
        v.finishedOn ? t('library.value.finished', v) : '');
      break;
    case 'turnover':
      parts.push(t('library.value.turnover', v));
      break;
    case 'past_bid':
      parts.push(String(v.title ?? ''), v.buyer ? String(v.buyer) : '', v.value ? String(v.value) : '',
        v.submittedOn ? t('library.value.submitted', v) : '');
      break;
  }
  if (v.validTo) parts.push(t('library.value.validTo', v));
  return parts.filter(Boolean).join(' · ');
}

function DocCard({ doc, onSource, onChanged }: { doc: Doc; onSource: (s: Schemas['Source']) => void; onChanged: () => void }) {
  const { t } = useTranslation();
  const [error, setError] = useState<string | undefined>();
  const busy = doc.analysis === 'queued' || doc.analysis === 'running';
  async function adopt(f: DocFact) {
    try {
      unwrap(await api.POST('/documents/facts/{factId}/adopt', { params: { path: { factId: f.id } } }));
      onChanged();
    } catch (e) {
      setError(e instanceof ApiError ? e.code : 'error.generic');
    }
  }
  async function remove() {
    unwrap(await api.DELETE('/documents/{documentId}', { params: { path: { documentId: doc.id } } }));
    onChanged();
  }
  if (busy || doc.status === 'uploaded') {
    return <FileSheet name={doc.filename} stage={doc.status === 'uploaded' ? 'reading' : 'analysing'} />;
  }
  const said = doc.tenderId ? [] : libraryDocSignals(doc).filter((x) => x.actor === 'archivist').map((x) => {
    const p = x.message.params ?? {};
    return tMessage({ key: x.message.key, params: { ...p, category: p.category ? t(String(p.category)) : undefined } });
  });
  return (
    <Card>
      {said.length > 0 && (
        <Text style={{ fontFamily: fonts.text, fontSize: 14, color: colors.agent }}>
          <Text style={{ fontWeight: '700' }}>{t('agent.archivist')} </Text>{said.join(' ')}
        </Text>
      )}
      <Row>
        <P style={{ fontWeight: '600' }}>{doc.filename}</P>
        <Badge tone={categoryTone[doc.category]} label={t(`library.category.${doc.category}`)} />
        {busy && <Badge tone="info" label={t(`analysis.${doc.analysis}`)} />}
        {doc.status === 'failed' && <Badge tone="bad" label={t('documents.status.failed')} />}
        {doc.pages > 0 && <P muted>{t('documents.pages', { count: doc.pages })}</P>}
        <P muted>{doc.origin
          ? t('library.syncedFrom', { source: doc.origin.sourceName ?? '', path: doc.origin.path, date: formatDate(doc.createdAt) })
          : t('library.uploadedAt', { date: formatDate(doc.createdAt) })}</P>
      </Row>
      {doc.tenderId && (
        <Button kind="link" label={t('library.openTender', { title: doc.tenderTitle ?? '' })} onPress={() => router.push(`/tenders/${doc.tenderId}`)} />
      )}
      {!doc.tenderId && !busy && doc.status === 'parsed' && doc.facts.length === 0 && <P muted>{t('library.nothingFound')}</P>}
      {doc.facts.map((f) => (
        <View key={f.id} style={{ borderTopWidth: 1, borderColor: colors.border, paddingVertical: 6, gap: 4 }}>
          <Row>
            <P muted style={{ minWidth: 150 }}>{t(`library.kind.${f.kind}`)}</P>
            <P style={{ fontWeight: '600', flexShrink: 1 }}>{factText(f)}</P>
            {f.adoptedId && <Badge tone="ok" label={t('library.adopted')} />}
          </Row>
          {f.needsReview && <Banner text={t('library.reviewBanner')} />}
          <Row>
            <SourceChip source={f.source} onOpen={onSource} />
            {!f.adoptedId && ['certificate', 'insurance', 'reference'].includes(f.kind) && (
              <Button kind="link" label={t('library.adopt')} onPress={() => void adopt(f)} />
            )}
          </Row>
        </View>
      ))}
      {error && <Banner tone="bad" text={t(error, { defaultValue: t('error.generic') })} />}
      {!doc.tenderId && <Button kind="link" label={t('library.delete')} onPress={() => void remove()} />}
    </Card>
  );
}

export default function Documents() {
  const { t } = useTranslation();
  const docs = useLoad(async () => unwrap(await api.GET('/documents')));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | undefined>();
  const [source, setSource] = useState<Schemas['Source'] | null>(null);

  const pending = docs.data?.some((d) => d.analysis === 'queued' || d.analysis === 'running');
  useEffect(() => {
    if (!pending) return;
    const timer = setInterval(() => void docs.reload(), 1500);
    return () => clearInterval(timer);
  }, [pending, docs.reload]);

  const [uploads, setUploads] = useState<PickedFile[]>([]);
  const upload = useCallback(async (files: PickedFile[]) => {
    setBusy(true);
    setUploads(files);
    setError(undefined);
    try {
      await uploadFiles('/documents', files);
      await docs.reload();
    } catch (e) {
      setError(e instanceof ApiError ? e.code : 'error.generic');
    } finally {
      setBusy(false);
      setUploads([]);
    }
  }, [docs.reload]);

  const company = docs.data?.filter((d) => !d.tenderId) ?? [];
  const tender = docs.data?.filter((d) => d.tenderId) ?? [];
  return (
    <Screen>
      <H1>{t('library.title')}</H1>
      <P style={{ marginBottom: 14, maxWidth: 720 }}>{t('library.intro')}</P>
      <DropZone label={t('library.upload')} hint={t('library.uploadHint')} onFiles={(f) => void upload(f)} busy={busy} />
      {error && <Banner tone="bad" text={t(error, { defaultValue: t('error.generic') })} />}
      {uploads.map((u) => <FileSheet key={u.name} name={u.name} stage="uploading" />)}
      <Sources onSynced={docs.reload} />
      {docs.loading && !docs.data && <Loading />}
      {docs.error && <ErrorBox code={docs.error} onRetry={docs.reload} />}
      {docs.data && (
        <>
          <H2>{t('library.company')}</H2>
          {company.length === 0 && <P muted>{t('library.emptyCompany')}</P>}
          {company.map((d) => <DocCard key={d.id} doc={d} onSource={setSource} onChanged={() => void docs.reload()} />)}
          <H2>{t('library.tenderDocs')}</H2>
          {tender.length === 0 && <P muted>{t('library.emptyTender')}</P>}
          {tender.map((d) => <DocCard key={d.id} doc={d} onSource={setSource} onChanged={() => void docs.reload()} />)}
        </>
      )}
      <SourceModal source={source} onClose={() => setSource(null)} />
    </Screen>
  );
}
