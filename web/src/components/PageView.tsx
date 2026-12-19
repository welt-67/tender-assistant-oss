import { useEffect } from 'react';
import { Platform, ScrollView, Text, View } from 'react-native';
import { useTranslation } from 'react-i18next';

import { api, unwrap, type Schemas } from '../api/client';
import { useLoad } from '../lib/useLoad';
import { colors, ErrorBox, fonts, Loading } from './ui';

export type Mark = { id: string; quote: string; state: 'needs' | 'found' | 'confirmed' };

type Seg = { text: string; mark?: Mark };

function segments(text: string, marks: Mark[]): Seg[] {
  const hits = marks
    .map((m) => ({ m, at: m.quote ? text.indexOf(m.quote) : -1 }))
    .filter((h) => h.at >= 0)
    .sort((a, b) => a.at - b.at);
  const out: Seg[] = [];
  let pos = 0;
  for (const h of hits) {
    if (h.at < pos) continue;
    if (h.at > pos) out.push({ text: text.slice(pos, h.at) });
    out.push({ text: h.m.quote, mark: h.m });
    pos = h.at + h.m.quote.length;
  }
  if (pos < text.length) out.push({ text: text.slice(pos) });
  return out;
}

export function PageView({ source, marks, currentId }: { source: Schemas['Source']; marks: Mark[]; currentId?: string }) {
  const { t } = useTranslation();
  const page = useLoad(async () => unwrap(await api.GET('/documents/{documentId}/pages/{page}', {
    params: { path: { documentId: source.documentId, page: source.page } },
  })), [source.documentId, source.page]);
  const text = page.data?.text ?? '';
  const found = currentId ? marks.some((m) => m.id === currentId && m.quote && text.includes(m.quote)) : true;

  useEffect(() => {
    if (Platform.OS !== 'web' || !currentId || !page.data) return;
    const el = document.getElementById(`mark-${currentId}`);
    const box = document.getElementById('page-scroll');
    if (el && box) box.scrollTo({ top: Math.max(el.offsetTop - box.clientHeight / 3, 0), behavior: 'smooth' });
  }, [currentId, page.data]);

  return (
    <View style={{ backgroundColor: colors.sheet, borderWidth: 1, borderColor: colors.rule, borderRadius: 3, flex: 1 }}>
      <View style={{ flexDirection: 'row', justifyContent: 'space-between', paddingHorizontal: 14, paddingVertical: 8, borderBottomWidth: 1, borderColor: colors.rule }}>
        <Text style={{ fontFamily: fonts.text, fontWeight: '600', color: colors.ink }} numberOfLines={1}>{source.filename}</Text>
        <Text style={{ fontFamily: fonts.text, color: colors.muted }}>{t('page.of', { page: source.page, pages: page.data?.pages ?? '?' })}</Text>
      </View>
      {page.loading && !page.data && <Loading />}
      {page.error && <ErrorBox code={page.error} />}
      {!found && page.data && (
        <Text style={{ fontFamily: fonts.text, backgroundColor: colors.attentionBg, color: '#7A4E00', padding: 10 }}>{t('page.quoteNotFound')}</Text>
      )}
      <ScrollView nativeID="page-scroll" style={{ maxHeight: 520 }} contentContainerStyle={{ padding: 18 }}>
        <Text style={{ fontFamily: fonts.text, fontSize: 15, lineHeight: 25, color: '#3C4347' }}>
          {segments(text, marks).map((sg, i) => {
            if (!sg.mark) return <Text key={i}>{sg.text}</Text>;
            const current = sg.mark.id === currentId;
            const st = sg.mark.state;
            return (
              <Text key={i} nativeID={`mark-${sg.mark.id}`} style={{
                color: colors.ink,
                backgroundColor: current ? colors.highlight : st === 'needs' ? colors.attentionBg : 'transparent',
                textDecorationLine: st === 'needs' && !current ? 'none' : 'underline',
                textDecorationColor: st === 'confirmed' ? colors.ok : colors.agent,
                fontWeight: current ? '600' : '400',
                ...(current && Platform.OS === 'web' ? { boxShadow: `0 0 0 2px ${colors.attention}`, borderRadius: 2 } : {}),
              }}>{sg.text}</Text>
            );
          })}
        </Text>
      </ScrollView>
    </View>
  );
}
