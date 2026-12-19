import assert from 'node:assert/strict';
import { test } from 'node:test';

import type { Schemas } from '../src/api/client';
import { deriveTenderSignals, isRunning, libraryDocSignals, type Signal } from '../src/lib/signals';
import { checklist, fact, item } from './fixtures';

type Detail = Schemas['TenderDetail'];

const doc = (id: string, status: Schemas['Document']['status'], pages = 0): Schemas['Document'] =>
  ({ id, filename: `${id}.pdf`, mime: 'application/pdf', pages, status }) as Schemas['Document'];

const detail = (p: { documents?: Schemas['Document'][]; facts?: Schemas['Fact'][]; job?: Partial<Schemas['Job']>; status?: string }): Detail =>
  ({
    tender: { status: p.status ?? 'preparing' },
    documents: p.documents ?? [],
    facts: p.facts ?? [],
    job: { state: 'done', stage: 'stage.done', done: 0, total: 0, ...p.job },
  }) as Detail;

const brief = (s: Signal[]) => s.map((x) => `${x.id}:${x.actor}:${x.state}:${x.message.key}`);

test('documents show upload and parse state while the pipeline runs', () => {
  const d = detail({
    documents: [doc('a', 'parsed', 4), doc('b', 'failed'), doc('c', 'uploaded')],
    job: { state: 'running', stage: 'stage.extract', done: 2, total: 5 },
  });
  const s = deriveTenderSignals(d);
  assert.deepEqual(brief(s), [
    'up-a:user:done:trail.uploaded',
    'parse-a:reader:done:trail.parsed',
    'up-b:user:done:trail.uploaded',
    'parse-b:reader:failed:trail.parseFailed',
    'up-c:user:done:trail.uploaded',
    'parse-c:reader:progress:trail.parsing',
    'extract:analyst:progress:trail.extracting',
  ]);
  assert.deepEqual(s[1].message.params, { filename: 'a.pdf', count: 4 });
  assert.equal(s[1].documentId, 'a');
  assert.deepEqual(s[6].message.params, { done: 2, total: 5 });
  assert.equal(isRunning(s), true);
});

test('a queued job shows parsing but no extraction yet', () => {
  const s = deriveTenderSignals(detail({ documents: [doc('c', 'uploaded')], job: { state: 'queued', stage: 'stage.queued' } }));
  assert.deepEqual(brief(s), ['up-c:user:done:trail.uploaded', 'parse-c:reader:progress:trail.parsing']);
  const idle = deriveTenderSignals(detail({ documents: [doc('c', 'uploaded')] }));
  assert.deepEqual(brief(idle), ['up-c:user:done:trail.uploaded']);
  assert.equal(isRunning(idle), false);
});

test('a failed job carries its error message, or a generic one', () => {
  const err = { key: 'error.budget_exceeded' };
  assert.deepEqual(deriveTenderSignals(detail({ job: { state: 'failed', error: err } }))[0].message, err);
  const s = deriveTenderSignals(detail({ job: { state: 'failed' } }));
  assert.deepEqual(brief(s), ['extract:analyst:failed:error.pipeline']);
});

test('extraction result asks for input only when facts are unsure', () => {
  const sure = deriveTenderSignals(detail({ facts: [fact('a'), fact('b')] }));
  assert.deepEqual(brief(sure), ['extract:analyst:done:trail.extracted']);
  assert.deepEqual(sure[0].message.params, { count: 2, unsure: 0 });
  assert.deepEqual(sure[0].data, { model: 'mock', promptVersion: 'v1' });
  const unsure = deriveTenderSignals(detail({ facts: [fact('a'), fact('b', { needsReview: true })] }));
  assert.deepEqual(brief(unsure), ['extract:analyst:needs_input:trail.extractedUnsure']);
  assert.deepEqual(unsure[0].message.params, { count: 2, unsure: 1 });
});

test('checklist, library, fit and similar signals', () => {
  const ev = (withSource: boolean) => [{ kind: 'certificate', id: 'x', label: 'x', ...(withSource ? { source: { documentId: 'd', page: 1, quote: 'q' } } : {}) }];
  const cand = (verdict: string) => ({ verdict, evidence: { kind: 'reference', id: verdict, label: verdict }, reason: { key: 'k' }, decidedBy: 'rule' });
  const cl = checklist([
    item('ok', { evidence: ev(true) as Schemas['Evidence'][] }),
    item('gap', { status: 'missing', candidates: [cand('fits'), cand('does_not_fit'), cand('does_not_fit')] as Schemas['Candidate'][] }),
    item('optional', { status: 'missing', mandatory: false, evidence: ev(false) as Schemas['Evidence'][] }),
  ]);
  const similar = [{ id: 's', title: 'BMA Rathaus' }, { id: 't', title: 'RWA' }] as Schemas['SimilarBid'][];
  const s = deriveTenderSignals(detail({}), cl, similar);
  assert.deepEqual(brief(s), [
    'check:checker:needs_input:trail.checkedGaps',
    'libmatch:archivist:done:trail.libraryMatch',
    'fit:archivist:done:trail.fit',
    'similar:archivist:done:trail.similar',
  ]);
  assert.deepEqual(s[0].message.params, { ok: 1, count: 1 });
  assert.deepEqual(s[1].message.params, { count: 1 });
  assert.deepEqual(s[2].message.params, { fits: 1, rejected: 2, review: 0 });
  assert.deepEqual(s[3].message.params, { count: 2, title: 'BMA Rathaus' });

  const review = checklist([item('r', { candidates: [cand('needs_review')] as Schemas['Candidate'][] })]);
  const r = deriveTenderSignals(detail({}), review, []);
  assert.deepEqual(brief(r), ['check:checker:done:trail.checkedOk', 'fit:archivist:needs_input:trail.fit']);
  assert.deepEqual(deriveTenderSignals(detail({}), checklist([])), []);
});

test('user actions: confirmed facts and a status change', () => {
  const s = deriveTenderSignals(detail({ facts: [fact('a', { confirmed: true }), fact('b', { confirmed: true }), fact('c')], status: 'submitted' }));
  assert.deepEqual(brief(s).slice(1), ['confirmed:user:done:trail.confirmed', 'status:user:done:trail.status']);
  assert.deepEqual(s[1].message.params, { count: 2 });
  assert.deepEqual(s[2].message.params, { status: 'submitted' });
});

test('library documents', () => {
  const lib = (p: Partial<Schemas['LibraryDocument']>) =>
    ({ id: 'l', filename: 'Police.pdf', pages: 3, status: 'parsed', analysis: 'done', category: 'insurance', facts: [], ...p }) as Schemas['LibraryDocument'];
  assert.deepEqual(brief(libraryDocSignals(lib({ status: 'failed', analysis: 'running' }))), ['p-l:reader:failed:trail.parseFailed']);
  assert.deepEqual(brief(libraryDocSignals(lib({ status: 'uploaded', analysis: 'queued' }))), ['a-l:archivist:progress:trail.classifying']);
  assert.deepEqual(brief(libraryDocSignals(lib({ status: 'uploaded', analysis: 'done' }))), []);
  const done = libraryDocSignals(lib({ facts: [{ needsReview: false }] as Schemas['DocumentFact'][] }));
  assert.deepEqual(brief(done), ['p-l:reader:done:trail.parsedShort', 'a-l:archivist:done:trail.classified']);
  assert.deepEqual(done[0].message.params, { count: 3 });
  assert.deepEqual(done[1].message.params, { category: 'library.category.insurance', count: 1 });
  const unsure = libraryDocSignals(lib({ facts: [{ needsReview: false }, { needsReview: true }] as Schemas['DocumentFact'][] }));
  assert.equal(unsure[1].state, 'needs_input');
  const running = libraryDocSignals(lib({ analysis: 'running' }));
  assert.deepEqual(brief(running), ['p-l:reader:done:trail.parsedShort', 'a-l:archivist:progress:trail.classifying']);
  assert.equal(isRunning(running), true);
  assert.equal(isRunning([{ ...running[1], state: 'started' }]), true);
  assert.equal(isRunning([{ ...running[1], state: 'needs_input' }]), false);
});
