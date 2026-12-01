import { useCallback, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import { Notice, useSpatialHold } from '@/ui';
import { AriaButton, FormDialog, StatusRegion, useStatusMessage } from '@/ui/aria';
import { useDeleteRecording, useDeleteRecordings, useStopRecording } from './api';
import { gb } from './format';
import styles from '../Live.module.css';

// LD-06 «Löschen und Abbrechen» (concept 28, 14 section 5.6): one recording, several (LS-08
// «Auswählen»), a running one («Nur stoppen» or «Stoppen und löschen»: the server deletes no running
// recording, so it is two requests), one of a profile with an age limit (LS-14, «Mia sieht die
// Aufnahme danach nicht mehr.») and an appointment that is not to be recorded. The focus starts on
// the harmless button.

export type DeleteTarget =
  | {
      kind: 'recording';
      id: string;
      title: string;
      bytes?: number;
      /** It is being written: stop first. */
      running?: boolean;
      /** The profile it belongs to, when the primary profile deletes it (LS-14). */
      ownerName?: string;
    }
  | { kind: 'many'; ids: string[]; bytes: number }
  | { kind: 'appointment'; id: string; title: string; when: string };

/** The dialog and the status line of LD-06 for a page; `onDeleted` runs after a deletion. */
export function useDeleteDialog(onDeleted?: (ids: string[]) => void) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const [target, setTarget] = useState<DeleteTarget | null>(null);
  const harmless = useRef<HTMLButtonElement>(null);
  const [error, setError] = useState<string | null>(null);
  const [message, say] = useStatusMessage();
  const removeOne = useDeleteRecording();
  const removeMany = useDeleteRecordings();
  const stop = useStopRecording();
  useSpatialHold(target !== null);

  const ask = useCallback((next: DeleteTarget) => {
    setError(null);
    setTarget(next);
  }, []);
  const close = () => setTarget(null);
  const pending = removeOne.isPending || removeMany.isPending || stop.isPending;

  const failed = (cause: unknown) => setError(problemMessage(t, cause));

  const deleteOne = async (id: string, running: boolean | undefined) => {
    if (running) await stop.mutateAsync(id);
    await removeOne.mutateAsync(id);
  };

  const confirm = () => {
    if (!target || pending) return;
    if (target.kind === 'many') {
      removeMany.mutate(target.ids, {
        onSuccess: (result) => {
          close();
          const running = result.skipped.filter((entry) => entry.reason === 'running').length;
          say(
            running > 0
              ? t('live.recordings.delete.doneSkipped', { count: result.deleted, running })
              : t('live.recordings.delete.doneMany', { count: result.deleted }),
          );
          const skipped = new Set(result.skipped.map((entry) => entry.id));
          onDeleted?.(target.ids.filter((id) => !skipped.has(id)));
        },
        onError: failed,
      });
      return;
    }
    const running = target.kind === 'recording' ? target.running : false;
    deleteOne(target.id, running).then(() => {
      close();
      say(
        target.kind === 'appointment'
          ? t('live.recordings.delete.doneAppointment')
          : t('live.recordings.delete.done'),
      );
      onDeleted?.([target.id]);
    }, failed);
  };

  const stopOnly = () => {
    if (!target || target.kind !== 'recording' || pending) return;
    stop.mutate(target.id, {
      onSuccess: () => {
        close();
        say(t('live.recordings.stopped'));
      },
      onError: failed,
    });
  };

  let title = '';
  let body = '';
  let confirmLabel = t('live.recordings.delete.confirm');
  if (target?.kind === 'recording') {
    title = t('live.recordings.delete.title');
    body = target.running
      ? t('live.recordings.delete.running', { title: target.title })
      : target.bytes !== undefined
        ? t('live.recordings.delete.oneSized', {
            title: target.title,
            size: gb(target.bytes, language),
          })
        : t('live.recordings.delete.one', { title: target.title });
    if (target.running) confirmLabel = t('live.recordings.delete.stopAndDelete');
  } else if (target?.kind === 'many') {
    title = t('live.recordings.delete.titleMany');
    body = t('live.recordings.delete.many', {
      count: target.ids.length,
      size: gb(target.bytes, language),
    });
  } else if (target?.kind === 'appointment') {
    title = t('live.recordings.delete.titleAppointment');
    body = t('live.recordings.delete.appointment', { title: target.title, when: target.when });
    confirmLabel = t('live.recordings.delete.notRecord');
  }

  const dialog = target && (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) close();
      }}
      title={title}
      initialFocus={harmless}
    >
      <div className={styles.form}>
        {error && <Notice tone="danger" title={error} />}
        <p>{body}</p>
        {target.kind === 'recording' && target.ownerName && (
          <p>{t('live.recordings.delete.owner', { name: target.ownerName })}</p>
        )}
        {target.kind !== 'appointment' && <p>{t('live.recordings.delete.final')}</p>}
        <div className={styles.dialogActions}>
          <span className={styles.spacer} />
          <AriaButton ref={harmless} variant="ghost" onPress={close}>
            {target.kind === 'appointment' ? t('live.recordings.delete.keep') : t('common.cancel')}
          </AriaButton>
          {target.kind === 'recording' && target.running && (
            <AriaButton variant="secondary" isDisabled={pending} onPress={stopOnly}>
              {t('live.recordings.delete.stopOnly')}
            </AriaButton>
          )}
          <AriaButton variant="danger" isPending={pending} onPress={confirm}>
            {confirmLabel}
          </AriaButton>
        </div>
      </div>
    </FormDialog>
  );

  return { ask, dialog, status: <StatusRegion message={message} />, say };
}
