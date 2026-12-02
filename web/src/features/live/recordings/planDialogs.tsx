import { useQuery } from '@tanstack/react-query';
import { useCallback, useDeferredValue, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice, SelectField, useSpatialHold } from '@/ui';
import {
  AriaButton,
  FormDialog,
  RadioGroup,
  StatusRegion,
  TextField,
  useStatusMessage,
  WeekdayPicker,
} from '@/ui/aria';
import { liveChannelListQuery } from '../queries';
import {
  useCreateRule,
  useRulePreview,
  useUpdateRule,
  type LiveRule,
  type LiveRuleCreate,
} from '../rules/api';
import { KeepField, keepChoice, keepOf, KeepNotes, KEEP_ALL, ruleRefusal } from '../rules/fields';
import { EVERY_DAY, localClock, weekdaysText, WORKDAYS } from '../rules/format';
import { RulePreview } from '../rules/RulePreview';
import { RuleWarnings } from '../rules/RuleWarnings';
import ruleStyles from '../rules/Rules.module.css';
import { clockOf, localDay, MINUTE, timeOfDay, atTime, addDays } from '../time';
import {
  useCreateRecording,
  useUpdateRecording,
  type LiveRecordingBrief,
  type LiveRecordingCreate,
  type LiveRetention,
} from './api';
import { shortDate } from './format';
import {
  DEFAULT,
  minuteOptions,
  POST,
  PRE,
  refusal,
  Summary,
  useRecordingPreview,
  withValue,
} from './planFields';
import { RetentionField, retentionOf } from './retention';
import { WarningNotices } from './WarningNotices';
import styles from '../Live.module.css';
import recordingStyles from './Recordings.module.css';

// LD-01 «Aufnahme planen» (concept 28, 14 section 5.1) for a programme of the guide and LD-03
// «Manuelle oder wiederkehrende Aufnahme» (5.3) for a time by hand. Planning and changing
// happen in the same dialog: «Aufnahme planen» or «Aufnahme ändern», in the change mode with the
// danger link «Aufnahme abbrechen» (LD-06). Before saving the dialog asks the server for the times,
// the expected size and the warnings (`previewLiveRecording`, LD-07); warnings never stop the
// planning. «Standard» keeps the pre- and post-roll of the administration at this moment (11 1).
// The series (LD-02) is rules/SeriesDialog.tsx; LD-01 leads there with «Stattdessen die Serie
// aufnehmen» or, for a programme without an episode mark, «Stattdessen jede Ausstrahlung dieses
// Titels aufnehmen» (14 sections 3.6, 5.1; Z-27).

/** What a programme of the guide brings to LD-01. */
export interface PlanProgramme {
  ref: string;
  title: string;
  subtitle?: string;
  channelName: string;
  start: number;
  stop?: number;
  /**
   * The way to LD-02 the page offers (stage 6, Z-27): `series` when the server offers «Serie
   * aufnehmen» (`actions.recordSeries`), `title` for a programme without an episode mark; absent
   * = no link (the profile records the series already).
   */
  seriesLink?: 'series' | 'title';
}

type PlanState =
  { mode: 'create'; programme: PlanProgramme } | { mode: 'change'; recording: LiveRecordingBrief };

/**
 * LD-01 for a page: `plan(programme)` plans a programme of the guide, `change(recording)` changes
 * a planned one. `onCancelRecording` opens LD-06 from the danger link of the change mode,
 * `onSeries` LD-02 from the link «Stattdessen …» of a programme with `seriesLink`.
 */
export function usePlanDialog(
  onCancelRecording?: (recording: LiveRecordingBrief) => void,
  onSeries?: (programme: PlanProgramme) => void,
) {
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
  const preview = useRecordingPreview(body);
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
          {isCreate && onSeries && state.programme.seriesLink && (
            // A way to another dialog, written as a link (underlined, review N8).
            <div className={recordingStyles.insteadLink}>
              <AriaButton
                variant="ghost"
                size="sm"
                icon="recordSeries"
                onPress={() => {
                  const programme = state.programme;
                  close();
                  onSeries(programme);
                }}
              >
                {state.programme.seriesLink === 'series'
                  ? t('live.recordings.plan.insteadSeries')
                  : t('live.recordings.plan.insteadTitle')}
              </AriaButton>
            </div>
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
  /** A repetition chosen beforehand (LS-11 «Wiederkehrend» › «Neue Aufnahme»). */
  repeat?: Exclude<Repeat, 'once'>;
}

/** «Wiederholen» of LD-03: once, every day, Monday to Friday or on chosen weekdays (14 5.3). */
export type Repeat = 'once' | 'daily' | 'workdays' | 'weekly';

type ManualState =
  | { mode: 'create'; prefill: ManualPrefill }
  | { mode: 'change'; recording: LiveRecordingBrief }
  | { mode: 'rule'; rule: LiveRule };

/** The longest recurring recording in minutes (contract: `durationMinutes` up to 720). */
const MAX_DURATION = 720;

/** The manual times of a form: `end` before `begin` is the next day (LD-03). */
function manualTimes(day: string, begin: string, end: string) {
  if (!day || !begin || !end) return undefined;
  const from = atTime(day, begin);
  let to = atTime(day, end);
  if (to <= from) to = atTime(addDays(day, 1), end);
  return { from, to, nextDay: localDay(to) !== day };
}

/** The repetition of stored weekdays: «täglich» and «Mo–Fr» are only presets of the days. */
function repeatOf(days: readonly number[]): Exclude<Repeat, 'once'> {
  if (days.length === 7) return 'daily';
  if (days.length === 5 && WORKDAYS.every((day) => days.includes(day))) return 'workdays';
  return 'weekly';
}

/** The weekdays a repetition records. */
function daysOf(repeat: Repeat, chosen: readonly number[]): number[] {
  if (repeat === 'daily') return [...EVERY_DAY];
  if (repeat === 'workdays') return [...WORKDAYS];
  return [...chosen];
}

/**
 * LD-03 for a page: `create(prefill)` opens it empty or with a channel (once, or recurring with
 * `repeat`), `change(recording)` changes a manual appointment (channel, times, pre- and
 * post-roll, retention; LS-12 «Anderen Sender wählen»), `changeRule(rule)` changes a recurring
 * rule (LS-11 «Wiederkehrend»). «Wiederholen» chooses once (stage 5) or a recurring rule (stage 6,
 * 11 3.5): the weekdays, the start in local time and the duration in minutes (so a change of the
 * clock neither lengthens nor shortens it), «Behalten» all or the last N; it runs until the
 * profile ends it, there is no end of the repetition (E-28-53 (B), 14.1a). `onCancelRecording`
 * opens LD-06 for an appointment, `onEndRule` for the rule.
 */
export function useManualDialog(
  onCancelRecording?: (recording: LiveRecordingBrief) => void,
  onEndRule?: (rule: LiveRule) => void,
) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const [state, setState] = useState<ManualState | null>(null);
  const [channelId, setChannelId] = useState('');
  const [search, setSearch] = useState('');
  const [repeat, setRepeat] = useState<Repeat>('once');
  const [weekdays, setWeekdays] = useState<number[]>([]);
  const [day, setDay] = useState('');
  const [begin, setBegin] = useState('');
  const [end, setEnd] = useState('');
  const [duration, setDuration] = useState<string | undefined>(undefined);
  const [name, setName] = useState<string | undefined>(undefined);
  const [pre, setPre] = useState('0');
  const [post, setPost] = useState('0');
  const [retention, setRetention] = useState<LiveRetention>(0);
  const [keep, setKeep] = useState<string>(KEEP_ALL);
  const [error, setError] = useState<string | null>(null);
  const [message, say] = useStatusMessage();
  const create = useCreateRecording();
  const update = useUpdateRecording();
  const createRule = useCreateRule();
  const updateRule = useUpdateRule();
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
  const reset = () => {
    setError(null);
    setSearch('');
    setDuration(undefined);
    setKeep(KEEP_ALL);
  };
  const create_ = useCallback((prefill: ManualPrefill = {}) => {
    reset();
    setChannelId(prefill.channelId === undefined ? '' : String(prefill.channelId));
    fill(prefill.start, prefill.end);
    setRepeat(prefill.repeat ?? 'once');
    setWeekdays([]);
    setName(undefined);
    setPre('0');
    setPost('0');
    setRetention(0);
    setState({ mode: 'create', prefill });
  }, []);
  const change = useCallback((recording: LiveRecordingBrief) => {
    reset();
    setChannelId(recording.channelId === undefined ? '' : String(recording.channelId));
    fill(recording.start, recording.end);
    setRepeat('once');
    setWeekdays([]);
    setName(recording.title);
    setPre(String(recording.preMinutes ?? 0));
    setPost(String(recording.postMinutes ?? 0));
    setRetention(retentionOf(recording));
    setState({ mode: 'change', recording });
  }, []);
  const changeRule = useCallback((rule: LiveRule) => {
    reset();
    setChannelId(rule.channelId === undefined ? '' : String(rule.channelId));
    fill(undefined, undefined);
    setBegin(rule.startLocal ?? '');
    setDuration(String(rule.durationMinutes ?? 60));
    const days = rule.weekdays ?? [];
    setRepeat(repeatOf(days));
    setWeekdays([...days]);
    setName(rule.name);
    setPre(String(rule.preMinutes));
    setPost(String(rule.postMinutes));
    setRetention(rule.retentionDays ?? 0);
    setKeep(keepChoice(rule.keepLast));
    setState({ mode: 'rule', rule });
  }, []);
  const close = () => setState(null);

  const recurring = repeat !== 'once';
  const times = manualTimes(day, begin, end);
  const items = channels.data?.items ?? [];
  const chosen = items.find((channel) => String(channel.id) === channelId);
  const changeRow = state?.mode === 'change' ? state.recording : undefined;
  const ruleRow = state?.mode === 'rule' ? state.rule : undefined;
  const channelName =
    chosen?.name ??
    (changeRow && String(changeRow.channelId) === channelId ? changeRow.channelName : '');
  const knownName =
    channelName ||
    (ruleRow && String(ruleRow.channelId) === channelId ? (ruleRow.channelName ?? '') : '');
  const days = daysOf(repeat, weekdays);
  // The duration of a recurring recording: chosen, or the time between «Beginn» and «Ende».
  const derived = times ? Math.round((times.to - times.from) / MINUTE) : 60;
  const minutes = Number(duration ?? String(derived));
  const durationValid = Number.isInteger(minutes) && minutes >= 1 && minutes <= MAX_DURATION;
  // The end on the day of the form (any day; only the clock and the next day show).
  const endsAt = begin && day ? atTime(day, begin) + minutes * MINUTE : undefined;
  // «Sender 7, Mo., 30.11., 21:00» or «Sender 7, Mo–Fr 21:00» until the profile names it.
  let defaultName = '';
  if (knownName && recurring && begin && days.length > 0) {
    defaultName = t('live.rules.recurring.defaultName', {
      channel: knownName,
      days: weekdaysText(t, days, language),
      time: localClock(begin, language),
    });
  } else if (knownName && !recurring && times) {
    defaultName = t('live.recordings.manual.defaultName', {
      channel: knownName,
      date: shortDate(times.from, language),
      time: clockOf(times.from, language),
    });
  }
  const finalName = (name ?? defaultName).trim();
  const body: LiveRecordingCreate | null =
    state?.mode === 'create' && !recurring && channelId && times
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
  const keepLast = keepOf(keep);
  const ruleBody: LiveRuleCreate | null =
    state &&
    state.mode !== 'change' &&
    recurring &&
    channelId &&
    begin &&
    days.length > 0 &&
    durationValid
      ? {
          kind: 'recurring',
          // The fields of a series stay off (the server refuses them switched on, 422).
          allChannels: false,
          matchOnscreen: false,
          matchSubtitle: false,
          firstRunOnly: false,
          channelId: Number(channelId),
          weekdays: days,
          startLocal: begin,
          durationMinutes: minutes,
          name: finalName || defaultName || knownName,
          preMinutes: Number(pre),
          postMinutes: Number(post),
          ...(retention > 0 && { retentionDays: retention as Exclude<LiveRetention, 0> }),
          ...(keepLast !== undefined && { keepLast }),
        }
      : null;
  const preview = useRecordingPreview(body);
  const rulePreview = useRulePreview(ruleBody, ruleRow?.id);
  const pending =
    create.isPending || update.isPending || createRule.isPending || updateRule.isPending;

  const submitRule = () => {
    if (!state || !ruleBody) {
      setError(t('live.rules.recurring.incomplete'));
      return;
    }
    const onError = (cause: unknown) => setError(ruleRefusal(t, cause));
    if (state.mode === 'rule') {
      const rule = state.rule;
      updateRule.mutate(
        {
          id: rule.id,
          body: {
            updatedAt: rule.updatedAt,
            name: ruleBody.name,
            channelId: ruleBody.channelId,
            weekdays: ruleBody.weekdays,
            startLocal: ruleBody.startLocal,
            durationMinutes: ruleBody.durationMinutes,
            preMinutes: ruleBody.preMinutes,
            postMinutes: ruleBody.postMinutes,
            retentionDays: retention,
            keepLast: keepLast ?? 0,
          },
        },
        {
          onError,
          onSuccess: () => {
            close();
            say(t('live.rules.recurring.changed', { title: ruleBody.name ?? '' }));
          },
        },
      );
      return;
    }
    createRule.mutate(ruleBody, {
      onError,
      onSuccess: ({ rule, existed }) => {
        close();
        say(
          existed
            ? t('live.rules.recurring.exists', { title: rule.name })
            : t('live.rules.recurring.saved', { title: rule.name }),
        );
      },
    });
  };

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!state || pending) return;
    if (recurring) {
      submitRule();
      return;
    }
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
    const editable =
      isCreate ||
      (state.mode === 'change' ? state.recording.actions.edit : state.rule.actions.edit);
    const options = [
      ...(channelId && !chosen && knownName ? [{ value: channelId, label: knownName }] : []),
      ...items.map((channel) => ({
        value: String(channel.id),
        label: channel.number === undefined ? channel.name : `${channel.number} ${channel.name}`,
      })),
    ];
    let summary: { from: number; to: number; bytes: number | undefined } | undefined;
    if (!recurring && isCreate) {
      summary = preview.data && {
        from: preview.data.start,
        to: preview.data.end,
        bytes: preview.data.expectedBytes,
      };
    } else if (!recurring && state.mode === 'change') {
      summary = times && {
        from: times.from - Number(pre) * MINUTE,
        to: times.to + Number(post) * MINUTE,
        bytes: state.recording.expectedBytes,
      };
    }
    let title = t('live.recordings.manual.title');
    let description = t('live.rules.recurring.intro');
    if (state.mode === 'change') {
      title = t('live.recordings.manual.changeTitle');
      description = state.recording.title;
    } else if (state.mode === 'rule') {
      title = t('live.rules.recurring.changeTitle');
      description = state.rule.name;
    }
    const repeatOptions = [
      ...(state.mode === 'rule' ? [] : [{ value: 'once', label: t('live.rules.repeat.once') }]),
      { value: 'daily', label: t('live.rules.repeat.daily') },
      { value: 'workdays', label: t('live.rules.repeat.workdays') },
      { value: 'weekly', label: t('live.rules.repeat.weekly') },
    ];
    dialog = (
      <FormDialog
        isOpen
        onOpenChange={(open) => {
          if (!open) close();
        }}
        title={title}
        description={description}
      >
        <form className={styles.form} onSubmit={onSubmit}>
          {error && <Notice tone="danger" title={error} />}
          {isCreate && !recurring && preview.isError && (
            <Notice tone="danger" title={refusal(t, preview.error)} />
          )}
          {recurring && rulePreview.isError && (
            <Notice tone="danger" title={ruleRefusal(t, rulePreview.error)} />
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
          {state.mode !== 'change' && (
            <RadioGroup
              label={t('live.rules.repeat.label')}
              orientation="vertical"
              value={repeat}
              onChange={(value) => setRepeat(value as Repeat)}
              isDisabled={!editable}
              options={repeatOptions}
            />
          )}
          {repeat === 'weekly' && (
            <WeekdayPicker
              label={t('live.rules.weekdays.label')}
              value={weekdays}
              onChange={setWeekdays}
              isDisabled={!editable}
              errorMessage={weekdays.length === 0 ? t('live.rules.weekdays.none') : undefined}
            />
          )}
          {!recurring && (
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
          )}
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
          {!recurring && (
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
          )}
          {!recurring && times?.nextDay && (
            <p className={styles.hint}>{t('live.recordings.manual.nextDay')}</p>
          )}
          {recurring && (
            <label className={styles.timeField}>
              <span>{t('live.rules.recurring.duration')}</span>
              <input
                type="number"
                inputMode="numeric"
                min={1}
                max={MAX_DURATION}
                step={1}
                value={duration ?? String(derived)}
                required
                disabled={!editable}
                aria-invalid={!durationValid || undefined}
                onChange={(event) => setDuration(event.target.value)}
              />
            </label>
          )}
          {recurring && endsAt !== undefined && durationValid && (
            <p className={styles.hint}>
              {localDay(endsAt) === day
                ? t('live.rules.recurring.until', { time: clockOf(endsAt, language) })
                : t('live.rules.recurring.untilNextDay', { time: clockOf(endsAt, language) })}
            </p>
          )}
          {recurring && !durationValid && (
            <p className={styles.hint} role="alert">
              {t('live.rules.recurring.durationInvalid', { max: MAX_DURATION })}
            </p>
          )}
          {(isCreate || state.mode === 'rule') && (
            <TextField
              label={t('live.recordings.manual.name')}
              value={name ?? defaultName}
              onChange={setName}
              isDisabled={!editable}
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
          {recurring && (
            <>
              <KeepField value={keep} onChange={setKeep} isDisabled={!editable} series={false} />
              <KeepNotes value={keep} drops={rulePreview.data?.dropsOnKeepLast} />
            </>
          )}
          <RetentionField
            value={retention}
            onChange={setRetention}
            isDisabled={state.mode === 'change' && !state.recording.actions.retention}
          />
          {summary && <Summary from={summary.from} to={summary.to} bytes={summary.bytes} />}
          {isCreate && !recurring && preview.data && preview.data.warnings.length > 0 && times && (
            <WarningNotices
              warnings={preview.data.warnings}
              row={{ title: finalName, channelName, start: times.from, end: times.to }}
            />
          )}
          {recurring && (
            <>
              <p className={ruleStyles.hint}>{t('live.rules.recurring.untilEnded')}</p>
              <p className={ruleStyles.hint}>{t('live.rules.recurring.dst')}</p>
              {/* Without a channel, a start or days there is nothing to preview (review N3). */}
              {ruleBody && (
                <RulePreview
                  preview={rulePreview.data}
                  kind="recurring"
                  isPending={rulePreview.isFetching}
                />
              )}
              {rulePreview.data && rulePreview.data.warnings.length > 0 && (
                <RuleWarnings
                  warnings={rulePreview.data.warnings}
                  first={rulePreview.data.upcoming[0]}
                  title={finalName}
                />
              )}
            </>
          )}
          {!editable && <p className={styles.hint}>{t('live.recordings.plan.begun')}</p>}
          <div className={styles.dialogActions}>
            {state.mode === 'change' && state.recording.actions.delete && onCancelRecording && (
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
            {state.mode === 'rule' && state.rule.actions.delete && onEndRule && (
              <AriaButton
                variant="dangerQuiet"
                onPress={() => {
                  const rule = state.rule;
                  close();
                  onEndRule(rule);
                }}
              >
                {t('live.rules.recurring.end')}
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

  return {
    create: create_,
    change,
    changeRule,
    dialog,
    status: <StatusRegion message={message} />,
  };
}
