import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { formatBytes } from '@/lib/format';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { FactList, Notice, SelectField, Skeleton, Text } from '@/ui';
import {
  afterRender,
  BandPanel,
  focusTitleIfLost,
  SaveBar,
  SettingRow,
  StatusRegion,
  TextField,
  useStatusMessage,
} from '@/ui/aria';
import { CompanionCard } from './CompanionCard';
import { GrantsPanel } from './GrantsPanel';
import styles from './LiveTv.module.css';
import {
  liveSettingsQuery,
  liveSourcesQuery,
  invalidateLiveTv,
  updateLiveSettings,
  updateLiveSource,
  type LiveSettings,
  type LiveSettingsUpdate,
  type LiveSource,
  type LiveZapping,
} from './queries';
import { hasSlots, slotsInRange, slotsUpdate } from './slots';

/**
 * The ranges of the contract: run-on 0 to 300 s, channels without viewers 0 to 64 (7.2),
 * conversions for the browser at the same time 0 to 16 (20.2).
 */
const LINGER_MAX = 300;
const WARM_MAX = 64;
const CONVERSIONS_MAX = 16;
/** The pause over the server (package 11): the most minutes (0 = off) and the budget in GB. */
const PAUSE_MINUTES_MAX = 240;
const PAUSE_BUDGET_MAX = 2000;

/** The levels of «Schnelles Zappen» (7.2 point 4), from none to both neighbours. */
const ZAPPING_LEVELS: readonly LiveZapping[] = ['off', 'next', 'direction', 'both'];
const isZapping = (value: string): value is LiveZapping =>
  (ZAPPING_LEVELS as readonly string[]).includes(value);

/** The form's state: numbers as typed, the networks of the home network one per line. */
interface Draft {
  lingerSeconds: string;
  maxWarm: string;
  maxConversions: string;
  homeNetworks: string;
  zapping: LiveZapping;
  pauseMinutes: string;
  pauseBudgetGb: string;
}

const draftOf = (settings: LiveSettings): Draft => ({
  lingerSeconds: String(settings.lingerSeconds),
  maxWarm: String(settings.maxWarm),
  maxConversions: String(settings.maxConversions),
  homeNetworks: settings.homeNetworks.join('\n'),
  zapping: settings.zapping,
  pauseMinutes: String(settings.pauseMinutes),
  pauseBudgetGb: String(settings.pauseBudgetGb),
});

/** The networks as typed: one per line (commas and spaces separate as well). */
const networksOf = (text: string) => text.split(/[\s,]+/).filter(Boolean);
const sameNetworks = (a: readonly string[], b: readonly string[]) =>
  a.length === b.length && a.every((net, index) => net === b[index]);

/** The slots as typed, by source; a source without an entry shows what the server holds. */
type SlotDrafts = Readonly<Record<number, string>>;

/** A changed `slots` of one source, as «Speichern» sends it. */
interface SlotChange {
  source: LiveSource;
  slots: number;
}

/** What one «Speichern» brought back: each request on its own (one may fail, the others stand). */
interface SaveOutcome {
  settings?: PromiseSettledResult<LiveSettings>;
  slots: { change: SlotChange; result: PromiseSettledResult<LiveSource> }[];
}

/** A whole number from 0 to `max` as typed, or undefined. */
const parse = (value: string, max: number) => {
  const text = value.trim();
  if (!/^\d+$/.test(text)) return undefined;
  const number = Number(text);
  return number <= max ? number : undefined;
};

/** The budget of the pause store as typed: a whole number from 1 to PAUSE_BUDGET_MAX. */
const parseBudget = (value: string) => {
  const number = parse(value, PAUSE_BUDGET_MAX);
  return number !== undefined && number >= 1 ? number : undefined;
};

interface SettingsTabProps {
  /** The page's h1: it takes the focus when «Verwerfen» went with the changes (ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
  /** The page leads to the card «Multicast-Begleiter» (CompanionCard). */
  showCompanion?: boolean;
  onArrived?: () => void;
}

/**
 * «Einstellungen» (concept 31, 11.6, 7.2 and 8.6): first the reception slots of every source with
 * their use (5.6, the same field as in «Quelle bearbeiten»; lock time and «Teilt Plätze mit» stay
 * there), then how long a channel stays received after its
 * last viewer («Nachlauf»), how many channels the server receives without a viewer at most, how
 * many channels it converts for browsers at the same time (20.2), which neighbours of a watched
 * channel it keeps warm for fast zapping (7.2 point 4, for every device), and the networks of the home network for «Nur im Heimnetz» (an entered list replaces the default
 * ranges, which the help names), and the pause over the server (package 11): its most minutes and
 * budget, below read-only its folder (from the environment), state, use and running pauses. All take effect at once; they save together with «Speichern»:
 * the settings and each changed source in a request of its own, so a refused one leaves the others
 * as the server answered them.
 * Below the save bar, apart from that form, stand the multicast companion (concept 33) and the
 * network grants with «Entziehen».
 */
export function SettingsTab({ titleRef, showCompanion, onArrived }: SettingsTabProps) {
  const { t } = useTranslation();
  const settings = useQuery(liveSettingsQuery);
  if (settings.isPending) return <Skeleton shape="block" />;
  if (settings.isError) return <Notice tone="danger" title={problemMessage(t, settings.error)} />;
  return (
    <SettingsForm
      settings={settings.data}
      titleRef={titleRef}
      showCompanion={showCompanion}
      onArrived={onArrived}
    />
  );
}

function SettingsForm({
  settings,
  titleRef,
  showCompanion,
  onArrived,
}: SettingsTabProps & { settings: LiveSettings }) {
  const { t, i18n } = useTranslation();
  const { language } = i18n;
  const queryClient = useQueryClient();
  const [message, setMessage] = useStatusMessage();
  // Ends the focus waits with the component, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);
  const [draft, setDraft] = useState(() => draftOf(settings));
  const sources = useQuery(liveSourcesQuery);
  const withSlots = (sources.data ?? []).filter(hasSlots);
  const [slotDrafts, setSlotDrafts] = useState<SlotDrafts>({});
  // The refusal of a source's slots stands at its field until the value changes.
  const [slotErrors, setSlotErrors] = useState<Readonly<Record<number, unknown>>>({});
  // The refusal of the settings themselves (only the request of the settings can fail with it).
  const [settingsError, setSettingsError] = useState<unknown>(null);
  const slotsOf = (source: LiveSource) => slotDrafts[source.id] ?? String(source.slots);
  const slotChanges: SlotChange[] = withSlots.flatMap((source) => {
    const typed = slotDrafts[source.id];
    const slots = typed === undefined ? undefined : slotsUpdate(typed, source);
    return slots === undefined ? [] : [{ source, slots }];
  });
  const slotsValid = withSlots.every((source) => slotsInRange(slotsOf(source)));
  const linger = parse(draft.lingerSeconds, LINGER_MAX);
  const warm = parse(draft.maxWarm, WARM_MAX);
  const conversions = parse(draft.maxConversions, CONVERSIONS_MAX);
  const pauseMinutes = parse(draft.pauseMinutes, PAUSE_MINUTES_MAX);
  const pauseBudget = parseBudget(draft.pauseBudgetGb);
  const networks = networksOf(draft.homeNetworks);
  const networksChanged = !sameNetworks(networks, settings.homeNetworks);
  const update: LiveSettingsUpdate = {
    ...(linger !== undefined && linger !== settings.lingerSeconds ? { lingerSeconds: linger } : {}),
    ...(warm !== undefined && warm !== settings.maxWarm ? { maxWarm: warm } : {}),
    ...(conversions !== undefined && conversions !== settings.maxConversions
      ? { maxConversions: conversions }
      : {}),
    ...(networksChanged ? { homeNetworks: networks } : {}),
    ...(draft.zapping !== settings.zapping ? { zapping: draft.zapping } : {}),
    ...(pauseMinutes !== undefined && pauseMinutes !== settings.pauseMinutes
      ? { pauseMinutes }
      : {}),
    ...(pauseBudget !== undefined && pauseBudget !== settings.pauseBudgetGb
      ? { pauseBudgetGb: pauseBudget }
      : {}),
  };
  const valid =
    linger !== undefined &&
    warm !== undefined &&
    conversions !== undefined &&
    pauseMinutes !== undefined &&
    pauseBudget !== undefined &&
    slotsValid;
  const settingsDirty =
    draft.lingerSeconds !== String(settings.lingerSeconds) ||
    draft.maxWarm !== String(settings.maxWarm) ||
    draft.maxConversions !== String(settings.maxConversions) ||
    draft.zapping !== settings.zapping ||
    draft.pauseMinutes !== String(settings.pauseMinutes) ||
    draft.pauseBudgetGb !== String(settings.pauseBudgetGb) ||
    networksChanged;
  const dirty =
    settingsDirty || withSlots.some((source) => slotsOf(source) !== String(source.slots));

  const save = useMutation({
    // The settings and each changed source in parallel; an unchanged value sends nothing.
    mutationFn: async (): Promise<SaveOutcome> => {
      const settingsRequest =
        Object.keys(update).length > 0
          ? Promise.allSettled([updateLiveSettings(update)]).then(([result]) => result)
          : undefined;
      const slotsRequests = Promise.allSettled(
        slotChanges.map((change) => updateLiveSource(change.source.id, { slots: change.slots })),
      );
      const [settingsResult, slotResults] = await Promise.all([settingsRequest, slotsRequests]);
      return {
        settings: settingsResult,
        slots: slotChanges.map((change, index) => ({ change, result: slotResults[index]! })),
      };
    },
    onSuccess: async (outcome) => {
      if (outcome.settings?.status === 'fulfilled') {
        const next = outcome.settings.value;
        queryClient.setQueryData(liveSettingsQuery.queryKey, next);
        setDraft(draftOf(next));
      } else if (!outcome.settings) {
        // Nothing of the settings changed («060» is 60): the fields show the stored values again.
        setDraft(draftOf(settings));
      }
      setSettingsError(outcome.settings?.status === 'rejected' ? outcome.settings.reason : null);
      const stored = new Map<number, LiveSource>();
      const refused: Record<number, unknown> = {};
      for (const { change, result } of outcome.slots) {
        if (result.status === 'fulfilled') stored.set(change.source.id, result.value);
        else refused[change.source.id] = result.reason;
      }
      // A stored source shows the server's answer; a refused one keeps what was typed.
      queryClient.setQueryData(liveSourcesQuery.queryKey, (list) =>
        list?.map((source) => stored.get(source.id) ?? source),
      );
      setSlotDrafts((previous) =>
        Object.fromEntries(Object.entries(previous).filter(([id]) => !stored.has(Number(id)))),
      );
      setSlotErrors(refused);
      if (outcome.settings?.status !== 'rejected' && Object.keys(refused).length === 0) {
        setMessage(t('admin.tv.settings.saved'));
      }
      await invalidateLiveTv(queryClient);
    },
  });

  // The server names the field only (`homeNetworks` `invalid_value`), not the line.
  const refusedField = (field: keyof LiveSettingsUpdate) =>
    isApiError(settingsError) &&
    (settingsError.problem?.errors ?? []).some((entry) => entry.field === field);
  const networksRefused = refusedField('homeNetworks');
  const zappingRefused = refusedField('zapping');
  const pauseMinutesRefused = refusedField('pauseMinutes');
  const pauseBudgetRefused = refusedField('pauseBudgetGb');
  const { pauseStore } = settings;
  const pauseUsage =
    pauseStore.freeBytes === undefined
      ? t('admin.tv.settings.pauseUsedOnly', { used: formatBytes(pauseStore.usedBytes, language) })
      : t('admin.tv.settings.pauseUsed', {
          used: formatBytes(pauseStore.usedBytes, language),
          free: formatBytes(pauseStore.freeBytes, language),
        });

  const changeSlots = (source: LiveSource, value: string) => {
    setSlotDrafts((previous) => ({ ...previous, [source.id]: value }));
    if (source.id in slotErrors) {
      setSlotErrors((previous) =>
        Object.fromEntries(Object.entries(previous).filter(([id]) => Number(id) !== source.id)),
      );
    }
  };

  return (
    <div className={styles.tab}>
      <StatusRegion message={message} />
      <BandPanel title={t('admin.tv.settings.slotsCard')} icon="plug">
        <Text tone="secondary" variant="caption">
          {t('admin.tv.settings.slotsHelp')}
        </Text>
        {sources.isPending ? (
          <Skeleton shape="block" />
        ) : sources.isError ? (
          <Notice tone="danger" title={problemMessage(t, sources.error)} />
        ) : withSlots.length === 0 ? (
          <Text tone="secondary">{t('admin.tv.settings.slotsEmpty')}</Text>
        ) : (
          withSlots.map((source) => (
            <SettingRow
              key={source.id}
              label={source.name}
              help={t('admin.tv.slotsValue', { inUse: source.slotsInUse, slots: source.slots })}
            >
              <TextField
                label={t('admin.tv.settings.slotsOf', { name: source.name })}
                hideLabel
                inputMode="numeric"
                value={slotsOf(source)}
                onChange={(value) => changeSlots(source, value)}
                validate={(value) => {
                  if (source.id in slotErrors) return problemMessage(t, slotErrors[source.id]);
                  return slotsInRange(value) ? null : t('admin.tv.dialog.slotsRange');
                }}
                validationBehavior="aria"
              />
            </SettingRow>
          ))
        )}
      </BandPanel>
      <BandPanel title={t('admin.tv.settings.warmCard')} icon="activity">
        <SettingRow
          label={t('admin.tv.settings.zapping')}
          help={t('admin.tv.settings.zappingHelp')}
        >
          <SelectField
            label={t('admin.tv.settings.zapping')}
            hideLabel
            value={draft.zapping}
            onChange={(value) => {
              if (!isZapping(value)) return;
              setDraft((previous) => ({ ...previous, zapping: value }));
              // The refusal sits at the field until its value changes.
              if (zappingRefused) setSettingsError(null);
            }}
            options={ZAPPING_LEVELS.map((level) => ({
              value: level,
              label: t(`admin.tv.settings.zappingLevels.${level}`),
            }))}
          />
          {zappingRefused && (
            <Text tone="secondary" variant="caption">
              {problemMessage(t, settingsError)}
            </Text>
          )}
        </SettingRow>
        <SettingRow label={t('admin.tv.settings.linger')} help={t('admin.tv.settings.lingerHelp')}>
          <TextField
            label={t('admin.tv.settings.linger')}
            hideLabel
            inputMode="numeric"
            value={draft.lingerSeconds}
            onChange={(lingerSeconds) => setDraft((previous) => ({ ...previous, lingerSeconds }))}
            validate={(value) =>
              parse(value, LINGER_MAX) === undefined ? t('admin.tv.settings.lingerRange') : null
            }
            validationBehavior="aria"
          />
        </SettingRow>
        <SettingRow
          label={t('admin.tv.settings.maxWarm')}
          help={t('admin.tv.settings.maxWarmHelp')}
        >
          <TextField
            label={t('admin.tv.settings.maxWarm')}
            hideLabel
            inputMode="numeric"
            value={draft.maxWarm}
            onChange={(maxWarm) => setDraft((previous) => ({ ...previous, maxWarm }))}
            validate={(value) =>
              parse(value, WARM_MAX) === undefined ? t('admin.tv.settings.maxWarmRange') : null
            }
            validationBehavior="aria"
          />
        </SettingRow>
      </BandPanel>
      <BandPanel title={t('admin.tv.settings.conversionsCard')} icon="monitor">
        <SettingRow
          label={t('admin.tv.settings.maxConversions')}
          help={t('admin.tv.settings.maxConversionsHelp')}
        >
          <TextField
            label={t('admin.tv.settings.maxConversions')}
            hideLabel
            inputMode="numeric"
            value={draft.maxConversions}
            onChange={(maxConversions) => setDraft((previous) => ({ ...previous, maxConversions }))}
            validate={(value) =>
              parse(value, CONVERSIONS_MAX) === undefined
                ? t('admin.tv.settings.maxConversionsRange')
                : null
            }
            validationBehavior="aria"
          />
        </SettingRow>
      </BandPanel>
      <BandPanel title={t('admin.tv.settings.homeCard')} icon="home">
        <SettingRow
          label={t('admin.tv.settings.homeNetworks')}
          help={t('admin.tv.settings.homeNetworksHelp')}
        >
          <TextField
            label={t('admin.tv.settings.homeNetworks')}
            hideLabel
            rows={4}
            mono
            placeholder={t('admin.tv.settings.homeNetworksPlaceholder')}
            value={draft.homeNetworks}
            onChange={(homeNetworks) => {
              setDraft((previous) => ({ ...previous, homeNetworks }));
              // The refusal sits on the field until its value changes.
              if (networksRefused) setSettingsError(null);
            }}
            validate={() => (networksRefused ? t('admin.tv.settings.homeNetworksInvalid') : null)}
            validationBehavior="aria"
          />
        </SettingRow>
      </BandPanel>
      <BandPanel
        title={t('admin.tv.settings.pauseCard')}
        icon="pause"
        collapsible
        meta={t(`admin.tv.settings.pauseStates.${pauseStore.state}`)}
      >
        <SettingRow
          label={t('admin.tv.settings.pauseMinutes')}
          help={t('admin.tv.settings.pauseMinutesHelp')}
        >
          <TextField
            label={t('admin.tv.settings.pauseMinutes')}
            hideLabel
            inputMode="numeric"
            value={draft.pauseMinutes}
            onChange={(value) => {
              setDraft((previous) => ({ ...previous, pauseMinutes: value }));
              if (pauseMinutesRefused) setSettingsError(null);
            }}
            validate={(value) => {
              if (pauseMinutesRefused) return problemMessage(t, settingsError);
              return parse(value, PAUSE_MINUTES_MAX) === undefined
                ? t('admin.tv.settings.pauseMinutesRange')
                : null;
            }}
            validationBehavior="aria"
          />
        </SettingRow>
        <SettingRow
          label={t('admin.tv.settings.pauseBudget')}
          help={t('admin.tv.settings.pauseBudgetHelp')}
        >
          <TextField
            label={t('admin.tv.settings.pauseBudget')}
            hideLabel
            inputMode="numeric"
            value={draft.pauseBudgetGb}
            onChange={(value) => {
              setDraft((previous) => ({ ...previous, pauseBudgetGb: value }));
              if (pauseBudgetRefused) setSettingsError(null);
            }}
            validate={(value) => {
              if (pauseBudgetRefused) return problemMessage(t, settingsError);
              return parseBudget(value) === undefined
                ? t('admin.tv.settings.pauseBudgetRange')
                : null;
            }}
            validationBehavior="aria"
          />
        </SettingRow>
        {pauseStore.state === 'unusable' && (
          <Notice tone="warning" live={false}>
            {t('admin.tv.settings.pauseUnusable')}
          </Notice>
        )}
        <FactList
          facts={[
            [t('admin.tv.settings.pauseDir'), pauseStore.dir],
            [
              t('admin.tv.settings.pauseState'),
              t(`admin.tv.settings.pauseStates.${pauseStore.state}`),
            ],
            [t('admin.tv.settings.pauseUsage'), pauseUsage],
            [t('admin.tv.settings.pauseActive'), String(pauseStore.active)],
          ]}
        />
        <Text tone="secondary" variant="caption">
          {t('admin.tv.settings.pauseDirHelp')}
        </Text>
      </BandPanel>
      <SaveBar
        dirty={dirty}
        saving={save.isPending}
        onSave={() => {
          if (dirty && valid) save.mutate();
        }}
        onDiscard={() => {
          setDraft(draftOf(settings));
          setSlotDrafts({});
          setSlotErrors({});
          const signal = unmounted.current?.signal;
          void afterRender(signal).then(() => {
            if (!signal?.aborted) focusTitleIfLost(titleRef);
          });
        }}
      />
      {settingsError !== null &&
        !networksRefused &&
        !zappingRefused &&
        !pauseMinutesRefused &&
        !pauseBudgetRefused && <Notice tone="danger">{problemMessage(t, settingsError)}</Notice>}
      <CompanionCard arrive={showCompanion} onArrived={onArrived} />
      <GrantsPanel titleRef={titleRef} />
    </div>
  );
}
