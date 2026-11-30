import { useMutation } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { formErrors } from '@/api/errors';
import { Notice, Text } from '@/ui';
import { AriaButton, Form, FormDialog, TextField, WeekdayPicker } from '@/ui/aria';
import { liveProblem } from './format';
import { createLiveSchedule, updateLiveSchedule } from './queries';
import { draftOfWindow, windowOfDraft, windowProblem, type WindowDraft } from './receptionFormat';
import type { LiveSchedule } from './types';
import styles from './Live.module.css';

/** A schedule holds at most this many windows (contract `windows` maxItems). */
const MAX_WINDOWS = 28;

/** The React keys of the window rows; only unique, never shown or sent. */
let windowKeys = 0;
const nextKey = () => `w${(windowKeys += 1)}`;

interface ScheduleDialogProps {
  /** The schedule to change; absent = a new one. */
  schedule?: LiveSchedule;
  onClose: () => void;
  /** After a save: the list reads its schedules anew and the page announces `message`. */
  onSaved: (message: string) => Promise<void> | void;
}

/**
 * Adding and changing a schedule in the same dialog (LA-09 «Zeitpläne», 15 section 3.9): the name,
 * then rows «Wochentage · von · bis», more than one if wished, and the time zone of the windows
 * (the server's, shown only). «Bis 00:00» is midnight (the contract's 24:00); a window that ends
 * before it begins runs over midnight into the next day.
 */
export function ScheduleDialog({ schedule, onClose, onSaved }: ScheduleDialogProps) {
  const { t } = useTranslation();
  const [name, setName] = useState(schedule?.name ?? '');
  const [windows, setWindows] = useState<WindowDraft[]>(() =>
    schedule && schedule.windows.length > 0
      ? schedule.windows.map((window) => draftOfWindow(window, nextKey()))
      : [{ key: nextKey(), weekdays: [1, 2, 3, 4, 5], from: '18:00', to: '23:00' }],
  );
  // The messages of the windows show once the reader tried to save, not while typing.
  const [tried, setTried] = useState(false);
  const change = (key: string, patch: Partial<WindowDraft>) =>
    setWindows((was) =>
      was.map((window) => (window.key === key ? { ...window, ...patch } : window)),
    );

  const save = useMutation({
    mutationFn: () => {
      const body = { name: name.trim(), windows: windows.map(windowOfDraft) };
      return schedule ? updateLiveSchedule(schedule.id, body) : createLiveSchedule(body);
    },
    onSuccess: async (saved) => {
      await onSaved(
        t(
          schedule
            ? 'admin.live.reception.schedules.saved'
            : 'admin.live.reception.schedules.created',
          { name: saved.name },
        ),
      );
      onClose();
    },
  });
  const errors = save.error ? formErrors(t, save.error) : undefined;
  // A 422 of a window (`windows`, `windows.0.from` …) has no field of its own: one sentence.
  const windowError = Object.keys(errors?.fields ?? {}).some((field) =>
    field.startsWith('windows'),
  );
  const problems = windows.map(windowProblem);
  const valid = name.trim() !== '' && problems.every((problem) => problem === undefined);

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setTried(true);
    if (valid) save.mutate();
  };

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={
        schedule
          ? t('admin.live.reception.schedules.titleEdit', { name: schedule.name })
          : t('admin.live.reception.schedules.titleNew')
      }
    >
      <Form
        className={styles.stack}
        onSubmit={onSubmit}
        validationErrors={errors?.fields.name ? { name: errors.fields.name } : undefined}
      >
        <TextField
          name="name"
          label={t('admin.live.reception.schedules.name')}
          value={name}
          onChange={setName}
          maxLength={100}
          isRequired
          autoComplete="off"
          autoFocus
        />
        {windows.map((window, index) => {
          const problem = tried ? problems[index] : undefined;
          return (
            <fieldset key={window.key} className={styles.fieldset}>
              <legend>{t('admin.live.reception.schedules.window', { n: index + 1 })}</legend>
              <WeekdayPicker
                label={t('admin.live.reception.schedules.weekdays')}
                value={window.weekdays}
                onChange={(weekdays) => change(window.key, { weekdays })}
                errorMessage={
                  problem === 'noDay' ? t('admin.live.reception.schedules.noDay') : undefined
                }
              />
              <div className={styles.fieldRow}>
                <span className={styles.timeField}>
                  <TextField
                    name={`from-${window.key}`}
                    type="time"
                    label={t('admin.live.reception.schedules.from')}
                    value={window.from}
                    onChange={(from) => change(window.key, { from })}
                    isInvalid={problem === 'badFrom' || problem === 'sameTime'}
                  />
                </span>
                <span className={styles.timeField}>
                  <TextField
                    name={`to-${window.key}`}
                    type="time"
                    label={t('admin.live.reception.schedules.to')}
                    // 00:00 as the end is midnight; the list writes it 24:00 (contract). The
                    // line stands below the row, so the two time fields stay level.
                    aria-describedby={window.to === '00:00' ? `midnight-${window.key}` : undefined}
                    value={window.to}
                    onChange={(to) => change(window.key, { to })}
                    isInvalid={problem === 'badTo' || problem === 'sameTime'}
                  />
                </span>
                {windows.length > 1 && (
                  <AriaButton
                    variant="ghost"
                    size="sm"
                    icon="trash"
                    onPress={() => setWindows((was) => was.filter((entry) => entry !== window))}
                  >
                    {t('admin.live.reception.schedules.removeWindow', { n: index + 1 })}
                  </AriaButton>
                )}
              </div>
              {window.to === '00:00' && (
                <span id={`midnight-${window.key}`}>
                  <Text tone="secondary" variant="caption" as="span">
                    {t('admin.live.reception.schedules.midnight')}
                  </Text>
                </span>
              )}
              {(problem === 'badFrom' || problem === 'badTo') && (
                <Text tone="primary">{t('admin.live.reception.schedules.badTime')}</Text>
              )}
              {problem === 'sameTime' && (
                <Text tone="primary">{t('admin.live.reception.schedules.sameTime')}</Text>
              )}
            </fieldset>
          );
        })}
        <Text tone="secondary" variant="caption">
          {t('admin.live.reception.schedules.toHelp')}
        </Text>
        <span>
          <AriaButton
            variant="secondary"
            size="sm"
            icon="plus"
            isDisabled={windows.length >= MAX_WINDOWS}
            onPress={() =>
              setWindows((was) => [
                ...was,
                { key: nextKey(), weekdays: [6, 7], from: '10:00', to: '00:00' },
              ])
            }
          >
            {t('admin.live.reception.schedules.addWindow')}
          </AriaButton>
        </span>
        <Text tone="secondary">
          {schedule
            ? t('admin.live.reception.schedules.timeZone', { zone: schedule.timeZone })
            : t('admin.live.reception.schedules.timeZoneServer')}
        </Text>
        {windowError && (
          <Notice tone="danger" title={t('admin.live.reception.schedules.windowsInvalid')} />
        )}
        {save.error && !windowError && !errors?.fields.name && (
          <Notice tone="danger" title={liveProblem(t, save.error)} />
        )}
        <span className={styles.footer}>
          <span />
          <span className={styles.actions}>
            <AriaButton variant="ghost" onPress={onClose}>
              {t('common.cancel')}
            </AriaButton>
            <AriaButton type="submit" variant="primary" isPending={save.isPending}>
              {schedule
                ? t('admin.live.reception.schedules.save')
                : t('admin.live.reception.schedules.create')}
            </AriaButton>
          </span>
        </span>
      </Form>
    </FormDialog>
  );
}
