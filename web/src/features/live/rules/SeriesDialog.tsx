import { useCallback, useId, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice, SelectField, useSpatialHold } from '@/ui';
import {
  AriaButton,
  FormDialog,
  RadioGroup,
  StatusRegion,
  Switch,
  useStatusMessage,
  WeekdayPicker,
} from '@/ui/aria';
import { clockOf } from '../time';
import type { LiveRetention } from '../recordings/api';
import { fullTitle, shortDate } from '../recordings/format';
import type { PlanProgramme } from '../recordings/planDialogs';
import {
  DEFAULT,
  minuteOptions,
  POST,
  PRE,
  useRecordingPreview,
  withValue,
} from '../recordings/planFields';
import { RetentionField } from '../recordings/retention';
import liveStyles from '../Live.module.css';
import {
  useCreateRule,
  useRulePreview,
  useUpdateRule,
  type LiveRule,
  type LiveRuleCreate,
  type LiveRuleUpdate,
} from './api';
import { KeepField, keepChoice, keepOf, KEEP_ALL, ruleRefusal } from './fields';
import { RulePreview } from './RulePreview';
import { RuleWarnings } from './RuleWarnings';
import styles from './Rules.module.css';

// LD-02 «Serienaufnahme» (concept 28, 14 section 5.2; 11 2.1, 2.4; E-28-52 (a), E-28-53 (B)): a
// series starts from a chosen programme, never from a free text (AK-L-178), and records every
// programme with the same title on its channel or on every channel the profile sees. Folgen are
// only told by the server: «Folgen werden erkannt» or «Folgen nicht identifizierbar», one switch
// for the uncertain marks (Z-14: `matchOnscreen` and `matchSubtitle` together). «Behalten» all or
// the last N, pre- and post-roll and the retention as in LD-01; the filters time window, weekdays
// and «nur Erstausstrahlungen» (locked with its sentence where no channel marks reruns, Z-13).
// There is no end of the repetition and no switch «Folgen nicht doppelt» (AK-L-363, 14.1a). The
// preview below names the coming appointments, the skipped airings with their reason and the
// warnings (LD-07). Planning and changing in the same dialog; the change mode has the danger link
// «Serienaufnahme beenden» (LD-06).

type SeriesState =
  { mode: 'create'; programme: PlanProgramme } | { mode: 'change'; rule: LiveRule };

/** The window of a series as the form holds it: off, or from and to («HH:MM»). */
interface Window {
  on: boolean;
  from: string;
  to: string;
}

const NO_WINDOW: Window = { on: false, from: '20:00', to: '22:30' };

/**
 * LD-02 for a page: `plan(programme)` records the series of a programme (LS-06 «Serie
 * aufnehmen», LD-01 «Stattdessen die Serie aufnehmen»), `change(rule)` changes a series (LS-11).
 * `onEndRule` opens LD-06 from the danger link of the change mode.
 */
export function useSeriesDialog(onEndRule?: (rule: LiveRule) => void) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const [state, setState] = useState<SeriesState | null>(null);
  const [allChannels, setAllChannels] = useState(false);
  const [uncertain, setUncertain] = useState(false);
  const [keep, setKeep] = useState<string>(KEEP_ALL);
  const [pre, setPre] = useState<string>(DEFAULT);
  const [post, setPost] = useState<string>(DEFAULT);
  const [retention, setRetention] = useState<LiveRetention | undefined>(undefined);
  const [window, setWindow] = useState<Window>(NO_WINDOW);
  const [weekdays, setWeekdays] = useState<number[]>([]);
  const [firstRunOnly, setFirstRunOnly] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [message, say] = useStatusMessage();
  const create = useCreateRule();
  const update = useUpdateRule();
  const firstRunHint = useId();
  useSpatialHold(state !== null);

  const plan = useCallback((programme: PlanProgramme) => {
    setError(null);
    setAllChannels(false);
    setUncertain(false);
    setKeep(KEEP_ALL);
    setPre(DEFAULT);
    setPost(DEFAULT);
    setRetention(undefined);
    setWindow(NO_WINDOW);
    setWeekdays([]);
    setFirstRunOnly(false);
    setState({ mode: 'create', programme });
  }, []);
  const change = useCallback((rule: LiveRule) => {
    setError(null);
    setAllChannels(rule.allChannels);
    setUncertain(rule.matchOnscreen === true || rule.matchSubtitle === true);
    setKeep(keepChoice(rule.keepLast));
    setPre(String(rule.preMinutes));
    setPost(String(rule.postMinutes));
    setRetention(rule.retentionDays ?? 0);
    setWindow(
      rule.windowFrom && rule.windowTo
        ? { on: true, from: rule.windowFrom, to: rule.windowTo }
        : NO_WINDOW,
    );
    setWeekdays(rule.weekdays ?? []);
    setFirstRunOnly(rule.firstRunOnly === true);
    setState({ mode: 'change', rule });
  }, []);
  const close = () => setState(null);

  const windowValid =
    !window.on || (window.from !== '' && window.to !== '' && window.from !== window.to);
  const isCreate = state?.mode === 'create';
  // The defaults of the administration (pre- and post-roll, the suggested retention) as LD-01
  // knows them: the preview of the single programme.
  const single = useRecordingPreview(
    state?.mode === 'create' ? { kind: 'single', programmeRef: state.programme.ref } : null,
  );
  const defaults = single.data?.defaults;
  const chosenRetention = retention ?? defaults?.retentionDays ?? 0;
  const keepLast = keepOf(keep);

  const body: LiveRuleCreate | null =
    state && windowValid
      ? {
          kind: 'series',
          ...(state.mode === 'create' && { programmeRef: state.programme.ref }),
          allChannels,
          matchOnscreen: uncertain,
          matchSubtitle: uncertain,
          ...(weekdays.length > 0 && { weekdays }),
          ...(window.on && { windowFrom: window.from, windowTo: window.to }),
          firstRunOnly,
          ...(pre !== DEFAULT && { preMinutes: Number(pre) }),
          ...(post !== DEFAULT && { postMinutes: Number(post) }),
          ...(chosenRetention > 0 && {
            retentionDays: chosenRetention as Exclude<LiveRetention, 0>,
          }),
          ...(keepLast !== undefined && { keepLast }),
        }
      : null;
  const preview = useRulePreview(body, state?.mode === 'change' ? state.rule.id : undefined);
  const pending = create.isPending || update.isPending;
  const firstRunDetectable =
    preview.data?.firstRunDetectable ??
    (state?.mode === 'change' ? state.rule.firstRunDetectable : false);
  const episodesDetectable =
    preview.data?.episodesDetectable ??
    (state?.mode === 'change' ? state.rule.episodesDetectable : true);

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!state || pending) return;
    if (!windowValid || !body) {
      setError(t('live.rules.window.invalid'));
      return;
    }
    const onError = (cause: unknown) => setError(ruleRefusal(t, cause));
    if (state.mode === 'create') {
      create.mutate(body, {
        onError,
        onSuccess: ({ rule, existed }) => {
          close();
          say(
            existed
              ? t('live.rules.series.exists', { title: rule.name })
              : t('live.rules.series.saved', { title: rule.name }),
          );
        },
      });
      return;
    }
    const rule = state.rule;
    const changes: LiveRuleUpdate = {
      updatedAt: rule.updatedAt,
      ...(allChannels !== rule.allChannels && { allChannels }),
      matchOnscreen: uncertain,
      matchSubtitle: uncertain,
      weekdays,
      windowFrom: window.on ? window.from : '',
      windowTo: window.on ? window.to : '',
      firstRunOnly,
      preMinutes: Number(pre),
      postMinutes: Number(post),
      retentionDays: chosenRetention,
      keepLast: keepLast ?? 0,
    };
    update.mutate(
      { id: rule.id, body: changes },
      {
        onError,
        onSuccess: () => {
          close();
          say(t('live.rules.series.changed', { title: rule.name }));
        },
      },
    );
  };

  let dialog = null;
  if (state) {
    const rule = state.mode === 'change' ? state.rule : undefined;
    const editable = rule === undefined || rule.actions.edit;
    const title = state.mode === 'create' ? state.programme.title : state.rule.name;
    const ownChannel =
      state.mode === 'create' ? state.programme.channelName : (state.rule.channelName ?? '');
    const found = (preview.data?.channels ?? []).map((channel) => channel.name);
    let description: string;
    if (state.mode === 'create') {
      const { programme } = state;
      description = t('live.rules.series.from', {
        title: fullTitle(t, programme),
        when: `${shortDate(programme.start, language)}, ${clockOf(programme.start, language)}`,
        channel: programme.channelName,
      });
    } else {
      description = state.rule.name;
    }
    dialog = (
      <FormDialog
        isOpen
        size="wide"
        onOpenChange={(open) => {
          if (!open) close();
        }}
        title={isCreate ? t('live.rules.series.title') : t('live.rules.series.changeTitle')}
        description={description}
        initialFocus="input:checked"
      >
        <form className={liveStyles.form} onSubmit={onSubmit}>
          {error && <Notice tone="danger" title={error} />}
          {preview.isError && <Notice tone="danger" title={ruleRefusal(t, preview.error)} />}
          <p>{t('live.rules.series.sameTitle', { title })}</p>
          <RadioGroup
            label={t('live.rules.series.channels')}
            orientation="vertical"
            value={allChannels ? 'all' : 'one'}
            onChange={(value) => setAllChannels(value === 'all')}
            isDisabled={!editable}
            description={
              allChannels && found.length > 0
                ? t('live.rules.series.found', {
                    names: found.join(t('format.listSeparator')),
                  })
                : undefined
            }
            options={[
              {
                value: 'one',
                label: ownChannel
                  ? t('live.rules.series.oneChannel', { channel: ownChannel })
                  : t('live.rules.series.oneChannelGone'),
                // A series on every channel has no channel of its own to go back to (422).
                isDisabled: rule?.allChannels === true,
              },
              {
                value: 'all',
                label: t('live.rules.series.allChannels'),
                description: t('live.rules.series.allChannelsHint'),
              },
            ]}
          />
          <div className={styles.cell}>
            <span className={styles.fieldLabel}>{t('live.rules.series.episodes')}</span>
            <p className={styles.hint}>
              {episodesDetectable
                ? t('live.rules.series.episodesKnown')
                : t('live.rules.series.episodesUnknown')}
            </p>
          </div>
          {/* The uncertain marks (levels C and D) only matter where the reliable ones are missing
              (Auslegung der Bau-Session: the contract does not say whether the data have them). */}
          {(!episodesDetectable || uncertain) && (
            <Switch isSelected={uncertain} onChange={setUncertain} isDisabled={!editable}>
              {t('live.rules.series.uncertain')}
            </Switch>
          )}
          <div className={styles.pair}>
            <KeepField
              value={keep}
              onChange={setKeep}
              isDisabled={!editable}
              series
              drops={preview.data?.dropsOnKeepLast}
            />
            <SelectField
              label={t('live.recordings.plan.pre')}
              value={pre}
              isDisabled={!editable}
              onChange={setPre}
              options={minuteOptions(
                t,
                withValue(PRE, rule?.preMinutes),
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
                withValue(POST, rule?.postMinutes),
                isCreate ? defaults?.postMinutes : undefined,
              )}
            />
          </div>
          <RetentionField value={chosenRetention} onChange={setRetention} isDisabled={!editable} />
          <fieldset className={styles.fieldset} disabled={!editable}>
            <legend className={styles.legend}>{t('live.rules.series.filters')}</legend>
            <RadioGroup
              label={t('live.rules.window.label')}
              description={t('live.rules.window.hint')}
              value={window.on ? 'on' : 'off'}
              onChange={(value) => setWindow((old) => ({ ...old, on: value === 'on' }))}
              isDisabled={!editable}
              options={[
                { value: 'off', label: t('live.rules.window.any') },
                { value: 'on', label: t('live.rules.window.between') },
              ]}
            />
            {window.on && (
              <div className={styles.pair}>
                <label className={liveStyles.timeField}>
                  <span>{t('live.rules.window.from')}</span>
                  <input
                    type="time"
                    value={window.from}
                    required
                    aria-invalid={!windowValid || undefined}
                    onChange={(event) => setWindow((old) => ({ ...old, from: event.target.value }))}
                  />
                </label>
                <label className={liveStyles.timeField}>
                  <span>{t('live.rules.window.to')}</span>
                  <input
                    type="time"
                    value={window.to}
                    required
                    aria-invalid={!windowValid || undefined}
                    onChange={(event) => setWindow((old) => ({ ...old, to: event.target.value }))}
                  />
                </label>
              </div>
            )}
            {window.on && !windowValid && (
              <p className={styles.hint} role="alert">
                {t('live.rules.window.invalid')}
              </p>
            )}
            <WeekdayPicker
              label={t('live.rules.weekdays.label')}
              value={weekdays}
              onChange={setWeekdays}
              isDisabled={!editable}
            />
            <p className={styles.hint}>{t('live.rules.weekdays.hint')}</p>
            <Switch
              isSelected={firstRunOnly && firstRunDetectable}
              onChange={setFirstRunOnly}
              isDisabled={!editable}
              isLocked={!firstRunDetectable}
              aria-describedby={firstRunHint}
            >
              {t('live.rules.firstRunOnlyLabel')}
            </Switch>
            <p id={firstRunHint} className={styles.hint}>
              {firstRunDetectable ? t('live.rules.firstRun.hint') : t('live.rules.firstRun.locked')}
            </p>
          </fieldset>
          <RulePreview preview={preview.data} kind="series" isPending={preview.isFetching} />
          {preview.data && preview.data.warnings.length > 0 && (
            <RuleWarnings
              warnings={preview.data.warnings}
              first={preview.data.upcoming[0]}
              title={title}
            />
          )}
          {!editable && <p className={styles.hint}>{t('live.rules.readOnly')}</p>}
          <div className={liveStyles.dialogActions}>
            {rule?.actions.delete && onEndRule && (
              <AriaButton
                variant="dangerQuiet"
                onPress={() => {
                  close();
                  onEndRule(rule);
                }}
              >
                {t('live.rules.series.end')}
              </AriaButton>
            )}
            <span className={liveStyles.spacer} />
            <AriaButton variant="ghost" onPress={close}>
              {t('common.cancel')}
            </AriaButton>
            {editable && (
              <AriaButton type="submit" variant="primary" isPending={pending}>
                {isCreate ? t('live.rules.series.submit') : t('common.save')}
              </AriaButton>
            )}
          </div>
        </form>
      </FormDialog>
    );
  }

  return { plan, change, dialog, status: <StatusRegion message={message} /> };
}
