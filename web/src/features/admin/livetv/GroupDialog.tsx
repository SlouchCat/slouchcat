import { useMutation, useQuery } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { formErrors } from '@/api/errors';
import { Notice, Skeleton } from '@/ui';
import { AriaButton, Form, FormDialog, TextField } from '@/ui/aria';
import { listErrorText } from './listErrors';
import styles from './LiveTv.module.css';
import {
  createLiveGroup,
  deleteLiveGroups,
  moveLiveGroup,
  renameLiveGroup,
  type LiveAdminGroup,
  type LiveGroupsDeleted,
} from './queries';

/** The longest name of a group (contract 1.59.0). */
const NAME_MAX = 100;

/** The field codes of `name` that have a sentence of their own (LiveGroupInvalid). */
const NAME_CODES = ['taken', 'too_many_groups'] as const;

interface GroupDialogProps {
  /** The group to rename; undefined: «Gruppe hinzufügen». */
  group?: LiveAdminGroup;
  onClose: () => void;
  /** The group as the server stored it. */
  onSaved: (group: LiveAdminGroup) => void;
}

/**
 * «Gruppe hinzufügen» and «Umbenennen» (concept 31 package 10, 11.6): one field, the name. The
 * server refuses a name another group has (without regard to case) and a group beyond the limit
 * at the field; a group that is gone reads as a message above it.
 */
export function GroupDialog({ group, onClose, onSaved }: GroupDialogProps) {
  const { t } = useTranslation();
  const [name, setName] = useState(group?.name ?? '');
  const save = useMutation({
    mutationFn: () =>
      group ? renameLiveGroup(group.id, name.trim()) : createLiveGroup(name.trim()),
    onSuccess: onSaved,
  });
  const errors = save.error ? formErrors(t, save.error) : null;
  const code =
    isApiError(save.error) &&
    (save.error.problem?.errors ?? [])
      .filter((entry) => entry.field === 'name')
      .map((entry) => entry.code)
      .find((entry): entry is (typeof NAME_CODES)[number] =>
        NAME_CODES.some((known) => known === entry),
      );
  const fields = {
    ...errors?.fields,
    ...(code ? { name: t(`admin.tv.groups.errors.${code}`) } : {}),
  };

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (save.isPending) return;
    save.mutate();
  };

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={
        group
          ? t('admin.tv.groups.dialog.renameTitle', { name: group.name })
          : t('admin.tv.groups.dialog.addTitle')
      }
    >
      <Form className={styles.form} onSubmit={onSubmit} validationErrors={fields}>
        {errors?.form && <Notice tone="danger">{errors.form}</Notice>}
        <TextField
          name="name"
          label={t('admin.tv.groups.dialog.name')}
          description={t('admin.tv.groups.dialog.nameHelp')}
          value={name}
          onChange={(value) => {
            setName(value);
            // A server error sits on its field until the value changes (ChannelDialog).
            if (save.error) save.reset();
          }}
          isRequired
          maxLength={NAME_MAX}
          autoComplete="off"
        />
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton type="submit" variant="primary" isPending={save.isPending}>
            {save.isPending ? t('admin.tv.dialog.saving') : t('admin.tv.dialog.save')}
          </AriaButton>
        </div>
      </Form>
    </FormDialog>
  );
}

/**
 * A refused change of groups (20.3.7): 404 is a group that is gone, a refused place has its own
 * sentence when `max` is given; any other field (`ids`) gets the general sentence of the problem.
 */
export function groupsFailure(t: TFunction, error: unknown, max?: number): string {
  return listErrorText(t, error, { notFound: 'groupGone', max });
}

interface MoveGroupDialogProps {
  group: LiveAdminGroup;
  /** Every group in the order of the administration (unfiltered). */
  order: readonly LiveAdminGroup[];
  onClose: () => void;
  /** The group stands at `position` (from 1). */
  onMoved: (group: LiveAdminGroup, position: number) => void;
}

/**
 * «Verschieben …» (concept 31 package 14, mockup «Gruppen»): hundreds of groups are too many for
 * the arrows alone, so the group goes to a place by number; «Ganz nach oben» and «Ganz nach unten»
 * fill in 1 and the last place. The hint names the neighbours the group gets there. Works in a
 * filtered list too, as the place counts in the whole order.
 */
export function MoveGroupDialog({ group, order, onClose, onMoved }: MoveGroupDialogProps) {
  const { t } = useTranslation();
  const total = order.length;
  const now = order.findIndex((entry) => entry.id === group.id) + 1;
  const [text, setText] = useState(String(now));
  const to = /^\d{1,6}$/.test(text.trim()) ? Number(text.trim()) : NaN;
  const ok = Number.isInteger(to) && to >= 1 && to <= total;
  const rest = order.filter((entry) => entry.id !== group.id);
  const before = ok ? rest[to - 2] : undefined;
  const after = ok ? rest[to - 1] : undefined;
  const quoted = (entry: LiveAdminGroup) => t('admin.tv.quoted', { name: entry.name });
  const move = useMutation({
    mutationFn: (position: number) => moveLiveGroup(group.id, position),
    onSuccess: (_done, position) => onMoved(group, position),
  });

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!ok || to === now || move.isPending) return;
    move.mutate(to);
  };

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.tv.groupList.move.title', { name: group.name })}
      description={t('admin.tv.groupList.move.now', { position: now, total })}
    >
      <Form className={styles.form} onSubmit={onSubmit}>
        {move.error && (
          <Notice
            tone="danger"
            title={groupsFailure(t, move.error, total)}
            actions={
              <AriaButton variant="secondary" onPress={() => move.reset()}>
                {t('common.close')}
              </AriaButton>
            }
          />
        )}
        <TextField
          label={t('admin.tv.groupList.move.field')}
          value={text}
          onChange={(value) => {
            setText(value);
            if (move.error) move.reset();
          }}
          inputMode="numeric"
          autoComplete="off"
          maxLength={6}
          selectOnFocus
          isInvalid={!ok}
          description={
            ok
              ? t('admin.tv.groupList.move.between', {
                  before: before ? quoted(before) : t('admin.tv.groupList.move.start'),
                  after: after ? quoted(after) : t('admin.tv.groupList.move.end'),
                })
              : t('admin.tv.groupList.move.range', { max: total })
          }
        />
        <div className={styles.actions}>
          <AriaButton variant="ghost" size="sm" onPress={() => setText('1')}>
            {t('admin.tv.groupList.move.top')}
          </AriaButton>
          <AriaButton variant="ghost" size="sm" onPress={() => setText(String(total))}>
            {t('admin.tv.groupList.move.bottom')}
          </AriaButton>
        </div>
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton
            type="submit"
            variant="primary"
            isDisabled={!ok || to === now}
            isPending={move.isPending}
          >
            {ok
              ? t('admin.tv.groupList.move.confirm', { position: to })
              : t('admin.tv.groupList.move.confirmPlain')}
          </AriaButton>
        </div>
      </Form>
    </FormDialog>
  );
}

interface DeleteGroupsDialogProps {
  /** The groups to delete; one from its row, several from the bar of the selection. */
  groups: readonly LiveAdminGroup[];
  onClose: () => void;
  onDeleted: (result: LiveGroupsDeleted) => void;
}

/**
 * «Löschen …» of one or several groups (concept 31 package 14, 9.3): a dry run first says what
 * happens. The channels stay in the offer and only leave these groups; those left in no group are
 * found under «Alle» only; a group that is the target of a chosen group of a source comes back with
 * the next new channel of that source. A refusal stays in the dialog until closed.
 */
export function DeleteGroupsDialog({ groups, onClose, onDeleted }: DeleteGroupsDialogProps) {
  const { t } = useTranslation();
  const ids = groups.map((group) => group.id);
  const one = groups.length === 1 ? groups[0] : undefined;
  const remove = useMutation({
    mutationFn: () => deleteLiveGroups(ids),
    onSuccess: onDeleted,
  });
  const facts = useQuery({
    // Outside liveTvKeys: the refresh after the deletion must not ask for the dry run again.
    queryKey: ['liveGroupsDeleteDryRun', ids],
    queryFn: () => deleteLiveGroups(ids, true),
    enabled: !remove.isPending && !remove.isSuccess,
    retry: false,
    gcTime: 0,
  });
  const plan = facts.data;
  // One line per consequence; the line of the groups the source makes again names them below it.
  const lines: { text: string; names?: readonly string[] }[] = [];
  if (plan) {
    if (plan.channels > 0) {
      lines.push({
        text: t(
          one
            ? 'admin.tv.groupList.deleteDialog.staysOne'
            : 'admin.tv.groupList.deleteDialog.staysMany',
          {
            count: plan.channels,
          },
        ),
      });
    } else {
      lines.push({
        text: one
          ? t('admin.tv.groups.confirm.bodyEmpty')
          : t('admin.tv.groupList.deleteDialog.emptyMany'),
      });
    }
    if (plan.orphans > 0) {
      lines.push({ text: t('admin.tv.groupList.deleteDialog.orphans', { count: plan.orphans }) });
    }
    // One line per consequence: channels only in hidden groups become visible to viewers.
    if (plan.becomeVisible > 0) {
      lines.push({
        text: t('admin.tv.groupList.deleteDialog.becomeVisible', { count: plan.becomeVisible }),
      });
    }
    if (plan.recreatedCount > 0) {
      lines.push(
        one
          ? { text: t('admin.tv.groupList.deleteDialog.recreateOne', { name: one.name }) }
          : {
              text: t('admin.tv.groupList.deleteDialog.recreateMany', {
                count: plan.recreatedCount,
              }),
              names: plan.recreated,
            },
      );
    }
  }

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={
        one
          ? t('admin.tv.groups.confirm.title', { name: one.name })
          : t('admin.tv.groupList.deleteDialog.titleMany', { count: groups.length })
      }
      initialFocus="button"
    >
      <div className={styles.form}>
        {facts.isError && <Notice tone="danger" title={groupsFailure(t, facts.error)} />}
        {facts.isPending && !remove.isSuccess && <Skeleton shape="line" />}
        {lines.length > 0 && (
          <ul className={styles.details}>
            {lines.map((line) => (
              <li key={line.text}>
                {line.text}
                {/* The groups the source makes again, under the bullet that names them. */}
                {line.names && line.names.length > 0 && (
                  <ul className={styles.detailNames}>
                    {line.names.map((name) => (
                      <li key={name}>{t('admin.tv.quoted', { name })}</li>
                    ))}
                  </ul>
                )}
              </li>
            ))}
          </ul>
        )}
        {remove.error && (
          <Notice
            tone="danger"
            title={groupsFailure(t, remove.error)}
            actions={
              <AriaButton variant="secondary" onPress={() => remove.reset()}>
                {t('common.close')}
              </AriaButton>
            }
          />
        )}
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton
            variant="danger"
            isDisabled={!plan}
            isPending={remove.isPending}
            onPress={() => remove.mutate()}
          >
            {one
              ? t('admin.tv.groups.confirm.confirm')
              : t('admin.tv.groupList.deleteDialog.confirmMany', { count: groups.length })}
          </AriaButton>
        </div>
      </div>
    </FormDialog>
  );
}
