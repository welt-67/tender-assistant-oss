import { Modal, Pressable, ScrollView, Text, View } from 'react-native';
import { useTranslation } from 'react-i18next';

import { api, unwrap, type Schemas } from '../api/client';
import { useLoad } from '../lib/useLoad';
import { Button, colors, ErrorBox, fonts, H2, Loading } from './ui';

export function SourceChip({ source, onOpen }: { source: Schemas['Source']; onOpen: (s: Schemas['Source']) => void }) {
  const { t } = useTranslation();
  return (
    <Pressable accessibilityRole="button" onPress={() => onOpen(source)}
      style={{ borderLeftWidth: 2, borderColor: colors.agent, paddingHorizontal: 8, paddingVertical: 1, alignSelf: 'flex-start' }}>
      <Text style={{ fontFamily: fonts.text, color: colors.agent, fontSize: 14 }}>{t('tender.source', { filename: source.filename, page: source.page })}</Text>
    </Pressable>
  );
}

export function SourceModal({ source, onClose }: { source: Schemas['Source'] | null; onClose: () => void }) {
  const { t } = useTranslation();
  const page = useLoad(async () => {
    if (!source) return undefined;
    return unwrap(await api.GET('/documents/{documentId}/pages/{page}', {
      params: { path: { documentId: source.documentId, page: source.page } },
    }));
  }, [source?.documentId, source?.page]);
  if (!source) return null;
  const text = page.data?.text ?? '';
  const at = text.indexOf(source.quote);
  return (
    <Modal transparent animationType="fade" onRequestClose={onClose}>
      <View style={{ flex: 1, backgroundColor: 'rgba(0,0,0,0.4)', justifyContent: 'center', alignItems: 'center', padding: 16 }}>
        <View style={{ backgroundColor: '#fff', borderRadius: 3, padding: 16, width: '100%', maxWidth: 760, maxHeight: '90%' }}>
          <H2>{t('tender.sourceTitle', { filename: source.filename, page: source.page, pages: page.data?.pages ?? '?' })}</H2>
          {page.loading && <Loading />}
          {page.error && <ErrorBox code={page.error} />}
          <ScrollView style={{ borderWidth: 1, borderColor: colors.border, borderRadius: 8, padding: 10, marginBottom: 10 }}>
            <Text style={{ fontFamily: fonts.text, fontSize: 15, lineHeight: 24 }}>
              {at >= 0 ? (
                <>
                  {text.slice(0, at)}
                  <Text style={{ backgroundColor: colors.highlight, fontWeight: '600' }}>{source.quote}</Text>
                  {text.slice(at + source.quote.length)}
                </>
              ) : text}
            </Text>
          </ScrollView>
          <Button kind="secondary" label={t('common.close')} onPress={onClose} />
        </View>
      </View>
    </Modal>
  );
}
