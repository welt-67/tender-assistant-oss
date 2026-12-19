import type { Schemas } from '../api/client';
import i18n, { formatParams } from '../i18n';

type Fact = Schemas['Fact'];

export function factValue(f: Fact): string {
  const t = i18n.t.bind(i18n);
  const v = formatParams(f.value as Record<string, unknown>);
  switch (f.kind) {
    case 'deadline_offer':
    case 'deadline_questions':
    case 'deadline_binding':
      return t('fact.value.at', v);
    case 'execution_period':
      return t('fact.value.period', v);
    case 'submission_form':
      return t(`fact.value.mode_${String(f.value.mode)}`, { defaultValue: f.source.quote });
    case 'award_criterion':
      return t('fact.value.award', { name: v.name, weight: v.weightPercent });
    case 'reference_requirement':
      return [t('fact.value.references', v), v.years ? t('fact.value.referencesYears', v) : '', v.minValue ? t('fact.value.referencesMin', v) : '']
        .filter(Boolean).join(', ');
    case 'certificate_requirement':
      return t('fact.value.certificate', v);
    case 'insurance_requirement':
      return t('fact.value.insurance', v);
    case 'turnover_requirement':
      return t('fact.value.turnover', v);
    case 'required_form':
      return String(v.name || t(`package.kind.${String(v.form)}`, { defaultValue: f.source.quote }));
    case 'contract_penalty':
      return t('fact.value.penalty', { perDay: v.perDayPercent, max: v.maxPercent });
    case 'warranty':
      return t('fact.value.warranty', v);
    case 'contact':
      return t('fact.value.text', v);
  }
  return f.source.quote;
}

export function itemLabel(it: Schemas['ChecklistItem']): string {
  if (it.label.key === 'req.form') {
    const p = it.label.params ?? {};
    return i18n.t('req.form', { name: p.name || i18n.t(`package.kind.${String(p.form)}`) });
  }
  return i18n.t(it.label.key, { ...formatParams(it.label.params), defaultValue: it.label.key });
}
