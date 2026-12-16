import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState, type FormEvent, type ReactNode, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import { Chip, Notice, Skeleton, Text } from '@/ui';
import {
  AriaButton,
  BandPanel,
  DataTable,
  Form,
  FormDialog,
  RadioGroup,
  StatusStrip,
  TextField,
  afterDialogsClosed,
  afterRender,
  focusTitleIfLost,
  type DataColumn,
  type StatusMessage,
} from '@/ui/aria';
import styles from './LiveTv.module.css';
import {
  EPG_SEARCH_MIN,
  liveChannelsQuery,
  liveEpgQuery,
  liveEpgSearchQuery,
  liveSourcesQuery,
  invalidateLiveTv,
  refreshLiveEpg,
  refreshLiveEpgSource,
  setLiveChannelEpg,
  type LiveAdminChannel,
  type LiveEpgCandidate,
  type LiveEpgChannelHit,
  type LiveEpgSource,
  type LiveEpgSuggestion,
} from './queries';

/**
 * After «Jetzt aktualisieren» the tab asks again this often, this long, for the new state; and
 * this often while a load of a source waits or runs (`LiveEpgSource.load`).
 */
const WATCH_EVERY_MS = 5_000;
const WATCH_FOR_MS = 60_000;

/** Whether a load that covers this programme source waits or runs. */
const isLoading = (source: LiveEpgSource) => source.load !== undefined;

/**
 * A load of one source refused because the source is gone (404) or is no programme source
 * (422 `validation_failed`, `sourceId`): removed or changed since the list was read.
 */
const isGone = (error: unknown) =>
  isApiError(error) && (error.code === 'not_found' || error.code === 'validation_failed');

/** The chip of the last fetch of a programme source. */
const fetchTone = {
  ok: 'success',
  unchanged: 'outline',
  refused: 'warning',
  failed: 'danger',
} as const satisfies Record<NonNullable<LiveEpgSource['lastFetch']>['result'], string>;

/** Typing in the search of «Anderer …» waits this long before the server is asked. */
const SEARCH_DELAY_MS = 300;

/** A channel of the programme data to map to: a candidate or a hit of the search. */
type Target = Pick<LiveEpgCandidate, 'epgSourceId' | 'epgChannelId' | 'name'>;

/**
 * A decision on a channel: a target, or null for «Keine». A suggestion stands in the work list; a
 * channel without programme data in the list below it (`unmapped`) has no candidates.
 */
interface Decision {
  suggestion: LiveEpgSuggestion;
  target: Target | null;
  list: 'suggestions' | 'unmapped';
}

/** A channel without programme data as a suggestion without candidates, for the same dialog. */
const asSuggestion = (channel: LiveAdminChannel): LiveEpgSuggestion => ({
  channelId: channel.id,
  channelName: channel.name,
  number: channel.number,
  candidates: [],
});

interface GuideTabProps {
  /** The page's h1: it takes the focus when its control went (a decided suggestion, ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
  /** «Programmquelle hinzufügen»: the page's dialog of a new source (address or list file). */
  onAdd: () => void;
  /** The page's status line. */
  onMessage: (text: ReactNode, tone?: StatusMessage['tone']) => void;
}

/**
 * «Programmdaten» (concept 31, 11.6 and 13): the counts of the mappings («248 automatisch, 31
 * Vorschläge, 33 ohne»), the programme sources with their last fetch and state as the server
 * reports them, «Jetzt aktualisieren» (the server loads every source; the tab asks again for a
 * minute), «Aktualisieren» per source (the server loads that one; «Wartet» and «Wird geladen»
 * show its load, and the tab asks again while one waits or runs) and «Programmquelle
 * hinzufügen» (the source dialog: an XMLTV address, or a list whose reference the server
 * follows). Below, the work list of the suggestions: each channel with the
 * best candidate and what runs there now, «Bestätigen», «Anderer …» (another candidate of the
 * server, or any channel of the programme data found by the search) and «Keine». Below it the
 * channels without programme data and without a suggestion, each with «Zuordnen …» (the same
 * dialog, the search alone). A failed load names its class (13.2). The client suggests nothing
 * itself; a mapping is what the server stores.
 */
export function GuideTab({ titleRef, onAdd, onMessage }: GuideTabProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const count = new Intl.NumberFormat(locale);
  const moment = new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' });
  const clock = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' });
  const queryClient = useQueryClient();
  const [watchUntil, setWatchUntil] = useState(0);
  const epg = useQuery({
    ...liveEpgQuery,
    refetchInterval: (query) =>
      Date.now() < watchUntil || query.state.data?.sources.some(isLoading) ? WATCH_EVERY_MS : false,
  });
  // A load that ended brings new channels and programmes: the counts, the suggestions and the
  // channels without programme data are asked again, as after «Jetzt aktualisieren».
  const loading = useRef<ReadonlySet<number>>(new Set());
  useEffect(() => {
    if (!epg.data) return;
    const now = new Set(epg.data.sources.filter(isLoading).map((source) => source.id));
    const ended = [...loading.current].some((id) => !now.has(id));
    loading.current = now;
    if (ended) void invalidateLiveTv(queryClient);
  }, [epg.data, queryClient]);
  // The state of a source and its problem class come with the sources; without them the table
  // still stands.
  const sources = useQuery(liveSourcesQuery);
  const sourceById = new Map((sources.data ?? []).map((source) => [source.id, source]));
  // The channels without programme data; those with a suggestion stand in the work list.
  const none = useQuery(liveChannelsQuery({ filter: 'no_guide' }));
  const [other, setOther] = useState<{
    suggestion: LiveEpgSuggestion;
    list: Decision['list'];
  } | null>(null);
  // Ends the focus waits with the component, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);
  const worklist = useRef<HTMLDivElement>(null);
  const unmappedList = useRef<HTMLDivElement>(null);

  const refresh = useMutation({
    mutationFn: refreshLiveEpg,
    onSuccess: async () => {
      onMessage(t('admin.tv.guide.refreshing'));
      setWatchUntil(Date.now() + WATCH_FOR_MS);
      await invalidateLiveTv(queryClient);
    },
  });

  const refreshOne = useMutation({
    mutationFn: (source: LiveEpgSource) => refreshLiveEpgSource(source.id),
    onSuccess: async (_started, source) => {
      onMessage(t('admin.tv.guide.refreshingOne', { name: source.name }));
      await invalidateLiveTv(queryClient);
    },
    // A source removed or changed meanwhile: the list shows what the server has now.
    onError: (error) => {
      if (isGone(error)) void invalidateLiveTv(queryClient);
    },
  });
  const refreshOneFailure = refreshOne.error
    ? isGone(refreshOne.error)
      ? t('admin.tv.guide.refreshOneGone', { name: refreshOne.variables?.name ?? '' })
      : problemMessage(t, refreshOne.error)
    : null;

  const decide = useMutation({
    mutationFn: ({ suggestion, target }: Decision) =>
      setLiveChannelEpg(suggestion.channelId, target),
    onSuccess: async (_channel, { suggestion, target, list }) => {
      const rowsBefore = list === 'suggestions' ? (epg.data?.suggestions ?? []) : unmapped;
      const place = rowsBefore.findIndex((entry) => entry.channelId === suggestion.channelId);
      onMessage(
        target
          ? t('admin.tv.guide.mapped', { channel: suggestion.channelName, name: target.name })
          : t('admin.tv.guide.unmapped', { channel: suggestion.channelName }),
      );
      await invalidateLiveTv(queryClient);
      // The decided row leaves its list, and its buttons with it: the focus goes to the first
      // button of the row now in its place (the next channel), else to the title.
      const signal = unmounted.current?.signal;
      await afterDialogsClosed(signal);
      await afterRender(signal);
      if (signal?.aborted) return;
      const container = list === 'suggestions' ? worklist.current : unmappedList.current;
      const rows = container?.querySelectorAll('tbody tr');
      const next = rows && rows.length > 0 ? rows[Math.min(place, rows.length - 1)] : undefined;
      const button = next?.querySelector('button');
      if (button) button.focus();
      else focusTitleIfLost(titleRef);
    },
  });
  /** The decision under way for this suggestion: the target, null for «Keine», or undefined. */
  const deciding = (suggestion: LiveEpgSuggestion) =>
    decide.isPending && decide.variables.suggestion.channelId === suggestion.channelId
      ? decide.variables.target
      : undefined;

  /** «Jetzt: Tagesschau, 20:00 – 20:15» of a candidate or a hit; «Keine Angabe» without one. */
  const evidence = (candidate: Pick<LiveEpgCandidate, 'now'>) =>
    candidate.now
      ? t('admin.tv.guide.running', {
          title: candidate.now.title,
          start: clock.format(new Date(candidate.now.start)),
          end: clock.format(new Date(candidate.now.end)),
        })
      : t('liveTv.noInfo');

  // Every column has a length: on a narrow screen the table scrolls sideways in its frame
  // instead of squeezing the name to a letter per line (DataTable, `layout="fixed"`).
  const sourceColumns: DataColumn<LiveEpgSource>[] = [
    {
      key: 'name',
      width: '12rem',
      header: t('admin.tv.columns.name'),
      rowHeader: true,
      cell: (row) => row.name,
    },
    {
      key: 'origin',
      width: '14rem',
      header: t('admin.tv.guide.columns.origin'),
      cell: (row) => {
        const parent = row.derivedFrom !== undefined ? sourceById.get(row.derivedFrom) : undefined;
        if (row.derivedFrom !== undefined) {
          return (
            <span className={styles.problem}>
              {t('admin.tv.guide.derived', { name: parent?.name ?? '' })}
            </span>
          );
        }
        const origin = sourceById.get(row.id)?.origin;
        return origin ? <span className={styles.origin}>{origin}</span> : null;
      },
    },
    {
      key: 'channels',
      width: '6rem',
      align: 'end',
      header: t('admin.tv.guide.columns.channels'),
      cell: (row) => count.format(row.channels),
    },
    {
      key: 'programmes',
      width: '7rem',
      align: 'end',
      header: t('admin.tv.guide.columns.programmes'),
      cell: (row) => count.format(row.programmes),
    },
    {
      key: 'fetch',
      width: '14rem',
      header: t('admin.tv.guide.columns.fetch'),
      cell: (row) => {
        const problem = sourceById.get(row.id)?.problem;
        // Why the last load failed (13.2); absent after a restart until the next load.
        const failure = row.lastFetch?.result === 'failed' ? row.lastFetch.problem : undefined;
        return (
          <span className={styles.state}>
            {row.load && <Chip tone="info">{t(`admin.tv.guide.load.${row.load}`)}</Chip>}
            {row.lastFetch ? (
              <>
                <Chip tone={fetchTone[row.lastFetch.result]}>
                  {t(`admin.tv.guide.fetch.${row.lastFetch.result}`)}
                </Chip>
                <span className={styles.problem}>{moment.format(new Date(row.lastFetch.at))}</span>
              </>
            ) : (
              <span className={styles.problem}>{t('admin.tv.guide.fetch.never')}</span>
            )}
            {failure && (
              <span className={styles.problem}>{t(`admin.tv.guide.problems.${failure}`)}</span>
            )}
            {problem && <span className={styles.problem}>{t(`admin.tv.problems.${problem}`)}</span>}
          </span>
        );
      },
    },
    {
      key: 'actions',
      width: '8rem',
      header: t('admin.tv.columns.actions'),
      hideHeader: true,
      align: 'end',
      // While a load of this source waits or runs, the button keeps its place and the focus but
      // takes no press (the server would queue nothing anyway).
      cell: (row) => (
        <AriaButton
          variant="ghost"
          size="sm"
          aria-label={t('admin.tv.guide.refreshOneLabel', { name: row.name })}
          isPending={
            row.load !== undefined || (refreshOne.isPending && refreshOne.variables.id === row.id)
          }
          onPress={() => refreshOne.mutate(row)}
        >
          {t('admin.tv.guide.refreshOne')}
        </AriaButton>
      ),
    },
  ];

  const numberColumn: DataColumn<LiveEpgSuggestion> = {
    key: 'number',
    width: '5rem',
    align: 'end',
    header: t('admin.tv.channels.columns.number'),
    cell: (row) => row.number,
  };
  const channelColumn: DataColumn<LiveEpgSuggestion> = {
    key: 'channel',
    header: t('admin.tv.guide.columns.channel'),
    rowHeader: true,
    cell: (row) => row.channelName,
  };
  const suggestionColumns: DataColumn<LiveEpgSuggestion>[] = [
    numberColumn,
    channelColumn,
    {
      key: 'candidate',
      width: '34%',
      header: t('admin.tv.guide.columns.candidate'),
      cell: (row) => {
        const best = row.candidates[0];
        if (!best) return null;
        return (
          <span className={styles.kindCell}>
            <span>{best.name}</span>
            <span className={styles.problem}>{evidence(best)}</span>
          </span>
        );
      },
    },
    {
      key: 'actions',
      width: '22rem',
      header: t('admin.tv.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (row) => {
        const best = row.candidates[0];
        const pending = deciding(row);
        return (
          <span className={styles.actions}>
            {best && (
              <AriaButton
                variant="ghost"
                size="sm"
                aria-label={t('admin.tv.guide.confirmLabel', {
                  channel: row.channelName,
                  name: best.name,
                })}
                isPending={pending !== undefined && pending !== null}
                onPress={() =>
                  decide.mutate({ suggestion: row, target: best, list: 'suggestions' })
                }
              >
                {t('admin.tv.guide.confirm')}
              </AriaButton>
            )}
            <AriaButton
              variant="ghost"
              size="sm"
              aria-label={t('admin.tv.guide.otherLabel', { channel: row.channelName })}
              onPress={() => setOther({ suggestion: row, list: 'suggestions' })}
            >
              {t('admin.tv.guide.other')}
            </AriaButton>
            <AriaButton
              variant="ghost"
              size="sm"
              aria-label={t('admin.tv.guide.noneLabel', { channel: row.channelName })}
              isPending={pending === null}
              onPress={() => decide.mutate({ suggestion: row, target: null, list: 'suggestions' })}
            >
              {t('admin.tv.guide.none')}
            </AriaButton>
          </span>
        );
      },
    },
  ];

  const unmappedColumns: DataColumn<LiveEpgSuggestion>[] = [
    numberColumn,
    channelColumn,
    {
      key: 'actions',
      width: '10rem',
      header: t('admin.tv.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (row) => (
        <AriaButton
          variant="ghost"
          size="sm"
          aria-label={t('admin.tv.guide.assignLabel', { channel: row.channelName })}
          isPending={deciding(row) !== undefined}
          onPress={() => setOther({ suggestion: row, list: 'unmapped' })}
        >
          {t('admin.tv.guide.assign')}
        </AriaButton>
      ),
    },
  ];
  const suggested = new Set((epg.data?.suggestions ?? []).map((entry) => entry.channelId));
  const unmapped = (none.data ?? [])
    .filter((channel) => !suggested.has(channel.id))
    .map(asSuggestion);

  if (epg.isPending) return <Skeleton shape="block" />;
  if (epg.isError) return <Notice tone="danger" title={problemMessage(t, epg.error)} />;
  const { counts, suggestions } = epg.data;
  const guides = epg.data.sources;

  return (
    <div className={styles.tab}>
      <StatusStrip
        label={t('admin.tv.guide.counts')}
        heading
        tiles={[
          {
            key: 'automatic',
            label: t('admin.tv.guide.automatic'),
            value: count.format(counts.automatic),
          },
          { key: 'manual', label: t('admin.tv.guide.manual'), value: count.format(counts.manual) },
          {
            key: 'suggested',
            label: t('admin.tv.guide.suggested'),
            value: count.format(counts.suggested),
            tone: counts.suggested > 0 ? 'warning' : 'neutral',
          },
          { key: 'none', label: t('admin.tv.guide.without'), value: count.format(counts.none) },
          {
            key: 'stale',
            label: t('admin.tv.guide.stale'),
            value: count.format(counts.stale),
            tone: counts.stale > 0 ? 'warning' : 'neutral',
          },
        ]}
      />
      {refresh.error && <Notice tone="danger">{problemMessage(t, refresh.error)}</Notice>}
      {refreshOneFailure && <Notice tone="danger">{refreshOneFailure}</Notice>}
      {decide.error && <Notice tone="danger">{problemMessage(t, decide.error)}</Notice>}

      <BandPanel title={t('admin.tv.guide.sources')} icon="list">
        <div className={styles.toolbar}>
          <AriaButton
            icon="refresh"
            isPending={refresh.isPending}
            isDisabled={guides.length === 0}
            onPress={() => refresh.mutate()}
          >
            {t('admin.tv.guide.refresh')}
          </AriaButton>
          <AriaButton icon="plus" onPress={onAdd}>
            {t('admin.tv.guide.add')}
          </AriaButton>
        </div>
        {guides.length === 0 ? (
          <Text tone="secondary">{t('admin.tv.guide.noSources')}</Text>
        ) : (
          <DataTable
            caption={t('admin.tv.guide.sources')}
            columns={sourceColumns}
            rows={guides}
            rowKey={(row) => String(row.id)}
            layout="fixed"
          />
        )}
      </BandPanel>

      <BandPanel title={t('admin.tv.guide.suggestions')} icon="check">
        {suggestions.length === 0 ? (
          <Text tone="secondary">{t('admin.tv.guide.noSuggestions')}</Text>
        ) : (
          <>
            <Text tone="secondary">{t('admin.tv.guide.suggestionsHelp')}</Text>
            <div ref={worklist}>
              <DataTable
                caption={t('admin.tv.guide.suggestions')}
                columns={suggestionColumns}
                rows={suggestions}
                rowKey={(row) => String(row.channelId)}
                layout="fixed"
              />
            </div>
          </>
        )}
      </BandPanel>

      <BandPanel title={t('admin.tv.guide.unmappedTitle')} icon="list">
        {none.isError && <Notice tone="danger" title={problemMessage(t, none.error)} />}
        {none.isPending ? (
          <Skeleton shape="block" />
        ) : unmapped.length === 0 ? (
          !none.isError && <Text tone="secondary">{t('admin.tv.guide.noUnmapped')}</Text>
        ) : (
          <>
            <Text tone="secondary">{t('admin.tv.guide.unmappedHelp')}</Text>
            <div ref={unmappedList}>
              <DataTable
                caption={t('admin.tv.guide.unmappedTitle')}
                columns={unmappedColumns}
                rows={unmapped}
                rowKey={(row) => String(row.channelId)}
                layout="fixed"
                virtual
              />
            </div>
          </>
        )}
      </BandPanel>

      {other && (
        <OtherDialog
          suggestion={other.suggestion}
          evidence={evidence}
          pending={decide.isPending}
          onClose={() => setOther(null)}
          onPick={(target) => {
            decide.mutate({ suggestion: other.suggestion, target, list: other.list });
            setOther(null);
          }}
        />
      )}
    </div>
  );
}

interface OtherDialogProps {
  suggestion: LiveEpgSuggestion;
  evidence: (candidate: Pick<LiveEpgCandidate, 'now'>) => string;
  pending: boolean;
  onClose: () => void;
  onPick: (target: Target) => void;
}

/** The key of a channel of the programme data among the radio buttons. */
const targetKey = (sourceId: number, channelId: string) => `${sourceId}:${channelId}`;
const candidateKey = (candidate: LiveEpgCandidate) =>
  targetKey(candidate.epgSourceId, candidate.epgChannelId);
const hitKey = (hit: LiveEpgChannelHit) => targetKey(hit.sourceId, hit.id);

/**
 * «Anderer …» and «Zuordnen …»: the candidates the server found for the channel, ordered by
 * similarity, and a search over every channel of the programme data (`searchLiveEpgChannels`,
 * from two characters on); each with what runs there now as the evidence (13.3 point 3). One
 * choice across both lists; «Übernehmen» stores it.
 */
function OtherDialog({ suggestion, evidence, pending, onClose, onPick }: OtherDialogProps) {
  const { t } = useTranslation();
  const [choice, setChoice] = useState(() => {
    const second = suggestion.candidates[1] ?? suggestion.candidates[0];
    return second ? candidateKey(second) : '';
  });
  const [text, setText] = useState('');
  const [q, setQ] = useState('');
  useEffect(() => {
    const timer = window.setTimeout(() => setQ(text.trim()), SEARCH_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, [text]);
  const search = useQuery(liveEpgSearchQuery(q));
  const searched = q.length >= EPG_SEARCH_MIN;
  const hits = searched ? (search.data ?? []) : [];

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const candidate = suggestion.candidates.find((entry) => candidateKey(entry) === choice);
    if (candidate) {
      onPick(candidate);
      return;
    }
    const hit = hits.find((entry) => hitKey(entry) === choice);
    if (hit) onPick({ epgSourceId: hit.sourceId, epgChannelId: hit.id, name: hit.name });
  };

  // The choice is one radio of one of the two groups; the other has none checked (and so a Tab
  // stop on its first radio).
  const inCandidates = suggestion.candidates.some((entry) => candidateKey(entry) === choice);
  const inHits = hits.some((entry) => hitKey(entry) === choice);

  let found: string | null = null;
  if (searched && search.isFetching && !search.data) found = t('admin.tv.guide.searching');
  else if (searched && search.isSuccess) {
    found =
      hits.length === 0
        ? t('admin.tv.guide.noHits')
        : t('admin.tv.guide.hitCount', { count: hits.length });
  }

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.tv.guide.otherTitle', { channel: suggestion.channelName })}
    >
      <Form className={styles.form} onSubmit={onSubmit}>
        {suggestion.candidates.length > 0 && (
          <RadioGroup
            label={t('admin.tv.guide.candidates')}
            value={inCandidates ? choice : null}
            onChange={setChoice}
            options={suggestion.candidates.map((candidate) => ({
              value: candidateKey(candidate),
              label: `${candidate.name} · ${evidence(candidate)}`,
            }))}
          />
        )}
        <TextField
          label={t('admin.tv.guide.searchLabel')}
          description={t('admin.tv.guide.searchHelp')}
          value={text}
          onChange={setText}
          autoComplete="off"
          spellCheck="false"
          maxLength={100}
        />
        <p className={styles.problem} aria-live="polite">
          {found}
        </p>
        {search.isError && searched && (
          <Notice tone="danger">{problemMessage(t, search.error)}</Notice>
        )}
        {hits.length > 0 && (
          <RadioGroup
            label={t('admin.tv.guide.hits')}
            orientation="vertical"
            value={inHits ? choice : null}
            onChange={setChoice}
            options={hits.map((hit) => ({
              value: hitKey(hit),
              label: t('admin.tv.guide.hit', {
                name: hit.name,
                source: hit.sourceName,
                evidence: evidence(hit),
              }),
            }))}
          />
        )}
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton type="submit" variant="primary" isPending={pending} isDisabled={!choice}>
            {t('admin.tv.guide.take')}
          </AriaButton>
        </div>
      </Form>
    </FormDialog>
  );
}
