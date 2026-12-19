import type { Schemas } from '../api/client';

export type Actor = 'reader' | 'analyst' | 'checker' | 'archivist' | 'user';
export type SignalState = 'started' | 'progress' | 'done' | 'failed' | 'needs_input';

export type Signal = {
  id: string;
  actor: Actor;
  kind: string;
  state: SignalState;
  message: { key: string; params?: Record<string, unknown> };
  documentId?: string;
  data?: Record<string, unknown>;
};

const running = (job: Schemas['Job']) => job.state === 'queued' || job.state === 'running';

export function deriveTenderSignals(
  d: Schemas['TenderDetail'],
  checklist?: Schemas['Checklist'],
  similar?: Schemas['SimilarBid'][],
): Signal[] {
  const out: Signal[] = [];
  const { job } = d;
  for (const doc of d.documents) {
    out.push({ id: `up-${doc.id}`, actor: 'user', kind: 'doc.uploaded', state: 'done', documentId: doc.id,
      message: { key: 'trail.uploaded', params: { filename: doc.filename } } });
    if (doc.status === 'failed') {
      out.push({ id: `parse-${doc.id}`, actor: 'reader', kind: 'doc.parse', state: 'failed', documentId: doc.id,
        message: { key: 'trail.parseFailed', params: { filename: doc.filename } } });
    } else if (doc.status === 'parsed') {
      out.push({ id: `parse-${doc.id}`, actor: 'reader', kind: 'doc.parse', state: 'done', documentId: doc.id,
        message: { key: 'trail.parsed', params: { filename: doc.filename, count: doc.pages } } });
    } else if (running(job)) {
      out.push({ id: `parse-${doc.id}`, actor: 'reader', kind: 'doc.parse', state: 'progress', documentId: doc.id,
        message: { key: 'trail.parsing', params: { filename: doc.filename } } });
    }
  }
  if (running(job) && job.stage === 'stage.extract') {
    out.push({ id: 'extract', actor: 'analyst', kind: 'extract.run', state: 'progress',
      message: { key: 'trail.extracting', params: { done: job.done, total: job.total } } });
  } else if (job.state === 'failed') {
    out.push({ id: 'extract', actor: 'analyst', kind: 'extract.run', state: 'failed', message: job.error ?? { key: 'error.pipeline' } });
  } else if (d.facts.length > 0) {
    const unsure = d.facts.filter((f) => f.needsReview).length;
    const model = d.facts[0].model;
    out.push({ id: 'extract', actor: 'analyst', kind: 'extract.run', state: unsure ? 'needs_input' : 'done',
      message: { key: unsure ? 'trail.extractedUnsure' : 'trail.extracted', params: { count: d.facts.length, unsure } },
      data: { model, promptVersion: d.facts[0].promptVersion } });
  }
  if (checklist && checklist.items.length > 0) {
    const c = checklist.counts;
    const gaps = checklist.items.filter((it) => it.status !== 'ok' && it.mandatory).length;
    out.push({ id: 'check', actor: 'checker', kind: 'checklist.evaluated', state: gaps ? 'needs_input' : 'done',
      message: { key: gaps ? 'trail.checkedGaps' : 'trail.checkedOk', params: { ok: c.ok ?? 0, count: gaps } } });
    const fromLibrary = checklist.items.filter((it) => it.evidence?.some((e) => e.source)).length;
    if (fromLibrary) {
      out.push({ id: 'libmatch', actor: 'archivist', kind: 'library.match', state: 'done',
        message: { key: 'trail.libraryMatch', params: { count: fromLibrary } } });
    }
    const cands = checklist.items.flatMap((it) => it.candidates ?? []);
    if (cands.length) {
      const by = (v: string) => cands.filter((c) => c.verdict === v).length;
      const review = by('needs_review');
      out.push({ id: 'fit', actor: 'archivist', kind: 'evidence.fit', state: review ? 'needs_input' : 'done',
        message: { key: 'trail.fit', params: { fits: by('fits'), rejected: by('does_not_fit'), review } } });
    }
  }
  if (similar && similar.length > 0) {
    out.push({ id: 'similar', actor: 'archivist', kind: 'similar.found', state: 'done',
      message: { key: 'trail.similar', params: { count: similar.length, title: similar[0].title } } });
  }
  const confirmed = d.facts.filter((f) => f.confirmed).length;
  if (confirmed) {
    out.push({ id: 'confirmed', actor: 'user', kind: 'fact.confirmed', state: 'done',
      message: { key: 'trail.confirmed', params: { count: confirmed } } });
  }
  if (d.tender.status !== 'preparing') {
    out.push({ id: 'status', actor: 'user', kind: 'tender.status', state: 'done',
      message: { key: 'trail.status', params: { status: d.tender.status } } });
  }
  return out;
}

export function libraryDocSignals(doc: Schemas['LibraryDocument']): Signal[] {
  const out: Signal[] = [];
  if (doc.status === 'failed') {
    out.push({ id: `p-${doc.id}`, actor: 'reader', kind: 'doc.parse', state: 'failed', message: { key: 'trail.parseFailed', params: { filename: doc.filename } } });
    return out;
  }
  if (doc.status === 'parsed') {
    out.push({ id: `p-${doc.id}`, actor: 'reader', kind: 'doc.parse', state: 'done', message: { key: 'trail.parsedShort', params: { count: doc.pages } } });
  }
  if (doc.analysis === 'queued' || doc.analysis === 'running') {
    out.push({ id: `a-${doc.id}`, actor: 'archivist', kind: 'extract.run', state: 'progress', message: { key: 'trail.classifying' } });
  } else if (doc.status === 'parsed') {
    out.push({ id: `a-${doc.id}`, actor: 'archivist', kind: 'extract.run', state: doc.facts.some((f) => f.needsReview) ? 'needs_input' : 'done',
      message: { key: 'trail.classified', params: { category: `library.category.${doc.category}`, count: doc.facts.length } } });
  }
  return out;
}

export function isRunning(signals: Signal[]): boolean {
  return signals.some((s) => s.state === 'started' || s.state === 'progress');
}
