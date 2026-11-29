import type { TFunction } from 'i18next';
import { imageUrl } from '@/api/client';
import { countryName, radioLanguageName } from '@/app/radio/labels';
import type { LiveChannel } from './queries';

// Texts of a channel for the UI. Countries and languages come from the browser (Intl.DisplayNames),
// the categories from the locale files (E-28-18 (a)).

export const categoryName = (t: TFunction, category: string) =>
  t(`live.category.${category}`, { defaultValue: category });

/** «Schweiz · Deutsch · Nachrichten»: what is known about the channel, in that order. */
export function channelCaption(t: TFunction, language: string, channel: LiveChannel): string {
  const parts = [
    channel.country ? countryName(language, channel.country) : undefined,
    channel.language ? radioLanguageName(language, channel.language) : undefined,
    ...(channel.categories ?? []).slice(0, 2).map((category) => categoryName(t, category)),
    channel.noVideo ? t('live.channels.noVideo') : undefined,
    channel.noAudio ? t('live.channels.noAudio') : undefined,
  ];
  return parts.filter(Boolean).join(' · ');
}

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
