import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { formErrors } from '@/api/errors';
import { MatchSearchForm, type MatchSearchInput } from '@/features/shared/MatchSearchForm';
import { invalidateAfterChange } from '@/lib/queryRefresh';
import { Button, FactList, Notice, Text, useSpatialHold, VisuallyHidden } from '@/ui';
import { AriaButton, Choices, Form, FormDialog } from '@/ui/aria';
import {
  clearLiveRecordingMatch,
  liveKey,
  searchLiveRecordingMatch,
  setLiveRecordingMatch,
  type LiveRecording,
  type LiveRecordingMatchHit,
} from './queries';
import type { RecordOutcome } from './RecordDialog';
import { recordingEpisodeNumbers } from './recordingState';
import { recordingProblem } from './recordingText';
import styles from './Recordings.module.css';

/** The value of «Programmdaten behalten» among the hits. */
const KEEP = 'keep';
const keyOf = (hit: Pick<LiveRecordingMatchHit, 'media' | 'tmdbId'>) =>
  `${hit.media}-${hit.tmdbId}`;

interface MatchRecordingDialogProps {
  recording: LiveRecording;
  /** «E02 · Zwischenlandung» for an episode of a series, else the title. */
  name: string;
  /** An episode of a series: the sentence says it holds for this episode only (E-M6). */
  episode?: boolean;
  onClose: () => void;
  /** Saved: the dialog closes and the page says what happened. */
  onDone: (outcome: RecordOutcome) => void;
}

/**
 * «Metadaten korrigieren» (concept 32, 14.6, 10.5): what is assigned at the top, the search
 * prefilled with the title of the programme (the search part shared with the administration,
 * N-12), the hits as choices with title, year and kind and without images (the contract has
 * none), and «Programmdaten behalten», which removes an assignment. Without hits a sentence says
 * that the recording stays with its programme data. It holds for this recording, for a series for
 * this episode (E-M6). Opened only where the server allows it (`canEdit`, 9.2); loaded on demand,
 * it holds the page's arrow keys while open. The first search runs when it opens.
 */
export function MatchRecordingDialog({
  recording,
  name,
  episode = false,
  onClose,
  onDone,
}: MatchRecordingDialogProps) {
  const { t } = useTranslation();
  useSpatialHold(true);
  const queryClient = useQueryClient();
  const metadata = recording.metadata;
  const matched =
    metadata !== undefined &&
    metadata.match !== 'manual_none' &&
    metadata.media !== undefined &&
    metadata.tmdbId !== undefined;
  const current =
    matched && metadata.media && metadata.tmdbId
      ? keyOf({ media: metadata.media, tmdbId: metadata.tmdbId })
      : null;
  const startQuery = (recording.programme?.title ?? metadata?.title ?? '').trim();

  const kindWord = (media: 'movie' | 'show') => t(`liveTv.recordings.detail.media.${media}`);
  const describe = (hit: { year?: number; media: 'movie' | 'show' }) =>
    [...(hit.year ? [String(hit.year)] : []), kindWord(hit.media)].join(t('format.separator'));

  const [query, setQuery] = useState(startQuery);
  const search = useMutation({
    mutationFn: (input: MatchSearchInput) => searchLiveRecordingMatch(recording.id, input),
  });
  const initial = matched ? current : KEEP;
  const [chosen, setChosen] = useState<string | null>(initial);
  const [missing, setMissing] = useState(false);
  // The first search with the title, once (the contract needs two characters at least).
  const started = useRef(false);
  useEffect(() => {
    if (started.current || startQuery.length < 2) return;
    started.current = true;
    search.mutate({ query: startQuery });
  }, [search, startQuery]);

  const hits = search.data ?? [];
  // The choice as the list shows it: one of its hits or «Programmdaten behalten». A choice the
  // hits no longer have (another search) shows none and asks for one when saved (W-1).
  const shown = chosen === KEEP || hits.some((hit) => keyOf(hit) === chosen) ? chosen : null;

  const busy = useRef(false);
  const save = useMutation({
    mutationFn: async (
      value: string,
    ): Promise<'matched' | 'unmatched' | 'unchanged' | 'missing'> => {
      if (value === KEEP) {
        if (!matched) return 'unchanged';
        await clearLiveRecordingMatch(recording.id);
        return 'unmatched';
      }
      if (value === current) return 'unchanged';
      // A hit the list no longer has is never saved silently: the dialog asks for a choice.
      const hit = search.data?.find((entry) => keyOf(entry) === value);
      if (!hit) return 'missing';
      // Season and episode from one source (hint 6).
      const { season, episode: number } = recordingEpisodeNumbers(recording);
      const withEpisode = hit.media === 'show' && season !== undefined && number !== undefined;
      try {
        await setLiveRecordingMatch(recording.id, {
          media: hit.media,
          tmdbId: hit.tmdbId,
          ...(withEpisode ? { season, episode: number } : {}),
        });
      } catch (error) {
        // TMDB may not know the episode of the programme data: the series alone, once.
        const fields = isApiError(error, 422) ? formErrors(t, error).fields : {};
        if (!withEpisode || (!fields.season && !fields.episode)) throw error;
        await setLiveRecordingMatch(recording.id, { media: hit.media, tmdbId: hit.tmdbId });
      }
      return 'matched';
    },
    onSuccess: (result) => {
      if (result === 'missing') {
        setMissing(true);
        return;
      }
      if (result === 'unchanged') {
        onClose();
        return;
      }
      onDone({
        tone: 'info',
        text: t(
          result === 'matched'
            ? 'liveTv.recordings.match.done.matched'
            : 'liveTv.recordings.match.done.unmatched',
        ),
      });
      void invalidateAfterChange(queryClient, { queryKey: liveKey });
    },
    onSettled: () => {
      busy.current = false;
    },
  });

  const onSave = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (shown === null) {
      setMissing(true);
      return;
    }
    if (busy.current) return;
    busy.current = true;
    save.mutate(shown);
  };

  let assigned = t('liveTv.recordings.match.assignedNone');
  if (metadata?.match === 'manual_none') {
    assigned = t('liveTv.recordings.match.assignedRemoved');
  } else if (metadata?.title) {
    assigned = [
      metadata.title,
      ...(metadata.media
        ? [describe({ media: metadata.media, ...(metadata.year ? { year: metadata.year } : {}) })]
        : []),
    ].join(t('format.separator'));
  }

  const saveError = save.isError
    ? (formErrors(t, save.error).fields.tmdbId ?? recordingProblem(t, save.error, 'recording'))
    : null;

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('liveTv.recordings.match.title')}
    >
      <div className={styles.matchBody}>
        <FactList
          facts={[
            [t('liveTv.recordings.match.recording'), name],
            [t('liveTv.recordings.match.assigned'), assigned],
          ]}
        />
        <MatchSearchForm
          query={startQuery}
          queryLabel={t('liveTv.recordings.match.query')}
          searchLabel={t('liveTv.recordings.match.search')}
          searchingLabel={t('liveTv.recordings.match.searching')}
          searching={search.isPending}
          onSearch={(input) => {
            if (input.query.length < 2) return;
            // Another search: the choice starts over, as when the dialog opened (W-1).
            setChosen(initial);
            setQuery(input.query);
            setMissing(false);
            save.reset();
            search.mutate(input);
          }}
        />
        {search.isError && (
          <Notice tone="danger">{recordingProblem(t, search.error, 'recording')}</Notice>
        )}
        <Form className={styles.dialogForm} onSubmit={onSave}>
          <div aria-busy={search.isPending || undefined}>
            {search.isSuccess && hits.length === 0 && (
              <p className={styles.matchNone}>{t('liveTv.recordings.match.none', { query })}</p>
            )}
            <Choices
              legend={t('liveTv.recordings.match.hits')}
              name="hit"
              value={shown}
              onChange={(value) => {
                setChosen(value);
                setMissing(false);
                save.reset();
              }}
              choices={[
                ...hits.map((hit) => ({
                  value: keyOf(hit),
                  label: hit.title,
                  help: [
                    describe(hit),
                    ...(hit.originalTitle && hit.originalTitle !== hit.title
                      ? [hit.originalTitle]
                      : []),
                  ].join(t('format.separator')),
                })),
                {
                  value: KEEP,
                  label: t('liveTv.recordings.match.keep'),
                  help: t(
                    matched
                      ? 'liveTv.recordings.match.keepRemoves'
                      : 'liveTv.recordings.match.keepNone',
                  ),
                },
              ]}
              {...(missing ? { errorMessage: t('liveTv.recordings.match.required') } : {})}
              {...(search.isPending ? { busy: t('liveTv.recordings.match.searching') } : {})}
            />
          </div>
          {saveError && <Notice tone="danger">{saveError}</Notice>}
          <Text tone="secondary" variant="caption">
            {t(
              episode
                ? 'liveTv.recordings.match.scopeEpisode'
                : 'liveTv.recordings.match.scopeRecording',
            )}
          </Text>
          <div className={styles.dialogActions}>
            <AriaButton variant="ghost" onPress={onClose}>
              {t('common.cancel')}
            </AriaButton>
            {/* The waiting state said politely, as the focused button's new label is not (H-h of the
                review of the correction round); empty it says nothing. */}
            <VisuallyHidden role="status">
              {save.isPending ? t('liveTv.recordings.match.saving') : null}
            </VisuallyHidden>
            {/* Its own waiting state, not react-aria's `isPending`: that one announces the button by
                `aria-labelledby` and leaves a nameless `role="img"` behind when the dialog closes
                with the button (axe `role-img-alt`, W-7). The label says it is on its way. */}
            <Button
              type={save.isPending ? 'button' : 'submit'}
              variant="primary"
              icon="check"
              isWaiting={save.isPending}
              aria-busy={save.isPending || undefined}
            >
              {save.isPending
                ? t('liveTv.recordings.match.saving')
                : t('liveTv.recordings.match.save')}
            </Button>
          </div>
        </Form>
      </div>
    </FormDialog>
  );
}
