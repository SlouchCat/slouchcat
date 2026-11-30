import type { TFunction } from 'i18next';
import { useCallback, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { Button, Notice, useSpatialHold } from '@/ui';
import { AriaButton, FormDialog, RadioGroup, StatusRegion, useStatusMessage } from '@/ui/aria';
import {
  DEFAULT_LEAD,
  REMINDER_LEADS,
  useCreateReminder,
  useDeleteReminder,
  useUpdateReminder,
  type LiveReminderLead,
} from './programmes';
import styles from './Live.module.css';

// LD-05 «Erinnerung» (concept 28, 14 section 5.5): remind of a future programme at its start or
// 5, 15 or 30 minutes before (5 by default, 03 DR-08), in Slouchcat and on the channels of the
// account (E-28-22 (a)). The same dialog changes the lead time and removes the reminder. The quick
// way of the guide (E on a programme with a reminder) removes it without the dialog, with «Rück-
// gängig». Only for programmes from the programme data (03 DR-09); the server decides.

/** What the dialog is about. */
export interface ReminderTarget {
  ref: string;
  title: string;
  /** «So., 29.11., 20:05». */
  when: string;
  channel: string;
  /** The open reminder of the profile for it. */
  reminder?: { id: string; leadMinutes: LiveReminderLead };
}

/** «zum Beginn» or «5 Min. vorher». */
export const leadLabel = (t: TFunction, lead: LiveReminderLead) =>
  lead === 0 ? t('live.reminder.leadStart') : t('live.reminder.leadMinutes', { minutes: lead });

/** The text of a refused reminder (the server's code). */
function refusal(t: TFunction, error: unknown): string {
  if (isApiError(error)) {
    if (error.code === 'live_programme_past') return t('live.reminder.past');
    if (error.code === 'live_no_epg') return t('live.reminder.noEpg');
    if (error.code === 'validation_failed') return t('live.reminder.limit');
  }
  return t('live.reminder.failed');
}

/**
 * The dialog and the status line of reminders for a page: `edit` opens LD-05, `toggle` is the
 * guide's E (remove at once when set, else the dialog). Returns the elements to place.
 */
export function useReminderDialog() {
  const { t } = useTranslation();
  const [target, setTarget] = useState<ReminderTarget | null>(null);
  const [lead, setLead] = useState<LiveReminderLead>(DEFAULT_LEAD);
  const create = useCreateReminder();
  const update = useUpdateReminder();
  const remove = useDeleteReminder();
  const [message, say] = useStatusMessage();
  const [error, setError] = useState<string | null>(null);
  // The page's arrow keys rest while the dialog is open (its radios use them).
  useSpatialHold(target !== null);

  const edit = useCallback((next: ReminderTarget) => {
    setError(null);
    setLead(next.reminder?.leadMinutes ?? DEFAULT_LEAD);
    setTarget(next);
  }, []);

  const { mutate: createMutate } = create;
  const { mutate: removeMutate } = remove;
  const removeNow = useCallback(
    (of: ReminderTarget) => {
      const reminder = of.reminder;
      if (!reminder) return;
      removeMutate(
        { id: reminder.id, ref: of.ref },
        {
          onSuccess: () =>
            say(
              <span className={styles.undoLine}>
                {t('live.reminder.removed')}
                <Button
                  variant="ghost"
                  size="sm"
                  onPress={() => {
                    say(null);
                    createMutate(
                      { programmeRef: of.ref, leadMinutes: reminder.leadMinutes },
                      { onError: (cause) => say(refusal(t, cause), 'danger') },
                    );
                  }}
                >
                  {t('live.reminder.undo')}
                </Button>
              </span>,
            ),
          onError: () => say(t('live.reminder.failed'), 'danger'),
        },
      );
    },
    [createMutate, removeMutate, say, t],
  );

  const toggle = useCallback(
    (of: ReminderTarget) => (of.reminder ? removeNow(of) : edit(of)),
    [edit, removeNow],
  );

  const close = () => setTarget(null);
  const pending = create.isPending || update.isPending || remove.isPending;
  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!target || pending) return;
    const done = {
      onSuccess: () => {
        close();
        say(t('live.reminder.saved'));
      },
      onError: (cause: unknown) => setError(refusal(t, cause)),
    };
    if (target.reminder) {
      update.mutate({ id: target.reminder.id, leadMinutes: lead, ref: target.ref }, done);
    } else create.mutate({ programmeRef: target.ref, leadMinutes: lead }, done);
  };

  const dialog = target && (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) close();
      }}
      title={t('live.reminder.dialogTitle', { title: target.title })}
      description={`${target.when} · ${target.channel}`}
      initialFocus="input:checked"
    >
      <form className={styles.form} onSubmit={onSubmit}>
        {error && <Notice tone="danger" title={error} />}
        <RadioGroup
          label={t('live.reminder.lead')}
          value={String(lead)}
          onChange={(value) => setLead(Number(value) as LiveReminderLead)}
          orientation="vertical"
          options={REMINDER_LEADS.map((value) => ({
            value: String(value),
            label:
              value === DEFAULT_LEAD
                ? t('live.reminder.leadDefault', { lead: leadLabel(t, value) })
                : leadLabel(t, value),
          }))}
        />
        <p className={styles.hint}>{t('live.reminder.way')}</p>
        <div className={styles.dialogActions}>
          {target.reminder && (
            <AriaButton
              variant="ghost"
              icon="trash"
              isDisabled={pending}
              onPress={() => {
                const of = target;
                close();
                removeNow(of);
              }}
            >
              {t('live.reminder.remove')}
            </AriaButton>
          )}
          <span className={styles.spacer} />
          <AriaButton variant="ghost" onPress={close}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton type="submit" variant="primary" isPending={pending}>
            {target.reminder ? t('common.save') : t('live.reminder.set')}
          </AriaButton>
        </div>
      </form>
    </FormDialog>
  );

  return { edit, toggle, dialog, status: <StatusRegion message={message} /> };
}
