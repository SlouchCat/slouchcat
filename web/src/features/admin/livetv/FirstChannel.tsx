import { useQuery } from '@tanstack/react-query';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { ButtonLink, Skeleton, Text } from '@/ui';
import { AriaButton, afterRender } from '@/ui/aria';
import styles from './LiveTv.module.css';
import { liveTvKeys, searchLiveAdminChannels, type LiveSource } from './queries';

/**
 * The first and the last number of the source's watchable channels and how many there are: one
 * channel each from `searchLiveAdminChannels` (on, by number), never the whole list.
 */
export const firstChannelQuery = (sourceId: number) => ({
  queryKey: [...liveTvKeys.all, 'sources', sourceId, 'first'],
  queryFn: async ({ signal }: { signal: AbortSignal }) => {
    const filter = { sourceIds: [sourceId], states: ['on' as const] };
    const first = await searchLiveAdminChannels(
      { filter, sort: 'number', offset: 0, limit: 1 },
      signal,
    );
    const channel = first.channels[0];
    if (!channel || first.matching <= 1) {
      return { first: channel, count: first.matching, last: channel?.number };
    }
    const last = await searchLiveAdminChannels(
      { filter, sort: 'number', offset: first.matching - 1, limit: 1 },
      signal,
    );
    return { first: channel, count: first.matching, last: last.channels[0]?.number };
  },
  staleTime: 0,
});

interface FirstChannelProps {
  /** The source just added with «Alles übernehmen». */
  source: LiveSource;
  onClose: () => void;
}

/**
 * The step after «Hinzufügen» of a small source (concept 31, 11.6 and 20.3.8, K31-F-53; mockup
 * «Quelle hinzufügen», done): how many channels are in the offer with their numbers, and one link
 * to the full screen of the first channel by number, which takes the focus, so the picture is the
 * fourth action (the fifth with a network grant). Whether it plays is the server's answer there
 * (rule 12). Without a watchable channel the step says so and offers only «Schliessen».
 */
export function FirstChannel({ source, onClose }: FirstChannelProps) {
  const { t } = useTranslation();
  const result = useQuery(firstChannelQuery(source.id));
  const link = useRef<HTMLAnchorElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const data = result.data;
  const ready = !result.isPending;
  const firstId = data?.first?.id;

  useEffect(() => {
    if (!ready) return;
    const unmounted = new AbortController();
    void afterRender(unmounted.signal).then(() => {
      if (!unmounted.signal.aborted) (link.current ?? closeRef.current)?.focus();
    });
    return () => unmounted.abort();
  }, [ready, firstId]);

  if (result.isPending) return <Skeleton shape="block" />;
  const first = data?.first;
  const count = data?.count ?? 0;
  const groups = source.offer?.chosenGroups ?? 0;
  // A list or a login brings groups; a single address brings its one channel.
  const isList = source.kind === 'list' || source.kind === 'xtream';
  return (
    <div className={styles.form}>
      {isList && (
        <>
          <Text>
            {t('admin.tv.sourceForm.done.head', {
              channels: t('admin.tv.sourceForm.done.channels', { count }),
              groups: t('admin.tv.sourceForm.done.groups', { count: groups }),
            })}{' '}
            {first &&
              (data?.last === undefined || data.last === first.number
                ? t('admin.tv.sourceForm.done.numberOne', { number: first.number })
                : t('admin.tv.sourceForm.done.numbers', { from: first.number, to: data.last }))}
          </Text>
          <Text tone="secondary">{t('admin.tv.sourceForm.done.body')}</Text>
        </>
      )}
      {first && (
        <Text tone={isList ? 'secondary' : undefined}>
          {t('admin.tv.first.body', { number: first.number, name: first.name })}
        </Text>
      )}
      <div className={styles.dialogActions}>
        <AriaButton ref={closeRef} variant="ghost" onPress={onClose}>
          {t('common.close')}
        </AriaButton>
        {first && (
          <ButtonLink ref={link} variant="primary" icon="play" href={paths.tvChannel(first.id)}>
            {t('admin.tv.first.play')}
          </ButtonLink>
        )}
      </div>
    </div>
  );
}
