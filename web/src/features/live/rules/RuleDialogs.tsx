import { useQuery } from '@tanstack/react-query';
import { useCallback, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { intlLocale } from '@/i18n';
import { Notice, Skeleton, useSpatialHold } from '@/ui';
import { AriaButton, FormDialog, RadioGroup, StatusRegion, useStatusMessage } from '@/ui/aria';
import type { LiveRecordingBrief } from '../recordings/api';
import { gb } from '../recordings/format';
import liveStyles from '../Live.module.css';
import {
  ruleQuery,
  useClearEpisodes,
  useEndRule,
  useSkipAppointment,
  type LiveRule,
  type LiveRuleKind,
} from './api';

// LD-06 for the rules (concept 28, 14 section 5.6; 08 2.5; Z-7, Z-8): «Serienaufnahme beenden»
// or «Wiederkehrende Aufnahme beenden» with the number of appointments that go and the choice for
// the recordings, «behalten» or «auch löschen» with their size; an appointment of a rule left out
// alone («Nur diesen Termin auslassen», it does not come back) or the whole rule ended; and
// «Gedächtnis leeren» of a series (11 2.4). The stage 5 dialog of the recordings
// (useDeleteDialog) stays as it is. The focus starts on the harmless button.

type Target =
  | { kind: 'end'; rule: LiveRule }
  | { kind: 'appointment'; row: LiveRecordingBrief; ruleId: string; when: string }
  | { kind: 'episodes'; rule: LiveRule };

/** The words of the two kinds: «Serienaufnahme» or «wiederkehrende Aufnahme». */
const kindKey = (kind: LiveRuleKind | undefined) => (kind === 'recurring' ? 'recurring' : 'series');

export function useRuleDialogs() {
  const { t, i18n } = useTranslation();
  const language = intlLocale(i18n.language);
  const [target, setTarget] = useState<Target | null>(null);
  const [whole, setWhole] = useState(false);
  const [recordings, setRecordings] = useState<'keep' | 'delete'>('keep');
  const [error, setError] = useState<string | null>(null);
  const [message, say] = useStatusMessage();
  const harmless = useRef<HTMLButtonElement>(null);
  const end = useEndRule();
  const skip = useSkipAppointment();
  const clear = useClearEpisodes();
  useSpatialHold(target !== null);

  const open = useCallback((next: Target) => {
    setError(null);
    setWhole(false);
    setRecordings('keep');
    setTarget(next);
  }, []);
  const endRule = useCallback((rule: LiveRule) => open({ kind: 'end', rule }), [open]);
  const clearEpisodes = useCallback((rule: LiveRule) => open({ kind: 'episodes', rule }), [open]);
  /** An appointment of a rule (`ruleId`): leave it out, or end its rule. */
  const leaveOut = useCallback(
    (row: LiveRecordingBrief, when: string) => {
      if (row.ruleId) open({ kind: 'appointment', row, ruleId: row.ruleId, when });
    },
    [open],
  );
  const close = () => setTarget(null);
  const pending = end.isPending || skip.isPending || clear.isPending;

  // The rule of an appointment, for its numbers when the whole rule is to end.
  const ruleId =
    target?.kind === 'appointment' ? target.ruleId : target ? target.rule.id : undefined;
  const loaded = useQuery({
    ...ruleQuery(ruleId ?? ''),
    enabled: target?.kind === 'appointment' && whole,
  });
  const rule: LiveRule | undefined =
    target?.kind === 'appointment' ? loaded.data : target ? target.rule : undefined;
  const ending = target?.kind === 'end' || (target?.kind === 'appointment' && whole);
  const failed = (cause: unknown) => setError(problemMessage(t, cause));

  const confirm = () => {
    if (!target || pending) return;
    if (target.kind === 'episodes') {
      clear.mutate(target.rule.id, {
        onSuccess: () => {
          close();
          say(t('live.rules.episodes.done', { title: target.rule.name }));
        },
        onError: failed,
      });
      return;
    }
    if (target.kind === 'appointment' && !whole) {
      skip.mutate(target.row.id, {
        onSuccess: () => {
          close();
          say(t('live.rules.skip.done'));
        },
        onError: failed,
      });
      return;
    }
    if (!rule) return;
    const choice = rule.counts.recordings > 0 ? recordings : 'keep';
    end.mutate(
      { id: rule.id, recordings: choice },
      {
        onSuccess: () => {
          close();
          say(
            choice === 'delete'
              ? t(`live.rules.end.doneDeleted.${kindKey(rule.kind)}`, {
                  title: rule.name,
                  count: rule.counts.recordings,
                })
              : t(`live.rules.end.done.${kindKey(rule.kind)}`, { title: rule.name }),
          );
        },
        onError: failed,
      },
    );
  };

  let dialog = null;
  if (target) {
    const kind = kindKey(target.kind === 'appointment' ? target.row.ruleKind : target.rule.kind);
    const name =
      target.kind === 'appointment' ? (target.row.ruleName ?? target.row.title) : target.rule.name;
    let title: string;
    let confirmLabel: string;
    if (target.kind === 'episodes') {
      title = t('live.rules.episodes.title');
      confirmLabel = t('live.rules.episodes.confirm');
    } else if (target.kind === 'appointment') {
      // The title says what happens: the one appointment, or the whole rule (design review M3).
      title = whole
        ? t(`live.rules.end.title.${kind}`)
        : t('live.recordings.delete.titleAppointment');
      confirmLabel = whole ? t('live.rules.end.confirm') : t('live.recordings.delete.notRecord');
    } else {
      title = t(`live.rules.end.title.${kind}`);
      confirmLabel = t('live.rules.end.confirm');
    }
    const endFacts = rule && (
      <>
        <p>
          {t('live.rules.end.appointments', { count: rule.counts.scheduled })}{' '}
          {t('live.rules.end.running')}
        </p>
        {rule.counts.recordings > 0 && (
          <RadioGroup
            label={t('live.rules.end.recordings', { count: rule.counts.recordings })}
            orientation="vertical"
            value={recordings}
            onChange={(value) => setRecordings(value === 'delete' ? 'delete' : 'keep')}
            options={[
              { value: 'keep', label: t('live.rules.end.keep') },
              {
                value: 'delete',
                label: t('live.rules.end.delete', { size: gb(rule.counts.bytes, language) }),
              },
            ]}
          />
        )}
        {recordings === 'delete' && rule.counts.recordings > 0 && (
          <p>{t('live.recordings.delete.final')}</p>
        )}
      </>
    );
    dialog = (
      <FormDialog
        isOpen
        onOpenChange={(isOpen) => {
          if (!isOpen) close();
        }}
        title={title}
        initialFocus={harmless}
      >
        <div className={liveStyles.form}>
          {error && <Notice tone="danger" title={error} />}
          {target.kind === 'episodes' && (
            <>
              <p>{t('live.rules.episodes.question', { title: name })}</p>
              <p>{t('live.rules.episodes.kept')}</p>
            </>
          )}
          {target.kind === 'end' && (
            <>
              <p>{t(`live.rules.end.question.${kind}`, { title: name })}</p>
              {endFacts}
            </>
          )}
          {target.kind === 'appointment' && (
            <>
              {/* The question follows the choice: the one appointment or the whole rule. */}
              <p>
                {whole
                  ? t(`live.rules.end.question.${kind}`, { title: name })
                  : t('live.recordings.delete.appointment', {
                      title: target.row.title,
                      when: target.when,
                    })}
              </p>
              <RadioGroup
                label={t('live.rules.skip.what')}
                orientation="vertical"
                value={whole ? 'rule' : 'one'}
                onChange={(value) => setWhole(value === 'rule')}
                options={[
                  { value: 'one', label: t('live.rules.skip.one') },
                  { value: 'rule', label: t(`live.rules.skip.rule.${kind}`, { title: name }) },
                ]}
              />
              {whole && loaded.isPending && <Skeleton shape="block" />}
              {whole && loaded.isError && (
                <Notice tone="danger" title={problemMessage(t, loaded.error)} />
              )}
              {whole && endFacts}
            </>
          )}
          <div className={liveStyles.dialogActions}>
            <span className={liveStyles.spacer} />
            <AriaButton ref={harmless} variant="ghost" onPress={close}>
              {target.kind === 'episodes' ? t('common.cancel') : t('live.recordings.delete.keep')}
            </AriaButton>
            <AriaButton
              variant={target.kind === 'episodes' ? 'primary' : 'danger'}
              isPending={pending}
              isDisabled={ending && !rule}
              onPress={confirm}
            >
              {confirmLabel}
            </AriaButton>
          </div>
        </div>
      </FormDialog>
    );
  }

  return { endRule, leaveOut, clearEpisodes, dialog, status: <StatusRegion message={message} /> };
}
