import type { TFunction } from 'i18next';
import { paths } from '@/app/paths';
import { TextLink } from '@/ui';
import type { Hint } from '../server/parts';
import { attentionText, attentionTone, clockText } from './format';
import type { LiveAttention } from './types';

/** Where an entry of «Braucht Aufmerksamkeit» leads (15 section 3.1). */
function attentionHref(entry: LiveAttention): string {
  if (
    (entry.kind === 'channel_disturbed' || entry.kind === 'multicast_no_packets') &&
    entry.channelId !== undefined
  )
    return `${paths.adminLiveDiagnostics}?channel=${entry.channelId}`;
  if (entry.sourceId !== undefined) {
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
} as const;

/**
 * The entries of «Braucht Aufmerksamkeit» as hints of the overview (HintList): errors first, then
 * warnings, newest first within each; each with its sentence and the link to its page. The
 * administration's overview (LA-20) shows the first few of them.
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
        Number(attentionTone(a) !== 'danger') - Number(attentionTone(b) !== 'danger') ||
        b.since - a.since,
    )
    .map((entry, index) => ({
      key: `${entry.kind}:${entry.channelId ?? entry.sourceId ?? index}`,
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
