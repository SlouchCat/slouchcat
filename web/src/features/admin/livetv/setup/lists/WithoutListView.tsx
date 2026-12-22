import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Notice, SelectField, Skeleton } from '@/ui';
import { AriaButton, SelectCheck } from '@/ui/aria';
import { TakeOutDialog } from '../../channels/TakeOutDialog';
import { listErrorText } from '../../listErrors';
import {
  LIVE_CHANNELS_PAGE,
  liveTvKeys,
  searchLiveAdminChannels,
  type LiveAdminChannel,
  type LiveSource,
} from '../../queries';
import { keyOf, type ListView, type RefKey } from '../setupState';
import type { ChannelInfo } from './channelInfo';
import styles from './Lists.module.css';
import { LogoPlate } from './LogoPlate';
import { PlaceGrid } from './PlaceGrid';

const VIRTUAL_FROM = 100;
const ROW_ESTIMATE = 58;

const refOfChannel = (channel: LiveAdminChannel) =>
  channel.entryId !== undefined ? { entryId: channel.entryId } : { channelId: channel.id };

/**
 * The channels in television without a list. The contract counts them (`withoutList`) but has no
 * filter for them, so the pages of all channels are read until that many are found; only when the
 * administrator opens the row.
 */
async function readWithoutList(count: number, signal: AbortSignal): Promise<LiveAdminChannel[]> {
  const found: LiveAdminChannel[] = [];
  for (let offset = 0; ; offset += LIVE_CHANNELS_PAGE) {
    const page = await searchLiveAdminChannels({ offset, limit: LIVE_CHANNELS_PAGE }, signal);
    found.push(...page.channels.filter((channel) => channel.groupIds.length === 0));
    if (found.length >= count || page.channels.length < LIVE_CHANNELS_PAGE) return found;
  }
}

interface WithoutListViewProps {
  count: number;
  /** Channels already put into a list here, not saved yet. */
  placed: ReadonlySet<RefKey>;
  views: readonly ListView[];
  sources: readonly LiveSource[];
  onPut: (listId: string, channels: readonly ChannelInfo[]) => void;
  /** Taken out of television, at once; the sentence for the status line. */
  onTakenOut: (count: number) => void;
}

/**
 * «Ohne Liste» (concept 34, 3.1): channels an earlier version left in television without a group.
 * They stay as they are until the administrator puts them into a list or takes them out.
 */
export function WithoutListView({
  count,
  placed,
  views,
  sources,
  onPut,
  onTakenOut,
}: WithoutListViewProps) {
  const { t } = useTranslation();
  const [chosen, setChosen] = useState<ReadonlySet<number>>(new Set());
  const [listId, setListId] = useState('');
  const [taking, setTaking] = useState(false);
  const query = useQuery({
    queryKey: [...liveTvKeys.all, 'channels', 'withoutList', count],
    queryFn: ({ signal }) => readWithoutList(count, signal),
  });

  if (query.isPending) return <Skeleton shape="block" />;
  if (query.isError) {
    return (
      <Notice
        tone="danger"
        actions={
          <AriaButton variant="secondary" size="sm" onPress={() => void query.refetch()}>
            {t('common.retry')}
          </AriaButton>
        }
      >
        {listErrorText(t, query.error)}
      </Notice>
    );
  }
  const channels = query.data.filter((channel) => !placed.has(keyOf(refOfChannel(channel))));
  if (channels.length === 0) {
    return <p className={styles.empty}>{t('admin.tv.lists.without.none')}</p>;
  }
  const marked = channels.filter((channel) => chosen.has(channel.id));
  const target = views.some((view) => view.id === listId) ? listId : (views[0]?.id ?? '');
  const toggle = (id: number, on: boolean) =>
    setChosen((now) => {
      const next = new Set(now);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  const several = sources.filter((source) => source.kind !== 'guide').length > 1;

  return (
    <div className={styles.order}>
      <p className={styles.hint}>{t('admin.tv.lists.without.help')}</p>
      <div className={styles.countLine}>
        <AriaButton
          variant="secondary"
          size="sm"
          onPress={() =>
            setChosen(
              marked.length === channels.length
                ? new Set()
                : new Set(channels.map((channel) => channel.id)),
            )
          }
        >
          {marked.length === channels.length
            ? t('admin.tv.lists.without.chooseNone')
            : t('admin.tv.lists.without.chooseAll', { count: channels.length })}
        </AriaButton>
        <span className={styles.hint} role="status">
          {t('admin.tv.lists.without.chosen', { count: marked.length })}
        </span>
      </div>
      <div className={styles.withoutActions}>
        {views.length > 0 && (
          <>
            <SelectField
              label={t('admin.tv.lists.without.target')}
              value={target}
              options={views.map((view) => ({ value: view.id, label: view.name }))}
              onChange={setListId}
            />
            <AriaButton
              variant="primary"
              isDisabled={marked.length === 0}
              onPress={() => {
                onPut(
                  target,
                  marked.map((channel) => ({
                    key: keyOf(refOfChannel(channel)),
                    name: channel.ownName ?? channel.name,
                    quality: '',
                    sourceId: channel.sourceId,
                    missing: channel.missingSince !== undefined,
                    hasLogo: channel.logo === 'ok',
                    off: !channel.enabled,
                  })),
                );
                setChosen(new Set());
              }}
            >
              {t('admin.tv.lists.without.put')}
            </AriaButton>
          </>
        )}
        <AriaButton
          variant="secondary"
          isDisabled={marked.length === 0}
          onPress={() => setTaking(true)}
        >
          {t('admin.tv.lists.without.takeOut')}
        </AriaButton>
      </div>
      <PlaceGrid
        label={t('admin.tv.lists.without.title')}
        count={channels.length}
        virtual={channels.length > VIRTUAL_FROM}
        className={styles.rows}
        estimate={ROW_ESTIMATE}
        ready={() => true}
        itemKey={(index) => String(channels[index]!.id)}
        oneStop
        renderItem={(index, stop) => {
          const channel = channels[index]!;
          const name = channel.ownName ?? channel.name;
          return (
            <div className={styles.row}>
              <SelectCheck
                label={t('admin.tv.lists.without.choose', { name })}
                isSelected={chosen.has(channel.id)}
                onChange={(on) => toggle(channel.id, on)}
                excludeFromTabOrder={!stop}
              />
              <LogoPlate
                channel={{ ref: refOfChannel(channel), hasLogo: channel.logo === 'ok' }}
                name={name}
              />
              <span className={styles.rowText}>
                <span className={styles.rowName}>{name}</span>
                {several && <span className={styles.tileDetail}>{channel.sourceName}</span>}
              </span>
            </div>
          );
        }}
      />
      {taking && (
        <TakeOutDialog
          target={{ body: { ids: marked.map((channel) => channel.id) }, count: marked.length }}
          sources={sources}
          onClose={() => setTaking(false)}
          onDone={(result) => {
            setTaking(false);
            setChosen(new Set());
            onTakenOut(result.updated);
          }}
        />
      )}
    </div>
  );
}
