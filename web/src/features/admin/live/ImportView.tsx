import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { Notice, Skeleton, Text } from '@/ui';
import {
  AriaButton,
  ConfirmDialog,
  DataTable,
  SelectCheck,
  StatusRegion,
  StatusStrip,
  ToggleToolbar,
  useStatusMessage,
  type DataColumn,
} from '@/ui/aria';
import { codeText, liveProblem } from './format';
import {
  IMPORT_ITEMS_LIMIT,
  deleteLiveChannel,
  liveAdminKeys,
  liveImportItemsQuery,
} from './queries';
import { LocalNotAllowedRows } from './LocalNotAllowed';
import { anythingWaits, waitingEntries } from './netTargets';
import type {
  LiveImport,
  LiveImportItem,
  LiveImportItemKind,
  LiveLocalNotAllowed,
  LiveSource,
} from './types';
import styles from './Live.module.css';

/** The groups of an import in the order of the concept (15 section 3.4); «zurückgehalten» is 1b. */
const GROUPS = [
  'new',
  'changed',
  'missing',
  'duplicate',
  'faulty',
] as const satisfies readonly LiveImportItemKind[];

const COUNT_OF: Record<LiveImportItemKind, keyof LiveImport['counts']> = {
  new: 'new',
  changed: 'changed',
  missing: 'missing',
  duplicate: 'duplicates',
  faulty: 'faulty',
};

/** The most new groups one import run creates (server, contract 1.48.0). */
const GROUPS_PER_RUN = 1000;

/** What a preview leaves out: the entries of «Neu» not ticked «übernehmen». */
export type Excluded = ReadonlySet<number>;

/**
 * The numbers and the entries of one import run, the same for a preview (before taking it over,
 * with «übernehmen» per new entry) and a result (LA-04): a strip with every group, a toolbar to
 * pick one, and the table of its entries (at most 500 at once).
 */
export function ImportView({
  run,
  excluded,
  onExcludedChange,
  source,
  previewRows,
  freeTargets,
}: {
  run: LiveImport;
  /** A preview: the new entries the reader does not take over. */
  excluded?: Excluded;
  onExcludedChange?: (next: Excluded) => void;
  /** The stored source of the run: what is blocked now; none for a preview. */
  source?: LiveSource;
  /** A preview: the networks and ports of its entries outside the targets (`LiveSourceTest`). */
  previewRows?: readonly LiveLocalNotAllowed[];
  /** «Diese Ziele freigeben»: the way to step 2a of the source. */
  freeTargets?: ReactNode;
}) {
  const { t, i18n } = useTranslation();
  const number = useMemo(() => new Intl.NumberFormat(intlLocale(i18n.language)), [i18n.language]);
  const preview = run.outcome === 'preview';
  // A held run applied nothing: its «Verschwunden» are channels that would go (stage 1b).
  const groupLabel = (kind: LiveImportItemKind) =>
    run.outcome === 'held' && kind === 'missing'
      ? t('admin.live.import.group.wouldMiss')
      : t(`admin.live.import.group.${kind}`);
  const [group, setGroup] = useState<LiveImportItemKind>('new');
  const count = (kind: LiveImportItemKind) => run.counts[COUNT_OF[kind]] ?? 0;
  const items = useQuery(liveImportItemsQuery(run.id, group));
  const queryClient = useQueryClient();
  const [message, setMessage] = useStatusMessage();
  const [deleting, setDeleting] = useState<LiveImportItem | null>(null);
  const remove = useMutation({
    mutationFn: (item: LiveImportItem) => deleteLiveChannel(item.channelId ?? 0),
    onSuccess: async (_data, item) => {
      setMessage(t('admin.live.import.deleted', { name: item.entryName ?? '' }));
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.all });
    },
  });

  const name = (item: LiveImportItem) =>
    item.entryName ?? t('admin.live.import.line', { line: number.format(item.line ?? item.seq) });
  const columns: DataColumn<LiveImportItem>[] = [
    ...(preview && group === 'new'
      ? [
          {
            key: 'take',
            header: t('admin.live.import.take'),
            width: '7rem',
            cell: (item: LiveImportItem) => (
              <SelectCheck
                label={t('admin.live.import.takeLabel', { name: name(item) })}
                isSelected={!excluded?.has(item.seq)}
                onChange={(take) => {
                  const next = new Set(excluded);
                  if (take) next.delete(item.seq);
                  else next.add(item.seq);
                  onExcludedChange?.(next);
                }}
              />
            ),
          },
        ]
      : []),
    { key: 'name', header: t('admin.live.import.columns.name'), rowHeader: true, cell: name },
    ...(group === 'faulty'
      ? [
          {
            key: 'line',
            header: t('admin.live.import.columns.line'),
            width: '8rem',
            cell: (item: LiveImportItem) =>
              item.line === undefined ? '–' : number.format(item.line),
          },
          {
            key: 'reason',
            header: t('admin.live.import.columns.reason'),
            cell: (item: LiveImportItem) => codeText(t, item.reason),
          },
        ]
      : []),
    ...(group === 'changed'
      ? [
          {
            key: 'changes',
            header: t('admin.live.import.columns.changes'),
            cell: (item: LiveImportItem) =>
              (item.changes ?? [])
                .map((change) => t(`admin.live.import.change.${change}`))
                .join(t('format.listSeparator')) || '–',
          },
          {
            key: 'kept',
            header: t('admin.live.import.columns.kept'),
            cell: (item: LiveImportItem) =>
              (item.kept ?? [])
                .map((kept) => t(`admin.live.import.kept.${kept}`))
                .join(t('format.listSeparator')) || '–',
          },
        ]
      : []),
    ...(group === 'missing'
      ? [
          {
            key: 'favorites',
            header: t('admin.live.import.columns.favorites'),
            width: '9rem',
            cell: (item: LiveImportItem) => number.format(item.favorites ?? 0),
          },
          ...(preview
            ? []
            : [
                {
                  key: 'actions',
                  header: t('admin.live.import.columns.actions'),
                  hideHeader: true,
                  align: 'end' as const,
                  width: '12rem',
                  cell: (item: LiveImportItem) =>
                    item.channelId === undefined ? null : (
                      <AriaButton
                        variant="dangerQuiet"
                        size="sm"
                        aria-label={t('admin.live.import.deleteLabel', { name: name(item) })}
                        onPress={() => setDeleting(item)}
                      >
                        {t('admin.live.import.delete')}
                      </AriaButton>
                    ),
                },
              ]),
        ]
      : []),
    ...(group === 'duplicate'
      ? [
          {
            key: 'duplicateOf',
            header: t('admin.live.import.columns.duplicateOf'),
            cell: (item: LiveImportItem) =>
              item.duplicateOf === undefined
                ? '–'
                : t('admin.live.import.channelId', { id: item.duplicateOf }),
          },
        ]
      : []),
  ];

  const total = items.data?.total ?? 0;
  const blocked = run.counts.blockedLocal ?? 0;
  // A preview has no source yet: its test names the networks and ports (15 3.4). A stored run
  // names what is blocked now: an old run stays what it was, and the targets may be allowed since.
  const rows = source ? (source.localNotAllowed ?? []) : (previewRows ?? []);
  const entries = source ? waitingEntries(source) : 0;
  const now = preview || (source !== undefined && anythingWaits(source));
  return (
    <div className={styles.stack}>
      <StatusRegion message={message} />
      <StatusStrip
        label={t('admin.live.import.strip')}
        tiles={[
          ...GROUPS.map((kind) => ({
            key: kind,
            label: groupLabel(kind),
            value: number.format(count(kind)),
            tone: kind === 'faulty' && count(kind) > 0 ? ('warning' as const) : undefined,
          })),
          {
            key: 'blockedLocal',
            label: t('admin.live.import.group.blockedLocal'),
            value: number.format(blocked),
            tone: blocked > 0 && now ? ('warning' as const) : undefined,
          },
          {
            key: 'unchanged',
            label: t('admin.live.import.group.unchanged'),
            value: number.format(run.counts.unchanged ?? 0),
          },
        ]}
      />
      {blocked > 0 && (preview || source) && (
        <BlockedNotice
          count={now ? entries || blocked : blocked}
          rows={rows}
          state={preview ? 'preview' : now ? 'now' : 'past'}
          action={freeTargets}
        />
      )}
      {(run.counts.groupsSkipped ?? 0) > 0 && (
        // At most 1000 new groups a run (server); the rest waits for the next run.
        <Notice
          tone="info"
          live={false}
          title={t('admin.live.import.groupsSkipped', {
            count: run.counts.groupsSkipped ?? 0,
            number: number.format(run.counts.groupsSkipped ?? 0),
            max: number.format(GROUPS_PER_RUN),
          })}
        />
      )}
      <Text tone="secondary">{t('admin.live.import.keptAlways')}</Text>
      {group === 'missing' && (
        <Text tone="secondary">
          {run.outcome === 'held'
            ? t('admin.live.import.wouldMissNote')
            : t('admin.live.import.missingNote')}
        </Text>
      )}
      <ToggleToolbar
        label={t('admin.live.import.groups')}
        options={GROUPS.map((kind) => ({
          value: kind,
          label: groupLabel(kind),
          count: number.format(count(kind)),
        }))}
        value={group}
        onChange={(value) => setGroup(GROUPS.find((kind) => kind === value) ?? 'new')}
      />
      {remove.error && <Notice tone="danger" title={liveProblem(t, remove.error)} />}
      {items.isError && <Notice tone="danger" title={liveProblem(t, items.error)} />}
      {items.isPending ? (
        <Skeleton shape="block" />
      ) : total === 0 ? (
        <Text tone="secondary">{t('admin.live.import.emptyGroup')}</Text>
      ) : (
        <>
          {total > IMPORT_ITEMS_LIMIT && (
            <Text tone="secondary">
              {t('admin.live.import.firstOnly', {
                shown: number.format(IMPORT_ITEMS_LIMIT),
                total: number.format(total),
              })}
            </Text>
          )}
          <DataTable
            caption={groupLabel(group)}
            columns={columns}
            rows={items.data?.items ?? []}
            rowKey={(item) => String(item.seq)}
            layout="fixed"
          />
        </>
      )}
      <ConfirmDialog
        isOpen={deleting !== null}
        onOpenChange={(isOpen) => {
          if (!isOpen) setDeleting(null);
        }}
        tone="danger"
        title={t('admin.live.import.deleteTitle', { name: deleting ? name(deleting) : '' })}
        body={t('admin.live.import.deleteBody', { count: deleting?.favorites ?? 0 })}
        confirmLabel={t('admin.live.import.delete')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => {
          if (deleting) remove.mutate(deleting);
        }}
      />
    </div>
  );
}

/**
 * Entries of a run outside the fixed targets (12 4.5): in a preview and while they are blocked
 * with the way to allow them, networks and ports when the source knows them. A run whose entries
 * are allowed by now only says what it was. «Testen» of an existing source shows it as a preview.
 */
export function BlockedNotice({
  count,
  rows,
  state,
  action,
}: {
  count: number;
  rows: readonly LiveLocalNotAllowed[];
  state: 'preview' | 'now' | 'past';
  action?: ReactNode;
}) {
  const { t, i18n } = useTranslation();
  const values = { count, number: new Intl.NumberFormat(intlLocale(i18n.language)).format(count) };
  if (state === 'past')
    return (
      <Notice tone="info" live={false} title={t('admin.live.import.blockedLocalPast', values)} />
    );
  return (
    <Notice
      tone="warning"
      live={false}
      title={t('admin.live.import.blockedLocal', values)}
      actions={action}
    >
      <div className={styles.stack}>
        <span>{t('admin.live.import.blockedLocalBody', values)}</span>
        {/* Without the rows of the test (an older server, a preview read again): where they are. */}
        {state === 'preview' && rows.length === 0 && (
          <span>
            {t('admin.live.import.blockedLocalWhere', {
              panel: t('admin.live.netTargets.panel'),
            })}
          </span>
        )}
        {rows.length > 0 && <LocalNotAllowedRows rows={rows} />}
      </div>
    </Notice>
  );
}
