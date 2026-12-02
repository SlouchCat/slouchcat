import type { TFunction } from 'i18next';
import { imageUrl } from '@/api/client';
import { currentLanguage, intlLocale } from '@/i18n';
import type { ChannelStatusInfo } from '@/ui';
import type { LiveChannel } from './queries';
import { clockOf, MINUTE, progressOf, rangeOf } from './time';

// Texts of a channel for the UI. The categories come from the locale files (E-28-18 (a)); the
// countries and languages of the filters from the browser (LiveChannelsPage, Intl.DisplayNames).

export const categoryName = (t: TFunction, category: string) =>
  t(`live.category.${category}`, { defaultValue: category });

/**
 * The line under a channel's name in rows, tiles and the player's list: what runs now («Beispielshow
 * · 20:10–22:00») and next («Danach 22:00 Nachrichten», stage 2, 14 section 3.2), or «Keine
 * Programmdaten» (muted) without programme data, and what the channel lacks («Nur Ton», «Ohne
 * Ton»). `now` and `next` come only from `listLiveChannels` with `now=true`. Country, language and
 * category stay with the filters: the mockups show none of them in a row.
 */
export function channelCaption(
  t: TFunction,
  channel: LiveChannel,
  language = intlLocale(currentLanguage()),
): string {
  const programme = [
    channel.now
      ? `${channel.now.title} · ${rangeOf(t, channel.now.start, channel.now.stop, language)}`
      : undefined,
    channel.next
      ? `${t('live.epg.next')} ${clockOf(channel.next.start, language)} ${channel.next.title}`
      : undefined,
  ].filter(Boolean);
  const parts = [
    ...(programme.length > 0 ? programme : [t('live.epg.none')]),
    channel.noVideo ? t('live.channels.noVideo') : undefined,
    channel.noAudio ? t('live.channels.noAudio') : undefined,
  ];
  return parts.filter(Boolean).join(' · ');
}

/**
 * The progress of the programme running now on a channel (`listLiveChannels` with `now=true`):
 * the bar and its spoken text («noch 64 Min.»); none without an end or without programme data.
 */
export function channelProgress(
  t: TFunction,
  programme: { start: number; stop?: number } | undefined,
  now = Date.now(),
): { value: number; label: string } | undefined {
  if (!programme) return undefined;
  const value = progressOf(programme.start, programme.stop, now);
  if (value === undefined || programme.stop === undefined) return undefined;
  const minutes = Math.max(1, Math.ceil((programme.stop - now) / MINUTE));
  return { value, label: t('live.epg.remaining', { minutes }) };
}

/**
 * Why a channel does not play: «Gestört» and «Gerade nicht erreichbar» (14 section 3.2), or «Noch
 * nicht freigegeben» when it waits for a confirmation of the administrator (contract 1.50.0): for
 * every profile, so no right of the profile and no age limit, and who can change it (never an
 * address, a host or the source's name); since contract 1.54.0 «Ausgeschaltet» when every source of
 * the channel is off. Every other state, also one a newer server adds, says nothing, as `unknown`
 * does.
 */
export function channelStatus(t: TFunction, channel: LiveChannel): ChannelStatusInfo | undefined {
  switch (channel.state) {
    case 'disturbed':
      return {
        kind: 'disturbed',
        label: t('live.channels.disturbed'),
        text: t('live.channels.unavailable'),
      };
    case 'not_permitted':
      return {
        kind: 'notPermitted',
        label: t('live.channels.notPermitted'),
        text: t('live.channels.notPermittedText'),
      };
    case 'source_off':
      // Every source of the channel is switched off (contract 1.54.0; seventh addendum to question
      // 37, point 7; Z-7b): who can change it, never the source's name.
      return {
        kind: 'sourceOff',
        label: t('live.channels.sourceOff'),
        text: t('live.channels.notPermittedText'),
      };
    default:
      return undefined;
  }
}

/**
 * Nobody can watch the channel now (`not_permitted`, since contract 1.54.0 also `source_off`):
 * nothing «läuft» on it.
 */
export const isBlocked = (channel: Pick<LiveChannel, 'state'>) =>
  channel.state === 'not_permitted' || channel.state === 'source_off';

/**
 * The status beside a programme: «Noch nicht freigegeben» of every programme that is not over, also
 * a coming one beside «Erinnern»; «Gestört» only of the running one, it may be gone by then.
 */
export function programmeStatus(
  t: TFunction,
  channel: LiveChannel,
  running: boolean,
): ChannelStatusInfo | undefined {
  return running || isBlocked(channel) ? channelStatus(t, channel) : undefined;
}

/** A channel without programme data plays all the same, unless nobody can watch it. */
export const noProgrammeText = (t: TFunction, channel: LiveChannel) =>
  t(channel.hasEpg === false && !isBlocked(channel) ? 'live.epg.noneButPlays' : 'live.epg.none');

/**
 * What a press on a channel's tile or row does («Einschalten»): hidden text after the name, so the
 * accessible name starts with what shows («3 SRF info Einschalten Keine Programmdaten»).
 */
export const channelWatchAction = (t: TFunction) => t('live.channels.menu.watch');

/** The logo's URL; a channel without a stored logo (no hash) shows its initials, unasked. */
export const channelLogo = (channel: LiveChannel, size: 'w96' | 'w256' = 'w96') =>
  channel.logo.hash ? imageUrl({ url: channel.logo.url.replace('/w256', `/${size}`) }) : undefined;

/** «3 SRF info» or the name alone. */
export const channelTitle = (channel: Pick<LiveChannel, 'name' | 'number'>) =>
  channel.number === undefined ? channel.name : `${channel.number} ${channel.name}`;

/** The heart's texts and action of a channel. */
export function favoriteOf(
  t: TFunction,
  channel: LiveChannel,
  toggle: (channel: LiveChannel) => void,
) {
  return {
    pressed: channel.favorite,
    label: t(channel.favorite ? 'live.channels.favorite.remove' : 'live.channels.favorite.add', {
      name: channel.name,
    }),
    onPress: () => toggle(channel),
  };
}
