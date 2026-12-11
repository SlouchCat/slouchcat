import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { Chip, Notice, Skeleton, Text } from '@/ui';
import { DataTable, type DataColumn } from '@/ui/aria';
import styles from './LiveTv.module.css';
import { liveChannelsQuery, type LiveAdminChannel } from './queries';

const ALL = {};

/** The state of a channel as one word and the tone of its chip. */
export function channelState(channel: LiveAdminChannel) {
  if (channel.missingSince) return { key: 'missing', tone: 'warning' } as const;
  if (channel.unplayable) return { key: 'unplayable', tone: 'danger' } as const;
  if (!channel.enabled) return { key: 'off', tone: 'outline' } as const;
  return { key: 'on', tone: 'success' } as const;
}

/**
 * «Sender» (concept 31, 11.6): every channel of every source in the order of its number (9.3),
 * with group, source and state; a long list draws only the rows near the view.
 */
export function ChannelsTab() {
  const { t } = useTranslation();
  const channels = useQuery(liveChannelsQuery(ALL));
  const list = channels.data ?? [];

  const columns: DataColumn<LiveAdminChannel>[] = [
    {
      key: 'number',
      width: '5rem',
      header: t('admin.tv.channels.columns.number'),
      align: 'end',
      cell: (channel) => channel.number,
    },
    {
      key: 'name',
      header: t('admin.tv.channels.columns.name'),
      rowHeader: true,
      cell: (channel) => channel.name,
    },
    {
      key: 'group',
      width: '18%',
      header: t('admin.tv.channels.columns.group'),
      cell: (channel) => channel.group || '–',
    },
    {
      key: 'source',
      width: '18%',
      header: t('admin.tv.channels.columns.source'),
      cell: (channel) => channel.sourceName,
    },
    {
      key: 'state',
      width: '11rem',
      header: t('admin.tv.channels.columns.state'),
      cell: (channel) => {
        const shown = channelState(channel);
        return <Chip tone={shown.tone}>{t(`admin.tv.channels.states.${shown.key}`)}</Chip>;
      },
    },
  ];

  return (
    <div className={styles.tab}>
      {channels.isError && <Notice tone="danger" title={problemMessage(t, channels.error)} />}
      {channels.isPending ? (
        <Skeleton shape="block" />
      ) : list.length === 0 ? (
        !channels.isError && <Text tone="secondary">{t('admin.tv.channels.empty')}</Text>
      ) : (
        <>
          <Text tone="secondary">{t('admin.tv.channels.count', { count: list.length })}</Text>
          <DataTable
            caption={t('admin.tv.channels.caption')}
            columns={columns}
            rows={list}
            rowKey={(channel) => String(channel.id)}
            layout="fixed"
            virtual
          />
        </>
      )}
    </div>
  );
}
