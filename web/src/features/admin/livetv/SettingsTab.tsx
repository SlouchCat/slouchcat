import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { Notice, Skeleton } from '@/ui';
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
import { GrantsPanel } from './GrantsPanel';
import styles from './LiveTv.module.css';
import {
  liveSettingsQuery,
  liveTvKeys,
  updateLiveSettings,
  type LiveSettings,
  type LiveSettingsUpdate,
} from './queries';

/**
 * The ranges of the contract: run-on 0 to 300 s, channels without viewers 0 to 64 (7.2),
 * conversions for the browser at the same time 0 to 16 (20.2).
 */
const LINGER_MAX = 300;
const WARM_MAX = 64;
const CONVERSIONS_MAX = 16;

/** The form's state: numbers as typed, the networks of the home network one per line. */
interface Draft {
  lingerSeconds: string;
  maxWarm: string;
  maxConversions: string;
  homeNetworks: string;
}

const draftOf = (settings: LiveSettings): Draft => ({
  lingerSeconds: String(settings.lingerSeconds),
  maxWarm: String(settings.maxWarm),
  maxConversions: String(settings.maxConversions),
  homeNetworks: settings.homeNetworks.join('\n'),
});

/** The networks as typed: one per line (commas and spaces separate as well). */
const networksOf = (text: string) => text.split(/[\s,]+/).filter(Boolean);
const sameNetworks = (a: readonly string[], b: readonly string[]) =>
  a.length === b.length && a.every((net, index) => net === b[index]);

/** A whole number from 0 to `max` as typed, or undefined. */
const parse = (value: string, max: number) => {
  const text = value.trim();
  if (!/^\d+$/.test(text)) return undefined;
  const number = Number(text);
  return number <= max ? number : undefined;
};

interface SettingsTabProps {
  /** The page's h1: it takes the focus when «Verwerfen» went with the changes (ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
}

/**
 * «Einstellungen» (concept 31, 11.6, 7.2 and 8.6): how long a channel stays received after its
 * last viewer («Nachlauf»), how many channels the server receives without a viewer at most, how
 * many channels it converts for browsers at the same time (20.2), and the networks of the home network for «Nur im Heimnetz» (an entered list replaces the default
 * ranges, which the help names). All take effect at once; they save together with «Speichern».
 * Below the save bar, apart from that form, stand the network grants with «Entziehen».
 */
export function SettingsTab({ titleRef }: SettingsTabProps) {
  const { t } = useTranslation();
  const settings = useQuery(liveSettingsQuery);
  if (settings.isPending) return <Skeleton shape="block" />;
  if (settings.isError) return <Notice tone="danger" title={problemMessage(t, settings.error)} />;
  return <SettingsForm settings={settings.data} titleRef={titleRef} />;
}

function SettingsForm({
  settings,
  titleRef,
}: {
  settings: LiveSettings;
  titleRef: SettingsTabProps['titleRef'];
}) {
  const { t } = useTranslation();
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
  const linger = parse(draft.lingerSeconds, LINGER_MAX);
  const warm = parse(draft.maxWarm, WARM_MAX);
  const conversions = parse(draft.maxConversions, CONVERSIONS_MAX);
  const networks = networksOf(draft.homeNetworks);
  const networksChanged = !sameNetworks(networks, settings.homeNetworks);
  const update: LiveSettingsUpdate = {
    ...(linger !== undefined && linger !== settings.lingerSeconds ? { lingerSeconds: linger } : {}),
    ...(warm !== undefined && warm !== settings.maxWarm ? { maxWarm: warm } : {}),
    ...(conversions !== undefined && conversions !== settings.maxConversions
      ? { maxConversions: conversions }
      : {}),
    ...(networksChanged ? { homeNetworks: networks } : {}),
  };
  const valid = linger !== undefined && warm !== undefined && conversions !== undefined;
  const dirty =
    draft.lingerSeconds !== String(settings.lingerSeconds) ||
    draft.maxWarm !== String(settings.maxWarm) ||
    draft.maxConversions !== String(settings.maxConversions) ||
    networksChanged;

  const save = useMutation({
    mutationFn: () => updateLiveSettings(update),
    onSuccess: async (next) => {
      queryClient.setQueryData(liveSettingsQuery.queryKey, next);
      setDraft(draftOf(next));
      setMessage(t('admin.tv.settings.saved'));
      await queryClient.invalidateQueries({ queryKey: liveTvKeys.all });
    },
  });

  // The server names the field only (`homeNetworks` `invalid_value`), not the line.
  const networksRefused =
    isApiError(save.error) &&
    (save.error.problem?.errors ?? []).some((entry) => entry.field === 'homeNetworks');

  return (
    <div className={styles.tab}>
      <StatusRegion message={message} />
      <BandPanel title={t('admin.tv.settings.warmCard')} icon="activity">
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
              if (networksRefused) save.reset();
            }}
            validate={() => (networksRefused ? t('admin.tv.settings.homeNetworksInvalid') : null)}
            validationBehavior="aria"
          />
        </SettingRow>
      </BandPanel>
      <SaveBar
        dirty={dirty}
        saving={save.isPending}
        onSave={() => {
          if (dirty && valid) save.mutate();
        }}
        onDiscard={() => {
          setDraft(draftOf(settings));
          const signal = unmounted.current?.signal;
          void afterRender(signal).then(() => {
            if (!signal?.aborted) focusTitleIfLost(titleRef);
          });
        }}
      />
      {save.error && !networksRefused && (
        <Notice tone="danger">{problemMessage(t, save.error)}</Notice>
      )}
      <GrantsPanel titleRef={titleRef} />
    </div>
  );
}
