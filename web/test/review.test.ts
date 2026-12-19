import assert from 'node:assert/strict';
import { test } from 'node:test';

import { buildQueue } from '../src/lib/review';
import { checklist, fact, item, source } from './fixtures';

test('unsure facts come first, then gaps by severity, then unconfirmed deadlines', () => {
  const facts = [
    fact('deadline', { kind: 'deadline_offer', source: source(1, 'Angebotsfrist') }),
    fact('unsure', { needsReview: true, source: source(2, 'Bindefrist?') }),
    fact('confirmed-unsure', { needsReview: true, confirmed: true }),
    fact('confirmed-deadline', { kind: 'deadline_binding', confirmed: true }),
    fact('plain'),
  ];
  const cl = checklist([
    item('unclear', { status: 'unclear' }),
    item('ok', { status: 'ok' }),
    item('missing', { status: 'missing' }),
    item('optional-missing', { status: 'missing', mandatory: false }),
    item('optional-expiring', { status: 'expiring', mandatory: false }),
  ]);
  const q = buildQueue(facts, cl);
  assert.deepEqual(
    q.map((p) => [p.id, p.reason]),
    [
      ['f-unsure', 'review.reason.unsure'],
      ['r-missing', 'review.reason.missing'],
      ['r-unclear', 'review.reason.unclear'],
      ['r-optional-expiring', 'review.reason.expiring'],
      ['f-deadline', 'review.reason.deadline'],
    ],
  );
  assert.equal(q[0].type, 'fact');
  assert.equal(q[1].type, 'requirement');
  assert.deepEqual(q[1].source, source(9, 'missing'));
});

test('an unsure deadline is listed once, as unsure', () => {
  const q = buildQueue([fact('d', { kind: 'deadline_questions', needsReview: true })]);
  assert.deepEqual(q.map((p) => [p.id, p.reason]), [['f-d', 'review.reason.unsure']]);
});

test('a requirement on the same quote as a queued fact is skipped', () => {
  const shared = source(4, 'Mindestumsatz 1 Mio. EUR');
  const q = buildQueue(
    [fact('turnover', { needsReview: true, source: shared })],
    checklist([
      item('same', { status: 'missing', source: shared }),
      item('other-page', { status: 'missing', source: source(5, 'Mindestumsatz 1 Mio. EUR') }),
      item('other-doc', { status: 'missing', source: source(4, 'Mindestumsatz 1 Mio. EUR', 'doc-2') }),
    ]),
  );
  assert.deepEqual(q.map((p) => p.id), ['f-turnover', 'r-other-page', 'r-other-doc']);
});

test('a requirement is not skipped for an unqueued fact with the same quote', () => {
  const shared = source(4, 'Q');
  const q = buildQueue([fact('fine', { source: shared })], checklist([item('gap', { status: 'missing', source: shared })]));
  assert.deepEqual(q.map((p) => p.id), ['r-gap']);
});

test('nothing to review without facts or checklist', () => {
  assert.deepEqual(buildQueue([]), []);
  assert.deepEqual(buildQueue([], checklist([item('ok')])), []);
});
