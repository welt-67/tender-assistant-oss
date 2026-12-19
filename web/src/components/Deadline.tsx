import { useTranslation } from 'react-i18next';

import { daysUntil, formatDateTime } from '../i18n';
import { Badge, P, Row } from './ui';

export function Deadline({ at }: { at?: string | null }) {
  const { t } = useTranslation();
  const days = daysUntil(at);
  if (days === null) return <P muted>{t('inbox.deadline')}: –</P>;
  const tone = days < 0 ? 'bad' : days <= 7 ? 'bad' : days <= 14 ? 'warn' : 'neutral';
  return (
    <Row>
      <P muted>{t('inbox.deadline')}: {formatDateTime(at)}</P>
      <Badge tone={tone} label={days < 0 ? t('inbox.expired') : t('inbox.daysLeft', { count: days })} />
    </Row>
  );
}
