import { router } from 'expo-router';
import { Pressable } from 'react-native';
import { useTranslation } from 'react-i18next';

import { api, unwrap } from '../../api/client';
import { Deadline } from '../../components/Deadline';
import { Badge, Card, ErrorBox, H1, Loading, P, Row, Screen } from '../../components/ui';
import { useLoad } from '../../lib/useLoad';

const statusTone = { preparing: 'neutral', submitted: 'info', won: 'ok', lost: 'warn', dropped: 'neutral' } as const;
const analysisTone = { no_documents: 'neutral', queued: 'info', running: 'info', done: 'ok', failed: 'bad' } as const;

export default function Tenders() {
  const { t } = useTranslation();
  const tenders = useLoad(async () => unwrap(await api.GET('/tenders')));
  return (
    <Screen>
      <H1>{t('tenders.title')}</H1>
      {tenders.loading && <Loading />}
      {tenders.error && <ErrorBox code={tenders.error} onRetry={tenders.reload} />}
      {tenders.data?.length === 0 && <P muted>{t('tenders.empty')}</P>}
      {tenders.data?.map((x) => (
        <Pressable key={x.id} onPress={() => router.push(`/tenders/${x.id}`)} accessibilityRole="link">
          <Card>
            <Row>
              <Badge tone={analysisTone[x.analysis]} label={t(`analysis.${x.analysis}`)} />
              {x.status !== 'preparing' && <Badge tone={statusTone[x.status]} label={t(`tenderStatus.${x.status}`)} />}
            </Row>
            <P style={{ fontWeight: '600', fontSize: 17 }}>{x.notice.title}</P>
            <P muted>{x.notice.buyer}</P>
            <Deadline at={x.notice.deadlineAt} />
          </Card>
        </Pressable>
      ))}
    </Screen>
  );
}
