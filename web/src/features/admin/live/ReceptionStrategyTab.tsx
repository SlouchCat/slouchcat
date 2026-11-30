import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Fragment, useMemo, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { formatBytes } from '@/lib/format';
import { Notice, SelectField, Skeleton, Text, TextLink, VisuallyHidden } from '@/ui';
import {
  afterRender,
  BandPanel,
  focusTitleIfLost,
  RadioGroup,
  SaveBar,
  SettingRow,
  Switch,
  TextField,
} from '@/ui/aria';
import { liveProblem } from './format';
import {
  liveAdminKeys,
  liveConfigQuery,
  liveSourcesQuery,
  updateLiveConfig,
  updateLiveSource,
} from './queries';
import { FACTORY_STRATEGY, STRATEGIES, precautionText } from './receptionFormat';
import type { LiveConfig, LiveConfigUpdate, LiveSchedule, LiveSource, LiveStrategy } from './types';
import { useNow } from './useNow';
import styles from './Live.module.css';

/** «Empfang … halten» 15 seconds to 5 minutes (04 14.1); another stored value stays choosable. */
const GRACE_SECONDS = [15, 30, 45, 60, 90, 120, 180, 240, 300] as const;
/** «Arbeitsspeicher für Startpuffer»: 0 = automatic, otherwise 64 MB to 8 GB (04 14.3). */
const RING_BUDGETS = [0, 64, 128, 256, 512, 1024, 2048, 4096, 8192] as const;
const IDLE_CHECK_HOURS = [6, 24, 0] as const;
/** «Ruhende Sender prüfen» every 24 hours from the factory (05 9.5, Marco on 30 November 2026). */
const IDLE_CHECK_DEFAULT = 24;
const PER_DIRECTION = [0, 1, 2] as const;
const PRELOAD_MAX = Array.from({ length: 17 }, (_, index) => index);
const AUTOMATIC_KEEP = Array.from({ length: 11 }, (_, index) => index);

/** What the strategy tab holds before «Speichern»: the settings and the switch of every source. */
export interface ReceptionDraft {
  defaultStrategy: LiveStrategy;
  /** The schedule of the default «Nach Zeitplan»; 0 = none chosen. */
  defaultScheduleId: number;
  preload: boolean;
  preloadPerDirection: number;
  preloadMax: number;
  automaticKeep: number;
  automaticFavorites: boolean;
  graceSeconds: number;
  /** As typed; saved only as a whole number from 1 to 200. */
  maxIngests: string;
  ringBudgetMb: number;
  idleCheckHours: 0 | 6 | 24;
  checkOthers: boolean;
  /** «Vorladen für Sender dieser Quelle» by source id. */
  sources: Readonly<Record<number, boolean>>;
}

/** The stored settings as a draft; a value an older server leaves out has its factory default. */
export function draftOf(config: LiveConfig, sources: readonly LiveSource[]): ReceptionDraft {
  const reception = config.reception;
  return {
    defaultStrategy: reception.defaultStrategy ?? FACTORY_STRATEGY,
    defaultScheduleId: reception.defaultScheduleId ?? 0,
    preload: reception.preload ?? true,
    preloadPerDirection: reception.preloadPerDirection ?? 1,
    preloadMax: reception.preloadMax ?? 4,
    automaticKeep: reception.automaticKeep ?? 3,
    automaticFavorites: reception.automaticFavorites ?? true,
    graceSeconds: reception.graceSeconds,
    maxIngests: String(reception.maxIngests),
    ringBudgetMb: reception.ringBudgetMb,
    idleCheckHours: config.monitoring.idleCheckHours ?? IDLE_CHECK_DEFAULT,
    checkOthers: config.monitoring.checkOthers ?? false,
    sources: Object.fromEntries(
      sources.map((source) => [source.id, source.preloadEnabled ?? false]),
    ),
  };
}

const ingestsValid = (text: string) => /^\d{1,3}$/.test(text) && +text >= 1 && +text <= 200;

/** What differs from the stored settings: a subset of `LiveConfig` and the changed switches. */
export function changesOf(
  config: LiveConfig,
  sources: readonly LiveSource[],
  draft: ReceptionDraft,
): { config: LiveConfigUpdate; sources: [number, boolean][] } {
  const stored = draftOf(config, sources);
  const reception: NonNullable<LiveConfigUpdate['reception']> = {};
  const monitoring: NonNullable<LiveConfigUpdate['monitoring']> = {};
  const scheduleChanged =
    draft.defaultStrategy === 'scheduled' && draft.defaultScheduleId !== stored.defaultScheduleId;
  if (draft.defaultStrategy !== stored.defaultStrategy || scheduleChanged) {
    reception.defaultStrategy = draft.defaultStrategy;
    if (draft.defaultStrategy === 'scheduled' && draft.defaultScheduleId > 0)
      reception.defaultScheduleId = draft.defaultScheduleId;
  }
  if (draft.preload !== stored.preload) reception.preload = draft.preload;
  if (draft.preloadPerDirection !== stored.preloadPerDirection)
    reception.preloadPerDirection = draft.preloadPerDirection;
  if (draft.preloadMax !== stored.preloadMax) reception.preloadMax = draft.preloadMax;
  if (draft.automaticKeep !== stored.automaticKeep) reception.automaticKeep = draft.automaticKeep;
  if (draft.automaticFavorites !== stored.automaticFavorites)
    reception.automaticFavorites = draft.automaticFavorites;
  if (draft.graceSeconds !== stored.graceSeconds) reception.graceSeconds = draft.graceSeconds;
  if (draft.maxIngests !== stored.maxIngests && ingestsValid(draft.maxIngests))
    reception.maxIngests = Number(draft.maxIngests);
  if (draft.ringBudgetMb !== stored.ringBudgetMb) reception.ringBudgetMb = draft.ringBudgetMb;
  if (draft.idleCheckHours !== stored.idleCheckHours)
    monitoring.idleCheckHours = draft.idleCheckHours;
  if (draft.checkOthers !== stored.checkOthers) monitoring.checkOthers = draft.checkOthers;
  const update: LiveConfigUpdate = {
    ...(Object.keys(reception).length > 0 ? { reception } : {}),
    ...(Object.keys(monitoring).length > 0 ? { monitoring } : {}),
  };
  const switched = sources
    .filter((source) => (draft.sources[source.id] ?? false) !== (source.preloadEnabled ?? false))
    .map((source): [number, boolean] => [source.id, draft.sources[source.id] ?? false]);
  return { config: update, sources: switched };
}

/** The draft differs from what the server holds (the save bar, the question before leaving). */
export function receptionDirty(
  config: LiveConfig | undefined,
  sources: readonly LiveSource[] | undefined,
  draft: ReceptionDraft | null,
): boolean {
  if (!config || !sources || !draft) return false;
  const changes = changesOf(config, sources, draft);
  return (
    Object.keys(changes.config).length > 0 ||
    changes.sources.length > 0 ||
    draft.maxIngests !== String(config.reception.maxIngests)
  );
}

interface ReceptionStrategyTabProps {
  config: LiveConfig | undefined;
  sources: LiveSource[] | undefined;
  schedules: LiveSchedule[] | undefined;
  /** The page holds the draft; null = nothing changed since the last save. */
  draft: ReceptionDraft | null;
  onDraftChange: (draft: ReceptionDraft | null) => void;
  onMessage: (text: string) => void;
  /** The page's h1: it takes the focus when «Verwerfen» took the changes away. */
  titleRef: RefObject<HTMLHeadingElement | null>;
}

/**
 * «Strategie» of LA-09 (15 section 3.9): the default for every channel, the preload (global on,
 * acting only on sources with their switch on, E-28-29 (b)), «automatisch», the receivers with
 * the grace time and the start buffer, the checks of resting channels, and the switch «Vorladen
 * für Sender dieser Quelle» of every source with the state of its precautionary reception. One
 * form, one save bar: the settings and the switches save together.
 */
export function ReceptionStrategyTab({
  config,
  sources,
  schedules,
  draft,
  onDraftChange,
  onMessage,
  titleRef,
}: ReceptionStrategyTabProps) {
  if (!config || !sources) return <Skeleton shape="block" />;
  return (
    <StrategyForm
      config={config}
      sources={sources}
      schedules={schedules ?? []}
      draft={draft ?? draftOf(config, sources)}
      onDraftChange={onDraftChange}
      onMessage={onMessage}
      titleRef={titleRef}
    />
  );
}

function StrategyForm({
  config,
  sources,
  schedules,
  draft,
  onDraftChange,
  onMessage,
  titleRef,
}: Omit<ReceptionStrategyTabProps, 'config' | 'sources' | 'schedules' | 'draft'> & {
  config: LiveConfig;
  sources: LiveSource[];
  schedules: LiveSchedule[];
  draft: ReceptionDraft;
}) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const now = useNow();
  const queryClient = useQueryClient();
  const set = <K extends keyof ReceptionDraft>(key: K, value: ReceptionDraft[K]) =>
    onDraftChange({ ...draft, [key]: value });
  const changes = changesOf(config, sources, draft);
  const dirty = receptionDirty(config, sources, draft);
  const needsSchedule = draft.defaultStrategy === 'scheduled' && draft.defaultScheduleId === 0;
  const invalid = !ingestsValid(draft.maxIngests) || needsSchedule;

  const save = useMutation({
    mutationFn: async () => {
      let next = config;
      if (Object.keys(changes.config).length > 0) next = await updateLiveConfig(changes.config);
      for (const [sourceId, preloadEnabled] of changes.sources)
        await updateLiveSource(sourceId, { preloadEnabled });
      return next;
    },
    onSuccess: async (next) => {
      queryClient.setQueryData(liveConfigQuery.queryKey, next);
      onDraftChange(null);
      onMessage(t('admin.live.reception.settings.saved'));
      await queryClient.invalidateQueries({ queryKey: liveSourcesQuery.queryKey });
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.overview });
    },
    // A part may have been saved before the error: read both anew, the draft stays.
    onError: async () => {
      await queryClient.invalidateQueries({ queryKey: liveConfigQuery.queryKey });
      await queryClient.invalidateQueries({ queryKey: liveSourcesQuery.queryKey });
    },
  });

  const seconds = (value: number) =>
    value < 60 || value % 60 !== 0
      ? t('admin.live.reception.settings.seconds', { count: value })
      : t('admin.live.reception.settings.minutes', { count: value / 60 });
  const graces: readonly number[] = (GRACE_SECONDS as readonly number[]).includes(
    draft.graceSeconds,
  )
    ? GRACE_SECONDS
    : [...GRACE_SECONDS, draft.graceSeconds].sort((a, b) => a - b);
  const budgets: readonly number[] = (RING_BUDGETS as readonly number[]).includes(
    draft.ringBudgetMb,
  )
    ? RING_BUDGETS
    : [...RING_BUDGETS, draft.ringBudgetMb].sort((a, b) => a - b);
  const megabytes = (mb: number) => formatBytes(mb * 1_000_000, locale);
  const preloading = sources.filter((source) => draft.sources[source.id]).length;

  return (
    <div className={styles.stack}>
      <BandPanel title={t('admin.live.reception.settings.cardDefault')} icon="live">
        <SettingRow
          label={t('admin.live.reception.settings.default')}
          help={t('admin.live.reception.settings.defaultHelp')}
        >
          <RadioGroup
            label={t('admin.live.reception.settings.default')}
            hideLabel
            orientation="vertical"
            value={draft.defaultStrategy}
            onChange={(value) => {
              const strategy = STRATEGIES.find((entry) => entry === value) ?? FACTORY_STRATEGY;
              onDraftChange({
                ...draft,
                defaultStrategy: strategy,
                // «Nach Zeitplan» takes the first schedule until another is chosen.
                defaultScheduleId:
                  strategy === 'scheduled' && draft.defaultScheduleId === 0
                    ? (schedules[0]?.id ?? 0)
                    : draft.defaultScheduleId,
              });
            }}
            options={STRATEGIES.map((strategy) => ({
              value: strategy,
              label: t(`admin.live.reception.strategy.${strategy}`),
              // What the choice does; for «Dauerhaft» what it means as the default of every channel.
              description: t(
                strategy === 'permanent'
                  ? 'admin.live.reception.explain.permanentDefault'
                  : `admin.live.reception.explain.${strategy}`,
              ),
            }))}
          />
        </SettingRow>
        {draft.defaultStrategy === 'scheduled' && (
          <SettingRow label={t('admin.live.reception.settings.defaultSchedule')}>
            {schedules.length === 0 ? (
              <span className={styles.stack}>
                <Text>{t('admin.live.reception.settings.noSchedule')}</Text>
                <TextLink href={`${paths.adminLiveReception}?tab=schedules`}>
                  {t('admin.live.reception.settings.toSchedules')}
                </TextLink>
              </span>
            ) : (
              <SelectField
                label={t('admin.live.reception.settings.defaultSchedule')}
                hideLabel
                value={String(draft.defaultScheduleId)}
                options={[
                  ...(draft.defaultScheduleId === 0
                    ? [{ value: '0', label: t('admin.live.reception.settings.scheduleRequired') }]
                    : []),
                  ...schedules.map((schedule) => ({
                    value: String(schedule.id),
                    label: schedule.name,
                  })),
                ]}
                onChange={(value) => set('defaultScheduleId', Number(value))}
              />
            )}
          </SettingRow>
        )}
        <Notice tone="info" live={false} title={t('admin.live.responsibility.v4')} />
      </BandPanel>

      <BandPanel title={t('admin.live.reception.settings.cardPreload')} icon="activity">
        <SettingRow
          label={t('admin.live.reception.settings.preload')}
          help={t('admin.live.reception.settings.preloadHelp')}
        >
          <Switch isSelected={draft.preload} onChange={(on) => set('preload', on)}>
            <VisuallyHidden>{t('admin.live.reception.settings.preload')}</VisuallyHidden>
          </Switch>
        </SettingRow>
        <SettingRow
          label={t('admin.live.reception.settings.perDirection')}
          help={t('admin.live.reception.settings.perDirectionHelp')}
        >
          <SelectField
            label={t('admin.live.reception.settings.perDirection')}
            hideLabel
            isDisabled={!draft.preload}
            value={String(draft.preloadPerDirection)}
            options={PER_DIRECTION.map((count) => ({
              value: String(count),
              label:
                count === 0
                  ? t('admin.live.reception.settings.perDirectionNone')
                  : t('admin.live.reception.settings.perDirectionValue', { count }),
            }))}
            onChange={(value) => set('preloadPerDirection', Number(value))}
          />
        </SettingRow>
        <SettingRow
          label={t('admin.live.reception.settings.preloadMax')}
          help={t('admin.live.reception.settings.preloadMaxHelp')}
        >
          <SelectField
            label={t('admin.live.reception.settings.preloadMax')}
            hideLabel
            isDisabled={!draft.preload}
            value={String(draft.preloadMax)}
            options={PRELOAD_MAX.map((count) => ({
              value: String(count),
              label: number.format(count),
            }))}
            onChange={(value) => set('preloadMax', Number(value))}
          />
        </SettingRow>
        <Text tone="secondary" variant="caption">
          {t('admin.live.reception.settings.noTranscode')}
        </Text>
        <Text tone="secondary" variant="caption">
          {t('admin.live.reception.settings.switchOnly')}
        </Text>
        <Text tone="secondary" variant="caption">
          {t('admin.live.reception.settings.resting')}
        </Text>
        <Notice tone="info" live={false} title={t('admin.live.responsibility.v7')} />
      </BandPanel>

      <BandPanel title={t('admin.live.reception.settings.cardAutomatic')} icon="star">
        <SettingRow
          label={t('admin.live.reception.settings.automaticKeep')}
          help={t('admin.live.reception.settings.automaticKeepHelp')}
        >
          <SelectField
            label={t('admin.live.reception.settings.automaticKeep')}
            hideLabel
            isDisabled={!draft.preload}
            value={String(draft.automaticKeep)}
            options={AUTOMATIC_KEEP.map((count) => ({
              value: String(count),
              label: number.format(count),
            }))}
            onChange={(value) => set('automaticKeep', Number(value))}
          />
        </SettingRow>
        <SettingRow
          label={t('admin.live.reception.settings.automaticFavorites')}
          help={t('admin.live.reception.settings.automaticFavoritesHelp')}
        >
          <Switch
            isSelected={draft.automaticFavorites}
            isDisabled={!draft.preload}
            onChange={(on) => set('automaticFavorites', on)}
          >
            <VisuallyHidden>{t('admin.live.reception.settings.automaticFavorites')}</VisuallyHidden>
          </Switch>
        </SettingRow>
      </BandPanel>

      <BandPanel title={t('admin.live.reception.settings.cardIngests')} icon="server">
        <SettingRow
          label={t('admin.live.reception.settings.grace')}
          help={t('admin.live.reception.settings.graceHelp')}
        >
          <SelectField
            label={t('admin.live.reception.settings.grace')}
            hideLabel
            value={String(draft.graceSeconds)}
            options={graces.map((value) => ({ value: String(value), label: seconds(value) }))}
            onChange={(value) => set('graceSeconds', Number(value))}
          />
        </SettingRow>
        <SettingRow
          label={t('admin.live.reception.settings.maxIngests')}
          help={t('admin.live.reception.settings.maxIngestsHelp')}
        >
          <TextField
            name="maxIngests"
            label={t('admin.live.reception.settings.maxIngests')}
            hideLabel
            inputMode="numeric"
            value={draft.maxIngests}
            validationBehavior="aria"
            validate={(value) =>
              ingestsValid(value) ? null : t('admin.live.reception.settings.maxIngestsRange')
            }
            onChange={(value) => set('maxIngests', value.replace(/\D/g, '').slice(0, 3))}
          />
        </SettingRow>
        <SettingRow
          label={t('admin.live.reception.settings.ringBudget')}
          help={t('admin.live.reception.settings.ringBudgetHelp')}
        >
          <SelectField
            label={t('admin.live.reception.settings.ringBudget')}
            hideLabel
            value={String(draft.ringBudgetMb)}
            options={budgets.map((mb) => ({
              value: String(mb),
              label:
                mb === 0
                  ? t('admin.live.reception.settings.ringAuto', {
                      size: megabytes(config.reception.effectiveRingBudgetMb),
                    })
                  : megabytes(mb),
            }))}
            onChange={(value) => set('ringBudgetMb', Number(value))}
          />
        </SettingRow>
        <Text tone="secondary" variant="caption">
          {t('admin.live.reception.settings.noEnd')}
        </Text>
        <Text tone="secondary" variant="caption">
          {t('admin.live.reception.settings.restart')}
        </Text>
      </BandPanel>

      <BandPanel title={t('admin.live.reception.settings.cardChecks')} icon="clock">
        <SettingRow
          label={t('admin.live.reception.settings.idleCheck')}
          help={[
            t('admin.live.reception.settings.idleCheckHelp'),
            // Every 6 hours checks a favourite up to four times a day (15 LA-09).
            draft.idleCheckHours === 6
              ? t('admin.live.reception.settings.idleCheckSix')
              : undefined,
          ]
            .filter(Boolean)
            .join(' ')}
        >
          <SelectField
            label={t('admin.live.reception.settings.idleCheck')}
            hideLabel
            value={String(draft.idleCheckHours)}
            options={IDLE_CHECK_HOURS.map((hours) => ({
              value: String(hours),
              label:
                hours === 0
                  ? t('admin.live.reception.settings.idleCheckOff')
                  : t('admin.live.reception.settings.idleCheckEvery', { count: hours }),
            }))}
            onChange={(value) =>
              set(
                'idleCheckHours',
                IDLE_CHECK_HOURS.find((hours) => String(hours) === value) ?? IDLE_CHECK_DEFAULT,
              )
            }
          />
        </SettingRow>
        <SettingRow
          label={t('admin.live.reception.settings.checkOthers')}
          help={t('admin.live.reception.settings.checkOthersHelp')}
        >
          <Switch isSelected={draft.checkOthers} onChange={(on) => set('checkOthers', on)}>
            <VisuallyHidden>{t('admin.live.reception.settings.checkOthers')}</VisuallyHidden>
          </Switch>
        </SettingRow>
      </BandPanel>

      <BandPanel
        title={t('admin.live.reception.settings.cardSources')}
        icon="list"
        meta={
          sources.length === 0
            ? undefined
            : preloading === 0
              ? t('admin.live.reception.settings.sourcesMetaNone')
              : t('admin.live.reception.settings.sourcesMeta', {
                  number: number.format(preloading),
                  max: number.format(sources.length),
                })
        }
      >
        <Text tone="secondary" variant="caption">
          {t('admin.live.reception.settings.sourcesHelp')}
        </Text>
        {sources.length === 0 ? (
          <Text tone="secondary" variant="caption">
            {t('admin.live.reception.settings.sourcesNone')}
          </Text>
        ) : (
          sources.map((source) => {
            const on = draft.sources[source.id] ?? false;
            const single = source.hint === 'single_connection' && on;
            return (
              <Fragment key={source.id}>
                <SettingRow
                  label={source.name}
                  help={
                    <>
                      {precautionText(t, { ...source, preloadEnabled: on }, now, locale)}
                      {source.runtime?.precautionResting && (
                        <>
                          {t('format.separator')}
                          <TextLink href={paths.adminLiveDiagnostics}>
                            {t('admin.live.reception.settings.toDiagnostics')}
                          </TextLink>
                        </>
                      )}
                    </>
                  }
                >
                  <Switch
                    isSelected={on}
                    onChange={(value) => set('sources', { ...draft.sources, [source.id]: value })}
                  >
                    <VisuallyHidden>
                      {t('admin.live.reception.settings.sourceSwitch', { name: source.name })}
                    </VisuallyHidden>
                  </Switch>
                </SettingRow>
                {single && (
                  <Notice
                    tone="warning"
                    live={false}
                    title={t('admin.live.precaution.hint', { name: source.name })}
                  />
                )}
              </Fragment>
            );
          })
        )}
        <Text tone="secondary" variant="caption">
          {t('admin.live.reception.schedules.independent')}
        </Text>
        <Notice tone="info" live={false} title={t('admin.live.responsibility.v7')} />
      </BandPanel>

      <SaveBar
        dirty={dirty}
        saving={save.isPending}
        onSave={() => {
          if (!invalid) save.mutate();
        }}
        onDiscard={() => {
          save.reset();
          onDraftChange(null);
          void afterRender().then(() => focusTitleIfLost(titleRef));
        }}
      />
      {dirty && invalid && (
        <Notice
          tone="danger"
          title={
            needsSchedule
              ? t('admin.live.reception.settings.scheduleRequired')
              : t('admin.live.reception.settings.maxIngestsRange')
          }
        />
      )}
      {save.error && <Notice tone="danger" title={liveProblem(t, save.error)} />}
    </div>
  );
}
