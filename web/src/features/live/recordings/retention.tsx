import type { TFunction } from 'i18next';
import { useCallback, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { Notice, useSpatialHold } from '@/ui';
import {
  AriaButton,
  FormDialog,
  RadioGroup,
  StatusRegion,
  Switch,
  useStatusMessage,
} from '@/ui/aria';
import { useUpdateRecording, type LiveRecordingBrief, type LiveRetention } from './api';
import styles from '../Live.module.css';

// LD-11 «Aufbewahrung ändern» (concept 28, 14 section 5.11) and the retention field of LD-01 and
// LD-03: until the profile deletes it or 7, 14, 30 or 90 days from the end of the recording
// (11 8.2). Only what the profile chose deletes a recording by itself (E-28-47 (a)). A recording of
// a rule with «Behalte die letzten N» (stage 6) has the switch «Diese Folge immer behalten (zählt
// nicht zu den N)» (`keep`); while it is on, the days do not apply (`kept` goes first, Z-12), so
// the field rests (Auslegung der Bau-Session).

/** The choices of «Aufbewahren»; 0 = «bis du löschst» (the default, 03 DR-18). */
export const RETENTIONS: readonly LiveRetention[] = [0, 7, 14, 30, 90];

/** «bis du löschst» or «30 Tage». */
export const retentionLabel = (t: TFunction, days: LiveRetention) =>
  days === 0
    ? t('live.recordings.retention.untilDeleted')
    : t('live.recordings.retention.days', { count: days });

/** The retention a row has now, as a choice of the field. */
export const retentionOf = (row: Pick<LiveRecordingBrief, 'retention'>): LiveRetention =>
  row.retention.mode === 'days' && row.retention.days !== undefined ? row.retention.days : 0;

/** LD-11 for a page: `edit(recording)` opens it. */
export function useRetentionDialog() {
  const { t } = useTranslation();
  const [target, setTarget] = useState<LiveRecordingBrief | null>(null);
  const [days, setDays] = useState<LiveRetention>(0);
  const [always, setAlways] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [message, say] = useStatusMessage();
  const update = useUpdateRecording();
  useSpatialHold(target !== null);

  const edit = useCallback((recording: LiveRecordingBrief) => {
    setError(null);
    setDays(retentionOf(recording));
    setAlways(recording.retention.keepLast !== undefined && recording.retention.mode === 'kept');
    setTarget(recording);
  }, []);
  const close = () => setTarget(null);

  // The N of the rule of the recording (contract 1.53.0); absent for every other recording.
  const keepLast = target?.retention.keepLast;

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!target || update.isPending) return;
    update.mutate(
      {
        id: target.id,
        body: {
          retentionDays: days,
          rev: target.rev,
          ...(keepLast !== undefined
            ? { keep: always }
            : // «behalten» gives way to a period the profile chooses now.
              target.retention.mode === 'kept' && days > 0 && { keep: false }),
        },
      },
      {
        onSuccess: () => {
          close();
          say(t('live.recordings.retention.saved'));
        },
        onError: (cause) => setError(problemMessage(t, cause)),
      },
    );
  };

  const dialog = target && (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) close();
      }}
      title={t('live.recordings.retention.title')}
      description={target.title}
      initialFocus="input:checked:not(:disabled)"
    >
      <form className={styles.form} onSubmit={onSubmit}>
        {error && <Notice tone="danger" title={error} />}
        <RetentionField
          value={days}
          onChange={setDays}
          isDisabled={always}
          // Why the days are locked: they rest while the episode is always kept.
          description={always ? t('live.recordings.retention.daysResting') : undefined}
        />
        {keepLast !== undefined && (
          <Switch isSelected={always} onChange={setAlways}>
            {t('live.recordings.retention.keepAlways', { count: keepLast })}
          </Switch>
        )}
        <p className={styles.hint}>{t('live.recordings.retention.auto')}</p>
        <div className={styles.dialogActions}>
          <span className={styles.spacer} />
          <AriaButton variant="ghost" onPress={close}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton type="submit" variant="primary" isPending={update.isPending}>
            {t('common.save')}
          </AriaButton>
        </div>
      </form>
    </FormDialog>
  );

  return { edit, dialog, status: <StatusRegion message={message} /> };
}

/** The field «Aufbewahren» of LD-01, LD-03 and LD-11. */
export function RetentionField({
  value,
  onChange,
  isDisabled,
  description,
}: {
  value: LiveRetention;
  onChange: (days: LiveRetention) => void;
  isDisabled?: boolean;
  /** A sentence instead of «Gezählt ab dem Ende der Aufnahme.» (LD-11: why the days rest). */
  description?: string;
}) {
  const { t } = useTranslation();
  return (
    <RadioGroup
      label={t('live.recordings.retention.label')}
      description={description ?? t('live.recordings.retention.fromEnd')}
      value={String(value)}
      onChange={(next) => onChange(Number(next) as LiveRetention)}
      orientation="vertical"
      isDisabled={isDisabled}
      options={RETENTIONS.map((days) => ({ value: String(days), label: retentionLabel(t, days) }))}
    />
  );
}
