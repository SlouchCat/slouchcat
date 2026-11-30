import { useMutation, useQueryClient, type UseQueryResult } from '@tanstack/react-query';
import { useMemo, useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Chip, Notice, Skeleton, Text } from '@/ui';
import {
  ActionMenu,
  AriaButton,
  ConfirmDialog,
  DataTable,
  afterDialogsClosed,
  focusTitleIfLost,
  type DataColumn,
} from '@/ui/aria';
import { liveProblem } from './format';
import { deleteLiveSchedule, liveAdminKeys, liveConfigQuery, liveSchedulesQuery } from './queries';
import { windowsText } from './receptionFormat';
import { ScheduleDialog } from './ScheduleDialog';
import type { LiveSchedule } from './types';
import styles from './Live.module.css';

interface ReceptionSchedulesTabProps {
  schedules: UseQueryResult<LiveSchedule[]>;
  /** «Zeitplan anlegen» of the page head opens the dialog for a new schedule. */
  adding: boolean;
  onAddingChange: (adding: boolean) => void;
  onMessage: (text: string) => void;
  titleRef: RefObject<HTMLHeadingElement | null>;
}

/**
 * «Zeitpläne» of LA-09 (15 section 3.9): the named schedules with their times and the number of
 * channels on them; adding and changing in the same dialog, deleting with the question that names
 * the channels falling back to «Standard». The schedule of the default cannot be deleted (409
 * `default_schedule`), so its button says why instead.
 */
export function ReceptionSchedulesTab({
  schedules,
  adding,
  onAddingChange,
  onMessage,
  titleRef,
}: ReceptionSchedulesTabProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const number = useMemo(() => new Intl.NumberFormat(locale), [locale]);
  const queryClient = useQueryClient();
  const [editing, setEditing] = useState<LiveSchedule | null>(null);
  const [deleting, setDeleting] = useState<LiveSchedule | null>(null);
  const remove = useMutation({
    mutationFn: (schedule: LiveSchedule) => deleteLiveSchedule(schedule.id),
    onSuccess: async (result, schedule) => {
      onMessage(
        t('admin.live.reception.schedules.deleted', {
          name: schedule.name,
          count: result.channelsReset,
          number: number.format(result.channelsReset),
        }),
      );
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.schedules });
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.channels });
      await queryClient.invalidateQueries({ queryKey: liveConfigQuery.queryKey });
      await afterDialogsClosed();
      focusTitleIfLost(titleRef);
    },
  });

  const columns: DataColumn<LiveSchedule>[] = [
    {
      key: 'name',
      header: t('admin.live.reception.schedules.columns.name'),
      rowHeader: true,
      cell: (schedule) => (
        <span className={styles.rowName}>
          <span className={styles.state}>
            {schedule.name}
            {schedule.isDefault && (
              <Chip tone="info">{t('admin.live.reception.schedules.isDefault')}</Chip>
            )}
          </span>
          {/* Below 768 px the actions are a menu at the name, never beyond a sideways scroll. */}
          <span className={styles.narrowOnly}>
            <ActionMenu
              rowName={schedule.name}
              items={[
                { id: 'edit', label: t('admin.live.reception.schedules.edit'), icon: 'pen' },
                {
                  id: 'delete',
                  label: t('admin.live.reception.schedules.delete'),
                  icon: 'trash',
                  danger: true,
                  disabled: schedule.isDefault,
                },
              ]}
              onAction={(id) => {
                if (id === 'edit') setEditing(schedule);
                if (id === 'delete') setDeleting(schedule);
              }}
            />
          </span>
        </span>
      ),
    },
    {
      key: 'times',
      header: t('admin.live.reception.schedules.columns.times'),
      cell: (schedule) => (
        <span className={styles.nameText}>
          <span>{windowsText(t, schedule, locale)}</span>
          <span className={styles.sub}>
            {t('admin.live.reception.schedules.timeZone', { zone: schedule.timeZone })}
          </span>
        </span>
      ),
    },
    {
      key: 'channels',
      header: t('admin.live.reception.schedules.columns.channels'),
      align: 'end',
      cell: (schedule) => number.format(schedule.channelCount),
    },
    {
      key: 'actions',
      header: t('admin.live.reception.schedules.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: (schedule) => (
        <span className={`${styles.actions} ${styles.noWrap} ${styles.wideOnly}`}>
          <AriaButton
            variant="ghost"
            size="sm"
            icon="pen"
            aria-label={t('admin.live.reception.schedules.editLabel', { name: schedule.name })}
            onPress={() => setEditing(schedule)}
          >
            {t('admin.live.reception.schedules.edit')}
          </AriaButton>
          <AriaButton
            variant="dangerQuiet"
            size="sm"
            icon="trash"
            isDisabled={schedule.isDefault}
            aria-label={t('admin.live.reception.schedules.deleteLabel', { name: schedule.name })}
            onPress={() => setDeleting(schedule)}
          >
            {t('admin.live.reception.schedules.delete')}
          </AriaButton>
        </span>
      ),
    },
  ];

  const list = schedules.data ?? [];
  return (
    <div className={styles.stack}>
      {schedules.isError && (
        <Notice
          tone="danger"
          title={liveProblem(t, schedules.error)}
          actions={
            <AriaButton icon="refresh" onPress={() => void schedules.refetch()}>
              {t('common.retry')}
            </AriaButton>
          }
        />
      )}
      {remove.error && <Notice tone="danger" title={liveProblem(t, remove.error)} />}
      {schedules.isPending ? (
        <Skeleton shape="block" />
      ) : list.length === 0 && !schedules.isError ? (
        <div className={styles.stack}>
          <Text tone="secondary">{t('admin.live.reception.schedules.empty')}</Text>
          <span>
            <AriaButton variant="secondary" icon="plus" onPress={() => onAddingChange(true)}>
              {t('admin.live.reception.schedules.add')}
            </AriaButton>
          </span>
        </div>
      ) : (
        <DataTable
          caption={t('admin.live.reception.schedules.caption')}
          columns={columns}
          rows={list}
          rowKey={(schedule) => String(schedule.id)}
        />
      )}
      {list.some((schedule) => schedule.isDefault) && (
        <Text tone="secondary" variant="caption">
          {t('admin.live.reception.schedules.defaultLocked')}
        </Text>
      )}
      <Text tone="secondary" variant="caption">
        {t('admin.live.reception.schedules.independent')}
      </Text>
      {(adding || editing) && (
        <ScheduleDialog
          schedule={editing ?? undefined}
          onClose={() => {
            onAddingChange(false);
            setEditing(null);
          }}
          onSaved={async (text) => {
            onMessage(text);
            await queryClient.invalidateQueries({ queryKey: liveSchedulesQuery.queryKey });
          }}
        />
      )}
      <ConfirmDialog
        isOpen={deleting !== null}
        onOpenChange={(isOpen) => {
          if (isOpen) return;
          setDeleting(null);
          void afterDialogsClosed().then(() => focusTitleIfLost(titleRef));
        }}
        tone="danger"
        title={t('admin.live.reception.schedules.deleteTitle', { name: deleting?.name ?? '' })}
        body={
          deleting && deleting.channelCount > 0
            ? t('admin.live.reception.schedules.deleteBody', {
                name: deleting.name,
                count: deleting.channelCount,
                number: number.format(deleting.channelCount),
              })
            : t('admin.live.reception.schedules.deleteBodyNone', { name: deleting?.name ?? '' })
        }
        confirmLabel={t('admin.live.reception.schedules.delete')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => {
          if (deleting) remove.mutate(deleting);
        }}
      />
    </div>
  );
}
