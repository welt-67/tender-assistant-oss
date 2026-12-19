import { Text, View } from 'react-native';
import { useTranslation } from 'react-i18next';

import type { Schemas } from '../api/client';
import { tMessage } from '../i18n';
import { Badge, colors, fonts, P } from './ui';

const tone = { fits: 'ok', does_not_fit: 'bad', needs_review: 'warn' } as const;
const order = { fits: 0, needs_review: 1, does_not_fit: 2 } as const;

export function Candidates({ items }: { items?: Schemas['Candidate'][] }) {
  const { t } = useTranslation();
  if (!items || items.length === 0) return null;
  const sorted = [...items].sort((a, b) => order[a.verdict] - order[b.verdict]);
  return (
    <View style={{ gap: 6, marginTop: 4 }}>
      <Text style={{ fontFamily: fonts.text, fontSize: 13, fontWeight: '600', color: colors.muted, textTransform: 'uppercase', letterSpacing: 0.6 }}>{t('fit.title')}</Text>
      {sorted.map((c) => (
        <View key={c.evidence.id} style={{ flexDirection: 'row', gap: 8, alignItems: 'flex-start' }}>
          <Badge tone={tone[c.verdict]} label={t(`fit.verdict.${c.verdict}`)} />
          <View style={{ flex: 1 }}>
            <P style={{ fontSize: 14 }}>{c.evidence.source ? `${c.evidence.source.filename}, S. ${c.evidence.source.page}` : c.evidence.label}</P>
            <P muted style={{ fontSize: 13 }}>{`${tMessage(c.reason)} · ${t(`fit.by.${c.decidedBy}`)}`}</P>
          </View>
        </View>
      ))}
    </View>
  );
}

export function Prefilled({ fields, references }: { fields?: Schemas['PrefilledField'][]; references?: Schemas['Evidence'][] }) {
  const { t } = useTranslation();
  const rows = [
    ...(fields ?? []).map((f) => ({ key: `${f.field}-${f.value}`, label: `${t(f.field)}: ${f.value}`, from: `${f.source.filename}, S. ${f.source.page}` })),
    ...(references ?? []).map((e) => ({ key: e.id, label: e.label, from: e.source ? `${e.source.filename}, S. ${e.source.page}` : t('package.fromVault') })),
  ];
  if (rows.length === 0) return null;
  return (
    <View style={{ gap: 2, marginTop: 4 }}>
      <P muted style={{ fontSize: 13 }}>{t(fields ? 'package.prefilledFrom' : 'package.referencesChosen')}</P>
      {rows.map((r) => (
        <P key={r.key} style={{ fontSize: 13 }}>{`${r.label}  ·  ${r.from}`}</P>
      ))}
    </View>
  );
}
