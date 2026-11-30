import type { TFunction } from 'i18next';
import { keepPreviousData, useMutation, useQuery } from '@tanstack/react-query';
import { useEffect, useMemo, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice, SearchField, Skeleton, Text } from '@/ui';
import { AriaButton, CheckboxGroup, EditorDialog, Form, Switch, TextField } from '@/ui/aria';
import { liveProblem } from './format';
import {
  createLiveGroup,
  liveGroupMembersQuery,
  liveChannelPickQuery,
  updateLiveGroup,
} from './queries';
import type { LiveGroup, LiveGroupWrite } from './types';
import styles from './Live.module.css';

/** Typing in the channel search waits this long before it asks the server. */
const DEBOUNCE_MS = 300;

/** A chosen channel: its id and what the list shows of it. */
interface Pick {
  id: number;
  label: string;
}

/**
 * «Gruppe hinzufügen» and «Bearbeiten» in one editor (LA-08, Marco's rule: create and change in
 * the same form): the name, «Für Zuschauer sichtbar» and, for an own group, its channels by search
 * and multiple choice with the list of the chosen ones. A group from a source keeps the channels
 * its source gives it; it may be renamed (the own name stays at later imports) and hidden.
 */
export function GroupDialog({
  group,
  onClose,
  onSaved,
}: {
  /** Absent: a new own group. */
  group?: LiveGroup;
  onClose: () => void;
  onSaved: (message: string) => Promise<void> | void;
}) {
  const { t } = useTranslation();
  const own = group === undefined || group.origin === 'own';
  const members = useQuery({ ...liveGroupMembersQuery(group?.id ?? 0), enabled: !!group && own });
  return (
    <EditorDialog
      onClose={onClose}
      title={
        group
          ? t('admin.live.groups.editTitle', { name: group.name })
          : t('admin.live.groups.addTitle')
      }
      subtitle={group ? originText(t, group) : t('admin.live.groups.own')}
      imageShape="square"
      closeLabel={t('admin.live.groups.close')}
    >
      {members.isError ? (
        <Notice tone="danger" title={liveProblem(t, members.error)} />
      ) : group && own && !members.data ? (
        <Skeleton shape="block" />
      ) : (
        <GroupForm group={group} initial={members.data ?? []} onClose={onClose} onSaved={onSaved} />
      )}
    </EditorDialog>
  );
}

/** «eigene» or «aus Quelle ‹Xtream› · Kategorie ‹CH | Allgemein›» (LA-08 «Herkunft»). */
export function originText(t: TFunction, group: LiveGroup): string {
  if (group.origin === 'own') return t('admin.live.groups.own');
  return [
    t('admin.live.groups.fromSource', { name: group.sourceName ?? '–' }),
    group.sourceKey ? t('admin.live.groups.sourceKey', { key: group.sourceKey }) : undefined,
  ]
    .filter(Boolean)
    .join(t('format.separator'));
}

function GroupForm({
  group,
  initial,
  onClose,
  onSaved,
}: {
  group?: LiveGroup;
  initial: readonly Pick[];
  onClose: () => void;
  onSaved: (message: string) => Promise<void> | void;
}) {
  const { t, i18n } = useTranslation();
  const number = useMemo(() => new Intl.NumberFormat(intlLocale(i18n.language)), [i18n.language]);
  const own = group === undefined || group.origin === 'own';
  const [name, setName] = useState(group?.name ?? '');
  const [visible, setVisible] = useState(group?.visible ?? true);
  const [chosen, setChosen] = useState<readonly Pick[]>(initial);

  // The search field asks the server after a short pause.
  const [text, setText] = useState('');
  const [query, setQuery] = useState('');
  useEffect(() => {
    const timer = window.setTimeout(() => setQuery(text.trim()), DEBOUNCE_MS);
    return () => window.clearTimeout(timer);
  }, [text]);
  const found = useQuery({
    ...liveChannelPickQuery(query),
    enabled: own,
    placeholderData: keepPreviousData,
  });
  const options = (found.data?.items ?? []).map((row) => ({
    id: row.id,
    label: row.number === undefined ? row.name : `${row.number} · ${row.name}`,
  }));
  const chosenIds = new Set(chosen.map((pick) => pick.id));

  const sameMembers =
    chosen.length === initial.length && initial.every((pick) => chosenIds.has(pick.id));
  const body = (): LiveGroupWrite => {
    const trimmed = name.trim();
    if (!group) return { name: trimmed, visible, channelIds: chosen.map((pick) => pick.id) };
    const patch: LiveGroupWrite = {};
    if (trimmed !== group.name) patch.name = trimmed;
    if (visible !== group.visible) patch.visible = visible;
    if (own && !sameMembers) patch.channelIds = chosen.map((pick) => pick.id);
    return patch;
  };
  const save = useMutation({
    mutationFn: () => {
      const write = body();
      return group ? updateLiveGroup(group.id, write) : createLiveGroup(write);
    },
    onSuccess: async (saved) => {
      await onSaved(t('admin.live.groups.saved', { name: saved.name }));
      onClose();
    },
  });
  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (name.trim() === '') return;
    if (group && Object.keys(body()).length === 0) {
      onClose();
      return;
    }
    save.mutate();
  };

  return (
    <Form className={styles.stack} onSubmit={onSubmit}>
      <TextField
        name="name"
        label={t('admin.live.groups.name')}
        description={own ? undefined : t('admin.live.groups.nameKept')}
        value={name}
        onChange={setName}
        isRequired
        validate={(value) => (value.trim() === '' ? t('admin.live.groups.nameMissing') : null)}
        autoComplete="off"
        autoFocus
      />
      <Switch isSelected={visible} onChange={setVisible}>
        {t('admin.live.groups.visible')}
      </Switch>
      {own ? (
        <section className={styles.stack} aria-labelledby="live-group-channels">
          <h3 id="live-group-channels" className={styles.sectionTitle}>
            {t('admin.live.groups.channels')}
          </h3>
          <SearchField
            label={t('admin.live.groups.search')}
            placeholder={t('admin.live.channels.searchPlaceholder')}
            value={text}
            onChange={setText}
            showLabel
          />
          {found.isError ? (
            <Notice tone="danger" title={liveProblem(t, found.error)} />
          ) : !found.data ? (
            <Skeleton shape="block" />
          ) : options.length === 0 ? (
            <Text tone="secondary">{t('admin.live.channels.noMatch')}</Text>
          ) : (
            <div className={styles.pickList}>
              <CheckboxGroup
                label={t('admin.live.groups.results', {
                  count: found.data.total,
                  number: number.format(found.data.total),
                })}
                value={options
                  .filter((pick) => chosenIds.has(pick.id))
                  .map((pick) => String(pick.id))}
                onChange={(values) => {
                  const on = new Set(values.map(Number));
                  setChosen((was) => [
                    ...was.filter(
                      (pick) => on.has(pick.id) || !options.some((option) => option.id === pick.id),
                    ),
                    ...options.filter(
                      (option) => on.has(option.id) && !was.some((pick) => pick.id === option.id),
                    ),
                  ]);
                }}
                options={options.map((pick) => ({ value: String(pick.id), label: pick.label }))}
              />
            </div>
          )}
          <h4 className={styles.sectionTitle}>
            {t('admin.live.groups.chosen', {
              count: chosen.length,
              number: number.format(chosen.length),
            })}
          </h4>
          {chosen.length === 0 ? (
            <Text tone="secondary">{t('admin.live.groups.noneChosen')}</Text>
          ) : (
            <ul className={styles.chosen}>
              {chosen.map((pick) => (
                <li key={pick.id} className={styles.chosenItem}>
                  <span>{pick.label}</span>
                  <AriaButton
                    size="sm"
                    variant="ghost"
                    icon="close"
                    iconOnly
                    aria-label={t('admin.live.groups.unpick', { name: pick.label })}
                    onPress={() => setChosen((was) => was.filter((entry) => entry.id !== pick.id))}
                  />
                </li>
              ))}
            </ul>
          )}
        </section>
      ) : (
        <Text tone="secondary">
          {t('admin.live.groups.sourceChannels', { name: group?.sourceName ?? '–' })}
        </Text>
      )}
      {save.error && <Notice tone="danger" title={liveProblem(t, save.error)} />}
      <span className={styles.footer}>
        <span />
        <span className={styles.actions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton type="submit" variant="primary" isPending={save.isPending}>
            {t('admin.live.groups.save')}
          </AriaButton>
        </span>
      </span>
    </Form>
  );
}
