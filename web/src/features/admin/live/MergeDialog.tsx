import { keepPreviousData, useMutation, useQueries, useQuery } from '@tanstack/react-query';
import { useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { imageUrl } from '@/api/client';
import { Notice, SelectField, Skeleton, StationLogo, Text } from '@/ui';
import {
  AriaButton,
  Form,
  FormDialog,
  RadioGroup,
  RankHint,
  RankSelect,
  StatusRegion,
  Switch,
  rankTo,
  useStatusMessage,
} from '@/ui/aria';
import { epgSummary } from './ChannelEpgPanel';
import { conflictViewers, liveProblem, siteText } from './format';
import { liveChannelQuery, mergeLiveChannels, previewLiveChannelMerge } from './queries';
import type { AdminLiveChannel, AdminLiveStream, LiveMergeRequest } from './types';
import styles from './Live.module.css';

/** The fields the channel that stays may take from another one (LA-07 step 2; EPG since stage 2). */
const TAKE_FIELDS = ['name', 'logo', 'number', 'epg', 'countryLanguageCategories'] as const;
type TakeField = (typeof TAKE_FIELDS)[number];

interface MergeDialogProps {
  /** The channels to merge, 2 to 20. */
  ids: readonly number[];
  /** The channel the suggestion keeps (LA-07); else the one with a number and most favourites. */
  keepId?: number;
  onClose: () => void;
  /** After the merge: the page reads anew and announces `message`. */
  onMerged: (message: string, kept: AdminLiveChannel) => Promise<void> | void;
}

/**
 * «Sender zusammenführen» (LA-07, 07 7.4, stage 1b) in four steps on one form: which channel stays,
 * what it takes over, the streams in their ranking and the summary of what follows, read from the
 * server (`previewLiveChannelMerge`) before anything changes. Only on this command, never by an
 * import. Viewers of the given up channels end within 5 seconds (B-9); the summary says how many,
 * and the merge sends that number as its confirmation.
 */
export function MergeDialog({ ids, keepId, onClose, onMerged }: MergeDialogProps) {
  const { t } = useTranslation();
  const results = useQueries({ queries: ids.map((id) => liveChannelQuery(id)) });
  const channels = results.map((result) => result.data);
  const failed = results.find((result) => result.isError)?.error;
  const ready = channels.every((channel): channel is AdminLiveChannel => channel !== undefined);
  return (
    <FormDialog
      isOpen
      size="wide"
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.live.merge.title')}
    >
      {failed ? (
        <div className={styles.stack}>
          <Notice tone="danger" title={liveProblem(t, failed)} />
          <span>
            <AriaButton onPress={onClose}>{t('common.cancel')}</AriaButton>
          </span>
        </div>
      ) : ready ? (
        <MergeForm channels={channels} keepId={keepId} onClose={onClose} onMerged={onMerged} />
      ) : (
        <Skeleton shape="block" />
      )}
    </FormDialog>
  );
}

/** The suggestion of LA-07 step 1: the channel with a number and the most favourites. */
function suggestedKeep(channels: readonly AdminLiveChannel[]): number {
  return [...channels].sort(
    (a, b) =>
      Number(b.number !== undefined) - Number(a.number !== undefined) ||
      (b.usage?.favorites ?? 0) - (a.usage?.favorites ?? 0),
  )[0]!.id;
}

/** The streams of the channel that stays first, then those of the others in their order. */
function defaultOrder(channels: readonly AdminLiveChannel[], keep: number): number[] {
  const ranked = (channel: AdminLiveChannel) =>
    [...channel.streams].sort((a, b) => a.rank - b.rank).map((stream) => stream.id);
  const kept = channels.find((channel) => channel.id === keep);
  return [
    ...(kept ? ranked(kept) : []),
    ...channels.filter((channel) => channel.id !== keep).flatMap(ranked),
  ];
}

function MergeForm({
  channels,
  keepId,
  onClose,
  onMerged,
}: {
  channels: readonly AdminLiveChannel[];
  keepId?: number;
  onClose: () => void;
  onMerged: MergeDialogProps['onMerged'];
}) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const hint = useId();
  const [keep, setKeep] = useState(() =>
    keepId !== undefined && channels.some((channel) => channel.id === keepId)
      ? keepId
      : suggestedKeep(channels),
  );
  const [take, setTake] = useState<Partial<Record<TakeField, number>>>({});
  const [unionGroups, setUnionGroups] = useState(true);
  const [order, setOrder] = useState(() => defaultOrder(channels, keep));

  const choose = (next: number) => {
    setKeep(next);
    // A new channel that stays takes its own values again and its streams lead.
    setTake({});
    setOrder(defaultOrder(channels, next));
  };
  const channelOf = (id: number) => channels.find((channel) => channel.id === id)!;
  const kept = channelOf(keep);
  const streamOf = new Map<number, { stream: AdminLiveStream; channel: AdminLiveChannel }>(
    channels.flatMap((channel) =>
      channel.streams.map((stream) => [stream.id, { stream, channel }] as const),
    ),
  );

  const request: LiveMergeRequest = {
    keepId: keep,
    mergeIds: channels.filter((channel) => channel.id !== keep).map((channel) => channel.id),
    take: Object.fromEntries(
      Object.entries(take).filter(([, id]) => id !== undefined && id !== keep),
    ),
    unionGroups,
    streamOrder: order,
  };
  const preview = useQuery({
    queryKey: ['admin', 'live', 'merge-preview', request] as const,
    queryFn: () => previewLiveChannelMerge(request),
    placeholderData: keepPreviousData,
    staleTime: 0,
  });
  const viewers = preview.data?.running.viewers ?? 0;
  const merge = useMutation({
    mutationFn: () => mergeLiveChannels(request, viewers),
    onSuccess: async (result) => {
      await onMerged(
        t('admin.live.merge.done', {
          name: result.name,
          count: result.streams.length,
          number: number.format(result.streams.length),
        }),
        result,
      );
      onClose();
    },
    // The number of viewers changed meanwhile: the summary reads anew and asks again.
    onError: (error) => {
      if (conflictViewers(error) !== undefined) void preview.refetch();
    },
  });

  const valueOf = (field: TakeField, channel: AdminLiveChannel): string => {
    switch (field) {
      case 'name':
        return channel.name;
      case 'logo':
        return t('admin.live.merge.logoOf', { name: channel.name });
      case 'number':
        return channel.number === undefined
          ? t('admin.live.merge.noNumber')
          : t('admin.live.editor.number', { number: channel.number });
      case 'epg':
        // «Programmdaten von»: the mapping the one that stays takes over (B-10 of stage 1b).
        return epgSummary(t, channel.epg);
      case 'countryLanguageCategories':
        return (
          [
            channel.country,
            channel.language,
            ...(channel.categories ?? []).map((category) => t(`admin.live.category.${category}`)),
          ]
            .filter(Boolean)
            .join(t('format.separator')) || '–'
        );
    }
  };
  // «von «Testkanal 1» · Nr. 1 · Kabel Beispiel»: two channels may have the same name.
  const optionOf = (channel: AdminLiveChannel) =>
    [
      t('admin.live.merge.from', { name: channel.name }),
      channel.number === undefined
        ? t('admin.live.merge.noNumber')
        : t('admin.live.editor.number', { number: channel.number }),
      channel.sourceName ?? channel.streams[0]?.sourceName,
    ]
      .filter(Boolean)
      .join(t('format.separator'));
  const favoritesOf = (channel: AdminLiveChannel) =>
    t('admin.live.editor.favorites', {
      count: channel.usage?.favorites ?? 0,
      number: number.format(channel.usage?.favorites ?? 0),
    });

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (preview.data && !preview.isFetching) merge.mutate();
  };

  return (
    <Form className={styles.stack} onSubmit={onSubmit}>
      {/* Step 1 is the radio group itself: its name is the step, read once (no legend too). */}
      <div className={`${styles.fieldset} ${styles.keepChoice}`}>
        <span className={styles.sectionTitle} aria-hidden="true">
          {t('admin.live.merge.step1')}
        </span>
        <RadioGroup
          label={t('admin.live.merge.step1')}
          hideLabel
          orientation="vertical"
          value={String(keep)}
          onChange={(value) => choose(Number(value))}
          options={channels.map((channel) => ({
            value: String(channel.id),
            label: [
              channel.name,
              channel.number === undefined
                ? t('admin.live.merge.noNumber')
                : t('admin.live.editor.number', { number: channel.number }),
              favoritesOf(channel),
              channel.sourceName ?? channel.streams[0]?.sourceName,
            ]
              .filter(Boolean)
              .join(t('format.separator')),
          }))}
        />
      </div>

      <fieldset className={styles.fieldset}>
        <legend className={styles.sectionTitle}>{t('admin.live.merge.step2')}</legend>
        <div className={styles.stack}>
          {TAKE_FIELDS.map((field) => {
            const from = take[field] ?? keep;
            const chosen = channelOf(from);
            return (
              <div key={field} className={styles.stack}>
                <SelectField
                  label={t(`admin.live.merge.field.${field}`)}
                  value={String(from)}
                  description={field === 'logo' ? undefined : valueOf(field, chosen)}
                  options={channels.map((channel) => ({
                    value: String(channel.id),
                    label: optionOf(channel),
                  }))}
                  onChange={(value) => setTake((was) => ({ ...was, [field]: Number(value) }))}
                />
                {field === 'logo' && (
                  // The logo itself, not words about it.
                  <span className={styles.nameCell}>
                    <StationLogo
                      name={chosen.name}
                      src={chosen.logo.hash ? imageUrl(chosen.logo) : undefined}
                      size="md"
                    />
                    <Text tone="secondary" variant="caption">
                      {valueOf(field, chosen)}
                    </Text>
                  </span>
                )}
              </div>
            );
          })}
          <Switch isSelected={unionGroups} onChange={setUnionGroups}>
            {t('admin.live.merge.unionGroups')}
          </Switch>
          <Text tone="secondary" variant="caption">
            {unionGroups
              ? t('admin.live.merge.unionGroupsOn')
              : t('admin.live.merge.unionGroupsOff', { name: kept.name })}
          </Text>
        </div>
      </fieldset>

      <fieldset className={styles.fieldset}>
        <legend className={styles.sectionTitle}>{t('admin.live.merge.step3')}</legend>
        <RankHint id={hint} />
        <ol className={styles.rows}>
          {order.map((streamId, index) => {
            const entry = streamOf.get(streamId);
            if (!entry) return null;
            const name = entry.stream.nameInSource ?? entry.stream.sourceName;
            return (
              <li key={streamId} className={styles.row}>
                <span className={styles.spread}>
                  <span className={styles.nameText}>
                    <span className={styles.rowTitle}>
                      {t('admin.live.editor.rank', {
                        rank: index + 1,
                        name: entry.stream.sourceName,
                      })}
                    </span>
                    <span className={styles.detail}>
                      {[
                        entry.stream.nameInSource,
                        siteText(t, entry.stream.site),
                        t('admin.live.merge.from', { name: entry.channel.name }),
                      ]
                        .filter(Boolean)
                        .join(t('format.separator'))}
                    </span>
                  </span>
                  <RankSelect
                    name={name}
                    position={index}
                    count={order.length}
                    describedBy={hint}
                    onChange={(to) => setOrder((was) => rankTo(was, index, to, 'move'))}
                  />
                </span>
              </li>
            );
          })}
        </ol>
      </fieldset>

      <section className={styles.summary} aria-labelledby={`${hint}-summary`}>
        <h3 id={`${hint}-summary`} className={styles.sectionTitle}>
          {t('admin.live.merge.step4')}
        </h3>
        {preview.isError ? (
          <Notice tone="danger" title={liveProblem(t, preview.error)} />
        ) : preview.data ? (
          <MergeSummary
            keptName={take.name !== undefined ? channelOf(take.name).name : kept.name}
            order={order}
            keep={keep}
            streamName={(id) => {
              const entry = streamOf.get(id);
              return entry ? (entry.stream.nameInSource ?? entry.stream.sourceName) : '';
            }}
            ownerOf={(id) => streamOf.get(id)?.channel.id}
            favoritesMoved={preview.data.favoritesMoved}
            duplicatesDropped={preview.data.duplicatesDropped}
            scheduledMoved={preview.data.scheduledMoved ?? 0}
            viewers={viewers}
          />
        ) : (
          <Skeleton shape="block" />
        )}
      </section>
      {merge.error && <Notice tone="danger" title={liveProblem(t, merge.error)} />}
      <span className={styles.footer}>
        <span />
        <span className={styles.actions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton
            type="submit"
            variant="primary"
            isPending={merge.isPending}
            isDisabled={!preview.data || preview.isError}
          >
            {t('admin.live.merge.action')}
          </AriaButton>
        </span>
      </span>
    </Form>
  );
}

/**
 * «SRF 1 bleibt. ‹SRF1 HD (Xtream)› wird zur Ersatzquelle 2. 4 Favoriten gehen auf SRF 1 über.»
 * (LA-07 step 4, 03 DR-14), with the viewers whose playback ends.
 */
function MergeSummary({
  keptName,
  order,
  keep,
  streamName,
  ownerOf,
  favoritesMoved,
  duplicatesDropped,
  scheduledMoved,
  viewers,
}: {
  keptName: string;
  order: readonly number[];
  keep: number;
  streamName: (id: number) => string;
  ownerOf: (id: number) => number | undefined;
  favoritesMoved: number;
  duplicatesDropped: number;
  /** Appointments of recordings that move to the channel that stays (stage 5, 08 3.8). */
  scheduledMoved: number;
  viewers: number;
}) {
  const { t, i18n } = useTranslation();
  const number = new Intl.NumberFormat(intlLocale(i18n.language));
  const moved = order
    .map((id, index) => ({ id, rank: index + 1 }))
    .filter((entry) => ownerOf(entry.id) !== keep);
  const sentences = [
    t('admin.live.merge.stays', { name: keptName }),
    ...moved.map((entry) =>
      entry.rank === 1
        ? t('admin.live.merge.becomesMain', { name: streamName(entry.id) })
        : t('admin.live.merge.becomesBackup', { name: streamName(entry.id), rank: entry.rank }),
    ),
    t('admin.live.merge.favoritesMoved', {
      count: favoritesMoved,
      number: number.format(favoritesMoved),
      name: keptName,
    }),
    ...(scheduledMoved > 0
      ? [
          t('admin.live.merge.scheduledMoved', {
            count: scheduledMoved,
            number: number.format(scheduledMoved),
            name: keptName,
          }),
        ]
      : []),
    ...(duplicatesDropped > 0
      ? [
          t('admin.live.merge.duplicatesDropped', {
            count: duplicatesDropped,
            number: number.format(duplicatesDropped),
          }),
        ]
      : []),
    ...(viewers > 0
      ? [t('admin.live.merge.viewers', { count: viewers, number: number.format(viewers) })]
      : []),
  ];
  // A change in steps 1 to 3 announces only the sentences of the summary that changed, not the
  // whole paragraph again.
  const [message, say] = useStatusMessage();
  const said = useRef<readonly string[]>([]);
  const key = sentences.join('\n');
  useEffect(() => {
    const now = key.split('\n');
    const changed = now.filter((sentence) => !said.current.includes(sentence));
    said.current = now;
    if (changed.length > 0) say(changed.join(' '));
  }, [key, say]);
  return (
    <div className={styles.stack}>
      <StatusRegion message={message} />
      <Text>{sentences.slice(0, viewers > 0 ? -1 : undefined).join(' ')}</Text>
      {viewers > 0 && (
        <Notice
          tone="warning"
          live={false}
          title={t('admin.live.merge.viewers', { count: viewers, number: number.format(viewers) })}
        />
      )}
    </div>
  );
}
