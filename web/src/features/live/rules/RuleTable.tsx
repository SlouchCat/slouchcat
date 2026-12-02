import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import { useWideScreen } from '@/lib/useWideScreen';
import { Button, FactList, Notice, Skeleton, StatusDot, type StatusDotState } from '@/ui';
import { DataCards, DataTable, type DataColumn } from '@/ui/aria';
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

// The rules as rows (concept 28, 14 sections 3.11, 3.14; mockup viewer-b-2.js, LS-11): the name
// and below it the rule in one line, LS-11 «Serien» «Testserie Beta» over «alle Sender · So ·
// 20:00–22:30 · behalte 10 · 1 Termin geplant · 6 Aufnahmen» (and «Folgen nicht erkennbar»),
// «Wiederkehrend» «Abendnachrichten» over «Sender 7 · Mo–Fr ab 19:30, 25 Min. · behalte 5 · …»;
// then the state with the next appointment and the buttons in the row. A row folds out (Enter on
// its name) to the next appointments (at most 50, then «Weitere Termine folgen»), the skipped
// airings with their reason and «Gedächtnis leeren». A phone shows the rows as cards (DataCards,
// 14 3.11 «Handy: Zeilen als Karten»), every button within 390 px. Without `actions` the rules
// only read (LS-14: no «Ändern», no «Beenden», E-28-43 (B)).

export interface RuleActions {
  onEdit: (rule: LiveRule) => void;
  onEnd: (rule: LiveRule) => void;
  onClear: (rule: LiveRule) => void;
}

/** The state of a rule that does not plan: «Ruht» or «Sender gelöscht», with its dot. */
function RuleState({ rule }: { rule: LiveRule }) {
  const { t } = useTranslation();
  if (rule.state === 'active') return null;
  const dot: StatusDotState = rule.state === 'suspended' ? 'warning' : 'danger';
  return (
    <span className={recordingStyles.stateCell}>
      <StatusDot state={dot} />
      {t(`live.rules.state.${rule.state}`)}
    </span>
  );
}

/**
 * A rule in its row (14 3.11): the name, and below it in one line the channel, what it records
 * (the filters, or the weekdays and the time), «behalte N» and for a series its numbers, for a
 * recurring rule its next appointment; on LS-14 the kind first. A rule that does not plan says so.
 */
function RuleLine({ rule, withKind }: { rule: LiveRule; withKind: boolean }) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const parts = [
    ...(withKind ? [ruleKindWord(t, rule.kind)] : []),
    ruleChannel(t, rule),
    ...(rule.kind === 'series'
      ? [...seriesFilters(t, rule, language), keepText(t, rule.keepLast), ruleCounts(t, rule)]
      : [
          recurringTime(t, rule, language),
          keepText(t, rule.keepLast),
          rule.next
            ? t('live.rules.next', {
                when: `${shortDate(rule.next.start, language)}, ${clockOf(rule.next.start, language)}`,
              })
            : t('live.rules.noNext'),
        ]),
  ];
  return (
    <span className={styles.ruleLine}>
      <span className={styles.ruleName}>{rule.name}</span>
      <span className={styles.muted}>{parts.join(' · ')}</span>
      {rule.kind === 'series' && !rule.episodesDetectable && (
        <span className={styles.muted}>{t('live.rules.episodesUnknown')}</span>
      )}
      <RuleState rule={rule} />
    </span>
  );
}

/** The level of the headings in a fold-out: below the page (LS-11) or below a profile (LS-14). */
type HeadingLevel = 2 | 4;

/** The fold-out of a rule: its settings, next appointments and skipped airings. */
function RuleDetails({
  rule,
  profileId,
  onClear,
  level,
}: {
  rule: LiveRule;
  profileId?: number;
  onClear?: (rule: LiveRule) => void;
  level: HeadingLevel;
}) {
  const Heading = `h${level}` as const;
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
            <Heading className={styles.detailsTitle}>{t('live.rules.upcomingTitle')}</Heading>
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
              <Heading className={styles.detailsTitle}>{t('live.rules.skippedTitle')}</Heading>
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
  headingLevel = 2,
}: {
  rules: readonly LiveRule[];
  caption: string;
  /** One kind; without it the rules of both kinds stand together and name their kind (LS-14). */
  kind?: LiveRuleKind;
  /** The profile whose rules the primary profile reads (LS-14). */
  profileId?: number;
  actions?: RuleActions;
  /** The headings of the fold-out: 2 below the page (LS-11), 4 below a profile (LS-14). */
  headingLevel?: HeadingLevel;
}) {
  const { t } = useTranslation();
  const wide = useWideScreen();
  const columns: DataColumn<LiveRule>[] = [
    {
      key: 'rule',
      header: kind === 'recurring' ? t('live.rules.name') : t('live.rules.title'),
      rowHeader: true,
      cell: (rule) => <RuleLine rule={rule} withKind={kind === undefined} />,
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
  // The open rules live here, not in the table or the cards: a rule stays open when the width
  // crosses 768 px and the page switches between them.
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  const onExpandedChange = (key: string, open: boolean) =>
    setExpanded((before) => {
      const next = new Set(before);
      if (open) next.add(key);
      else next.delete(key);
      return next;
    });
  const details = (rule: LiveRule) => (
    <RuleDetails
      rule={rule}
      profileId={profileId}
      onClear={actions?.onClear}
      level={headingLevel}
    />
  );
  return wide ? (
    // One table per tab (not one per day as «Termine»): the rule column takes the room the state
    // and the buttons leave, so a name does not wrap while there is room.
    <DataTable
      caption={caption}
      columns={columns}
      rows={rules}
      rowKey={(rule) => rule.id}
      expand={{ render: details, expandedKeys: expanded, onExpandedChange }}
    />
  ) : (
    <DataCards
      label={caption}
      columns={columns}
      rows={rules}
      rowKey={(rule) => rule.id}
      detail={details}
      detailLabel={t('live.recordings.details')}
      expandedKeys={expanded}
      onExpandedChange={onExpandedChange}
    />
  );
}
