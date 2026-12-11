import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useRef, useState, type FormEvent, type ReactNode, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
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
  afterDialogsClosed,
  afterRender,
  focusTitleIfLost,
  type DataColumn,
  type StatusMessage,
} from '@/ui/aria';
import styles from './LiveTv.module.css';
import {
  liveEpgQuery,
  liveSourcesQuery,
  liveTvKeys,
  refreshLiveEpg,
  setLiveChannelEpg,
  type LiveEpgCandidate,
  type LiveEpgSource,
  type LiveEpgSuggestion,
} from './queries';

/** After «Jetzt aktualisieren» the tab asks again this often, this long, for the new state. */
const WATCH_EVERY_MS = 5_000;
const WATCH_FOR_MS = 60_000;

/** The chip of the last fetch of a programme source. */
const fetchTone = {
  ok: 'success',
  unchanged: 'outline',
  refused: 'warning',
  failed: 'danger',
} as const satisfies Record<NonNullable<LiveEpgSource['lastFetch']>['result'], string>;

/** A decision on a suggestion: a candidate, or null for «Keine». */
interface Decision {
  suggestion: LiveEpgSuggestion;
  target: LiveEpgCandidate | null;
}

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
 * minute) and «Programmquelle hinzufügen» (the source dialog: an XMLTV address, or a list whose
 * reference the server follows). Below, the work list of the suggestions: each channel with the
 * best candidate and what runs there now, «Bestätigen», «Anderer …» (another candidate of the
 * server) and «Keine». The client suggests nothing itself; a mapping is what the server stores.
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
    refetchInterval: () => (Date.now() < watchUntil ? WATCH_EVERY_MS : false),
  });
  // The state of a source and its problem class come with the sources; without them the table
  // still stands.
  const sources = useQuery(liveSourcesQuery);
  const sourceById = new Map((sources.data ?? []).map((source) => [source.id, source]));
  const [other, setOther] = useState<LiveEpgSuggestion | null>(null);
  const worklist = useRef<HTMLDivElement>(null);

  const refresh = useMutation({
    mutationFn: refreshLiveEpg,
    onSuccess: async () => {
      onMessage(t('admin.tv.guide.refreshing'));
      setWatchUntil(Date.now() + WATCH_FOR_MS);
      await queryClient.invalidateQueries({ queryKey: liveTvKeys.all });
    },
  });

  const decide = useMutation({
    mutationFn: ({ suggestion, target }: Decision) =>
      setLiveChannelEpg(suggestion.channelId, target),
    onSuccess: async (_channel, { suggestion, target }) => {
      const place = (epg.data?.suggestions ?? []).findIndex(
        (entry) => entry.channelId === suggestion.channelId,
      );
      onMessage(
        target
          ? t('admin.tv.guide.mapped', { channel: suggestion.channelName, name: target.name })
          : t('admin.tv.guide.unmapped', { channel: suggestion.channelName }),
      );
      await queryClient.invalidateQueries({ queryKey: liveTvKeys.all });
      // The decided row leaves the work list, and its buttons with it: the focus goes to the
      // first button of the row now in its place (the next suggestion), else to the title.
      await afterDialogsClosed();
      await afterRender();
      const rows = worklist.current?.querySelectorAll('tbody tr');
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

  /** «Jetzt: Tagesschau, 20:00 – 20:15» of a candidate; «Keine Angabe» without one. */
  const evidence = (candidate: LiveEpgCandidate) =>
    candidate.now
      ? t('admin.tv.guide.running', {
          title: candidate.now.title,
          start: clock.format(new Date(candidate.now.start)),
          end: clock.format(new Date(candidate.now.end)),
        })
      : t('liveTv.noInfo');

  const sourceColumns: DataColumn<LiveEpgSource>[] = [
    { key: 'name', header: t('admin.tv.columns.name'), rowHeader: true, cell: (row) => row.name },
    {
      key: 'origin',
      width: '26%',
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
        return (
          <span className={styles.state}>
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
            {problem && <span className={styles.problem}>{t(`admin.tv.problems.${problem}`)}</span>}
          </span>
        );
      },
    },
  ];

  const suggestionColumns: DataColumn<LiveEpgSuggestion>[] = [
    {
      key: 'number',
      width: '5rem',
      align: 'end',
      header: t('admin.tv.channels.columns.number'),
      cell: (row) => row.number,
    },
    {
      key: 'channel',
      header: t('admin.tv.guide.columns.channel'),
      rowHeader: true,
      cell: (row) => row.channelName,
    },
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
                onPress={() => decide.mutate({ suggestion: row, target: best })}
              >
                {t('admin.tv.guide.confirm')}
              </AriaButton>
            )}
            {row.candidates.length > 1 && (
              <AriaButton
                variant="ghost"
                size="sm"
                aria-label={t('admin.tv.guide.otherLabel', { channel: row.channelName })}
                onPress={() => setOther(row)}
              >
                {t('admin.tv.guide.other')}
              </AriaButton>
            )}
            <AriaButton
              variant="ghost"
              size="sm"
              aria-label={t('admin.tv.guide.noneLabel', { channel: row.channelName })}
              isPending={pending === null}
              onPress={() => decide.mutate({ suggestion: row, target: null })}
            >
              {t('admin.tv.guide.none')}
            </AriaButton>
          </span>
        );
      },
    },
  ];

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

      {other && (
        <OtherDialog
          suggestion={other}
          evidence={evidence}
          pending={decide.isPending}
          onClose={() => setOther(null)}
          onPick={(target) => {
            decide.mutate({ suggestion: other, target });
            setOther(null);
          }}
        />
      )}
    </div>
  );
}

interface OtherDialogProps {
  suggestion: LiveEpgSuggestion;
  evidence: (candidate: LiveEpgCandidate) => string;
  pending: boolean;
  onClose: () => void;
  onPick: (target: LiveEpgCandidate) => void;
}

/** The key of a candidate among the radio buttons. */
const candidateKey = (candidate: LiveEpgCandidate) =>
  `${candidate.epgSourceId}:${candidate.epgChannelId}`;

/**
 * «Anderer …»: every candidate the server found for the channel, ordered by similarity, each with
 * what runs there now as the evidence (13.3 point 3).
 */
function OtherDialog({ suggestion, evidence, pending, onClose, onPick }: OtherDialogProps) {
  const { t } = useTranslation();
  const [choice, setChoice] = useState(() => {
    const second = suggestion.candidates[1] ?? suggestion.candidates[0];
    return second ? candidateKey(second) : '';
  });
  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const picked = suggestion.candidates.find((candidate) => candidateKey(candidate) === choice);
    if (picked) onPick(picked);
  };
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.tv.guide.otherTitle', { channel: suggestion.channelName })}
    >
      <Form className={styles.form} onSubmit={onSubmit}>
        <RadioGroup
          label={t('admin.tv.guide.candidates')}
          value={choice}
          onChange={setChoice}
          options={suggestion.candidates.map((candidate) => ({
            value: candidateKey(candidate),
            label: `${candidate.name} · ${evidence(candidate)}`,
          }))}
        />
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton type="submit" variant="primary" isPending={pending}>
            {t('admin.tv.guide.take')}
          </AriaButton>
        </div>
      </Form>
    </FormDialog>
  );
}
