import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { intlLocale } from '@/i18n';
import { formatBytes } from '@/lib/format';
import { FactList, Icon, Notice, Skeleton, Text, VisuallyHidden } from '@/ui';
import { afterRender, AriaButton, BandPanel, FormDialog, PathList } from '@/ui/aria';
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
  failureTexts,
  fsText,
  minutesOn,
  storageProblem,
} from './storageFormat';
import type { LiveStorageCandidate, LiveStorageCheck, LiveStorageLocation } from './types';
import styles from './Live.module.css';

const STEPS = ['folder', 'checks', 'contents', 'confirm'] as const;
type Step = (typeof STEPS)[number];

interface MoveStorageDialogProps {
  /** The location in use; none while its set-up failed. */
  location: LiveStorageLocation | undefined;
  onClose: () => void;
  onMessage: (text: string) => void;
}

/**
 * «Speicherort wechseln» (LA-16, 15 section 3.16) in four steps: the folder out of the writable
 * mounted ones (no free typing, rule 4), its checks, what happens to the running buffers, and the
 * confirmation. Choosing a folder checks it at once; a failed check locks «Weiter» and opens the
 * explanation. The server decides every check and runs them again before it moves anything.
 * While the location in use is missing, its own folder is offered too: «Hier neu einrichten».
 */
export function MoveStorageDialog({ location, onClose, onMessage }: MoveStorageDialogProps) {
  const { t, i18n } = useTranslation();
  const locale = intlLocale(i18n.language);
  const queryClient = useQueryClient();
  const { sandbox } = useInstance();
  const heading = useRef<HTMLHeadingElement>(null);
  const [step, setStep] = useState<Step>('folder');
  const [folder, setFolder] = useState<LiveStorageCandidate | null>(null);
  // Free space changes: every opening of the dialog reads the folders anew.
  const candidates = useQuery({ ...liveStorageCandidatesQuery, staleTime: 0, gcTime: 0 });
  // The chosen folder is the missing one in use: it is set up again, nothing moves.
  const renew = folder?.current === true;
  const validate = useMutation({ mutationFn: validateLiveStorage });
  const move = useMutation({
    mutationFn: setLiveStorage,
    onSuccess: async (moved) => {
      queryClient.setQueryData(
        liveStorageQuery.queryKey,
        (was) =>
          was && {
            ...was,
            locations: [...was.locations.filter((entry) => entry.role !== moved.role), moved],
          },
      );
      onMessage(
        t(renew ? 'admin.live.storage.move.renew.done' : 'admin.live.storage.move.done', {
          path: moved.path,
        }),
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
  const choose = (path: string) => {
    const chosen = candidates.data?.find((entry) => entry.path === path);
    if (!chosen || !canChoose(chosen, location)) return;
    setFolder(chosen);
    validate.mutate(chosen.path);
    go('checks');
  };
  const position = STEPS.indexOf(step);
  const path = folder?.path ?? '';
  const passed = validate.data?.ok === true && !validate.isPending;

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.live.storage.move.title')}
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
              {t(`admin.live.storage.move.steps.${entry}`)}
            </li>
          ))}
        </ol>
        <h3 ref={heading} tabIndex={-1} className={styles.stepTitle}>
          {t('admin.live.storage.move.heading', {
            n: position + 1,
            total: STEPS.length,
            step: t(`admin.live.storage.move.steps.${step}`),
          })}
        </h3>

        {step === 'folder' && (
          <>
            {sandbox && (
              <Notice live={false} title={t('admin.live.storage.move.sandboxTitle')}>
                {t('admin.live.storage.move.sandbox')}
              </Notice>
            )}
            <Text variant="caption" tone="secondary">
              {t('admin.live.storage.move.folderHelp')}
            </Text>
            {candidates.error ? (
              <Notice
                tone="danger"
                title={storageProblem(t, candidates.error)}
                actions={
                  <AriaButton icon="refresh" onPress={() => void candidates.refetch()}>
                    {t('common.retry')}
                  </AriaButton>
                }
              />
            ) : !candidates.data ? (
              <Skeleton shape="block" />
            ) : (
              <>
                <PathList
                  label={t('admin.live.storage.move.folders')}
                  items={candidates.data.map((entry) => ({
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
                      fsText(t, entry.fsType),
                      // A missing folder has no volume to read: no «0 Byte frei».
                      ...(entry.freeBytes === 0 && entry.totalBytes === undefined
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
                  autoFocus
                />
                {!sandbox && !candidates.data.some((entry) => canChoose(entry, location)) && (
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
                : validate.data && <Summary checks={validate.data.checks} />}
            </p>
            {!validate.isPending && validate.data && (
              <CheckResults
                checks={validate.data.checks}
                folder={folder}
                renew={renew}
                locale={locale}
              />
            )}
            {validate.error && <Notice tone="danger" title={storageProblem(t, validate.error)} />}
            {!validate.isPending && !passed && (
              <span>
                <AriaButton
                  variant="secondary"
                  size="sm"
                  icon="refresh"
                  onPress={() => {
                    validate.mutate(path);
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
            <Text variant="caption">{t('admin.live.storage.move.renew.contents')}</Text>
            <Text variant="caption">
              <span className={styles.path}>{path}</span>
            </Text>
          </>
        )}

        {step === 'contents' && !renew && (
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
                renew ? 'admin.live.storage.move.renew.confirm' : 'admin.live.storage.move.confirm',
              )}
            </Text>
            <Text variant="caption">
              <span className={styles.path}>{path}</span>
            </Text>
            {move.error && <Notice tone="danger" title={storageProblem(t, move.error)} />}
          </>
        )}

        <span className={styles.footer}>
          <AriaButton variant="ghost" onPress={onClose}>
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
                <AriaButton
                  variant="primary"
                  isPending={move.isPending}
                  onPress={() => move.mutate(path)}
                >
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

/** «Alle Prüfungen bestanden.» or how many failed. */
function Summary({ checks }: { checks: readonly LiveStorageCheck[] }) {
  const { t, i18n } = useTranslation();
  const failed = checks.filter((check) => checkResult(check) === 'failed').length;
  if (failed > 0)
    return t('admin.live.storage.move.failed', {
      count: failed,
      number: new Intl.NumberFormat(intlLocale(i18n.language)).format(failed),
    });
  return checks.some((check) => check.warning)
    ? t('admin.live.storage.move.passedWithHint')
    : t('admin.live.storage.move.allPassed');
}

const RESULT_ICON = {
  ok: 'check',
  warning: 'warning',
  failed: 'close',
  skipped: 'info',
} as const;

/** The checks with ✓, ✗, a note or «nicht geprüft»; the reasons of the failed ones in a fold that opens itself. */
function CheckResults({
  checks,
  folder,
  renew,
  locale,
}: {
  checks: readonly LiveStorageCheck[];
  folder: LiveStorageCandidate | null;
  renew: boolean;
  locale: string;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(true);
  const failures = failureTexts(t, checks);
  // «Möglich, aber …» only for a folder that can be chosen.
  const hints =
    failures.length > 0
      ? []
      : checks.filter((check) => check.ok && check.warning).map((check) => check.code);
  const capacity = folder?.totalBytes ?? folder?.freeBytes ?? 0;
  return (
    <>
      <ul className={styles.checks} aria-label={t('admin.live.storage.move.steps.checks')}>
        {checks.map((check) => {
          const result = checkResult(check);
          const detail = checkDetail(t, check, locale);
          return (
            <li key={check.name} className={styles.check} data-result={result}>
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
      {failures.length > 0 && (
        <BandPanel
          collapsible
          isExpanded={open}
          onExpandedChange={setOpen}
          icon="warning"
          title={t('admin.live.storage.move.whyTitle')}
        >
          <div className={styles.stack}>
            {failures.map((text) => (
              <Text variant="caption" key={text}>
                {text}
              </Text>
            ))}
            <Text variant="caption" tone="secondary">
              {t('admin.live.storage.move.whyNext')}
            </Text>
          </div>
        </BandPanel>
      )}
      {hints.includes('tmpfs') && (
        <Notice tone="warning" live={false} title={t('admin.live.storage.move.tmpfsTitle')}>
          {t('admin.live.storage.move.tmpfs', {
            size: formatBytes(capacity, locale),
            minutes: new Intl.NumberFormat(locale).format(minutesOn(capacity)),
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
