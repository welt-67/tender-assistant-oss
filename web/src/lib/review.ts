import type { Schemas } from '../api/client';

type Fact = Schemas['Fact'];
type Item = Schemas['ChecklistItem'];

export type Place =
  | { id: string; type: 'fact'; reason: string; fact: Fact; source: Schemas['Source'] }
  | { id: string; type: 'requirement'; reason: string; item: Item; source: Schemas['Source'] };

const deadlineKinds: Schemas['FactKind'][] = ['deadline_offer', 'deadline_questions', 'deadline_binding'];

const sameSource = (a: Schemas['Source'], b: Schemas['Source']) => a.documentId === b.documentId && a.page === b.page && a.quote === b.quote;

export function buildQueue(facts: Fact[], checklist?: Schemas['Checklist']): Place[] {
  const out: Place[] = [];
  const seen = new Set<string>();
  const addFact = (f: Fact, reason: string) => {
    if (seen.has(f.id)) return;
    seen.add(f.id);
    out.push({ id: `f-${f.id}`, type: 'fact', reason, fact: f, source: f.source });
  };
  facts.filter((f) => f.needsReview && !f.confirmed).forEach((f) => addFact(f, 'review.reason.unsure'));
  const items = checklist?.items ?? [];
  const rank = (it: Item) => (it.status === 'missing' ? 0 : it.status === 'unclear' ? 1 : 2);
  items
    .filter((it) => it.status !== 'ok' && (it.mandatory || it.status === 'expiring'))
    .sort((a, b) => rank(a) - rank(b))
    .filter((it) => !facts.some((f) => seen.has(f.id) && sameSource(f.source, it.source)))
    .forEach((it) => out.push({ id: `r-${it.requirementId}`, type: 'requirement', reason: `review.reason.${it.status}`, item: it, source: it.source }));
  facts.filter((f) => deadlineKinds.includes(f.kind) && !f.confirmed).forEach((f) => addFact(f, 'review.reason.deadline'));
  return out;
}
