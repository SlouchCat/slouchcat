import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { ButtonLink, Chip, FactList, Text, useSpatialHold } from '@/ui';
import { paths } from '@/app/paths';
import { AriaButton, FormDialog } from '@/ui/aria';
import { ChannelLogo } from './NowNext';
import { clockTime } from './programme';
import type { LiveChannel, LiveRecording } from './queries';
import { dayLabel, recordingReason, recordingTitle } from './recordingText';
import styles from './Recordings.module.css';

interface PlannedDialogProps {
  recording: LiveRecording;
  /** The channel of the recording as the channel list knows it, for its logo. */
  channel?: Pick<LiveChannel, 'id' | 'logoVersion'>;
  now: number;
  /** «Planung entfernen»: the page cancels the recording without a further question (14.4). */
  onRemove: () => void;
  onClose: () => void;
}

/**
 * «Geplante Aufnahme» or «Wartende Aufnahme» (concept 32, 14.4; `#web/aufnahmen-geplant`): what
 * the menu «…» of a planned row opens: title, state, the wait reason, channel, day, time, kind and
 * «Erstellt von». With `canEdit` (V-6) «Planung entfernen», which cancels without a further
 * question; an episode of a series rule says that the rule does not plan it again (7.1). Without
 * the right a sentence says who may (9.2). Loaded on demand from a browsing page; it holds the
 * page's arrow keys while open. «Aufnahme öffnen» leads to the page of the recording (B5).
 */
export function PlannedDialog({ recording, channel, now, onRemove, onClose }: PlannedDialogProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  useSpatialHold(true);
  const waiting = recording.state === 'waiting';
  const title = recordingTitle(recording);
  const reason = waiting ? recordingReason(t, recording) : null;
  const facts: [string, string][] = [
    [t('liveTv.recordings.planned.channel'), recording.channelName],
    [t('liveTv.recordings.planned.day'), dayLabel(t, recording.start, now, locale)],
    [
      t('liveTv.recordings.planned.time'),
      t('liveTv.times', {
        start: clockTime(Date.parse(recording.start), locale),
        end: clockTime(Date.parse(recording.end), locale),
      }),
    ],
    [t('liveTv.recordings.planned.kind'), t(`liveTv.recordings.kindLong.${recording.kind}`)],
    ...(recording.createdByProfile
      ? [[t('liveTv.recordings.planned.createdBy'), recording.createdByProfile] as [string, string]]
      : []),
  ];
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t(
        waiting ? 'liveTv.recordings.planned.titleWaiting' : 'liveTv.recordings.planned.title',
      )}
    >
      <div className={styles.dialogForm}>
        <div className={styles.dialogHead}>
          {channel && <ChannelLogo channel={channel} className={styles.dialogLogo} />}
          <div className={styles.dialogText}>
            <p className={styles.dialogProgramme}>{title}</p>
            <span>
              <Chip tone={waiting ? 'warning' : 'outline'} icon="clock">
                {t(`liveTv.recordings.state.${recording.state}`)}
              </Chip>
            </span>
          </div>
        </div>
        {reason && <Text tone="secondary">{reason}</Text>}
        <FactList facts={facts} />
        {recording.canEdit ? (
          recording.kind === 'series' && (
            <Text tone="secondary" variant="caption">
              {t('liveTv.recordings.planned.seriesNote')}
            </Text>
          )
        ) : (
          <Text tone="secondary" variant="caption">
            {t('liveTv.recordings.planned.notYours')}
          </Text>
        )}
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.close')}
          </AriaButton>
          <ButtonLink
            variant="secondary"
            icon="chevronRight"
            href={paths.tvRecording(recording.id)}
          >
            {t('liveTv.recordings.choice.open')}
          </ButtonLink>
          {recording.canEdit && (
            <AriaButton
              variant="danger"
              icon="close"
              onPress={() => {
                onClose();
                onRemove();
              }}
            >
              {t('liveTv.recordings.planned.remove')}
            </AriaButton>
          )}
        </div>
      </div>
    </FormDialog>
  );
}
