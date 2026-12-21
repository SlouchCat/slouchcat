import { useMutation, useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useEffect, useId, useRef, useState, type ReactNode, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { BreakAnywhere, QuotaLoad } from '@/features/admin/CellText';
import { clockTime } from '@/features/livetv/programme';
import { RECORDING_STATE_TONE } from '@/features/livetv/recordingState';
import { dayAndTime, formatRecordingBytes, GIB } from '@/features/livetv/recordingText';
import { PathBrowserButton } from '@/features/shared/PathBrowserButton';
import type { PathPlace } from '@/features/shared/PathBrowserDialog';
import { intlLocale } from '@/i18n';
import { invalidateAfterChange } from '@/lib/queryRefresh';
import { Button, ButtonLink, Chip, FactList, Icon, Notice, Skeleton, Text } from '@/ui';
import {
  afterRender,
  BandPanel,
  DataTable,
  focusTitleIfLost,
  SaveBar,
  SectionHeader,
  SettingRow,
  StatusRegion,
  StorageMeter,
  TextField,
  useStatusMessage,
  type DataColumn,
  type StatusMessage,
} from '@/ui/aria';
import styles from './LiveTv.module.css';
import {
  liveRecordingAccountsQuery,
  liveRecordingActivityQuery,
  liveRecordingSettingsQuery,
  liveTvKeys,
  setLiveRecordingQuota,
  updateLiveRecordingSettings,
  type LiveRecordingAccount,
  type LiveRecordingActivity,
  type LiveRecordingActivityEntry,
  type LiveRecordingFolderCheckName,
  type LiveRecordingSettings,
} from './queries';

/** The range of a quota in the contract, in whole GB (default and per account alike). */
const QUOTA_MAX = 100_000;

/** A quota as typed: a whole number from 1 to QUOTA_MAX, or undefined. */
const parseQuota = (value: string) => {
  const text = value.trim();
  if (!/^\d+$/.test(text)) return undefined;
  const number = Number(text);
  return number >= 1 && number <= QUOTA_MAX ? number : undefined;
};

/** The quota of a row as typed: empty is the default (`null`), else as parseQuota. */
const parseRowQuota = (value: string): number | null | undefined =>
  value.trim() === '' ? null : parseQuota(value);

/** What a row shows before it is changed: its own value, or empty for the default. */
const shownQuota = (account: LiveRecordingAccount) =>
  account.quotaCustom ? String(account.quotaGb) : '';

/** Changes the administration reads again: its own and the viewer's (nav, areas; 14.2). */
const refreshRecordings = (queryClient: ReturnType<typeof useQueryClient>) =>
  Promise.all([
    invalidateAfterChange(queryClient, { queryKey: liveTvKeys.all }),
    invalidateAfterChange(queryClient, { queryKey: ['live'] }),
  ]).then(() => undefined);

/** The tone of the folder's state word (Ergänzung: green, neutral, red, gold, red). */
const STATE_TONE = {
  ok: 'success',
  unset: 'neutral',
  unavailable: 'danger',
  readonly: 'warning',
  foreign: 'danger',
} as const satisfies Record<LiveRecordingSettings['state'], string>;

/** The sentence of a refused folder (409): the failed checks, the sandbox, a running recording. */
function folderProblem(t: TFunction, error: unknown): string {
  if (isApiError(error, 409)) {
    const code = error.problem?.code;
    if (code === 'recording_folder_invalid') {
      const failed = error.problem?.recordingChecks ?? [];
      if (failed.length > 0) {
        return t('admin.tv.recordings.folderInvalid', {
          checks: failed
            .map((check: LiveRecordingFolderCheckName) => t(`admin.tv.recordings.checks.${check}`))
            .join('; '),
        });
      }
    }
    if (code === 'sandbox') return t('admin.tv.recordings.folderSandbox');
    if (code === 'recording_active') return t('admin.tv.recordings.folderActive');
  }
  return problemMessage(t, error);
}

interface RecordingsTabProps {
  /** The page's h1: it takes the focus when «Verwerfen» went with the changes (ALL-2). */
  titleRef: RefObject<HTMLHeadingElement | null>;
  /** What was done, in the line of the page as the other tabs say it (H-4). */
  onMessage: (text: ReactNode, tone?: StatusMessage['tone']) => void;
}

/**
 * «Aufnahmen» of the TV administration (concept 32, 6.1, 8.1, 13.2 and 14.7; package 6 step B8;
 * `#web/verwaltung` of the Ergänzung): «Aufnahmespeicher» with the folder chosen below a shared
 * root (rule 4, N-13), its state, the six checks and the warnings in plain text and the default
 * quota; «Physischer Speicher»; «Kontingente je Konto» with an own value per account (empty is
 * the default); «Aktuelle Lage» without titles and without actions (9.2, O-13). The default and
 * the changed rows save together with «Speichern», each in a request of its own, so a refused row
 * leaves the others as the server answered them. The folder takes effect when it is chosen.
 */
export function RecordingsTab({ titleRef, onMessage }: RecordingsTabProps) {
  const { t } = useTranslation();
  const settings = useQuery(liveRecordingSettingsQuery);
  if (settings.isPending) return <Skeleton shape="block" />;
  if (settings.isError && settings.data === undefined) {
    return (
      <Notice
        tone="danger"
        title={problemMessage(t, settings.error)}
        actions={
          <Button icon="refresh" onPress={() => void settings.refetch()}>
            {t('common.retry')}
          </Button>
        }
      />
    );
  }
  return (
    <RecordingsForm
      settings={settings.data}
      checking={settings.isFetching}
      onCheck={() => void settings.refetch()}
      titleRef={titleRef}
      onMessage={onMessage}
    />
  );
}

/** What one «Speichern» brought back: each request on its own. */
interface SaveOutcome {
  quotaDefault?: PromiseSettledResult<LiveRecordingSettings>;
  rows: { accountId: number; result: PromiseSettledResult<LiveRecordingAccount> }[];
}

function RecordingsForm({
  settings,
  checking,
  onCheck,
  titleRef,
  onMessage: say,
}: {
  settings: LiveRecordingSettings;
  checking: boolean;
  onCheck: () => void;
  titleRef: RecordingsTabProps['titleRef'];
  onMessage: RecordingsTabProps['onMessage'];
}) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const queryClient = useQueryClient();
  // Ends the focus waits with the component, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);
  const unset = settings.state === 'unset';
  const accounts = useQuery(liveRecordingAccountsQuery);
  const activity = useQuery({ ...liveRecordingActivityQuery, enabled: !unset });

  // The folder: chosen in the dialog, stored at once (as the Ergänzung shows it). A refusal is
  // said at once at the folder, as the success is said (W-1 of the final review, WCAG 4.1.3).
  const [refusal, sayRefusal] = useStatusMessage();
  const choose = useMutation({
    mutationFn: (place: PathPlace) =>
      updateLiveRecordingSettings({ folder: { rootId: place.rootId, rel: place.rel } }),
    onSuccess: async (next) => {
      queryClient.setQueryData(liveRecordingSettingsQuery.queryKey, next);
      sayRefusal(null);
      say(t('admin.tv.recordings.folderSet'));
      // The viewer's storage as well: «Aufnahmen» in the navigation and the areas appear without
      // a reload (14.2).
      await refreshRecordings(queryClient);
    },
    onError: (error) => sayRefusal(folderProblem(t, error), 'danger'),
  });

  // The default quota and the rows, as typed.
  const [quotaDefault, setQuotaDefault] = useState(String(settings.quotaDefaultGb));
  const [defaultError, setDefaultError] = useState<unknown>(null);
  const [rowDrafts, setRowDrafts] = useState<Readonly<Record<number, string>>>({});
  const [rowErrors, setRowErrors] = useState<Readonly<Record<number, unknown>>>({});
  const rows = accounts.data ?? [];
  const quotasHelpId = useId();
  const rowOf = (account: LiveRecordingAccount) =>
    rowDrafts[account.accountId] ?? shownQuota(account);
  const changedRows = rows.filter((account) => rowOf(account).trim() !== shownQuota(account));
  const defaultValue = parseQuota(quotaDefault);
  const defaultDirty = quotaDefault.trim() !== String(settings.quotaDefaultGb);
  const dirty = defaultDirty || changedRows.length > 0;
  const valid =
    defaultValue !== undefined &&
    changedRows.every((account) => parseRowQuota(rowOf(account)) !== undefined);

  const sending = useRef(false);
  const save = useMutation({
    mutationFn: async (): Promise<SaveOutcome> => {
      const defaultRequest =
        defaultDirty && defaultValue !== undefined
          ? Promise.allSettled([
              updateLiveRecordingSettings({ quotaDefaultGb: defaultValue }),
            ]).then(([result]) => result)
          : undefined;
      const rowRequests = Promise.allSettled(
        changedRows.map((account) =>
          setLiveRecordingQuota(account.accountId, parseRowQuota(rowOf(account)) ?? null),
        ),
      );
      const [defaultResult, rowResults] = await Promise.all([defaultRequest, rowRequests]);
      return {
        quotaDefault: defaultResult,
        rows: changedRows.map((account, index) => ({
          accountId: account.accountId,
          result: rowResults[index]!,
        })),
      };
    },
    onSuccess: async (outcome) => {
      if (outcome.quotaDefault?.status === 'fulfilled') {
        const next = outcome.quotaDefault.value;
        queryClient.setQueryData(liveRecordingSettingsQuery.queryKey, next);
        setQuotaDefault(String(next.quotaDefaultGb));
      } else if (!outcome.quotaDefault) setQuotaDefault(String(settings.quotaDefaultGb));
      setDefaultError(
        outcome.quotaDefault?.status === 'rejected' ? outcome.quotaDefault.reason : null,
      );
      const stored = new Map<number, LiveRecordingAccount>();
      const refused: Record<number, unknown> = {};
      for (const { accountId, result } of outcome.rows) {
        if (result.status === 'fulfilled') stored.set(accountId, result.value);
        else refused[accountId] = result.reason;
      }
      // A stored row shows the server's answer; a refused one keeps what was typed.
      queryClient.setQueryData(liveRecordingAccountsQuery.queryKey, (list) =>
        list?.map((account) => stored.get(account.accountId) ?? account),
      );
      setRowDrafts((previous) =>
        Object.fromEntries(Object.entries(previous).filter(([id]) => !stored.has(Number(id)))),
      );
      setRowErrors(refused);
      // A refusal names what was not saved: the default, else the first refused row and how many
      // more (H-10).
      const refusedEmails = rows
        .filter((account) => account.accountId in refused)
        .map((account) => account.email);
      const missed =
        outcome.quotaDefault?.status === 'rejected'
          ? [t('admin.tv.recordings.quotaDefault'), ...refusedEmails]
          : refusedEmails;
      const [first] = missed;
      say(
        first === undefined ? (
          t('admin.tv.recordings.saved')
        ) : (
          <>
            <span>{t('admin.tv.recordings.savedPartly')}</span>{' '}
            <span>
              {missed.length === 1
                ? t('admin.tv.recordings.savedPartlyFirst', { first })
                : t('admin.tv.recordings.savedPartlyMore', { first, count: missed.length - 1 })}
            </span>
          </>
        ),
      );
      await refreshRecordings(queryClient);
    },
  });

  const changeRow = (account: LiveRecordingAccount, value: string) => {
    setRowDrafts((previous) => ({ ...previous, [account.accountId]: value }));
    // The refusal stands at its row until the value changes.
    if (account.accountId in rowErrors) {
      setRowErrors((previous) =>
        Object.fromEntries(
          Object.entries(previous).filter(([id]) => Number(id) !== account.accountId),
        ),
      );
    }
  };

  // Konto | Kontingent | Auslastung; what is used stands under the bar (design review W-1).
  const quotaColumns: DataColumn<LiveRecordingAccount>[] = [
    {
      key: 'account',
      header: t('admin.tv.recordings.columns.account'),
      rowHeader: true,
      // Breaks anywhere without the least width of BreakAnywhere: the columns after it keep
      // their room in a narrow frame.
      cell: (account) => <span className={styles.quotaEmail}>{account.email}</span>,
    },
    {
      key: 'quota',
      // With a soft hyphen: the header breaks at a syllable in a narrow column.
      header: t('admin.tv.recordings.columns.quota'),
      width: 'min(8rem, 30%)',
      cell: (account) => (
        <TextField
          label={t('admin.tv.recordings.quotaOf', { email: account.email })}
          hideLabel
          inputMode="numeric"
          // The default an empty field means, as a number: the word did not fit at 390 px. The
          // note above the table describes the field (empty means the default).
          placeholder={String(settings.quotaDefaultGb)}
          aria-describedby={quotasHelpId}
          value={rowOf(account)}
          onChange={(value) => changeRow(account, value)}
          validate={(value) => {
            if (account.accountId in rowErrors) {
              return problemMessage(t, rowErrors[account.accountId]);
            }
            return parseRowQuota(value) === undefined
              ? t('admin.tv.recordings.quotaRowRange')
              : null;
          }}
          validationBehavior="aria"
        />
      ),
    },
    {
      key: 'load',
      header: t('admin.tv.recordings.columns.load'),
      width: 'min(12rem, 36%)',
      cell: (account) => (
        <QuotaLoad
          share={account.quotaGb > 0 ? account.usedBytes / (account.quotaGb * GIB) : 0}
          used={formatRecordingBytes(account.usedBytes, locale)}
          label={t('admin.tv.recordings.loadOf', { email: account.email })}
        />
      ),
    },
  ];

  return (
    <div className={styles.tab}>
      <BandPanel
        title={t('admin.tv.recordings.storage')}
        icon="disk"
        meta={
          <Chip tone={STATE_TONE[settings.state]}>
            {t(`admin.tv.recordings.states.${settings.state}`)}
          </Chip>
        }
      >
        <SettingRow
          label={t('admin.tv.recordings.folder')}
          help={t('admin.tv.recordings.folderHelp')}
        >
          <div className={styles.folderLine}>
            {/* Without a folder plain words, not a path (H-6). */}
            {settings.folder ? (
              <code className={styles.folderPath}>{settings.folder.path}</code>
            ) : (
              <Text tone="secondary">{t('admin.tv.recordings.folderUnset')}</Text>
            )}
            <PathBrowserButton
              path={settings.folder?.path ?? ''}
              source="configured"
              label={t(unset ? 'admin.tv.recordings.choose' : 'admin.tv.recordings.chooseOther')}
              variant={unset ? 'primary' : undefined}
              // Not locked while the folder is stored: the dialog gives the focus back here
              // (hint 4); a second choice before the answer is not sent.
              onPathChange={(_path, place) => {
                if (place && !choose.isPending) choose.mutate(place);
              }}
            />
          </div>
        </SettingRow>
        <StatusRegion role="alert" message={refusal} />
        <FolderNotices state={settings.state} checking={checking} onCheck={onCheck} />
        {settings.checks.length > 0 && <FolderChecks checks={settings.checks} />}
        {settings.warnings.map((warning) => (
          <Notice
            key={warning}
            tone="warning"
            title={t('admin.tv.recordings.warningTitle')}
            live={false}
          >
            {t(`admin.tv.recordings.warnings.${warning}`)}
          </Notice>
        ))}
        <SettingRow
          label={t('admin.tv.recordings.quotaDefault')}
          help={t('admin.tv.recordings.quotaDefaultHelp')}
        >
          <TextField
            label={t('admin.tv.recordings.quotaDefault')}
            hideLabel
            inputMode="numeric"
            value={quotaDefault}
            onChange={(value) => {
              setQuotaDefault(value);
              if (defaultError !== null) setDefaultError(null);
            }}
            validate={(value) => {
              if (defaultError !== null) return problemMessage(t, defaultError);
              return parseQuota(value) === undefined ? t('admin.tv.recordings.quotaRange') : null;
            }}
            validationBehavior="aria"
          />
        </SettingRow>
      </BandPanel>
      <PhysicalStorage settings={settings} running={activity.data} locale={locale} />
      <BandPanel title={t('admin.tv.recordings.quotas')} icon="users">
        <div id={quotasHelpId}>
          <Text tone="secondary" variant="caption">
            {t('admin.tv.recordings.quotasHelp', { gb: settings.quotaDefaultGb })}
          </Text>
        </div>
        {accounts.isPending ? (
          <Skeleton shape="block" />
        ) : accounts.isError && accounts.data === undefined ? (
          <Notice
            tone="danger"
            title={problemMessage(t, accounts.error)}
            actions={
              <Button icon="refresh" onPress={() => void accounts.refetch()}>
                {t('common.retry')}
              </Button>
            }
          />
        ) : rows.length === 0 ? (
          <Text tone="secondary">{t('admin.tv.recordings.quotasEmpty')}</Text>
        ) : (
          // Every quota field is a Tab stop of its own: `rowKeys` would leave the fields of the
          // other rows unreachable, because ↑/↓ stay with a text field (check of H-3). The table
          // has no least width of its own and fits its frame at every width (check of W-1).
          <div className={styles.quotaTable}>
            <DataTable
              caption={t('admin.tv.recordings.quotas')}
              columns={quotaColumns}
              rows={rows}
              rowKey={(account) => String(account.accountId)}
              layout="fixed"
            />
          </div>
        )}
      </BandPanel>
      <SaveBar
        dirty={dirty}
        saving={save.isPending}
        onSave={() => {
          // A double click sends one request: the second press comes before the re-render.
          if (!dirty || !valid || sending.current) return;
          sending.current = true;
          save.mutate(undefined, {
            onSettled: () => {
              sending.current = false;
            },
          });
        }}
        onDiscard={() => {
          setQuotaDefault(String(settings.quotaDefaultGb));
          setDefaultError(null);
          setRowDrafts({});
          setRowErrors({});
          const signal = unmounted.current?.signal;
          void afterRender(signal).then(() => {
            if (!signal?.aborted) focusTitleIfLost(titleRef);
          });
        }}
      />
      {!unset && <Situation activity={activity} locale={locale} />}
      {/* The way to the statistics at the end of the tab, as the statistics lead back (H-5). */}
      <div className={styles.recordingsHead}>
        <ButtonLink href={paths.adminStatsRecordings} icon="chart">
          {t('admin.tv.recordings.stats')}
        </ButtonLink>
      </div>
    </div>
  );
}

/** The sentence of the folder's state, with «Erneut prüfen» where the folder is not reachable. */
function FolderNotices({
  state,
  checking,
  onCheck,
}: {
  state: LiveRecordingSettings['state'];
  checking: boolean;
  onCheck: () => void;
}) {
  const { t } = useTranslation();
  if (state === 'unset') {
    return <Notice live={false}>{t('admin.tv.recordings.unsetNotice')}</Notice>;
  }
  if (state === 'unavailable') {
    return (
      <Notice
        tone="danger"
        live={false}
        title={t('admin.tv.recordings.unavailableNotice')}
        actions={
          <Button icon="refresh" size="sm" isWaiting={checking} onPress={onCheck}>
            {t('admin.tv.recordings.recheck')}
          </Button>
        }
      />
    );
  }
  if (state === 'readonly') {
    return (
      <Notice tone="warning" live={false} title={t('admin.tv.recordings.readonlyTitle')}>
        {t('admin.tv.recordings.readonlyNotice')}
      </Notice>
    );
  }
  if (state === 'foreign') {
    return (
      <Notice tone="danger" live={false} title={t('admin.tv.recordings.foreignTitle')}>
        {t('admin.tv.recordings.foreignNotice')}
      </Notice>
    );
  }
  return null;
}

const CHECK_ICON = { passed: 'check', failed: 'close', skipped: 'clock' } as const;

/** The six checks of K32-S-01 in their order, each with its result in words. */
function FolderChecks({ checks }: { checks: LiveRecordingSettings['checks'] }) {
  const { t } = useTranslation();
  return (
    <ul className={styles.checks} aria-label={t('admin.tv.recordings.checksLabel')}>
      {checks.map(({ check, result }) => (
        <li key={check} className={styles.check} data-result={result}>
          <span className={styles.checkIcon}>
            <Icon name={CHECK_ICON[result]} />
          </span>
          <span>
            {t(`admin.tv.recordings.checkResult.${result}`, {
              check: t(`admin.tv.recordings.checks.${check}`),
            })}
          </span>
        </li>
      ))}
    </ul>
  );
}

/** «Physischer Speicher»: what the recordings use, the file system, running, unknown entries. */
function PhysicalStorage({
  settings,
  running,
  locale,
}: {
  settings: LiveRecordingSettings;
  running: LiveRecordingActivity | undefined;
  locale: string;
}) {
  const { t } = useTranslation();
  if (settings.state === 'unset') {
    return (
      <BandPanel title={t('admin.tv.recordings.physical')} icon="server">
        <Text tone="secondary">{t('admin.tv.recordings.physicalUnset')}</Text>
      </BandPanel>
    );
  }
  const used = formatRecordingBytes(settings.usedBytes, locale);
  const { freeBytes, totalBytes } = settings;
  let filesystem = t('admin.tv.recordings.filesystemUnknown');
  if (totalBytes !== undefined && freeBytes !== undefined) {
    filesystem = t('admin.tv.recordings.filesystemValue', {
      total: formatRecordingBytes(totalBytes, locale),
      free: formatRecordingBytes(freeBytes, locale),
    });
  } else if (freeBytes !== undefined) {
    filesystem = t('admin.tv.recordings.filesystemFree', {
      free: formatRecordingBytes(freeBytes, locale),
    });
  }
  const unknown = settings.unknownFiles ?? 0;
  const runningCount = running?.active.filter((entry) => entry.state === 'recording').length;
  return (
    <BandPanel title={t('admin.tv.recordings.physical')} icon="server">
      <p className={styles.bigFigure}>{used}</p>
      <Text tone="secondary" variant="caption">
        {t('admin.tv.recordings.used')}
      </Text>
      {totalBytes !== undefined && totalBytes > 0 && (
        <StorageMeter
          label={t('admin.tv.recordings.used')}
          valueText={filesystem}
          total={totalBytes}
          parts={[{ key: 'recordings', value: settings.usedBytes, label: used, tone: 'accent' }]}
          legend={false}
        />
      )}
      <FactList
        facts={[
          [t('admin.tv.recordings.filesystem'), filesystem],
          [
            t('admin.tv.recordings.running'),
            runningCount === undefined ? '–' : String(runningCount),
          ],
          [
            t('admin.tv.recordings.unknown'),
            unknown === 0
              ? t('admin.tv.recordings.unknownNone')
              : t('admin.tv.recordings.unknownValue', {
                  count: unknown,
                  size: formatRecordingBytes(settings.unknownBytes ?? 0, locale),
                }),
          ],
          [
            t('admin.tv.recordings.folderState'),
            <Chip key="state" tone={STATE_TONE[settings.state]}>
              {t(`admin.tv.recordings.states.${settings.state}`)}
            </Chip>,
          ],
        ]}
      />
      {unknown > 0 && (
        <Text tone="secondary" variant="caption">
          {t('admin.tv.recordings.unknownHelp')}
        </Text>
      )}
    </BandPanel>
  );
}

/**
 * «Aktuelle Lage» (13.2): running and waiting open, the next planned ones and the problems of the
 * last 24 hours folded away with their count and one line in the head. Channel, time, state and
 * account; never a title, never an action (9.2, O-13).
 */
function Situation({
  activity,
  locale,
}: {
  activity: UseQueryResult<LiveRecordingActivity>;
  locale: string;
}) {
  const { t } = useTranslation();
  const [activeOpen, setActiveOpen] = useState(true);
  // «Heute» and «Morgen» as of the reading (it is read again every minute).
  const now = activity.dataUpdatedAt;
  const when = (entry: LiveRecordingActivityEntry) =>
    `${dayAndTime(t, entry.start, now, locale)}–${clockTime(Date.parse(entry.end), locale)}`;
  const stateWord = (entry: LiveRecordingActivityEntry) =>
    t(`liveTv.recordings.state.${entry.state}`);
  const columns: DataColumn<LiveRecordingActivityEntry>[] = [
    {
      key: 'channel',
      header: t('admin.tv.recordings.columns.channel'),
      rowHeader: true,
      cell: (entry) =>
        entry.channelNumber === undefined
          ? entry.channelName
          : `${entry.channelNumber} ${entry.channelName}`,
    },
    { key: 'time', header: t('admin.tv.recordings.columns.time'), cell: when },
    {
      key: 'state',
      header: t('admin.tv.recordings.columns.state'),
      cell: (entry) => {
        let why: string | undefined;
        if (entry.state === 'waiting' && entry.waitReason) {
          why = t(`liveTv.recordings.waitReason.${entry.waitReason}`);
        } else if (entry.reason && ['incomplete', 'failed', 'cancelled'].includes(entry.state)) {
          why = t(`liveTv.recordings.reason.${entry.reason}`);
        }
        return (
          <span className={styles.stateCell}>
            <Chip tone={RECORDING_STATE_TONE[entry.state]}>{stateWord(entry)}</Chip>
            {why && (
              <Text tone="secondary" variant="caption">
                {why}
              </Text>
            )}
            {entry.notRunHere && (
              <Text tone="secondary" variant="caption">
                {t('admin.tv.recordings.notRunHere')}
              </Text>
            )}
          </span>
        );
      },
    },
    {
      key: 'account',
      header: t('admin.tv.recordings.columns.account'),
      cell: (entry) => <BreakAnywhere>{entry.email}</BreakAnywhere>,
    },
  ];
  // The same account may have two entries on one channel at one start (two orders, or a
  // problem twice in a day): the place in the list keeps the rows apart (hint 9).
  const table = (title: string, entries: LiveRecordingActivityEntry[], empty: string) =>
    entries.length === 0 ? (
      <Text tone="secondary">{empty}</Text>
    ) : (
      <DataTable
        caption={title}
        columns={columns}
        rows={entries.map((entry, index) => ({ ...entry, place: index }))}
        rowKey={(entry) => `${entry.accountId}-${entry.channelName}-${entry.start}-${entry.place}`}
      />
    );

  let body;
  if (activity.isPending) body = <Skeleton shape="block" />;
  else if (activity.isError && activity.data === undefined) {
    body = (
      <Notice
        tone="danger"
        title={problemMessage(t, activity.error)}
        actions={
          <Button icon="refresh" onPress={() => void activity.refetch()}>
            {t('common.retry')}
          </Button>
        }
      />
    );
  } else {
    const { active, planned, problems } = activity.data;
    const [nextPlanned] = planned;
    const [lastProblem] = problems;
    const number = new Intl.NumberFormat(locale);
    const head = (count: number, line?: string) =>
      line ? `${number.format(count)} · ${line}` : number.format(count);
    // «1 läuft, 0 wartend» (H-1).
    const runningNow = active.filter((entry) => entry.state === 'recording').length;
    const activeHead = [
      t('admin.tv.recordings.activeRunning', {
        count: runningNow,
        number: number.format(runningNow),
      }),
      t('admin.tv.recordings.activeWaiting', {
        number: number.format(active.length - runningNow),
      }),
    ].join(', ');
    body = (
      <>
        <BandPanel
          title={t('admin.tv.recordings.active')}
          collapsible
          isExpanded={activeOpen}
          onExpandedChange={setActiveOpen}
          meta={activeHead}
        >
          {table(t('admin.tv.recordings.active'), active, t('admin.tv.recordings.activeEmpty'))}
        </BandPanel>
        <BandPanel
          title={t('admin.tv.recordings.planned')}
          collapsible
          meta={head(
            planned.length,
            nextPlanned &&
              t('admin.tv.recordings.plannedSummary', {
                when: dayAndTime(t, nextPlanned.start, now, locale),
                channel: nextPlanned.channelName,
              }),
          )}
        >
          {table(t('admin.tv.recordings.planned'), planned, t('admin.tv.recordings.plannedEmpty'))}
        </BandPanel>
        <BandPanel
          title={t('admin.tv.recordings.problems')}
          collapsible
          meta={head(
            problems.length,
            lastProblem &&
              t('admin.tv.recordings.problemsSummary', {
                channel: lastProblem.channelName,
                when: dayAndTime(t, lastProblem.start, now, locale),
                state: stateWord(lastProblem),
              }),
          )}
        >
          {table(
            t('admin.tv.recordings.problems'),
            problems,
            t('admin.tv.recordings.problemsEmpty'),
          )}
        </BandPanel>
      </>
    );
  }
  return (
    <section className={styles.situation} aria-labelledby="rec-situation">
      <SectionHeader
        id="rec-situation"
        title={t('admin.tv.recordings.situation')}
        description={t('admin.tv.recordings.situationHelp')}
      />
      {body}
    </section>
  );
}
