import { router } from 'expo-router';
import { Pressable, View } from 'react-native';
import { useTranslation } from 'react-i18next';

import type { Schemas } from '../api/client';
import { formatDate, tMessage } from '../i18n';
import { Badge, colors, P, Row } from './ui';

const statusTone = { preparing: 'neutral', submitted: 'info', won: 'ok', lost: 'warn', dropped: 'neutral' } as const;

export function SimilarBids({ bids }: { bids: Schemas['SimilarBid'][] }) {
  const { t } = useTranslation();
  return (
    <View style={{ gap: 6 }}>
      {bids.map((b) => {
        const open = () => router.push(b.kind === 'tender' ? `/tenders/${b.id}` : '/documents');
        return (
          <Pressable key={b.id} accessibilityRole="link" onPress={open}
            style={{ borderLeftWidth: 3, borderColor: colors.info, paddingLeft: 8, paddingVertical: 2 }}>
            <Row>
              <P style={{ fontWeight: '600' }}>{b.title}</P>
              {b.status
                ? <Badge tone={statusTone[b.status]} label={t(`tenderStatus.${b.status}`)} />
                : <Badge label={t('similar.fromLibrary')} />}
              {b.at && <P muted>{formatDate(b.at)}</P>}
            </Row>
            <P muted>{[b.buyer, ...b.reasons.map((r) => tMessage(r))].filter(Boolean).join(' · ')}</P>
          </Pressable>
        );
      })}
    </View>
  );
}
