import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { formatBytes } from '@/lib/format';
import { FactList, Icon, Notice, Skeleton, Text, VisuallyHidden } from '@/ui';
import { afterRender, AriaButton, BandPanel, CheckboxGroup, FormDialog, PathList } from '@/ui/aria';
import { useInstance } from '../../system/useHealth';
import {
  liveAdminKeys,
  liveStorageCandidatesQuery,
  liveStorageQuery,
  setLiveStorage,
  validateLiveStorage,
} from './queries';
import {
  canChoose,
  checkDetail,
  checkResult,
  checkTitle,
  fixTexts,
  fsText,
  ramDiskFit,
  recheckAfter,
  renewalReason,
  storageProblem,
} from './storageFormat';
import type {
  LiveStorageCandidate,
  LiveStorageCheck,
  LiveStorageLocation,
  LiveStorageRenewal,
  LiveStorageRole,
} from './types';
import styles from './Live.module.css';

const STEPS = ['folder', 'checks', 'contents', 'confirm'] as const;
type Step = (typeof STEPS)[number];

interface MoveStorageDialogProps {
  /** «Timeshift» (stage 4) or, since stage 5, «Aufnahmen»; Timeshift without it. */
  role?: LiveStorageRole;
  /** The location in use; none while its set-up failed (or, for recordings, none was chosen). */
  location: LiveStorageLocation | undefined;
  /** The own cap of LA-15 in bytes; 0 = the factory cap, which the server computes anew. */
  ownCapBytes: number;
  onClose: () => void;
  onMessage: (text: string) => void;
}

/**
 * «Speicherort wechseln» (LA-16, 15 section 3.16) in four steps: the folder out of the writable
 * mounted ones (no free typing, rule 4), its checks, what happens to the running buffers, and the
 * confirmation. Choosing a folder checks it at once; a failed check locks «Weiter» and opens what
 * to do. The server decides every check and runs them again before it moves anything.
 * While the location in use is missing, its own folder is offered too, «Hier neu einrichten», with
 * a title and steps of its own. A folder the server cannot prove to be the one of before (or that
 * carries the marker of another location, `renewal`) may be the disk below a missing drive: the
 * dialog says why and asks for an explicit confirmation, which goes along with the move.
 */
export function MoveStorageDialog({
  role = 'timeshift',
  location,
  ownCapBytes,
  onClose,
  onMessage,
}: MoveStorageDialogProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const queryClient = useQueryClient();
  const { sandbox } = useInstance();
  const heading = useRef<HTMLHeadingElement>(null);
  const [step, setStep] = useState<Step>('folder');
  const [folder, setFolder] = useState<LiveStorageCandidate | null>(null);
  // The confirmation the administrator ticked; it holds only for the folder as the check saw it.
  const [confirmed, setConfirmed] = useState<string | null>(null);
  const [showUnconfirmed, setShowUnconfirmed] = useState(false);
  // Free space changes: every opening of the dialog reads the folders anew.
  const listed = useQuery({ ...liveStorageCandidatesQuery(role), staleTime: 0, gcTime: 0 });
  const recordings = role === 'recordings';
  // The server marks the folder of «Timeshift» as `current`; for «Aufnahmen» the folder in use is
  // the one of its location (stage 5).
  const candidates = {
    ...listed,
    data: recordings
      ? listed.data?.map((entry) => ({ ...entry, current: entry.path === location?.path }))
      : listed.data,
  };
  // The chosen folder is the missing one in use: it is set up again, nothing moves.
  const renew = folder?.current === true;
  const validate = useMutation({
    mutationFn: (folderPath: string) => validateLiveStorage(folderPath, role),
  });
  const renewal = validate.isPending ? undefined : validate.data?.renewal;
  const move = useMutation({
    mutationFn: (target: { path: string; confirmation?: string }) =>
      setLiveStorage({ ...target, role }),
    onSuccess: async (moved) => {
      // The location in use of the role is the new one; an earlier location «Aufnahmen» shows as
      // `read_only` with the next answer.
      queryClient.setQueryData(
        liveStorageQuery.queryKey,
        (was) =>
          was && {
            ...was,
            locations: [
              ...was.locations.filter(
                (entry) => entry.role !== moved.role || entry.status === 'read_only',
              ),
              moved,
            ],
          },
      );
      onMessage(
        t(
          renew
            ? recordings
              ? 'admin.live.storage.move.recordings.renewDone'
              : 'admin.live.storage.move.renew.done'
            : recordings
              ? 'admin.live.storage.move.recordings.done'
              : 'admin.live.storage.move.done',
          { path: moved.path },
        ),
      );
      onClose();
      // The factory cap is another one now, and the health of the overview.
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.all });
    },
  });

  /** The heading of the step takes the focus; the list of step 1 focuses its first row itself. */
  const go = (next: Step) => {
    move.reset();
    setStep(next);
    if (next !== 'folder') void afterRender().then(() => heading.current?.focus());
  };
  const check = (path: string) => {
    setConfirmed(null);
    setShowUnconfirmed(false);
    validate.mutate(path);
  };
  const choose = (path: string) => {
    const chosen = candidates.data?.find((entry) => entry.path === path);
    if (!chosen || !canChoose(chosen, location)) return;
    setFolder(chosen);
    check(chosen.path);
    go('checks');
  };
  const position = STEPS.indexOf(step);
  const path = folder?.path ?? '';
  const passed = validate.data?.ok === true && !validate.isPending;
  const isConfirmed = renewal !== undefined && confirmed === renewal.confirmation;
  const submit = () => {
    if (renewal && !isConfirmed) {
      setShowUnconfirmed(true);
      return;
    }
    move.mutate(renewal ? { path, confirmation: renewal.confirmation } : { path });
  };
  const stepName = (entry: Step) =>
    recordings && entry === 'contents'
      ? t(
          renew
            ? 'admin.live.storage.move.recordings.renewContentsStep'
            : 'admin.live.storage.move.recordings.contentsStep',
        )
      : t(
          renew
            ? `admin.live.storage.move.renew.steps.${entry}`
            : `admin.live.storage.move.steps.${entry}`,
        );

  // «Hier neu einrichten» never takes the first focus (review 13): it comes after the other
  // folders, and when it is the only one, the heading of the step has the focus instead.
  const folders = candidates.data && [
    ...candidates.data.filter((entry) => !(entry.current && canChoose(entry, location))),
    ...candidates.data.filter((entry) => entry.current && canChoose(entry, location)),
  ];
  const first = folders?.[0];
  const renewFirst = first !== undefined && first.current && canChoose(first, location);
  useEffect(() => {
    if (step === 'folder' && renewFirst) void afterRender().then(() => heading.current?.focus());
  }, [step, renewFirst]);

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        // A move on its way finishes first: it may already have happened on the server.
        if (!open && !move.isPending) onClose();
      }}
      title={t(
        renew
          ? recordings
            ? 'admin.live.storage.move.recordings.renewTitle'
            : 'admin.live.storage.move.renew.title'
          : recordings
            ? location
              ? 'admin.live.storage.move.recordings.title'
              : 'admin.live.storage.move.recordings.titleFirst'
            : 'admin.live.storage.move.title',
      )}
      initialFocus='[role="option"]'
    >
      <div className={styles.wizard}>
        <ol className={styles.stepper} aria-label={t('admin.live.storage.move.stepsLabel')}>
          {STEPS.map((entry, index) => (
            <li
              key={entry}
              className={styles.stepperItem}
              aria-current={entry === step ? 'step' : undefined}
            >
              <span className={styles.stepMark} aria-hidden="true">
                {index < position ? <Icon name="check" size="sm" /> : index + 1}
              </span>
              {stepName(entry)}
            </li>
          ))}
        </ol>
        <h3 ref={heading} tabIndex={-1} className={styles.stepTitle}>
          {t('admin.live.storage.move.heading', {
            n: position + 1,
            total: STEPS.length,
            step: stepName(step),
          })}
        </h3>

        {step === 'folder' && (
          <>
            {sandbox && (
              <Notice live={false} title={t('admin.live.storage.move.sandboxTitle')}>
                {t(
                  recordings
                    ? 'admin.live.storage.move.recordings.sandbox'
                    : 'admin.live.storage.move.sandbox',
                )}
              </Notice>
            )}
            <Text variant="caption" tone="secondary">
              {t(
                recordings
                  ? 'admin.live.storage.move.recordings.folderHelp'
                  : 'admin.live.storage.move.folderHelp',
              )}
            </Text>
            {listed.error ? (
              <Notice
                tone="danger"
                title={storageProblem(t, listed.error)}
                actions={
                  <AriaButton icon="refresh" onPress={() => void listed.refetch()}>
                    {t('common.retry')}
                  </AriaButton>
                }
              />
            ) : !folders ? (
              <Skeleton shape="block" />
            ) : (
              <>
                <PathList
                  label={t(
                    recordings
                      ? 'admin.live.storage.move.recordings.folders'
                      : 'admin.live.storage.move.folders',
                  )}
                  items={folders.map((entry) => ({
                    id: entry.path,
                    name: entry.path,
                    note: [
                      ...(entry.current
                        ? [
                            t(
                              canChoose(entry, location)
                                ? 'admin.live.storage.move.renew.label'
                                : 'admin.live.storage.move.current',
                            ),
                          ]
                        : []),
                      // A folder that does not answer has neither a known type nor free space.
                      ...(entry.notResponding
                        ? [t('admin.live.storage.move.notRespondingNote')]
                        : [fsText(t, entry.fsType)]),
                      // A missing folder has no volume to read: no «0 Byte frei».
                      ...(entry.notResponding ||
                      (entry.freeBytes === 0 && entry.totalBytes === undefined)
                        ? []
                        : [
                            t('admin.live.storage.move.freeOn', {
                              free: formatBytes(entry.freeBytes, locale),
                            }),
                          ]),
                    ].join(t('format.separator')),
                    closed: !canChoose(entry, location),
                  }))}
                  onAction={choose}
                  emptyText={t('admin.live.storage.move.empty')}
                  autoFocus={!renewFirst}
                />
                {!sandbox && !folders.some((entry) => canChoose(entry, location)) && (
                  <Notice live={false}>{t('admin.live.storage.move.onlyCurrent')}</Notice>
                )}
              </>
            )}
          </>
        )}

        {step === 'checks' && (
          <>
            <Text variant="caption">
              <span className={styles.path}>{path}</span>
            </Text>
            {/* Always there while the step shows, so the result is announced. */}
            <p role="status" className={styles.checkSummary}>
              {validate.isPending
                ? t('admin.live.storage.move.checking')
                : validate.data && (
                    <Summary checks={validate.data.checks} confirm={renewal !== undefined} />
                  )}
            </p>
            {!validate.isPending && validate.data && (
              <CheckResults
                checks={validate.data.checks}
                folder={folder}
                renew={renew}
                renewal={renewal}
                ownCapBytes={ownCapBytes}
                recordings={recordings}
                locale={locale}
              />
            )}
            {renewal && <RenewalNotice renewal={renewal} />}
            {validate.error && <Notice tone="danger" title={storageProblem(t, validate.error)} />}
            {!validate.isPending && (!passed || renewal) && (
              <span>
                <AriaButton
                  variant="secondary"
                  size="sm"
                  icon="refresh"
                  onPress={() => {
                    check(path);
                    // The button goes while the checks run.
                    void afterRender().then(() => heading.current?.focus());
                  }}
                >
                  {t('admin.live.storage.move.again')}
                </AriaButton>
              </span>
            )}
          </>
        )}

        {step === 'contents' && renew && (
          <>
            <Text variant="caption">
              {t(
                recordings
                  ? 'admin.live.storage.move.recordings.renewContents'
                  : 'admin.live.storage.move.renew.contents',
              )}
            </Text>
            <Text variant="caption">
              <span className={styles.path}>{path}</span>
            </Text>
          </>
        )}

        {step === 'contents' && !renew && recordings && (
          <>
            <Text variant="caption">
              {t(
                location
                  ? 'admin.live.storage.move.recordings.contents'
                  : 'admin.live.storage.move.recordings.contentsFirst',
              )}
            </Text>
            {location && (
              <FactList
                facts={[
                  [
                    t('admin.live.storage.move.old'),
                    <span key="old" className={styles.path}>
                      {location.path}
                    </span>,
                  ],
                  [
                    t('admin.live.storage.move.new'),
                    <span key="new" className={styles.path}>
                      {path}
                    </span>,
                  ],
                  [
                    t('admin.live.storage.move.recordings.stays'),
                    formatBytes(location.usedBytes, locale),
                  ],
                ]}
              />
            )}
          </>
        )}

        {step === 'contents' && !renew && !recordings && (
          <>
            <Text variant="caption">{t('admin.live.storage.move.contents')}</Text>
            <Text variant="caption" tone="secondary">
              {t('admin.live.storage.move.capAgain')}
            </Text>
            <FactList
              facts={[
                [
                  t('admin.live.storage.move.old'),
                  <span key="old" className={styles.path}>
                    {location?.path || '–'}
                  </span>,
                ],
                [
                  t('admin.live.storage.move.new'),
                  <span key="new" className={styles.path}>
                    {path}
                  </span>,
                ],
                [
                  t('admin.live.storage.location.buffers'),
                  new Intl.NumberFormat(locale).format(location?.buffers ?? 0),
                ],
              ]}
            />
          </>
        )}

        {step === 'confirm' && (
          <>
            <Text variant="caption">
              {t(
                renew
                  ? recordings
                    ? 'admin.live.storage.move.recordings.renewConfirm'
                    : 'admin.live.storage.move.renew.confirm'
                  : recordings
                    ? 'admin.live.storage.move.recordings.confirm'
                    : 'admin.live.storage.move.confirm',
              )}
            </Text>
            <Text variant="caption">
              <span className={styles.path}>{path}</span>
            </Text>
            {renewal && (
              <>
                <Notice
                  tone="warning"
                  live={false}
                  title={t(`admin.live.storage.move.renewal.${warningOf(renewal)}Title`)}
                >
                  {t(`admin.live.storage.move.renewal.${warningOf(renewal)}`)}
                </Notice>
                <CheckboxGroup
                  label={t('admin.live.storage.move.renewal.confirmLabel')}
                  value={isConfirmed ? ['confirmed'] : []}
                  onChange={(value) => {
                    setConfirmed(value.includes('confirmed') ? renewal.confirmation : null);
                    if (value.includes('confirmed')) setShowUnconfirmed(false);
                  }}
                  isInvalid={showUnconfirmed && !isConfirmed}
                  isDisabled={move.isPending}
                  options={[
                    { value: 'confirmed', label: t('admin.live.storage.move.renewal.confirm') },
                  ]}
                />
                {showUnconfirmed && !isConfirmed && (
                  <Notice tone="danger">{t('admin.live.storage.move.renewal.required')}</Notice>
                )}
              </>
            )}
            {move.error && (
              <Notice
                tone="danger"
                title={storageProblem(t, move.error)}
                actions={
                  recheckAfter(move.error) ? (
                    <AriaButton
                      variant="secondary"
                      size="sm"
                      icon="refresh"
                      onPress={() => {
                        check(path);
                        go('checks');
                      }}
                    >
                      {t('admin.live.storage.move.again')}
                    </AriaButton>
                  ) : undefined
                }
              />
            )}
          </>
        )}

        <span className={styles.footer}>
          <AriaButton variant="ghost" isDisabled={move.isPending} onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          {step !== 'folder' && (
            <span className={styles.actions}>
              <AriaButton
                variant="secondary"
                isDisabled={move.isPending}
                onPress={() => go(STEPS[position - 1] ?? 'folder')}
              >
                {t('common.back')}
              </AriaButton>
              {step === 'confirm' ? (
                <AriaButton variant="primary" isPending={move.isPending} onPress={submit}>
                  {move.isPending
                    ? t(
                        renew
                          ? 'admin.live.storage.move.renew.submitting'
                          : 'admin.live.storage.move.submitting',
                      )
                    : t(
                        renew
                          ? 'admin.live.storage.move.renew.submit'
                          : 'admin.live.storage.move.submit',
                      )}
                </AriaButton>
              ) : (
                <AriaButton
                  variant="primary"
                  isDisabled={step === 'checks' && !passed}
                  onPress={() => go(STEPS[position + 1] ?? 'confirm')}
                >
                  {t('admin.live.storage.move.next')}
                </AriaButton>
              )}
            </span>
          )}
        </span>
      </div>
    </FormDialog>
  );
}

/** «Alle Prüfungen bestanden.», how many failed, or that the folder waits for a confirmation. */
function Summary({ checks, confirm }: { checks: readonly LiveStorageCheck[]; confirm: boolean }) {
  const { t, i18n } = useTranslation();
  const failed = checks.filter((check) => checkResult(check) === 'failed').length;
  if (failed > 0)
    return t('admin.live.storage.move.failed', {
      count: failed,
      number: new Intl.NumberFormat(intlLocale(i18n.language)).format(failed),
    });
  if (confirm) return t('admin.live.storage.move.needsConfirmation');
  return checks.some((check) => check.warning)
    ? t('admin.live.storage.move.passedWithHint')
    : t('admin.live.storage.move.allPassed');
}

/**
 * The way that is right instead of a confirmation: mount a missing drive first, or leave the folder
 * of another server alone.
 */
const warningOf = (renewal: LiveStorageRenewal) =>
  renewal.reason === 'other_marker' ? ('markerWarn' as const) : ('warn' as const);

/**
 * Why the folder needs a confirmation (`renewal`): the reason, the file systems now and at the
 * set-up, and «Laufwerk fehlt? Zuerst einhängen, nicht neu einrichten.» (for the marker of another
 * location: whether another server still uses it).
 */
function RenewalNotice({ renewal }: { renewal: LiveStorageRenewal }) {
  const { t } = useTranslation();
  const warning = warningOf(renewal);
  const facts: [string, string][] = [
    ...(renewal.fsType
      ? [[t('admin.live.storage.move.renewal.now'), fsText(t, renewal.fsType)] as [string, string]]
      : []),
    ...(renewal.previousFsType
      ? [
          [t('admin.live.storage.move.renewal.before'), fsText(t, renewal.previousFsType)] as [
            string,
            string,
          ],
        ]
      : []),
  ];
  return (
    <Notice
      tone="warning"
      live={false}
      title={t(
        renewal.reason === 'other_marker'
          ? 'admin.live.storage.move.renewal.titleMarker'
          : 'admin.live.storage.move.renewal.titleDrive',
      )}
    >
      <div className={styles.stack}>
        <span>{renewalReason(t, renewal)}</span>
        {facts.length > 0 && <FactList facts={facts} />}
        <span>
          <strong>{t(`admin.live.storage.move.renewal.${warning}Title`)}</strong>{' '}
          {t(`admin.live.storage.move.renewal.${warning}`)}
        </span>
      </div>
    </Notice>
  );
}

/** The result of the row a renewal puts in doubt: passed, but not proven («Nicht beweisbar»). */
const DOUBT = 'doubt' as const;

/** The check a renewal puts in doubt: the marker of another location, else the mounted drive. */
const doubtful = (renewal: LiveStorageRenewal) =>
  renewal.reason === 'other_marker' ? 'not_same' : 'mounted';

const RESULT_ICON = {
  ok: 'check',
  warning: 'warning',
  doubt: 'warning',
  failed: 'close',
  skipped: 'info',
} as const;

/**
 * The checks with ✓, ✗, a note or «nicht geprüft», each with its sentence (15 3.16); what to do
 * about the failed ones in a fold that opens itself.
 */
function CheckResults({
  checks,
  folder,
  renew,
  renewal,
  ownCapBytes,
  recordings,
  locale,
}: {
  checks: readonly LiveStorageCheck[];
  folder: LiveStorageCandidate | null;
  renew: boolean;
  renewal: LiveStorageRenewal | undefined;
  ownCapBytes: number;
  /** The checks of a folder for «Aufnahmen» (stage 5): no buffers, other notes. */
  recordings: boolean;
  locale: string;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(true);
  const fixes = fixTexts(t, checks);
  // «Möglich, aber …» only for a folder that can be chosen.
  const hints =
    fixes.length > 0
      ? []
      : checks.filter((check) => check.ok && check.warning).map((check) => check.code);
  const space = checks.find((check) => check.name === 'space');
  const free = space?.freeBytes ?? folder?.freeBytes ?? 0;
  const ram = ramDiskFit({ freeBytes: free, reserveBytes: space?.reserveBytes ?? 0 }, ownCapBytes);
  return (
    <>
      <ul className={styles.checks} aria-label={t('admin.live.storage.move.steps.checks')}>
        {checks.map((check) => {
          // A renewal is what the checks cannot prove (review M2): the drive, or whose the marker
          // is; that row says so instead of a plain ✓.
          const doubt = renewal && check.ok && check.name === doubtful(renewal);
          const result: keyof typeof RESULT_ICON = doubt ? DOUBT : checkResult(check);
          const detail = doubt
            ? t(
                renewal.reason === 'other_marker'
                  ? 'admin.live.storage.move.renewal.rowMarker'
                  : 'admin.live.storage.move.renewal.rowDrive',
              )
            : checkDetail(t, check, locale);
          return (
            <li
              key={check.name}
              className={styles.check}
              data-result={result === 'doubt' ? 'warning' : result}
            >
              <Icon name={RESULT_ICON[result]} size="sm" />
              <span className={styles.checkText}>
                <span>
                  <VisuallyHidden>{t(`admin.live.storage.move.result.${result}`)} </VisuallyHidden>
                  {renew && check.name === 'not_same' && check.ok
                    ? t('admin.live.storage.move.renew.check')
                    : checkTitle(t, check.name)}
                </span>
                {detail && <span className={styles.detail}>{detail}</span>}
              </span>
            </li>
          );
        })}
      </ul>
      {fixes.length > 0 && (
        <BandPanel
          collapsible
          isExpanded={open}
          onExpandedChange={setOpen}
          icon="warning"
          title={t('admin.live.storage.move.whyTitle')}
        >
          <div className={styles.stack}>
            {fixes.map((text) => (
              <Text variant="caption" key={text}>
                {text}
              </Text>
            ))}
          </div>
        </BandPanel>
      )}
      {hints.includes('tmpfs') && recordings && (
        <Notice tone="warning" live={false} title={t('admin.live.storage.move.tmpfsTitle')}>
          {t('admin.live.storage.move.recordings.tmpfs')}
        </Notice>
      )}
      {hints.includes('timeshift') && (
        <Notice
          tone="warning"
          live={false}
          title={t('admin.live.storage.move.recordings.sameTitle')}
        >
          {t('admin.live.storage.move.recordings.same')}
        </Notice>
      )}
      {hints.includes('tmpfs') && !recordings && (
        <Notice tone="warning" live={false} title={t('admin.live.storage.move.tmpfsTitle')}>
          {t('admin.live.storage.move.tmpfs', {
            size: formatBytes(folder?.totalBytes ?? free, locale),
            room: formatBytes(ram.room, locale),
            cap: formatBytes(ram.cap, locale),
            minutes: new Intl.NumberFormat(locale).format(ram.minutes),
          })}
        </Notice>
      )}
      {hints.includes('network') && (
        <Notice tone="warning" live={false} title={t('admin.live.storage.move.networkTitle')}>
          {t('admin.live.storage.move.network')}
        </Notice>
      )}
    </>
  );
}
