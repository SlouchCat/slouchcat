import { useQuery } from '@tanstack/react-query';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { Notice } from '@/ui';
import { AriaButton, Form, FormDialog, RadioGroup, TextField } from '@/ui/aria';
import styles from '../LiveTv.module.css';
import { EPG_SEARCH_MIN } from '../queries';
import { useSettledText } from '../useSettledText';
import { targetKey, type GuideRow } from './guideMatches';
import { guideSearchQuery, type GuideTarget } from './stepQueries';

interface GuideMatchDialogProps {
  row: GuideRow;
  /** The name of the channel. */
  name: string;
  guideSourceId: number;
  /** What runs there now, or that nothing is known. */
  evidence: (target: GuideTarget) => string;
  onClose: () => void;
  /** The programme by hand; null is «Ohne Programm lassen». */
  onPick: (target: GuideTarget | null) => void;
}

/** «Programm für …»: the similar names, a search in the programme source, or none (4.4). */
export function GuideMatchDialog({
  row,
  name,
  guideSourceId,
  evidence,
  onClose,
  onPick,
}: GuideMatchDialogProps) {
  const { t } = useTranslation();
  const { candidates, target } = row;
  const [choice, setChoice] = useState(target ? targetKey(target) : '');
  const [text, setText] = useState('');
  const [q, setQ] = useState('');
  useSettledText(text, (typed) => setQ(typed.trim()));
  const search = useQuery(guideSearchQuery(guideSourceId, q));
  const searched = q.length >= EPG_SEARCH_MIN;
  const hits: GuideTarget[] = searched
    ? (search.data ?? []).map((hit) => ({
        epgSourceId: hit.sourceId,
        epgChannelId: hit.id,
        name: hit.name,
        now: hit.now,
      }))
    : [];
  const picked = [...candidates, ...hits].find((entry) => targetKey(entry) === choice);
  const inCandidates = candidates.some((entry) => targetKey(entry) === choice);

  let found: string | null = null;
  if (searched && search.isFetching && !search.data) found = t('admin.tv.guide.searching');
  else if (searched && search.isSuccess) {
    found =
      hits.length === 0
        ? t('admin.tv.guide.noHits')
        : t('admin.tv.guide.hitCount', { count: hits.length });
  }

  const optionsOf = (targets: readonly GuideTarget[]) =>
    targets.map((entry) => ({
      value: targetKey(entry),
      label: `${entry.name} · ${evidence(entry)}`,
    }));
  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (picked) onPick(picked);
  };

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.tv.setupGuide.dialogTitle', { name })}
    >
      <Form className={styles.form} onSubmit={onSubmit}>
        {candidates.length > 0 && (
          <RadioGroup
            label={t('admin.tv.setupGuide.similar')}
            orientation="vertical"
            value={inCandidates ? choice : null}
            onChange={setChoice}
            options={optionsOf(candidates)}
          />
        )}
        <TextField
          label={t('admin.tv.setupGuide.search')}
          description={t('admin.tv.setupGuide.searchHelp')}
          value={text}
          onChange={setText}
          autoComplete="off"
          spellCheck="false"
          maxLength={100}
        />
        <p className={styles.problem} aria-live="polite">
          {found}
        </p>
        {search.isError && searched && (
          <Notice tone="danger">{problemMessage(t, search.error)}</Notice>
        )}
        {hits.length > 0 && (
          <RadioGroup
            label={t('admin.tv.guide.hits')}
            orientation="vertical"
            value={!inCandidates && picked ? choice : null}
            onChange={setChoice}
            options={optionsOf(hits)}
          />
        )}
        <div className={styles.dialogActions}>
          <AriaButton variant="secondary" onPress={() => onPick(null)}>
            {t('admin.tv.setupGuide.leave')}
          </AriaButton>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          <AriaButton type="submit" variant="primary" isDisabled={!picked}>
            {t('admin.tv.guide.take')}
          </AriaButton>
        </div>
      </Form>
    </FormDialog>
  );
}
