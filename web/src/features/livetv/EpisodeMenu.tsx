import { useTranslation } from 'react-i18next';
import { useSpatialHold } from '@/ui';
import { CellMenu, type CellMenuItem } from '@/ui/aria';
import type { LiveRecording } from './queries';
import { recordingPlayTarget } from './recordingPlayback';
import styles from './Recordings.module.css';

/** What a pick of the menu of an episode asks the page to do. */
export type EpisodeAction = 'play' | 'match' | 'delete' | 'stop';

interface EpisodeMenuProps {
  recording: LiveRecording;
  /** «E02 · Zwischenlandung»: what the menu acts on. */
  name: string;
  /** The button «…» the menu stands at; the focus returns to it. */
  anchor: Element;
  onAction: (action: EpisodeAction) => void;
  onClose: () => void;
}

/**
 * The menu «…» of one episode on the page of its series (concept 32, 14.4, E-M6;
 * `#web/serie-menue-folge`, `#web/folgenmenue`): its actions act on this episode only, never on
 * the series. «Abspielen» (or «Fortsetzen») plays it, «Zuordnung korrigieren» opens «Metadaten korrigieren» for
 * it, «Löschen» asks first; an episode that records now has «Aufnahme beenden» instead of those two
 * (asks first; design review B5–B7, W-3). Shown only with `canEdit` of the server (9.2). Loaded on demand
 * from the browsing page (react-aria); it holds the page's arrow keys while open.
 */
export function EpisodeMenu({ recording, name, anchor, onAction, onClose }: EpisodeMenuProps) {
  const { t } = useTranslation();
  useSpatialHold(true);
  const items: CellMenuItem[] = [];
  // «Abspielen» or «Fortsetzen» first, where there is something to play (B7).
  const play = recordingPlayTarget(t, recording);
  if (play) items.push({ id: 'play', label: play.label, icon: 'play' });
  if (recording.canEdit && recording.state === 'recording') {
    items.push({
      id: 'stop',
      label: t('liveTv.recordings.choice.stop'),
      icon: 'stop',
      danger: true,
    });
  } else if (recording.canEdit) {
    items.push({
      id: 'match',
      label: t('liveTv.recordings.match.button'),
      icon: 'pen',
    });
    items.push({
      id: 'delete',
      label: t('liveTv.recordings.delete.button'),
      description: t('liveTv.recordings.episodeMenu.deleteHelp'),
      icon: 'trash',
      danger: true,
    });
  }
  return (
    <CellMenu
      anchor={anchor}
      label={t('liveTv.recordings.planned.menu', { name })}
      head={
        <>
          <p className={styles.choiceTitle}>{name}</p>
          <p className={styles.choiceLine}>{t('liveTv.recordings.episodeMenu.scope')}</p>
        </>
      }
      items={items}
      onAction={(id) => onAction(id as EpisodeAction)}
      onClose={onClose}
    />
  );
}
