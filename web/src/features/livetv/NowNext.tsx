import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { ProgressBar } from '@/ui';
import { clockTime, nowNextAt, progressOf, type LiveProgrammeBrief } from './programme';
import { liveLogoUrl, type LiveChannel } from './queries';
import styles from './LiveTv.module.css';

// Now and next of a channel and its logo (concept 31, 11.5), shared by the channel list, the
// overlay of the full screen and the guide.

/**
 * The logo of a channel from the server's cache; nothing without one or when it does not load, so
 * number and name stand as before and there is never a broken picture. Decorative: the line names
 * the channel. `reserve` keeps the logo's place empty instead, so the lines of a list where some
 * channels have a logo line up.
 */
export function ChannelLogo({
  channel,
  reserve = false,
}: {
  channel: Pick<LiveChannel, 'id' | 'logoVersion'>;
  reserve?: boolean;
}) {
  const [failed, setFailed] = useState<string | null>(null);
  const src = liveLogoUrl(channel);
  if (!src || failed === src) {
    return reserve ? <span className={styles.logo} aria-hidden="true" /> : null;
  }
  return (
    <img
      className={styles.logo}
      src={src}
      alt=""
      loading="lazy"
      decoding="async"
      onError={() => setFailed(src)}
    />
  );
}

/** «20:15 – 21:45» on the browser's clock. */
export function useProgrammeTimes() {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  return (programme: { start: string; end: string }) =>
    t('liveTv.times', {
      start: clockTime(Date.parse(programme.start), locale),
      end: clockTime(Date.parse(programme.end), locale),
    });
}

interface NowNextProps {
  channel: Pick<LiveChannel, 'now' | 'next'>;
  /** The clock of the page (useProgrammeClock). */
  now: number;
  /** `list`: one line each in a row of the list; `overlay`: with times, in the full screen. */
  variant: 'list' | 'overlay';
}

/**
 * The programme running now with its progress and the one after it. Without programme data the
 * overlay says «Keine Programmdaten»; a line of the list then stays as it was (number and name).
 */
export function NowNextLines({ channel, now, variant }: NowNextProps) {
  const { t } = useTranslation();
  const times = useProgrammeTimes();
  const shown = nowNextAt(channel, now);
  if (!shown.now && !shown.next) {
    return variant === 'overlay' ? <p className={styles.noGuide}>{t('liveTv.noGuide')}</p> : null;
  }
  const line = (label: string, programme: LiveProgrammeBrief, current: boolean) => (
    <span className={current ? styles.nowLine : styles.nextLine}>
      <span className={styles.programmeLabel}>{label}</span>
      {variant === 'overlay' && <span className={styles.programmeTime}>{times(programme)}</span>}
      <span className={styles.programmeTitle}>{programme.title}</span>
    </span>
  );
  return (
    <span className={variant === 'overlay' ? styles.nowNextOverlay : styles.nowNextList}>
      {shown.now && (
        <>
          {line(t('liveTv.now'), shown.now, true)}
          <span className={styles.programmeProgress}>
            <ProgressBar
              value={progressOf(shown.now, now)}
              label={t('liveTv.progress', { title: shown.now.title })}
            />
          </span>
        </>
      )}
      {shown.next && line(t('liveTv.next'), shown.next, false)}
    </span>
  );
}
