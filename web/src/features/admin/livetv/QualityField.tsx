import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { Notice, SelectField, Skeleton } from '@/ui';
import styles from './channels/Channels.module.css';
import type { LiveAdminChannel } from './queries';
import { entryTilesQuery } from './setup/stepQueries';

interface QualityFieldProps {
  channel: LiveAdminChannel & { entryId: number };
  /** The entry chosen. */
  value: number;
  onChange: (entryId: number) => void;
  /** What the server said about the choice. */
  error?: string;
}

/**
 * The quality of a channel its source carries in several (concept 34, 4.3). One that is a channel
 * of its own already is shown and cannot be chosen. Nothing for a channel with one quality.
 */
export function QualityField({ channel, value, onChange, error }: QualityFieldProps) {
  const { t } = useTranslation();
  const ref = { entryId: channel.entryId };
  const { data, isPending, isError } = useQuery(entryTilesQuery(channel.sourceId, [ref]));
  if (isPending) return <Skeleton />;
  if (isError) {
    return (
      <Notice tone="warning" live={false}>
        {t('admin.tv.overview.quality.unread')}
      </Notice>
    );
  }
  const qualities =
    data.find((tile) => tile.qualities.some((entry) => entry.entryId === channel.entryId))
      ?.qualities ?? [];
  if (qualities.length < 2) return null;
  const isTaken = (channelId: number | undefined) =>
    channelId !== undefined && channelId !== channel.id;
  return (
    <div className={styles.groupSet}>
      <SelectField
        label={t('admin.tv.overview.quality.label')}
        value={String(value)}
        options={qualities.map(({ entryId, quality, channelId }) => {
          const label = quality || t('admin.tv.overview.quality.unnamed');
          return {
            value: String(entryId),
            label: isTaken(channelId)
              ? t('admin.tv.overview.quality.taken', { quality: label })
              : label,
            disabled: isTaken(channelId),
          };
        })}
        onChange={(next) => onChange(Number(next))}
      />
      {error && <Notice tone="danger">{error}</Notice>}
    </div>
  );
}
