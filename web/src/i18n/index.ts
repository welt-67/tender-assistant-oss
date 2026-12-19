import i18n from 'i18next';
import { initReactI18next } from 'react-i18next';

import de from './de.json';

export const locale = 'de-DE';

void i18n.use(initReactI18next).init({
  resources: { de: { translation: de } },
  lng: 'de',
  fallbackLng: 'de',
  interpolation: { escapeValue: false },
  returnNull: false,
});

export default i18n;

const euro = new Intl.NumberFormat(locale, { style: 'currency', currency: 'EUR', maximumFractionDigits: 0 });
const euroCents = new Intl.NumberFormat(locale, { style: 'currency', currency: 'EUR', minimumFractionDigits: 2 });
const dateFmt = new Intl.DateTimeFormat(locale, { day: '2-digit', month: '2-digit', year: 'numeric', timeZone: 'Europe/Berlin' });
const dateTimeFmt = new Intl.DateTimeFormat(locale, {
  day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit', timeZone: 'Europe/Berlin',
});

export function formatMoney(cents?: number | null, precise = false): string {
  if (cents === undefined || cents === null) return '–';
  return (precise ? euroCents : euro).format(cents / 100);
}

export function formatDate(iso?: string | null): string {
  if (!iso) return '–';
  const d = new Date(iso.length === 10 ? iso + 'T12:00:00Z' : iso);
  return Number.isNaN(d.getTime()) ? iso : dateFmt.format(d);
}

export function formatDateTime(iso?: string | null): string {
  if (!iso) return '–';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const hm = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', timeZone: 'Europe/Berlin' }).format(d);
  return hm === '23:59' ? dateFmt.format(d) : dateTimeFmt.format(d);
}

export function daysUntil(iso?: string | null): number | null {
  if (!iso) return null;
  return Math.ceil((new Date(iso).getTime() - Date.now()) / 86_400_000);
}

export function formatParams(params?: Record<string, unknown> | null): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(params ?? {})) {
    if (k.endsWith('Cents') && typeof v === 'number') {
      out[k.slice(0, -5)] = formatMoney(v);
    } else if (typeof v === 'string' && /^[a-z_]+(,[a-z_]+)*$/.test(v) && v.split(',').every((id) => i18n.exists(`scope.${id}`))) {
      out[k] = v.split(',').map((id) => i18n.t(`scope.${id}`)).join(', ');
    } else if (typeof v === 'string' && /^\d{4}-\d{2}-\d{2}/.test(v)) {
      out[k] = v.length > 10 ? formatDateTime(v) : formatDate(v);
    } else {
      out[k] = v;
    }
  }
  return out;
}

export function tMessage(m?: { key: string; params?: Record<string, unknown> | null } | null): string {
  if (!m) return '';
  return i18n.t(m.key, { ...formatParams(m.params), defaultValue: m.key });
}
