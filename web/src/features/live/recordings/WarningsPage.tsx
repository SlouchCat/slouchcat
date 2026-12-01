import { useQuery } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { isApiError } from '@/api/client';
import { problemMessage } from '@/api/errors';
import { paths } from '@/app/paths';
import { intlLocale } from '@/i18n';
import { useDocumentTitle } from '@/lib/useDocumentTitle';
import {
  Notice,
  Skeleton,
  SpatialButton,
  SpatialButtonLink,
  SpatialGroup,
  SpatialPage,
  useSpatialHold,
} from '@/ui';
import { AriaButton, FormDialog, RadioGroup, StatusRegion, useStatusMessage } from '@/ui/aria';
import { LiveNotFound } from '../LiveNotFound';
import { LiveTabs } from '../LiveTabs';
import { clockOf } from '../time';
import {
  recordingQuery,
  recordingWarningsQuery,
  useUpdateRecording,
  type LiveRecordingBrief,
  type LiveWarning,
} from './api';
import {
  appointmentWhen,
  coreRange,
  fullTitle,
  NOTE_KINDS,
  shortDate,
  warningKind,
  warningText,
} from './format';
import { useManualDialog } from './planDialogs';
import { useDeleteDialog } from './useDeleteDialog';
import { noticeTone } from './WarningNotices';
import liveStyles from '../Live.module.css';
import styles from './Recordings.module.css';

const FIRST_KEY = 'live-tab-recordings';

/** A card of LS-12: one warning of one appointment (an overlap once for both). */
interface Card {
  key: string;
  row: LiveRecordingBrief;
  warning: LiveWarning;
  other?: LiveRecordingBrief;
}

/** The cards in the server's order (by start); the ambiguous match of 11 2.3 as a card of its own. */
function cardsOf(items: readonly { recording: LiveRecordingBrief; warnings: LiveWarning[] }[]) {
  const byId = new Map(items.map((item) => [item.recording.id, item.recording]));
  const seen = new Set<string>();
  const cards: Card[] = [];
  for (const { recording, warnings } of items) {
    for (const warning of warnings) {
      const other = warning.otherRecordingId ? byId.get(warning.otherRecordingId) : undefined;
      const key =
        warning.kind === 'overlap' && warning.otherRecordingId
          ? `overlap-${[recording.id, warning.otherRecordingId].sort().join('-')}`
          : `${warning.kind}-${recording.id}`;
      if (seen.has(key)) continue;
      seen.add(key);
      cards.push({ key, row: recording, warning, other });
    }
    const unclear =
      (recording.matchState === 'missing' || recording.matchState === 'ambiguous') &&
      !warnings.some((warning) => warning.kind === 'programme_gone');
    if (unclear) {
      cards.push({
        key: `programme_gone-${recording.id}`,
        row: recording,
        warning: { kind: 'programme_gone', severity: 'warning' },
      });
    }
  }
  return cards;
}

/**
 * LS-12 «Konflikte und Warnungen» (concept 28, 14 section 3.12; stage 5): everything that stands
 * in the way of an appointment, as cards framed by severity with the kind, the appointments
 * concerned, what follows in plain words and the actions: «Aufnahmen aufräumen» (LS-08 by size),
 * «Anderen Sender wählen» (LD-03), «Nicht aufnehmen» (LD-06), «Sendung wählen» for a programme that
 * cannot be found again for sure, «OK» to hide a note. There are no tuners and no limit per
 * provider, so there is no fight for a receiver; two recordings at the same time are no conflict.
 */
export function WarningsPage() {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  useDocumentTitle(t('live.recordings.warnings.title'));
  const warnings = useQuery(recordingWarningsQuery);
  const update = useUpdateRecording();
  const [message, say] = useStatusMessage();
  const remove = useDeleteDialog();
  const manual = useManualDialog();
  const [choosing, setChoosing] = useState<LiveRecordingBrief | null>(null);

  if (isApiError(warnings.error, 404)) return <LiveNotFound />;

  const cards = cardsOf(warnings.data?.items ?? []);
  const cancel = (row: LiveRecordingBrief) =>
    remove.ask({
      kind: 'appointment',
      id: row.id,
      title: row.title,
      when: appointmentWhen(row.start, language),
    });
  const acknowledge = (row: LiveRecordingBrief, kind: LiveWarning['kind']) =>
    update.mutate(
      { id: row.id, body: { acknowledge: [kind], rev: row.rev } },
      {
        onSuccess: () => say(t('live.recordings.warnings.hidden')),
        onError: (cause) => say(problemMessage(t, cause), 'danger'),
      },
    );

  const actions = ({ row, warning }: Card) => {
    const buttons = [];
    if (warning.kind === 'quota') {
      buttons.push(
        <SpatialButtonLink
          key="tidy"
          variant="secondary"
          size="sm"
          icon="trash"
          href={paths.liveRecordings({ sort: 'size' })}
        >
          {t('live.recordings.warnings.tidy')}
        </SpatialButtonLink>,
      );
    }
    if (warning.kind === 'channel_gone' && row.kind === 'manual' && row.actions.edit) {
      buttons.push(
        <SpatialButton
          key="channel"
          variant="secondary"
          size="sm"
          icon="pen"
          onPress={() => manual.change(row)}
        >
          {t('live.recordings.warnings.otherChannel')}
        </SpatialButton>,
      );
    }
    if (row.matchState === 'ambiguous' && warning.kind === 'programme_gone' && row.actions.edit) {
      buttons.push(
        <SpatialButton key="choose" variant="secondary" size="sm" onPress={() => setChoosing(row)}>
          {t('live.recordings.warnings.choose')}
        </SpatialButton>,
      );
    }
    if (NOTE_KINDS.includes(warning.kind)) {
      buttons.push(
        <SpatialButton
          key="ok"
          variant="secondary"
          size="sm"
          icon="check"
          isDisabled={update.isPending}
          onPress={() => acknowledge(row, warning.kind)}
        >
          {t('live.recordings.warnings.ok')}
        </SpatialButton>,
      );
    }
    if (
      row.actions.delete &&
      ['channel_gone', 'programme_gone', 'duplicate'].includes(warning.kind)
    ) {
      buttons.push(
        <SpatialButton
          key="cancel"
          variant="ghost"
          size="sm"
          icon="close"
          onPress={() => cancel(row)}
        >
          {t('live.recordings.delete.notRecord')}
        </SpatialButton>,
      );
    }
    return buttons.length > 0 ? (
      <SpatialGroup className={styles.actionRow} ordered>
        {buttons}
      </SpatialGroup>
    ) : undefined;
  };

  return (
    <SpatialPage defaultFocusKey={FIRST_KEY}>
      <main className={liveStyles.page} aria-busy={warnings.isPending || undefined}>
        <div className={liveStyles.head}>
          <LiveTabs current="recordings" />
          <div className={styles.titleRow}>
            <div className={liveStyles.titleLine}>
              <h1 className={liveStyles.title}>{t('live.recordings.warnings.title')}</h1>
              {cards.length > 0 && (
                <span className={liveStyles.count}>
                  {t('live.recordings.warnings.count', { count: cards.length })}
                </span>
              )}
            </div>
            <SpatialGroup className={styles.headActions}>
              <SpatialButtonLink variant="ghost" icon="back" href={paths.liveScheduled}>
                {t('live.recordings.scheduled.title')}
              </SpatialButtonLink>
            </SpatialGroup>
          </div>
        </div>
        <StatusRegion message={message} />
        {remove.status}
        {manual.status}
        {warnings.isPending && <Skeleton shape="block" />}
        {warnings.isError && (
          <Notice
            tone="danger"
            title={problemMessage(t, warnings.error)}
            actions={
              <SpatialGroup>
                <SpatialButton
                  variant="secondary"
                  icon="refresh"
                  onPress={() => void warnings.refetch()}
                >
                  {t('live.errors.retry')}
                </SpatialButton>
              </SpatialGroup>
            }
          />
        )}
        {warnings.isSuccess && cards.length === 0 && (
          <Notice
            tone="info"
            title={t('live.recordings.warnings.emptyTitle')}
            actions={
              <SpatialGroup>
                <SpatialButtonLink variant="secondary" href={paths.liveScheduled}>
                  {t('live.recordings.warnings.toScheduled')}
                </SpatialButtonLink>
              </SpatialGroup>
            }
          >
            {t('live.recordings.warnings.empty')}
          </Notice>
        )}
        {cards.length > 0 && (
          <p className={liveStyles.hint}>{t('live.recordings.warnings.intro')}</p>
        )}
        <ul className={styles.cardList}>
          {cards.map((card) => (
            <li key={card.key}>
              <Notice
                tone={noticeTone(card.warning.severity)}
                title={warningKind(t, card.warning.kind)}
                live={false}
                actions={actions(card)}
              >
                <p>
                  {card.row.matchState === 'ambiguous' && card.warning.kind === 'programme_gone'
                    ? t('live.recordings.warning.ambiguous', { title: card.row.title })
                    : warningText(t, card.warning, card.row, language, card.other)}
                </p>
                <ul className={styles.affected} aria-label={t('live.recordings.warnings.affected')}>
                  {[card.row, ...(card.other ? [card.other] : [])].map((row) => (
                    <li key={row.id}>
                      {[
                        fullTitle(t, row),
                        `${shortDate(row.start, language)}, ${coreRange(t, row, language)}`,
                        row.channelName,
                      ].join(' · ')}
                    </li>
                  ))}
                </ul>
              </Notice>
            </li>
          ))}
        </ul>
        {manual.dialog}
        {remove.dialog}
        {choosing && (
          <CandidateDialog
            row={choosing}
            onClose={() => setChoosing(null)}
            onDone={() => {
              setChoosing(null);
              say(t('live.recordings.warnings.chosen'));
            }}
          />
        )}
      </main>
    </SpatialPage>
  );
}

/** «Sendung wählen»: the programmes the server offers for an ambiguous match (11 2.3). */
function CandidateDialog({
  row,
  onClose,
  onDone,
}: {
  row: LiveRecordingBrief;
  onClose: () => void;
  onDone: () => void;
}) {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const detail = useQuery(recordingQuery(row.id));
  const update = useUpdateRecording();
  const [ref, setRef] = useState('');
  const [error, setError] = useState<string | null>(null);
  useSpatialHold(true);
  const candidates = detail.data?.candidates ?? [];
  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!ref || update.isPending) return;
    update.mutate(
      { id: row.id, body: { chooseCandidate: ref, rev: detail.data?.rev ?? row.rev } },
      { onSuccess: onDone, onError: (cause) => setError(problemMessage(t, cause)) },
    );
  };
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('live.recordings.warnings.chooseTitle')}
      description={row.title}
    >
      <form className={liveStyles.form} onSubmit={onSubmit}>
        {error && <Notice tone="danger" title={error} />}
        {detail.isPending && <Skeleton shape="block" />}
        {detail.isSuccess && candidates.length === 0 && (
          <p>{t('live.recordings.warnings.noCandidates')}</p>
        )}
        {candidates.length > 0 && (
          <RadioGroup
            label={t('live.recordings.warnings.candidates')}
            value={ref}
            onChange={setRef}
            orientation="vertical"
            options={candidates.map((candidate) => ({
              value: candidate.ref,
              label: `${candidate.title} · ${shortDate(candidate.start, language)}, ${clockOf(candidate.start, language)}`,
            }))}
          />
        )}
        <div className={liveStyles.dialogActions}>
          <span className={liveStyles.spacer} />
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton
            type="submit"
            variant="primary"
            isDisabled={!ref}
            isPending={update.isPending}
          >
            {t('live.recordings.warnings.chooseSubmit')}
          </AriaButton>
        </div>
      </form>
    </FormDialog>
  );
}
