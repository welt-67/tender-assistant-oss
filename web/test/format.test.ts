import assert from 'node:assert/strict';
import { test } from 'node:test';

import { daysUntil, formatDate, formatDateTime, formatMoney, formatParams, tMessage } from '../src/i18n';
import { factValue, itemLabel } from '../src/lib/facts';
import { fact, item } from './fixtures';

const plain = (s: string) => s.replace(/\u00a0/g, ' ');

test('money in euro, rounded or to the cent', () => {
  assert.equal(plain(formatMoney(123456789)), '1.234.568 €');
  assert.equal(plain(formatMoney(123456789, true)), '1.234.567,89 €');
  assert.equal(formatMoney(null), '–');
  assert.equal(formatMoney(undefined), '–');
  assert.equal(plain(formatMoney(0)), '0 €');
});

test('dates in Berlin time', () => {
  assert.equal(formatDate('2027-01-22'), '22.01.2027');
  assert.equal(formatDate('2027-01-21T23:30:00Z'), '22.01.2027');
  assert.equal(formatDate(''), '–');
  assert.equal(formatDate(null), '–');
  assert.equal(formatDate('bald'), 'bald');
  assert.equal(formatDateTime('2027-01-22T09:00:00Z'), '22.01.2027, 10:00');
  assert.equal(formatDateTime('2027-03-31T21:59:00Z'), '31.03.2027');
  assert.equal(formatDateTime('nie'), 'nie');
  assert.equal(formatDateTime(undefined), '–');
});

test('days until a deadline, rounded up', () => {
  assert.equal(daysUntil(null), null);
  assert.equal(daysUntil(new Date(Date.now() + 1.5 * 86_400_000).toISOString()), 2);
  assert.equal(daysUntil(new Date(Date.now() - 1.5 * 86_400_000).toISOString()), -1);
});

test('message params: cents, scopes, dates and the rest', () => {
  const out = formatParams({
    minCoverageCents: 500000000, scope: 'fire_alarm,sprinkler', other: 'not_a_scope', validTo: '2027-01-22',
    at: '2027-01-22T09:00:00Z', count: 3, name: 'Formblatt 124',
  });
  assert.equal(plain(String(out.minCoverage)), '5.000.000 €');
  assert.equal(out.minCoverageCents, undefined);
  assert.equal(out.scope, 'Brandmeldeanlagen, Sprinkleranlagen');
  assert.equal(out.other, 'not_a_scope');
  assert.equal(out.validTo, '22.01.2027');
  assert.equal(out.at, '22.01.2027, 10:00');
  assert.equal(out.count, 3);
  assert.equal(out.name, 'Formblatt 124');
  assert.deepEqual(formatParams(null), {});
  assert.deepEqual(formatParams({ countCents: 'x' }), { countCents: 'x' });
});

test('tMessage translates with formatted params and falls back to the key', () => {
  assert.equal(tMessage({ key: 'req.certificate', params: { type: 'DIN 14675' } }), 'DIN 14675');
  assert.equal(tMessage({ key: 'req.reference_scope', params: { count: 2, scope: 'smoke_vent' } }), '2 Referenzen: Rauch- und Wärmeabzug');
  assert.equal(tMessage({ key: 'no.such.key' }), 'no.such.key');
  assert.equal(tMessage(null), '');
});

test('fact values per kind', () => {
  const v = (kind: string, value: Record<string, unknown>, quote = 'Zitat') =>
    factValue(fact('x', { kind: kind as never, value, source: { documentId: 'd', page: 1, quote } as never }));
  assert.equal(v('deadline_offer', { at: '2027-01-22T09:00:00Z' }), '22.01.2027, 10:00');
  assert.equal(v('execution_period', { from: '2027-03-01', to: '2027-06-30' }), '01.03.2027 bis 30.06.2027');
  assert.equal(v('submission_form', { mode: 'electronic' }), 'elektronisch');
  assert.equal(v('submission_form', { mode: 'carrier_pigeon' }, 'per Brieftaube'), 'per Brieftaube');
  assert.equal(v('award_criterion', { name: 'Preis', weightPercent: 70 }), 'Preis: 70 %');
  assert.equal(v('reference_requirement', { count: 3 }), '3 Referenzen');
  assert.equal(plain(v('reference_requirement', { count: 3, years: 5, minValueCents: 5000000 })), '3 Referenzen, aus den letzten 5 Jahren, je mind. 50.000 €');
  assert.equal(v('certificate_requirement', { type: 'DIN 14675' }), 'DIN 14675');
  assert.equal(plain(v('insurance_requirement', { kind: 'Betriebshaftpflicht', minCoverageCents: 300000000 })), 'Betriebshaftpflicht, Deckung mind. 3.000.000 €');
  assert.equal(plain(v('turnover_requirement', { minAnnualCents: 100000000 })), 'mind. 1.000.000 € pro Jahr');
  assert.equal(v('required_form', { name: 'Formblatt 124' }), 'Formblatt 124');
  assert.equal(v('required_form', { form: 'referenzliste' }), 'Referenzliste');
  assert.equal(v('contract_penalty', { perDayPercent: 1, maxPercent: 5 }), '1 % je Werktag, max. 5 %');
  assert.equal(v('warranty', { years: 5 }), '5 Jahre');
  assert.equal(v('contact', { text: 'Frau Muster' }), 'Frau Muster');
  assert.equal(v('unknown_kind', {}, 'Originaltext'), 'Originaltext');
});

test('checklist labels, forms by name or kind', () => {
  assert.equal(itemLabel(item('a', { label: { key: 'req.form', params: { name: 'Formblatt 124' } } })), 'Formblatt: Formblatt 124');
  assert.equal(itemLabel(item('b', { label: { key: 'req.form', params: { form: 'eigenerklaerung' } } })), 'Formblatt: Eigenerklärung zur Eignung');
  assert.equal(itemLabel(item('c', { label: { key: 'req.certificate', params: { type: 'VdS' } } })), 'VdS');
  assert.equal(itemLabel(item('d', { label: { key: 'req.unknown' } })), 'req.unknown');
});
