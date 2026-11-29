import type { TFunction } from 'i18next';
import { imageUrl } from '@/api/client';
import type { LiveChannel } from './queries';

// Texts of a channel for the UI. The categories come from the locale files (E-28-18 (a)); the
// countries and languages of the filters from the browser (LiveChannelsPage, Intl.DisplayNames).

export const categoryName = (t: TFunction, category: string) =>
  t(`live.category.${category}`, { defaultValue: category });

/**
 * The line under a channel's name in rows, tiles and the player's list: «Keine Programmdaten»
 * (muted, 14 section 3.2; the programme comes with stage 2, as in the apps) and what the channel
 * lacks («Nur Ton», «Ohne Ton»). Country, language and category stay with the filters: the
 * mockups show none of them in a row.
 */
export function channelCaption(t: TFunction, channel: LiveChannel): string {
  const parts = [
    t('live.epg.none'),
    channel.noVideo ? t('live.channels.noVideo') : undefined,
    channel.noAudio ? t('live.channels.noAudio') : undefined,
  ];
  return parts.filter(Boolean).join(' · ');
}

/** A disturbed channel: the word «Gestört» and «Gerade nicht erreichbar» (14 section 3.2). */
export const channelDisturbed = (t: TFunction, channel: LiveChannel) =>
  channel.state === 'disturbed'
    ? { label: t('live.channels.disturbed'), text: t('live.channels.unavailable') }
    : undefined;

/** The accessible name of a channel's tile or row: what a press does («3 SRF info einschalten»). */
export const channelWatchLabel = (t: TFunction, channel: Pick<LiveChannel, 'name' | 'number'>) =>
  channel.number === undefined
    ? t('live.channels.watch', { name: channel.name })
    : t('live.channels.watchNumber', { number: channel.number, name: channel.name });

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
