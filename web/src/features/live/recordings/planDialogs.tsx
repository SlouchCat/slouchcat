import { keepPreviousData, useQuery } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useCallback, useDeferredValue, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api, isApiError, request } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import { Notice, SelectField, useSpatialHold } from '@/ui';
import { AriaButton, FormDialog, StatusRegion, TextField, useStatusMessage } from '@/ui/aria';
import { liveChannelListQuery } from '../queries';
import { clockOf, localDay, MINUTE, timeOfDay, atTime, addDays } from '../time';
import {
  recordingKeys,
  useCreateRecording,
  useUpdateRecording,
  type LiveRecordingBrief,
  type LiveRecordingCreate,
  type LiveRecordingPreview,
  type LiveRetention,
} from './api';
import { gb, shortDate } from './format';
import { RetentionField, retentionOf } from './retention';
import { WarningNotices } from './WarningNotices';
import styles from '../Live.module.css';

// LD-01 «Aufnahme planen» (concept 28, 14 section 5.1) for a programme of the guide and LD-03
// «Manuelle Aufnahme» (5.3, only «einmal» in stage 5) for a time by hand. Planning and changing
// happen in the same dialog: «Aufnahme planen» or «Aufnahme ändern», in the change mode with the
// danger link «Aufnahme abbrechen» (LD-06). Before saving the dialog asks the server for the times,
// the expected size and the warnings (`previewLiveRecording`, LD-07); warnings never stop the
// planning. «Standard» keeps the pre- and post-roll of the administration at this moment (11 1).
// The series (LD-02) and repeating recordings come with stage 6.

/** The pre-roll choices in minutes (LD-01). */
const PRE = [0, 1, 2, 5, 10, 15, 30] as const;
/** The post-roll choices in minutes (LD-01). */
const POST = [0, 5, 10, 15, 30, 60] as const;
const DEFAULT = 'default';

/** What a programme of the guide brings to LD-01. */
export interface PlanProgramme {
  ref: string;
  title: string;
  subtitle?: string;
  channelName: string;
  start: number;
  stop?: number;
}

/** The text of a refusal of the server, by its code. */
function refusal(t: TFunction, error: unknown): string {
  if (isApiError(error)) {
    switch (error.code) {
      case 'live_programme_past':
        return t('live.recordings.plan.past');
      case 'live_no_epg':
        return t('live.recordings.plan.noEpg');
      case 'live_conflict':
        return t('live.recordings.plan.changed');
      case 'live_quota_full':
        return t('live.recordings.plan.quotaFull');
      case 'live_storage_full':
      case 'live_storage_unavailable':
        return t('live.recordings.plan.storage');
      default:
        break;
    }
  }
  return problemMessage(t, error);
}

/** The preview of a planned recording; it stores nothing (`previewLiveRecording`). */
function usePreview(body: LiveRecordingCreate | null) {
  const deferred = useDeferredValue(body);
  return useQuery({
    queryKey: [...recordingKeys.all, 'preview', deferred] as const,
    queryFn: ({ signal }): Promise<LiveRecordingPreview> =>
      request(api.POST('/live/recordings/preview', { body: deferred!, signal })),
    enabled: deferred !== null,
    placeholderData: keepPreviousData,
    retry: false,
    staleTime: 30_000,
  });
}

/** «Standard (2 Min.)» and the minutes. */
function minuteOptions(
  t: TFunction,
  values: readonly number[],
  standard: number | undefined,
): { value: string; label: string }[] {
  return [
    ...(standard === undefined
      ? []
      : [{ value: DEFAULT, label: t('live.recordings.plan.standard', { minutes: standard }) }]),
    ...values.map((minutes) => ({
      value: String(minutes),
      label: t('live.recordings.plan.minutes', { count: minutes }),
    })),
  ];
}

/** Keeps a stored value that is not one of the choices (set elsewhere) choosable. */
const withValue = (values: readonly number[], value: number | undefined) =>
  value === undefined || values.includes(value) ? values : [...values, value].sort((a, b) => a - b);

/** «Aufnahme von 20:13 bis 21:55 · etwa 6,4 GB». */
function Summary({ from, to, bytes }: { from: number; to: number; bytes: number | undefined }) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const range = t('live.recordings.plan.summary', {
    from: clockOf(from, language),
    to: clockOf(to, language),
  });
  return (
    <p aria-live="polite">
      {bytes === undefined
        ? t('live.recordings.plan.summaryUnknown', { range })
        : t('live.recordings.plan.summarySize', { range, size: gb(bytes, language) })}
    </p>
  );
}

type PlanState =
  { mode: 'create'; programme: PlanProgramme } | { mode: 'change'; recording: LiveRecordingBrief };

/**
 * LD-01 for a page: `plan(programme)` plans a programme of the guide, `change(recording)` changes
 * a planned one. `onCancelRecording` opens LD-06 from the danger link of the change mode.
 */
export function usePlanDialog(onCancelRecording?: (recording: LiveRecordingBrief) => void) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const [state, setState] = useState<PlanState | null>(null);
  const [pre, setPre] = useState<string>(DEFAULT);
  const [post, setPost] = useState<string>(DEFAULT);
  const [retention, setRetention] = useState<LiveRetention | undefined>(undefined);
  const [error, setError] = useState<string | null>(null);
  const [message, say] = useStatusMessage();
  const create = useCreateRecording();
  const update = useUpdateRecording();
  useSpatialHold(state !== null);

  const plan = useCallback((programme: PlanProgramme) => {
    setError(null);
    setPre(DEFAULT);
    setPost(DEFAULT);
    setRetention(undefined);
    setState({ mode: 'create', programme });
  }, []);
  const change = useCallback((recording: LiveRecordingBrief) => {
    setError(null);
    setPre(String(recording.preMinutes ?? 0));
    setPost(String(recording.postMinutes ?? 0));
    setRetention(retentionOf(recording));
    setState({ mode: 'change', recording });
  }, []);
  const close = () => setState(null);

  const minutesOf = (value: string) => (value === DEFAULT ? undefined : Number(value));
  const body: LiveRecordingCreate | null =
    state?.mode === 'create'
      ? {
          kind: 'single',
          programmeRef: state.programme.ref,
          ...(pre !== DEFAULT && { preMinutes: Number(pre) }),
          ...(post !== DEFAULT && { postMinutes: Number(post) }),
        }
      : null;
  const preview = usePreview(body);
  const defaults = preview.data?.defaults;
  // The suggestion of the administration fills the field once; only saving makes it the choice.
  const chosenRetention = retention ?? defaults?.retentionDays ?? 0;
  const pending = create.isPending || update.isPending;

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!state || pending) return;
    const done = {
      onError: (cause: unknown) => setError(refusal(t, cause)),
    };
    if (state.mode === 'create' && body) {
      create.mutate(
        {
          ...body,
          ...(chosenRetention > 0 && {
            retentionDays: chosenRetention as Exclude<LiveRetention, 0>,
          }),
        },
        {
          ...done,
          onSuccess: () => {
            close();
            say(t('live.recordings.plan.saved', { title: state.programme.title }));
          },
        },
      );
      return;
    }
    if (state.mode === 'change') {
      const row = state.recording;
      update.mutate(
        {
          id: row.id,
          body: {
            rev: row.rev,
            ...(row.actions.edit && {
              preMinutes: minutesOf(pre) ?? 0,
              postMinutes: minutesOf(post) ?? 0,
            }),
            ...(row.actions.retention && { retentionDays: chosenRetention }),
          },
        },
        {
          ...done,
          onSuccess: () => {
            close();
            say(t('live.recordings.plan.changedSaved'));
          },
        },
      );
    }
  };

  let dialog = null;
  if (state) {
    const isCreate = state.mode === 'create';
    const title = isCreate ? state.programme.title : state.recording.title;
    const subtitle = isCreate ? state.programme.subtitle : state.recording.subtitle;
    const channel = isCreate ? state.programme.channelName : state.recording.channelName;
    const start = isCreate ? state.programme.start : state.recording.start;
    const end = isCreate ? state.programme.stop : state.recording.end;
    const editable = isCreate || state.recording.actions.edit;
    const when = `${shortDate(start, language)}, ${
      end === undefined
        ? clockOf(start, language)
        : t('live.epg.range', { from: clockOf(start, language), to: clockOf(end, language) })
    }`;
    // The times with pre- and post-roll: from the preview, or from the row and the fields.
    const summary = isCreate
      ? preview.data && {
          from: preview.data.start,
          to: preview.data.end,
          bytes: preview.data.expectedBytes,
        }
      : {
          from: start - (minutesOf(pre) ?? 0) * MINUTE,
          to: (end ?? start) + (minutesOf(post) ?? 0) * MINUTE,
          bytes: state.recording.expectedBytes,
        };
    const startsNow = isCreate && preview.data?.startsNow === true;
    dialog = (
      <FormDialog
        isOpen
        onOpenChange={(open) => {
          if (!open) close();
        }}
        title={isCreate ? t('live.recordings.plan.title') : t('live.recordings.plan.changeTitle')}
        description={`${subtitle ? `${title} · ${subtitle}` : title} · ${channel} · ${when}`}
      >
        <form className={styles.form} onSubmit={onSubmit}>
          {error && <Notice tone="danger" title={error} />}
          {isCreate && preview.isError && (
            <Notice tone="danger" title={refusal(t, preview.error)} />
          )}
          {startsNow && (
            <Notice title={t('live.recordings.plan.runningTitle')}>
              {t('live.recordings.plan.running', { time: clockOf(start, language) })}
            </Notice>
          )}
          <SelectField
            label={t('live.recordings.plan.pre')}
            value={pre}
            // A programme that runs records from now: a pre-roll has nothing to add (review N4).
            isDisabled={!editable || startsNow}
            onChange={setPre}
            options={minuteOptions(
              t,
              withValue(PRE, isCreate ? undefined : state.recording.preMinutes),
              isCreate ? defaults?.preMinutes : undefined,
            )}
          />
          <SelectField
            label={t('live.recordings.plan.post')}
            value={post}
            isDisabled={!editable}
            onChange={setPost}
            options={minuteOptions(
              t,
              withValue(POST, isCreate ? undefined : state.recording.postMinutes),
              isCreate ? defaults?.postMinutes : undefined,
            )}
          />
          <RetentionField
            value={chosenRetention}
            onChange={setRetention}
            isDisabled={!isCreate && !state.recording.actions.retention}
          />
          {summary && <Summary from={summary.from} to={summary.to} bytes={summary.bytes} />}
          {isCreate && preview.data && preview.data.warnings.length > 0 && (
            <WarningNotices
              warnings={preview.data.warnings}
              row={{ title, channelName: channel, start, end }}
            />
          )}
          {!isCreate && !editable && (
            <p className={styles.hint}>{t('live.recordings.plan.begun')}</p>
          )}
          <div className={styles.dialogActions}>
            {!isCreate && state.recording.actions.delete && onCancelRecording && (
              <AriaButton
                variant="dangerQuiet"
                onPress={() => {
                  const row = state.recording;
                  close();
                  onCancelRecording(row);
                }}
              >
                {t('live.recordings.plan.cancelRecording')}
              </AriaButton>
            )}
            <span className={styles.spacer} />
            <AriaButton variant="ghost" onPress={close}>
              {t('common.cancel')}
            </AriaButton>
            <AriaButton type="submit" variant="primary" isPending={pending}>
              {!isCreate
                ? t('common.save')
                : startsNow
                  ? t('live.recordings.plan.fromNow')
                  : t('live.recordings.plan.submit')}
            </AriaButton>
          </div>
        </form>
      </FormDialog>
    );
  }

  return { plan, change, dialog, status: <StatusRegion message={message} /> };
}

/** What LS-15 «Zeit aufnehmen» brings to LD-03: the channel, and the time when it knows one. */
export interface ManualPrefill {
  channelId?: number;
  start?: number;
  end?: number;
}

type ManualState =
  { mode: 'create'; prefill: ManualPrefill } | { mode: 'change'; recording: LiveRecordingBrief };

/** The manual times of a form: `end` before `begin` is the next day (LD-03). */
function manualTimes(day: string, begin: string, end: string) {
  if (!day || !begin || !end) return undefined;
  const from = atTime(day, begin);
  let to = atTime(day, end);
  if (to <= from) to = atTime(addDays(day, 1), end);
  return { from, to, nextDay: localDay(to) !== day };
}

/**
 * LD-03 for a page, only «einmal» (stage 5): `create(prefill)` opens it empty or with a channel,
 * `change(recording)` changes a manual appointment (channel, times, pre- and post-roll,
 * retention; LS-12 «Anderen Sender wählen»).
 */
export function useManualDialog(onCancelRecording?: (recording: LiveRecordingBrief) => void) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const [state, setState] = useState<ManualState | null>(null);
  const [channelId, setChannelId] = useState('');
  const [search, setSearch] = useState('');
  const [day, setDay] = useState('');
  const [begin, setBegin] = useState('');
  const [end, setEnd] = useState('');
  const [name, setName] = useState<string | undefined>(undefined);
  const [pre, setPre] = useState('0');
  const [post, setPost] = useState('0');
  const [retention, setRetention] = useState<LiveRetention>(0);
  const [error, setError] = useState<string | null>(null);
  const [message, say] = useStatusMessage();
  const create = useCreateRecording();
  const update = useUpdateRecording();
  useSpatialHold(state !== null);

  const query = useDeferredValue(search.trim());
  const channels = useQuery({
    ...liveChannelListQuery(query ? { q: query } : {}, 200),
    enabled: state !== null,
  });

  const fill = (from: number | undefined, to: number | undefined) => {
    const now = Date.now();
    const start = from ?? Math.ceil(now / (15 * MINUTE)) * 15 * MINUTE;
    setDay(localDay(start));
    setBegin(timeOfDay(start));
    setEnd(timeOfDay(to ?? start + 60 * MINUTE));
  };
  const create_ = useCallback((prefill: ManualPrefill = {}) => {
    setError(null);
    setSearch('');
    setChannelId(prefill.channelId === undefined ? '' : String(prefill.channelId));
    fill(prefill.start, prefill.end);
    setName(undefined);
    setPre('0');
    setPost('0');
    setRetention(0);
    setState({ mode: 'create', prefill });
  }, []);
  const change = useCallback((recording: LiveRecordingBrief) => {
    setError(null);
    setSearch('');
    setChannelId(recording.channelId === undefined ? '' : String(recording.channelId));
    fill(recording.start, recording.end);
    setName(recording.title);
    setPre(String(recording.preMinutes ?? 0));
    setPost(String(recording.postMinutes ?? 0));
    setRetention(retentionOf(recording));
    setState({ mode: 'change', recording });
  }, []);
  const close = () => setState(null);

  const times = manualTimes(day, begin, end);
  const items = channels.data?.items ?? [];
  const chosen = items.find((channel) => String(channel.id) === channelId);
  const changeRow = state?.mode === 'change' ? state.recording : undefined;
  const channelName =
    chosen?.name ??
    (changeRow && String(changeRow.channelId) === channelId ? changeRow.channelName : '');
  // «TeleZüri, Mo., 30.11., 21:00» until the profile names it itself.
  const defaultName =
    channelName && times
      ? t('live.recordings.manual.defaultName', {
          channel: channelName,
          date: shortDate(times.from, language),
          time: clockOf(times.from, language),
        })
      : '';
  const finalName = (name ?? defaultName).trim();
  const body: LiveRecordingCreate | null =
    state?.mode === 'create' && channelId && times
      ? {
          kind: 'manual',
          channelId: Number(channelId),
          start: times.from,
          end: times.to,
          name: finalName || defaultName,
          preMinutes: Number(pre),
          postMinutes: Number(post),
        }
      : null;
  const preview = usePreview(body);
  const pending = create.isPending || update.isPending;

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!state || pending) return;
    if (!channelId || !times) {
      setError(t('live.recordings.manual.incomplete'));
      return;
    }
    const onError = (cause: unknown) => setError(refusal(t, cause));
    if (state.mode === 'create' && body) {
      create.mutate(
        {
          ...body,
          ...(retention > 0 && { retentionDays: retention as Exclude<LiveRetention, 0> }),
        },
        {
          onError,
          onSuccess: () => {
            close();
            say(t('live.recordings.plan.saved', { title: body.name ?? '' }));
          },
        },
      );
      return;
    }
    if (state.mode === 'change') {
      const row = state.recording;
      update.mutate(
        {
          id: row.id,
          body: {
            rev: row.rev,
            ...(row.actions.edit && {
              start: times.from,
              end: times.to,
              channelId: Number(channelId),
              preMinutes: Number(pre),
              postMinutes: Number(post),
            }),
            ...(row.actions.retention && { retentionDays: retention }),
          },
        },
        {
          onError,
          onSuccess: () => {
            close();
            say(t('live.recordings.plan.changedSaved'));
          },
        },
      );
    }
  };

  let dialog = null;
  if (state) {
    const isCreate = state.mode === 'create';
    const editable = isCreate || state.recording.actions.edit;
    const options = [
      ...(channelId && !chosen && channelName ? [{ value: channelId, label: channelName }] : []),
      ...items.map((channel) => ({
        value: String(channel.id),
        label: channel.number === undefined ? channel.name : `${channel.number} ${channel.name}`,
      })),
    ];
    const summary = isCreate
      ? preview.data && {
          from: preview.data.start,
          to: preview.data.end,
          bytes: preview.data.expectedBytes,
        }
      : times && {
          from: times.from - Number(pre) * MINUTE,
          to: times.to + Number(post) * MINUTE,
          bytes: state.recording.expectedBytes,
        };
    dialog = (
      <FormDialog
        isOpen
        onOpenChange={(open) => {
          if (!open) close();
        }}
        title={
          isCreate ? t('live.recordings.manual.title') : t('live.recordings.manual.changeTitle')
        }
        description={isCreate ? t('live.recordings.manual.intro') : state.recording.title}
      >
        <form className={styles.form} onSubmit={onSubmit}>
          {error && <Notice tone="danger" title={error} />}
          {isCreate && preview.isError && (
            <Notice tone="danger" title={refusal(t, preview.error)} />
          )}
          <TextField
            label={t('live.recordings.manual.channelSearch')}
            value={search}
            onChange={setSearch}
            isDisabled={!editable}
          />
          <SelectField
            label={t('live.recordings.manual.channel')}
            value={channelId}
            onChange={setChannelId}
            isDisabled={!editable}
            options={[{ value: '', label: t('live.recordings.manual.chooseChannel') }, ...options]}
          />
          <label className={styles.timeField}>
            <span>{t('live.recordings.manual.date')}</span>
            <input
              type="date"
              value={day}
              required
              disabled={!editable}
              onChange={(event) => setDay(event.target.value)}
            />
          </label>
          <label className={styles.timeField}>
            <span>{t('live.recordings.manual.begin')}</span>
            <input
              type="time"
              value={begin}
              required
              disabled={!editable}
              onChange={(event) => setBegin(event.target.value)}
            />
          </label>
          <label className={styles.timeField}>
            <span>{t('live.recordings.manual.end')}</span>
            <input
              type="time"
              value={end}
              required
              disabled={!editable}
              onChange={(event) => setEnd(event.target.value)}
            />
          </label>
          {times?.nextDay && <p className={styles.hint}>{t('live.recordings.manual.nextDay')}</p>}
          {isCreate && (
            <TextField
              label={t('live.recordings.manual.name')}
              value={name ?? defaultName}
              onChange={setName}
            />
          )}
          <SelectField
            label={t('live.recordings.plan.pre')}
            value={pre}
            onChange={setPre}
            isDisabled={!editable}
            options={minuteOptions(t, withValue(PRE, Number(pre)), undefined)}
          />
          <SelectField
            label={t('live.recordings.plan.post')}
            value={post}
            onChange={setPost}
            isDisabled={!editable}
            options={minuteOptions(t, withValue(POST, Number(post)), undefined)}
          />
          <RetentionField
            value={retention}
            onChange={setRetention}
            isDisabled={!isCreate && !state.recording.actions.retention}
          />
          {summary && <Summary from={summary.from} to={summary.to} bytes={summary.bytes} />}
          {isCreate && preview.data && preview.data.warnings.length > 0 && times && (
            <WarningNotices
              warnings={preview.data.warnings}
              row={{ title: finalName, channelName, start: times.from, end: times.to }}
            />
          )}
          {!isCreate && !editable && (
            <p className={styles.hint}>{t('live.recordings.plan.begun')}</p>
          )}
          <div className={styles.dialogActions}>
            {!isCreate && state.recording.actions.delete && onCancelRecording && (
              <AriaButton
                variant="dangerQuiet"
                onPress={() => {
                  const row = state.recording;
                  close();
                  onCancelRecording(row);
                }}
              >
                {t('live.recordings.plan.cancelRecording')}
              </AriaButton>
            )}
            <span className={styles.spacer} />
            <AriaButton variant="ghost" onPress={close}>
              {t('common.cancel')}
            </AriaButton>
            <AriaButton type="submit" variant="primary" isPending={pending}>
              {isCreate ? t('live.recordings.plan.submit') : t('common.save')}
            </AriaButton>
          </div>
        </form>
      </FormDialog>
    );
  }

  return { create: create_, change, dialog, status: <StatusRegion message={message} /> };
}
