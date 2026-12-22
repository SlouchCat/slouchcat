import { useQuery } from '@tanstack/react-query';
import { useNavigate, useRouter, useSearch } from '@tanstack/react-router';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { paths } from '@/app/paths';
import { AppLink, Notice, SelectField } from '@/ui';
import {
  afterRender,
  AriaButton,
  ConfirmDialog,
  useUnsavedChanges,
  type StatusMessage,
} from '@/ui/aria';
import type { ListsSearch } from '../../address';
import { liveSourcesQuery } from '../../queries';
import setupStyles from '../Setup.module.css';
import { liveListsQuery } from '../queries';
import { isDirty, NO_EDITS, toChanges, type Edits } from '../setupState';
import { useKnownLists } from '../useKnownLists';
import type { ChannelInfoStore } from './channelInfo';
import { ListGone } from './ListGone';
import { ListsEditor } from './ListsEditor';
import { changesErrorText } from './texts';
import { isCancelled, useSaveLists } from './useSaveLists';

interface ListsTabProps {
  /** Held by the page, which takes them back with «Rückgängig» after the tab was left. */
  edits: Edits;
  onEdits: (next: Edits) => void;
  info: ChannelInfoStore;
  onMessage: (text: ReactNode, tone?: StatusMessage['tone']) => void;
}

/**
 * «Kanallisten» (concept 34, 5.2 and 6): changing looks like adding, with «Änderungen speichern»
 * instead of the next step. Nothing is stored before that; what leaves television is said first.
 * When the saved channels need the network, the page goes on to that step.
 */
export function ListsTab({ edits, onEdits, info, onMessage }: ListsTabProps) {
  const { t } = useTranslation();
  const router = useRouter();
  const sources = useQuery(liveSourcesQuery);
  const { save, dialog, isStoring } = useSaveLists();
  const [saving, setSaving] = useState(false);
  const [failure, setFailure] = useState<unknown>(null);
  // A link brings a source with a search or its new channels; it stays in the address until the
  // reader searches or filters, so every list can be filled from it.
  const { quelle, suche, neue }: ListsSearch = useSearch({ strict: false });
  const navigate = useNavigate();
  const [sourceId, setSourceId] = useState(quelle === undefined ? null : String(quelle));
  const [dropped, setDropped] = useState(false);
  const dirty = isDirty(edits);
  const unsaved = useUnsavedChanges(dirty, { keep: ['quelle', 'suche', 'neue'] });
  const root = useRef<HTMLDivElement>(null);
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);

  // A source with a draft brings its channels in only through its own steps.
  const offered = (sources.data ?? []).filter((source) => source.kind !== 'guide' && !source.setup);
  const source = offered.find((one) => String(one.id) === sourceId) ?? offered[0];
  const isLinked = (suche !== undefined || neue === true) && source?.id === quelle;
  const leaveLink = () =>
    void navigate({
      to: '.',
      replace: true,
      search: ((previous: Record<string, unknown>) => ({
        ...previous,
        quelle: undefined,
        suche: undefined,
        neue: undefined,
      })) as never,
    });
  const focusLists = async () => {
    const signal = unmounted.current?.signal;
    await afterRender(signal);
    if (signal?.aborted) return;
    root.current?.querySelector<HTMLElement>('[data-list][aria-pressed="true"]')?.focus();
  };

  const lists = useQuery(liveListsQuery);
  useKnownLists(edits, lists.data?.lists, saving, (left) => {
    setDropped(true);
    setFailure(null);
    onEdits(left);
  });

  const saveAll = async () => {
    setSaving(true);
    setFailure(null);
    setDropped(false);
    try {
      const saved = await save({ changes: toChanges(edits) });
      onEdits(NO_EDITS);
      const open = saved.networkOpen[0];
      if (open) {
        // The question about unsaved changes looks at what is drawn.
        await afterRender();
        await router.navigate({ href: paths.adminTvSetup(open.sourceId, 4) });
        return;
      }
      onMessage(t('admin.tv.lists.saved'));
      void focusLists();
    } catch (error) {
      if (!isCancelled(error)) setFailure(error);
      // Something is gone from the server: with the lists read anew its changes go too.
      if (isApiError(error, 404)) void lists.refetch();
    } finally {
      setSaving(false);
    }
  };

  return (
    <div ref={root} className={setupStyles.tab}>
      {failure !== null && (
        <Notice tone="danger" title={t('admin.tv.lists.saveFailed')}>
          {changesErrorText(t, failure)}
        </Notice>
      )}
      {dropped && <ListGone />}
      {sources.data && offered.length === 0 && (
        <Notice
          title={t('admin.tv.lists.noSourceTitle')}
          actions={<AppLink href={paths.adminTvNew}>{t('admin.tv.add')}</AppLink>}
        >
          {t('admin.tv.lists.noSource')}
        </Notice>
      )}
      <div className={setupStyles.lockable} inert={saving}>
        <ListsEditor
          edits={edits}
          onChange={(next) => {
            // Not in the save under way, so it would be lost with its answer.
            if (saving) return;
            setFailure(null);
            setDropped(false);
            onEdits(next);
          }}
          info={info}
          source={source}
          sources={sources.data ?? []}
          start={isLinked ? { q: suche, isNew: neue } : undefined}
          onStartLeft={isLinked ? leaveLink : undefined}
          saved
          sourcePicker={
            offered.length > 1 && source ? (
              <SelectField
                label={t('admin.tv.lists.fromSource')}
                value={String(source.id)}
                options={offered.map((one) => ({ value: String(one.id), label: one.name }))}
                onChange={setSourceId}
              />
            ) : undefined
          }
          onTakenOut={(count) => {
            onMessage(t('admin.tv.lists.done.takenOut', { count }));
            void focusLists();
          }}
        />
      </div>
      {dirty && (
        <div
          className={setupStyles.foot}
          data-setup-foot=""
          role="region"
          aria-label={t('admin.tv.lists.unsaved')}
        >
          <p className={setupStyles.footInfo} role="status">
            {t(isStoring ? 'common.saving' : 'admin.tv.lists.unsaved')}
          </p>
          <div className={setupStyles.footButtons}>
            <AriaButton
              variant="ghost"
              isDisabled={saving}
              onPress={() => {
                setFailure(null);
                onEdits(NO_EDITS);
                void focusLists();
              }}
            >
              {t('admin.tv.lists.discard')}
            </AriaButton>
            <AriaButton variant="primary" isPending={saving} onPress={() => void saveAll()}>
              {t('admin.tv.lists.save')}
            </AriaButton>
          </div>
        </div>
      )}
      {dialog}
      <ConfirmDialog {...unsaved.dialog} />
    </div>
  );
}
