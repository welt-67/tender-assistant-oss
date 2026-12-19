import type { Schemas } from '../src/api/client';

export type Fact = Schemas['Fact'];
export type Item = Schemas['ChecklistItem'];

export const source = (page: number, quote = `Seite ${page}`, documentId = 'doc-1'): Schemas['Source'] =>
  ({ documentId, filename: 'Vergabeunterlagen.pdf', page, quote }) as Schemas['Source'];

export const fact = (id: string, p: Partial<Fact> = {}): Fact =>
  ({ id, kind: 'contact', value: {}, source: source(1, id), needsReview: false, confirmed: false, model: 'mock', promptVersion: 'v1', ...p }) as Fact;

export const item = (requirementId: string, p: Partial<Item> = {}): Item =>
  ({ requirementId, type: 'certificate', mandatory: true, status: 'ok', label: { key: 'req.other' }, source: source(9, requirementId), ...p }) as Item;

export const checklist = (items: Item[]): Schemas['Checklist'] => {
  const counts: Record<string, number> = { ok: 0, missing: 0, expiring: 0, unclear: 0 };
  items.forEach((it) => (counts[it.status] += 1));
  return { overall: 'gaps', items, counts } as Schemas['Checklist'];
};
