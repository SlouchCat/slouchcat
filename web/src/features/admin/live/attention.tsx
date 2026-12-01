import type { TFunction } from 'i18next';
import { paths } from '@/app/paths';
import { TextLink } from '@/ui';
import type { Hint } from '../server/parts';
import { epgMappingHref, epgSourceHref } from './epgFormat';
import { attentionText, attentionTone, clockText } from './format';
import { targetsHref } from './netTargets';
import type { LiveAttention } from './types';

/** Where an entry of «Braucht Aufmerksamkeit» leads (15 section 3.1). */
function attentionHref(entry: LiveAttention): string {
  // Programme data (stage 2): the EPG source with its runs, the channels without a mapping, jobs.
  if (entry.kind === 'epg_import_failed' || entry.kind === 'epg_held')
    return entry.epgSourceId === undefined ? paths.adminLiveEpg : epgSourceHref(entry.epgSourceId);
  if (entry.kind === 'channels_without_epg') return epgMappingHref('missing');
  if (entry.kind === 'reminders_paused') return `${paths.adminJobs}?tab=livetv`;
  // A deferred permanent channel (stage 3): the receivers, where it shows with its cause.
  if (entry.kind === 'channel_deferred') return paths.adminLiveStreams;
  // The location of Timeshift (stage 4) or of the recordings (stage 5): its card on LA-16.
  if (entry.kind === 'storage_problem') return `${paths.adminLiveStorage}?tab=storage`;
  // The byte budget is set on LA-09 (stage 5: too small for the recordings).
  if (entry.kind === 'recording_budget_low') return paths.adminLiveReception;
  if (
    (entry.kind === 'channel_disturbed' || entry.kind === 'multicast_no_packets') &&
    entry.channelId !== undefined
  )
    return `${paths.adminLiveDiagnostics}?channel=${entry.channelId}`;
  if (entry.sourceId !== undefined) {
    // Targets that are not confirmed (stage 3): straight to «Ziele im Heimnetz» of the source.
    if (entry.kind === 'source_not_permitted') return targetsHref(entry.sourceId);
    // A failed or held back import opens the source's last runs (LA-02), the way to LA-04.
    return entry.kind === 'source_import_failed' || entry.kind === 'source_held'
      ? `${paths.adminLiveSources}?open=${entry.sourceId}`
      : paths.adminLiveSource(entry.sourceId);
  }
  return paths.adminLiveDiagnostics;
}

const LINK_KEY = {
  channel_disturbed: 'admin.live.attention.link.diagnostics',
  source_import_failed: 'admin.live.attention.link.source',
  source_access_check: 'admin.live.attention.link.edit',
  source_host_mismatch: 'admin.live.attention.link.edit',
  multicast_no_packets: 'admin.live.attention.link.diagnostics',
  source_held: 'admin.live.attention.link.source',
  epg_import_failed: 'admin.live.attention.link.epgSource',
  epg_held: 'admin.live.attention.link.epgSource',
  channels_without_epg: 'admin.live.attention.link.mapping',
  reminders_paused: 'admin.live.attention.link.jobs',
  channel_deferred: 'admin.live.attention.link.streams',
  source_not_permitted: 'admin.live.netTargets.free',
  storage_problem: 'admin.live.attention.link.storage',
  recording_budget_low: 'admin.live.attention.link.reception',
} as const;

/**
 * The entries of «Braucht Aufmerksamkeit» as hints of the overview (HintList): sources whose
 * channels wait for «Ziele im Heimnetz» first (`source_not_permitted`, which the server keeps beyond
 * its 50 entries: so it never ends below them), then errors, then warnings, newest first within
 * each; each with its sentence and the link to its page. The administration's overview (LA-20)
 * shows the first few of them.
 */
export function liveHints(
  t: TFunction,
  attention: readonly LiveAttention[],
  now: number,
  locale: string,
): Hint[] {
  return [...attention]
    .sort(
      (a, b) =>
        Number(a.kind !== 'source_not_permitted') - Number(b.kind !== 'source_not_permitted') ||
        Number(attentionTone(a) !== 'danger') - Number(attentionTone(b) !== 'danger') ||
        b.since - a.since,
    )
    .map((entry, index) => ({
      key: `${entry.kind}:${entry.channelId ?? entry.sourceId ?? entry.epgSourceId ?? index}`,
      place: 'overview',
      tone: attentionTone(entry),
      title: attentionText(t, entry, clockText(entry.since, now, locale)),
      action: (
        <TextLink href={attentionHref(entry)}>
          {t(
            LINK_KEY[entry.kind as keyof typeof LINK_KEY] ??
              'admin.live.attention.link.diagnostics',
          )}
        </TextLink>
      ),
    }));
}
