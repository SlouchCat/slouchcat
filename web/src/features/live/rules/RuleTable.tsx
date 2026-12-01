import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import { Button, Chip, FactList, Notice, Skeleton, StatusDot, type StatusDotState } from '@/ui';
import { DataTable, type DataColumn } from '@/ui/aria';
import { clockOf } from '../time';
import { coreRange, fullTitle, shortDate } from '../recordings/format';
import { retentionLabel } from '../recordings/retention';
import recordingStyles from '../recordings/Recordings.module.css';
import { ruleQuery, type LiveRule, type LiveRuleKind } from './api';
import {
  keepText,
  recurringTime,
  ruleChannel,
  ruleCounts,
  ruleKindWord,
  seriesFilters,
  skipReason,
} from './format';
import styles from './Rules.module.css';

// The rules as a table (concept 28, 14 sections 3.11, 3.14): LS-11 «Serien» («Testserie Beta ·
// alle Sender · behalte 10 · 1 Termin geplant · 6 Aufnahmen», the filters, «Folgen nicht
// erkennbar») and «Wiederkehrend» («Abendnachrichten · Sender 7 · Mo–Fr ab 19:30, 25 Min. ·
// behalte 5 · nächster Termin»), LS-14 read only. A row folds out (Enter on its name) to the
// next appointments (at most 50, then «Weitere Termine folgen»), the skipped airings with their
// reason and «Gedächtnis leeren».
// Without `actions` the table only reads (LS-14: no «Ändern», no «Beenden», E-28-43 (B)).

export interface RuleActions {
  onEdit: (rule: LiveRule) => void;
  onEnd: (rule: LiveRule) => void;
  onClear: (rule: LiveRule) => void;
}

/** The state of a rule: «Ruht», «Sender gelöscht» or its next appointment. */
function RuleState({ rule }: { rule: LiveRule }) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  let dot: StatusDotState = 'success';
  let text: string;
  if (rule.state === 'suspended') {
    dot = 'warning';
    text = t('live.rules.state.suspended');
  } else if (rule.state === 'channel_gone') {
    dot = 'danger';
    text = t('live.rules.state.channel_gone');
  } else if (rule.next) {
    text = t('live.rules.next', {
      when: `${shortDate(rule.next.start, language)}, ${clockOf(rule.next.start, language)}`,
    });
  } else {
    dot = 'pending';
    text = t('live.rules.noNext');
  }
  return (
    <span className={recordingStyles.stateCell}>
      <StatusDot state={dot} />
      {text}
    </span>
  );
}

/** What a rule records, in words: the filters and «behalte N» or the weekdays and the time. */
function RuleSummary({ rule }: { rule: LiveRule }) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const parts =
    rule.kind === 'series'
      ? [...seriesFilters(t, rule, language), keepText(t, rule.keepLast)]
      : [recurringTime(t, rule, language), keepText(t, rule.keepLast)];
  return (
    <span className={styles.cell}>
      <span>{parts.join(' · ')}</span>
      {rule.kind === 'series' && !rule.episodesDetectable && (
        <span className={styles.muted}>{t('live.rules.episodesUnknown')}</span>
      )}
    </span>
  );
}

/** The fold-out of a rule: its settings, next appointments and skipped airings. */
function RuleDetails({
  rule,
  profileId,
  onClear,
}: {
  rule: LiveRule;
  profileId?: number;
  onClear?: (rule: LiveRule) => void;
}) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const details = useQuery(ruleQuery(rule.id, profileId));
  const full = details.data ?? rule;
  const upcoming = full.upcoming ?? [];
  const skipped = full.skipped ?? [];
  const facts: [string, string][] = [
    [
      t('live.rules.padding'),
      t('live.recordings.scheduled.padding', { pre: full.preMinutes, post: full.postMinutes }),
    ],
    [t('live.recordings.retention.label'), retentionLabel(t, full.retentionDays ?? 0)],
    [t('live.rules.keep.label'), keepText(t, full.keepLast)],
  ];
  return (
    <div className={styles.foldout}>
      <FactList facts={facts} />
      {details.isPending && <Skeleton shape="block" />}
      {details.isError && <Notice tone="danger" title={problemMessage(t, details.error)} />}
      {details.isSuccess && (
        <>
          <section className={styles.details} aria-label={t('live.rules.upcomingTitle')}>
            <h3 className={styles.detailsTitle}>{t('live.rules.upcomingTitle')}</h3>
            {upcoming.length === 0 ? (
              <p className={styles.muted}>{t('live.rules.noUpcoming')}</p>
            ) : (
              <ul className={styles.detailsList}>
                {upcoming.map((row) => (
                  <li key={row.id}>
                    {[
                      `${shortDate(row.start, language)}, ${coreRange(t, row, language)}`,
                      row.channelName,
                      fullTitle(t, row),
                    ].join(' · ')}
                  </li>
                ))}
              </ul>
            )}
            {full.limitReached && <p className={styles.muted}>{t('live.rules.limitReached')}</p>}
          </section>
          {/* The primary profile does not see what the rule of another profile skips (07 4.3). */}
          {rule.kind === 'series' && !full.ownedByOtherProfile && (
            <section className={styles.details} aria-label={t('live.rules.skippedTitle')}>
              <h3 className={styles.detailsTitle}>{t('live.rules.skippedTitle')}</h3>
              {skipped.length === 0 ? (
                <p className={styles.muted}>{t('live.rules.noSkipped')}</p>
              ) : (
                <ul className={styles.detailsList}>
                  {skipped.map((item) => {
                    const reason = skipReason(t, item.reason);
                    const what = [
                      `${shortDate(item.programme.start, language)}, ${clockOf(item.programme.start, language)}`,
                      item.channelName,
                      ...(item.episode?.label ? [item.episode.label] : []),
                    ].join(' · ');
                    return (
                      <li key={`${item.programme.ref}-${item.reason}`}>
                        {reason ? t('live.rules.skippedLine', { what, reason }) : what}
                      </li>
                    );
                  })}
                </ul>
              )}
            </section>
          )}
          {onClear && full.actions.clearEpisodes && (
            <div className={styles.memory}>
              <Button
                variant="secondary"
                size="sm"
                icon="refresh"
                aria-label={t('live.rules.episodes.label', { title: rule.name })}
                onPress={() => onClear(full)}
              >
                {t('live.rules.episodes.action')}
              </Button>
              <p className={styles.hint}>{t('live.rules.episodes.hint')}</p>
            </div>
          )}
        </>
      )}
    </div>
  );
}

export function RuleTable({
  rules,
  caption,
  kind,
  profileId,
  actions,
}: {
  rules: readonly LiveRule[];
  caption: string;
  /** One kind; without it the table mixes both and has a column «Art» (LS-14). */
  kind?: LiveRuleKind;
  /** The profile whose rules the primary profile reads (LS-14). */
  profileId?: number;
  actions?: RuleActions;
}) {
  const { t } = useTranslation();
  const columns: DataColumn<LiveRule>[] = [
    {
      key: 'name',
      header: kind === 'recurring' ? t('live.rules.name') : t('live.rules.title'),
      rowHeader: true,
      cell: (rule) => rule.name,
    },
    ...(kind === undefined
      ? [
          {
            key: 'kind',
            header: t('live.recordings.scheduled.kind'),
            cell: (rule: LiveRule) => <Chip tone="info">{ruleKindWord(t, rule.kind)}</Chip>,
          },
        ]
      : []),
    {
      key: 'channel',
      header: t('live.recordings.scheduled.channel'),
      cell: (rule) => ruleChannel(t, rule),
    },
    {
      key: 'rule',
      header: kind === 'recurring' ? t('live.rules.when') : t('live.rules.filters'),
      cell: (rule) => <RuleSummary rule={rule} />,
    },
    {
      key: 'counts',
      header: t('live.rules.counts'),
      cell: (rule) => ruleCounts(t, rule),
    },
    {
      key: 'state',
      header: t('live.recordings.scheduled.state'),
      cell: (rule) => <RuleState rule={rule} />,
    },
    ...(actions
      ? [
          {
            key: 'actions',
            header: t('live.recordings.scheduled.actions'),
            hideHeader: true,
            align: 'end' as const,
            cell: (rule: LiveRule) => (
              <span className={recordingStyles.rowActions}>
                {rule.actions.edit && (
                  <Button
                    variant="secondary"
                    size="sm"
                    icon="pen"
                    aria-label={t('live.rules.editLabel', { title: rule.name })}
                    onPress={() => actions.onEdit(rule)}
                  >
                    {t('live.recordings.scheduled.edit')}
                  </Button>
                )}
                {rule.actions.delete && (
                  <Button
                    variant="ghost"
                    size="sm"
                    icon="close"
                    aria-label={t('live.rules.endLabel', { title: rule.name })}
                    onPress={() => actions.onEnd(rule)}
                  >
                    {t('live.rules.endAction')}
                  </Button>
                )}
              </span>
            ),
          },
        ]
      : []),
  ];
  return (
    <DataTable
      caption={caption}
      columns={columns}
      rows={rules}
      rowKey={(rule) => rule.id}
      expand={{
        render: (rule) => (
          <RuleDetails rule={rule} profileId={profileId} onClear={actions?.onClear} />
        ),
      }}
    />
  );
}
