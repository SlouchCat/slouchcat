import { queryOptions, useQuery, useQueryClient } from '@tanstack/react-query';
import { useCallback, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api, isApiError, request } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { useActiveSession } from '@/app/session';
import { intlLocale } from '@/i18n';
import { ButtonLink, Notice, useSpatialHold } from '@/ui';
import { AriaButton, FormDialog, RadioGroup, StatusRegion, useStatusMessage } from '@/ui/aria';
import { programmeQuery } from './programmes';
import {
  isRunningState,
  recordingKeys,
  recordingQuery,
  recordingUsageQuery,
  useCreateRecording,
  useUpdateRecording,
  type LiveRecording,
  type LiveRecordingBrief,
  type LiveRecordingCreate,
  type LiveRecordingPreview,
  type LiveRetention,
} from './recordings/api';
import { gb } from './recordings/format';
import {
  usePlanDialog,
  useManualDialog,
  type ManualPrefill,
  type PlanProgramme,
} from './recordings/planDialogs';
import { RetentionField } from './recordings/retention';
import { useDeleteDialog } from './recordings/useDeleteDialog';
import { ruleQuery } from './rules/api';
import { useRuleDialogs } from './rules/RuleDialogs';
import { useSeriesDialog } from './rules/SeriesDialog';
import { clockOf, dayLabel, HOUR, localDay, MINUTE } from './time';
import styles from './Live.module.css';

// The ways into the recordings outside their own pages (concept 28 stage 5, 14 sections 3.6, 3.15,
// 4.1, 4.10 and 5.4): «Aufnehmen» of a programme (LS-04, LS-06, LD-01), «Zeit aufnehmen» of a
// channel (LS-15, LD-03), the recording button of the live player with LD-04 «Jetzt aufnehmen»,
// and «Aufnahme beenden» (LD-06). Only with the effective right «Aufnahmen» (`SessionInfo.live`);
// the server decides every row (`actions`, rule 12) and answers 404 without the right. A
// recording of another profile is never shown here (14 section 4.10).

/** The effective right «Aufnahmen» of the active profile (contract 1.52.0). */
export function useRecordRight(): boolean {
  return useActiveSession().live?.recordings === true;
}

/** The states of an appointment that has not begun to write. */
const PLANNED: readonly LiveRecordingBrief['state'][] = ['scheduled', 'suspended'];
export const isPlannedState = (state: LiveRecordingBrief['state'] | undefined) =>
  state !== undefined && PLANNED.includes(state);

/** The own recordings that are being written now, for «Nimmt auf» of the player (LS-07). */
export const runningRecordingsQuery = queryOptions({
  queryKey: [...recordingKeys.all, 'running'] as const,
  queryFn: async ({ signal }): Promise<LiveRecordingBrief[]> =>
    (
      await request(
        api.GET('/live/recordings', {
          params: {
            query: { state: ['waiting', 'recording', 'recording_gap'], limit: 100 },
          },
          signal,
        }),
      )
    ).items,
  retry: false,
  // The recording ends by itself (end of programme, «bis ich stoppe»): read again now and then.
  refetchInterval: 30_000,
});

/** The own running recording of a channel; the newest when there are several. */
export function runningOn(
  rows: readonly LiveRecordingBrief[] | undefined,
  channelId: number,
): LiveRecordingBrief | undefined {
  return rows
    ?.filter((row) => row.channelId === channelId && isRunningState(row.state))
    .reduce<LiveRecordingBrief | undefined>(
      (newest, row) => (newest === undefined || row.start > newest.start ? row : newest),
      undefined,
    );
}

/** «0:29»: hours and minutes since the recording began to write. */
export function elapsedText(row: Pick<LiveRecordingBrief, 'start' | 'preMinutes'>, now: number) {
  const minutes = Math.max(
    0,
    Math.floor((now - (row.start - (row.preMinutes ?? 0) * MINUTE)) / MINUTE),
  );
  return `${Math.floor(minutes / 60)}:${String(minutes % 60).padStart(2, '0')}`;
}

/** The end of a recording with its post-roll; undefined «bis ich stoppe». */
export const endWithPost = (row: Pick<LiveRecordingBrief, 'end' | 'postMinutes'>) =>
  row.end === undefined ? undefined : row.end + (row.postMinutes ?? 0) * MINUTE;

/** A programme as LD-01 and LD-02 take it. */
export interface RecordProgramme {
  ref: string;
  title: string;
  subtitle?: string;
  start: number;
  stop?: number;
  channelName: string;
}

/**
 * «Aufnehmen» of a programme and the dialogs behind it for a page (LS-04, LS-06, LS-15):
 * `record(programme)` reads the programme first and opens LD-01 to change the recording the profile
 * has planned already («schon geplant», no second appointment, AK-L-131), else to plan it with the
 * way to LD-02 the server allows (Z-27); `change(id)` opens LD-01 or LD-03 of a planned recording,
 * `time(prefill)` LD-03 «Zeit aufnehmen», `stop(row)` LD-06 for a running one. Stage 6:
 * `series(programme)` opens LD-02 for a programme, `changeSeries(ruleId)` LD-02 of the own series
 * («Serie geplant»); an appointment of a rule is left out or ends its rule (LD-06, Z-7). `dialogs`
 * holds the dialogs and their status lines.
 */
export function useRecordEntries() {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const client = useQueryClient();
  const [message, say] = useStatusMessage();
  const remove = useDeleteDialog();
  const rules = useRuleDialogs();
  const { ask } = remove;
  const { leaveOut, endRule } = rules;
  const cancel = useCallback(
    (row: LiveRecordingBrief) => {
      const when = `${dayLabel(t, localDay(row.start), localDay(Date.now()), language)}, ${clockOf(row.start, language)}`;
      // An appointment of a rule is left out (it does not come back) or ends its rule (Z-7).
      if (row.kind === 'rule' && row.ruleId) leaveOut(row, when);
      else ask({ kind: 'appointment', id: row.id, title: row.title, when });
    },
    [ask, language, leaveOut, t],
  );
  const seriesDialog = useSeriesDialog(endRule);
  const { plan: planSeries, change: changeRule } = seriesDialog;
  const planDialog = usePlanDialog(cancel, planSeries);
  const manualDialog = useManualDialog(cancel);
  const { plan, change: changePlan } = planDialog;
  const { create: createManual, change: changeManual } = manualDialog;

  const change = useCallback(
    async (id: string): Promise<LiveRecording | undefined> => {
      try {
        const row = await client.fetchQuery(recordingQuery(id));
        if (isRunningState(row.state)) return row;
        if (row.kind === 'manual') changeManual(row);
        else changePlan(row);
        return row;
      } catch (error) {
        say(problemMessage(t, error));
        return undefined;
      }
    },
    [changeManual, changePlan, client, say, t],
  );
  const record = useCallback(
    async (programme: RecordProgramme) => {
      let planned: string | undefined;
      let seriesLink: PlanProgramme['seriesLink'];
      try {
        const details = await client.fetchQuery(programmeQuery(programme.ref));
        planned = details.mine?.recordingId;
        // LD-01 leads to LD-02 unless the profile records the series already (Z-27).
        if (details.mine?.ruleId === undefined && details.actions.record === true) {
          seriesLink = details.actions.recordSeries === true ? 'series' : 'title';
        }
      } catch {
        // The dialog asks the server again and says what it refuses.
      }
      if (planned === undefined) {
        plan({
          ref: programme.ref,
          title: programme.title,
          subtitle: programme.subtitle,
          channelName: programme.channelName,
          start: programme.start,
          stop: programme.stop,
          seriesLink,
        });
        return;
      }
      say(t('live.rec.alreadyPlanned', { title: programme.title }));
      await change(planned);
    },
    [change, client, plan, say, t],
  );
  const series = useCallback(
    (programme: RecordProgramme) =>
      planSeries({
        ref: programme.ref,
        title: programme.title,
        subtitle: programme.subtitle,
        channelName: programme.channelName,
        start: programme.start,
        stop: programme.stop,
      }),
    [planSeries],
  );
  const changeSeries = useCallback(
    async (ruleId: string) => {
      try {
        changeRule(await client.fetchQuery(ruleQuery(ruleId)));
      } catch (error) {
        say(problemMessage(t, error));
      }
    },
    [changeRule, client, say, t],
  );
  const time = useCallback((prefill: ManualPrefill) => createManual(prefill), [createManual]);
  const stop = useCallback(
    (row: Pick<LiveRecordingBrief, 'id' | 'title' | 'bytes'>) =>
      ask({ kind: 'recording', id: row.id, title: row.title, bytes: row.bytes, running: true }),
    [ask],
  );

  const dialogs = (
    <>
      {planDialog.dialog}
      {manualDialog.dialog}
      {seriesDialog.dialog}
      {rules.dialog}
      {remove.dialog}
      {planDialog.status}
      {manualDialog.status}
      {seriesDialog.status}
      {rules.status}
      {remove.status}
      <StatusRegion message={message} />
    </>
  );
  return { record, change, time, stop, series, changeSeries, dialogs };
}

/** What LD-04 needs of the channel the player shows. */
export interface InstantTarget {
  channelId: number;
  channelName: string;
  /** The programme that runs now; absent without programme data («bis ich stoppe» only). */
  now?: { title: string; stop?: number };
  /** The viewer watches behind live: the recording begins at the live edge (E-28-37 (a)). */
  shifted: boolean;
}

type Until = NonNullable<LiveRecordingCreate['until']>;

/** The preview of an instant recording: times with post-roll, the longest time, the size. */
function useInstantPreview(target: InstantTarget | null, until: Until) {
  return useQuery({
    queryKey: [...recordingKeys.all, 'instantPreview', target?.channelId, until] as const,
    queryFn: ({ signal }): Promise<LiveRecordingPreview> =>
      request(
        api.POST('/live/recordings/preview', {
          body: { kind: 'instant', channelId: target!.channelId, until },
          signal,
        }),
      ),
    enabled: target !== null,
    retry: false,
    staleTime: 30_000,
  });
}

/**
 * LD-04 «Jetzt aufnehmen» of the live player (concept 28, 14 section 5.4, 11 1): until the end of
 * the programme with the post-roll, or «bis ich stoppe» up to the longest time of the
 * administration; no pre-roll, and no fixed durations (X-1). Behind live it records from the live
 * edge and says so. A full quota shows the notice instead of the choice. `onStarted` gets what the
 * player says once it runs («Aufnahme läuft bis 21:55.»).
 */
export function useInstantDialog(onStarted: (text: string) => void) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const [target, setTarget] = useState<InstantTarget | null>(null);
  // When the dialog opened: «Die Aufnahme beginnt jetzt (20:41)».
  const [openedAt, setOpenedAt] = useState(0);
  const [until, setUntil] = useState<Until>('until_stopped');
  const [retention, setRetention] = useState<LiveRetention | undefined>(undefined);
  const [error, setError] = useState<string | null>(null);
  const [full, setFull] = useState(false);
  const create = useCreateRecording();
  useSpatialHold(target !== null);
  const withEnd = target?.now?.stop !== undefined;
  const toEnd = useInstantPreview(withEnd ? target : null, 'programme_end');
  const open = useInstantPreview(target, 'until_stopped');
  const chosen = until === 'programme_end' ? toEnd : open;
  const usage = useQuery({ ...recordingUsageQuery(), enabled: target !== null });

  const start = useCallback((next: InstantTarget) => {
    setError(null);
    setFull(false);
    setRetention(undefined);
    setUntil(next.now?.stop !== undefined ? 'programme_end' : 'until_stopped');
    setOpenedAt(Date.now());
    setTarget(next);
  }, []);
  const close = () => setTarget(null);

  const quotaFull = full || (usage.data !== undefined && usage.data.freeBytes <= 0);
  // The suggestion of the administration fills the field once; only «Aufnehmen» makes it a choice.
  const chosenRetention = retention ?? chosen.data?.defaults.retentionDays ?? 0;

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!target || create.isPending) return;
    create.mutate(
      {
        kind: 'instant',
        channelId: target.channelId,
        until,
        ...(chosenRetention > 0 && {
          retentionDays: chosenRetention as Exclude<LiveRetention, 0>,
        }),
      },
      {
        onSuccess: ({ recording }) => {
          close();
          const end = endWithPost(recording);
          onStarted(
            end === undefined || recording.untilStopped
              ? t('live.rec.instant.startedOpen')
              : t('live.rec.instant.started', { time: clockOf(end, language) }),
          );
        },
        onError: (cause) => {
          if (isApiError(cause, 507) && cause.code === 'live_quota_full') {
            setFull(true);
            return;
          }
          setError(
            isApiError(cause, 503) || (isApiError(cause, 507) && cause.code === 'live_storage_full')
              ? t('live.recordings.plan.storage')
              : problemMessage(t, cause),
          );
        },
      },
    );
  };

  let dialog = null;
  if (target) {
    const stop = target.now?.stop;
    const description = target.now
      ? stop !== undefined
        ? t('live.rec.instant.lead', {
            channel: target.channelName,
            title: target.now.title,
            end: clockOf(stop, language),
          })
        : t('live.rec.instant.leadOpen', {
            channel: target.channelName,
            title: target.now.title,
          })
      : t('live.rec.instant.leadNoEpg', { channel: target.channelName });
    const hours =
      open.data && open.data.end > open.data.start
        ? Math.round((open.data.end - open.data.start) / HOUR)
        : undefined;
    const options = [
      ...(stop !== undefined
        ? [
            {
              value: 'programme_end',
              label:
                toEnd.data && toEnd.data.end > stop
                  ? t('live.rec.instant.toEnd', {
                      end: clockOf(stop, language),
                      post: clockOf(toEnd.data.end, language),
                    })
                  : t('live.rec.instant.toEndPlain', { end: clockOf(stop, language) }),
            },
          ]
        : []),
      {
        value: 'until_stopped',
        label:
          hours === undefined
            ? t('live.rec.instant.untilStoppedPlain')
            : t('live.rec.untilStopped', { count: hours }),
      },
    ];
    dialog = (
      <FormDialog
        isOpen
        onOpenChange={(isOpen) => {
          if (!isOpen) close();
        }}
        title={t('live.rec.instant.title')}
        description={description}
      >
        {quotaFull ? (
          <div className={styles.form}>
            <Notice tone="danger" title={t('live.rec.instant.quotaTitle')}>
              {usage.data
                ? t('live.rec.instant.quotaFull', {
                    used: gb(usage.data.quotaBytes - usage.data.freeBytes, language),
                    quota: gb(usage.data.quotaBytes, language),
                  })
                : t('live.rec.instant.quotaFullPlain')}
            </Notice>
            <div className={styles.dialogActions}>
              <span className={styles.spacer} />
              <ButtonLink variant="secondary" href={paths.liveRecordings({ sort: 'size' })}>
                {t('live.rec.mine')}
              </ButtonLink>
              <AriaButton variant="primary" onPress={close} autoFocus>
                {t('common.close')}
              </AriaButton>
            </div>
          </div>
        ) : (
          <form className={styles.form} onSubmit={onSubmit}>
            {error && <Notice tone="danger" title={error} />}
            <RadioGroup
              label={t('live.rec.instant.until')}
              value={until}
              onChange={(value) => setUntil(value as Until)}
              orientation="vertical"
              options={options}
            />
            <RetentionField value={chosenRetention} onChange={setRetention} />
            <p>{t('live.rec.startsNow', { time: clockOf(openedAt, language) })}</p>
            {target.shifted && (
              <Notice title={t('live.rec.instant.shiftedTitle')}>
                {t('live.rec.instant.shifted')}
              </Notice>
            )}
            <div className={styles.dialogActions}>
              <span className={styles.spacer} />
              <AriaButton variant="ghost" onPress={close}>
                {t('common.cancel')}
              </AriaButton>
              <AriaButton
                type="submit"
                variant="primary"
                icon="record"
                isPending={create.isPending}
              >
                {target.shifted ? t('live.rec.startNowLive') : t('live.rec.record')}
              </AriaButton>
            </div>
          </form>
        )}
      </FormDialog>
    );
  }
  return { start, dialog };
}

/** «Bis Sendungsende verlängern» of a running instant recording (14 section 4.10). */
export function useExtendRecording(onDone: (text: string) => void) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const update = useUpdateRecording();
  return (row: LiveRecordingBrief) =>
    update.mutate(
      { id: row.id, body: { rev: row.rev, extendToProgrammeEnd: true } },
      {
        onSuccess: (next) => {
          const end = endWithPost(next);
          onDone(
            end === undefined
              ? t('live.rec.instant.startedOpen')
              : t('live.rec.instant.started', { time: clockOf(end, language) }),
          );
        },
        onError: (cause) => onDone(problemMessage(t, cause)),
      },
    );
}
