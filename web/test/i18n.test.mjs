import assert from 'node:assert/strict';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { test } from 'node:test';

const de = JSON.parse(readFileSync(new URL('../src/i18n/de.json', import.meta.url), 'utf8'));
const has = (key) => {
  let node = de;
  for (const part of key.split('.')) {
    if (node && typeof node === 'object' && part in node) node = node[part];
    else if (node && typeof node === 'object' && `${part}_one` in node) return true;
    else return false;
  }
  return typeof node === 'string';
};

function files(dir) {
  return readdirSync(dir).flatMap((f) => {
    const p = join(dir, f);
    return statSync(p).isDirectory() ? files(p) : /\.tsx?$/.test(f) ? [p] : [];
  });
}

test('literal t() keys exist', () => {
  const missing = [];
  for (const f of files(new URL('../src', import.meta.url).pathname)) {
    const src = readFileSync(f, 'utf8');
    for (const m of src.matchAll(/\bt\(\s*'([a-zA-Z0-9_.]+)'/g)) if (!has(m[1])) missing.push(`${f}: ${m[1]}`);
  }
  assert.deepEqual(missing, []);
});

test('keys sent by the server exist', () => {
  const server = [
    'reason.region', 'reason.cpv', 'reason.keyword',
    'procedure.open', 'procedure.restricted', 'procedure.negotiated', 'procedure.public_vob', 'procedure.limited_vob',
    'procedure.public', 'procedure.limited', 'procedure.other',
    'stage.none', 'stage.queued', 'stage.parse', 'stage.extract', 'stage.done',
    'error.pipeline', 'error.budget_exceeded', 'error.not_found', 'error.unauthenticated', 'error.bad_request',
    'error.no_supported_files', 'error.forbidden', 'error.internal', 'error.not_adoptable',
    'similar.cpv', 'similar.terms', 'similar.buyer', 'detail.coverage_ok', 'detail.coverage_below',
    'req.certificate', 'req.insurance', 'req.reference', 'req.turnover', 'req.form', 'req.other',
    'detail.evidence_found', 'detail.no_evidence', 'detail.expired', 'detail.expires_before_deadline', 'detail.check_coverage',
    'detail.references_found', 'detail.references_short', 'detail.no_turnover', 'detail.turnover_years_missing',
    'detail.turnover_below', 'detail.form_prefill', 'detail.check_manually',
    'vault.company.name', 'vault.company.address', 'vault.company.registerNumber', 'vault.company.vatId',
    'vault.company.employees', 'vault.company.turnover', 'vault.references.approved',
  ];
  for (const k of ['deadline_offer', 'deadline_questions', 'deadline_binding', 'execution_period', 'submission_form',
    'award_criterion', 'reference_requirement', 'certificate_requirement', 'insurance_requirement', 'turnover_requirement',
    'required_form', 'contract_penalty', 'warranty', 'contact']) server.push(`fact.kind.${k}`);
  for (const s of ['ok', 'missing', 'expiring', 'unclear']) server.push(`checklist.status.${s}`);
  for (const k of ['tender', 'certificate', 'insurance', 'reference', 'past_bid', 'other']) server.push(`library.category.${k}`);
  for (const k of ['certificate', 'insurance', 'reference', 'turnover', 'past_bid']) server.push(`library.kind.${k}`);
  for (const k of ['preparing', 'submitted', 'won', 'lost', 'dropped']) server.push(`tenderStatus.${k}`);
  for (const k of ['available', 'expired', 'missing']) server.push(`scan.status.${k}`);
  for (const s of ['ready', 'gaps', 'cannot_assess', 'no_requirements']) server.push(`checklist.overall.${s}`);
  assert.deepEqual(server.filter((k) => !has(k)), []);
});
