import { useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { paths } from '@/app/paths';
import { notificationsQuery, useMarkReadMutation } from '@/features/discover/queries';
import { Button, ButtonLink, Icon } from '@/ui';
import styles from './ReminderBand.module.css';

/** A reminder is worth the band until this long after its programme began (09 10.4: missed). */
const RELEVANT_MS = 10 * 60_000;
/** Bands closed in this tab, so a page change does not bring them back before the bell is read. */
const CLOSED_KEY = 'slouchcat.reminderBand.closed';

function closedIds(): number[] {
  try {
    const value: unknown = JSON.parse(sessionStorage.getItem(CLOSED_KEY) ?? '[]');
    return Array.isArray(value) ? value.filter((id): id is number => typeof id === 'number') : [];
  } catch {
    return [];
  }
}

/**
 * «Tatort beginnt in 5 Min. auf SRF 1» (concept 28, 14 section 3.13): when a reminder fires while
 * the app is open, a band at the top with «Einschalten» and «Schliessen» that pushes the page down
 * (as in the apps); it stays until one is pressed (its text is a live region; the band takes no
 * focus). It reads the newest entry of the bell, which the header asks for every 30 s anyway
 * (`notificationsQuery`): no request of its own, no new server operation. Either button marks the entry read; the bell keeps it.
 */
export function ReminderBand() {
  const { t } = useTranslation();
  const inbox = useQuery(notificationsQuery);
  const markRead = useMarkReadMutation();
  const [closed, setClosed] = useState<number[]>(closedIds);
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 15_000);
    return () => window.clearInterval(timer);
  }, []);

  const entry = inbox.data?.notifications[0];
  const live = entry?.kind === 'live_reminder' ? entry.live : undefined;
  if (!entry || !live || live.at === undefined || entry.readAt || closed.includes(entry.id)) {
    return null;
  }
  if (now > live.at + RELEVANT_MS) return null;

  const close = () => {
    const next = [...closed, entry.id];
    setClosed(next);
    sessionStorage.setItem(CLOSED_KEY, JSON.stringify(next.slice(-20)));
    markRead.mutate(entry.id);
  };
  const minutes = Math.ceil((live.at - now) / 60_000);
  const values = {
    title: live.title ?? t('notifications.live.programme'),
    channel: live.channelName ?? '',
    minutes,
  };
  const text =
    minutes > 0 ? t('live.reminder.startsIn', values) : t('live.reminder.startsNow', values);

  return (
    // The text alone is the live region (read once when it comes); the buttons stand beside it.
    <div className={styles.band} data-testid="reminder-band">
      <Icon name="reminder" />
      <p className={styles.text} role="status">
        {text}
      </p>
      <div className={styles.actions}>
        {live.channelId !== undefined && (
          <ButtonLink
            variant="primary"
            size="sm"
            icon="play"
            href={paths.liveWatch(live.channelId)}
            onClick={close}
          >
            {t('live.reminder.switchOn')}
          </ButtonLink>
        )}
        <Button variant="ghost" size="sm" icon="close" onPress={close}>
          {t('common.close')}
        </Button>
      </div>
    </div>
  );
}
