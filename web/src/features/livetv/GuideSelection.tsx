import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Chip } from '@/ui';
import { CellMenu, type CellMenuItem } from '@/ui/aria';
import { clockTime } from './programme';
import { GuideMarkLabel, isEmptyElsewhen, marksOf, type GuideCellChoice } from './GuideRows';
import type { LiveRecording } from './queries';
import { dayLabel, recordingReason } from './recordingText';
import styles from './Recordings.module.css';

// The choice at a cell of the programme guide (concept 32, 14.3, E-M1; `#web/programm-auswahl-*`):
// «Schauen» first and focused, below the recording's actions that apply: «Aufnehmen» for a
// programme without a recording that has not ended (or a cell without programme data that has the
// time now, C-1), «Aufnahme öffnen» and, with `canEdit` of the mark (V-6), «Aufnahme absagen» or «Aufnahme beenden» for one
// that is planned, waits or records; «Serienregel öffnen» for a programme of a series rule. The
// head names the programme, its marks and, for a waiting one, «Wartend» with the reason. The server
// decides what is marked and who may change it (9.2, 9.3, rule 12). Loaded on demand from the guide.

/** What a pick of the choice asks the page to do. */
export type GuideAction = 'watch' | 'record' | 'open' | 'stop' | 'cancel' | 'rule';

interface GuideSelectionProps {
  choice: GuideCellChoice;
  /** The page's clock: whether the programme has ended or runs. */
  now: number;
  /** The recording of the mark, when the lists of the account have it (wait reason, creator). */
  recording?: LiveRecording;
  onAction: (action: GuideAction) => void;
  onClose: () => void;
}

export function GuideSelection({ choice, now, recording, onAction, onClose }: GuideSelectionProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const { channel, programme } = choice;
  const mark = programme?.recording;
  const marks = programme ? marksOf(programme) : [];
  const ended = programme !== undefined && Date.parse(programme.end) <= now;
  const running = programme !== undefined && Date.parse(programme.start) <= now && !ended;

  const items: CellMenuItem[] = [
    {
      id: 'watch',
      label: t('liveTv.recordings.choice.watch'),
      description: t('liveTv.recordings.choice.watchHelp', { channel: channel.name }),
      icon: 'play',
    },
  ];
  if (!programme) {
    if (!isEmptyElsewhen(choice, now)) {
      items.push({
        id: 'record',
        label: t('liveTv.recordings.choice.record'),
        description: t('liveTv.recordings.choice.recordNoGuide'),
        icon: 'record',
      });
    }
  } else if (mark?.state === 'recording') {
    items.push({
      id: 'open',
      label: t('liveTv.recordings.choice.open'),
      // What it does on a recording that runs: it plays from its start (11.3, 14.5;
      // `#web/programm-auswahl-aufnahme-laeuft`; B7).
      description: t('liveTv.recordings.play.fromStart'),
      icon: 'play',
    });
    if (mark.canEdit) {
      items.push({
        id: 'stop',
        label: t('liveTv.recordings.choice.stop'),
        description: t('liveTv.recordings.choice.stopHelp'),
        icon: 'stop',
        danger: true,
      });
    }
  } else if (mark) {
    items.push({
      id: 'open',
      label: t('liveTv.recordings.choice.open'),
      // The action, not the state (the mark says that): the page of the recording (B5).
      description: t('liveTv.recordings.choice.openHelp'),
      icon: 'chevronRight',
    });
    if (mark.canEdit) {
      items.push({
        id: 'cancel',
        label: t('liveTv.recordings.choice.cancel'),
        // Whether the recording came from the rule the mark does not say; a programme that a
        // rule covers stands for it (code review H-7, a limit of the contract).
        description: t(
          programme.seriesRule
            ? 'liveTv.recordings.choice.cancelRuleHelp'
            : 'liveTv.recordings.choice.cancelHelp',
        ),
        icon: 'close',
        danger: true,
      });
    }
  } else if (!ended) {
    items.push({
      id: 'record',
      label: t('liveTv.recordings.choice.record'),
      description: t(
        running ? 'liveTv.recordings.choice.recordNow' : 'liveTv.recordings.choice.recordHelp',
      ),
      icon: 'record',
    });
  }
  if (programme?.seriesRule) {
    items.push({
      id: 'rule',
      label: t('liveTv.recordings.choice.rule'),
      description: t('liveTv.recordings.choice.ruleHelp', { channel: channel.name }),
      icon: 'stack',
    });
  }

  const title = programme?.title ?? channel.name;
  const when = programme
    ? `${dayLabel(t, programme.start, now, locale)} ${t('liveTv.times', {
        start: clockTime(Date.parse(programme.start), locale),
        end: clockTime(Date.parse(programme.end), locale),
      })}`
    : t('liveTv.noGuide');
  const reason = recording && mark?.state === 'waiting' ? recordingReason(t, recording) : null;
  const head = (
    <>
      <p className={styles.choiceTitle}>{title}</p>
      <p className={styles.choiceLine}>{[channel.name, when].join(t('format.separator'))}</p>
      {programme?.subtitle && <p className={styles.choiceLine}>{programme.subtitle}</p>}
      {marks.length > 0 && (
        <p className={styles.choiceMarks}>
          {marks.map((entry) => (
            <GuideMarkLabel key={entry} mark={entry} />
          ))}
        </p>
      )}
      {mark?.state === 'waiting' && (
        <p className={styles.choiceWait}>
          <Chip tone="warning" icon="clock">
            {t('liveTv.recordings.state.waiting')}
          </Chip>
          {reason && <span>{reason}</span>}
        </p>
      )}
      {recording?.createdByProfile && (
        <p className={styles.choiceLine}>
          {t('liveTv.recordings.createdBy', { name: recording.createdByProfile })}
        </p>
      )}
    </>
  );

  return (
    <CellMenu
      anchor={choice.anchor}
      label={t('liveTv.recordings.choice.label', { title })}
      head={head}
      items={items}
      onAction={(id) => onAction(id as GuideAction)}
      onClose={onClose}
    />
  );
}
