import { useEffect, useRef, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { Text } from '@/ui';
import { afterRender, AriaButton, FormDialog } from '@/ui/aria';
import { GrantDecisions } from './GrantDecisions';
import styles from './LiveTv.module.css';
import type { LiveSource } from './queries';

interface GrantStepProps {
  source: Pick<LiveSource, 'id' | 'name'>;
  /** The sentence above the proposals; it takes the focus when a decided proposal went. */
  intro: string;
  introRef: RefObject<HTMLParagraphElement | null>;
  onDecided: (sentence: string, open: number) => void;
  /** The multicast companion is being switched on: the dialog closes, the proposals stay open. */
  onSwitching: () => void;
  /** «Später entscheiden»: the proposals stay open, the source keeps its channels off. */
  onLater: () => void;
}

/**
 * The decision on the network grants of one source (concept 31, 8.4 and 11.6): one sentence that
 * the channels stay off until then, the proposals, and «Später entscheiden». The step after
 * «Hinzufügen» in the source dialog and the content of the grant dialog.
 */
export function GrantStep({
  source,
  intro,
  introRef,
  onDecided,
  onSwitching,
  onLater,
}: GrantStepProps) {
  const { t } = useTranslation();
  // Ends the focus waits with the component, so no timer outlives it.
  const unmounted = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    unmounted.current = controller;
    return () => controller.abort();
  }, []);
  return (
    <div className={styles.form}>
      <p ref={introRef} tabIndex={-1} className={styles.intro}>
        {intro}
      </p>
      <GrantDecisions
        source={source}
        onSwitching={onSwitching}
        onDecided={(sentence, open) => {
          onDecided(sentence, open);
          // The decided proposal went with its buttons; the sentence above the rest takes over.
          if (open === 0) return;
          const signal = unmounted.current?.signal;
          void afterRender(signal).then(() => {
            if (!signal?.aborted) introRef.current?.focus();
          });
        }}
      />
      <Text tone="secondary">{t('admin.tv.grants.revokeLater')}</Text>
      <div className={styles.dialogActions}>
        <AriaButton variant="ghost" onPress={onLater}>
          {t('admin.tv.grants.later')}
        </AriaButton>
      </div>
    </div>
  );
}

interface GrantDialogProps {
  source: LiveSource;
  onClose: () => void;
  /** A decision went through, with its sentence for the page's status line. */
  onDecided: (sentence: string) => void;
}

/** «Freigabe ansehen» of a source in «Quellen»: its open proposals in a dialog of their own. */
export function GrantDialog({ source, onClose, onDecided }: GrantDialogProps) {
  const { t } = useTranslation();
  const introRef = useRef<HTMLParagraphElement>(null);
  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t('admin.tv.grants.dialogTitle', { name: source.name })}
      initialFocus={introRef}
    >
      <GrantStep
        source={source}
        intro={t('admin.tv.grants.intro')}
        introRef={introRef}
        onDecided={(sentence, open) => {
          onDecided(sentence);
          if (open === 0) onClose();
        }}
        onSwitching={onClose}
        onLater={onClose}
      />
    </FormDialog>
  );
}
