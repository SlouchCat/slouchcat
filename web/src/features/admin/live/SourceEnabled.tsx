import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { StatusDot } from '@/ui';
import { Switch } from '@/ui/aria';
import { liveAdminKeys, liveSourceQuery, updateLiveSource } from './queries';
import type { LiveSource } from './types';
import styles from './Live.module.css';

/**
 * The switch «Aktiv» of a source (LA-02 row, LA-03 head) is locked while it is off and the server
 * would refuse to turn it on: a confirmed UDP target and no interface (S-13, seventh addendum to
 * question 37, point 8; `LiveSource.interfaceMissing`, contract 1.54.0). A source that is on from
 * an older state keeps a switch that turns it off.
 */
export const enableLocked = (source: Pick<LiveSource, 'enabled' | 'interfaceMissing'>) =>
  !source.enabled && source.interfaceMissing === true;

/**
 * «Schnittstelle fehlt» with its dot; `id` names the reason of the switch beside it. In a narrow
 * column it wraps between its words, never cut.
 */
export function InterfaceMissing({ id }: { id: string }) {
  const { t } = useTranslation();
  return (
    <span id={id} className={styles.state}>
      <StatusDot state="warning" />
      {t('admin.live.sources.interfaceMissing')}
    </span>
  );
}

/**
 * Turns a source on or off at once, as «Aktiv» of a channel does (LA-05, LA-06); the switch keeps
 * nothing of a form. `onDone` gets the sentence of the outcome («‹Name› ist ausgeschaltet. Gilt
 * sofort.»), the mutation's error the refusal.
 */
export function useSourceEnabled({ onDone }: { onDone: (text: string) => void }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ source, on }: { source: LiveSource; on: boolean }) =>
      updateLiveSource(source.id, { enabled: on }),
    onSuccess: async (next) => {
      queryClient.setQueryData(liveSourceQuery(next.id).queryKey, next);
      // The sentences of a switch that applies at once, shared with «Wünsche aktiv»; no own text
      // for a source (review of the seventh addendum, L1).
      onDone(
        t(next.enabled ? 'admin.wishes.settings.switchedOn' : 'admin.wishes.settings.switchedOff', {
          name: next.name,
        }),
      );
      // The state of its channels follows the switch (`source_off`, contract 1.54.0).
      await queryClient.invalidateQueries({ queryKey: liveAdminKeys.all });
    },
  });
}

/**
 * The switch «Aktiv» of a source, locked by `enableLocked`. `label` is its visible or hidden name;
 * `describedBy` names the element with the reason of the lock for a screen reader.
 */
export function SourceEnabledSwitch({
  source,
  label,
  describedBy,
  onChange,
}: {
  source: LiveSource;
  label: ReactNode;
  describedBy: string | undefined;
  onChange: (on: boolean) => void;
}) {
  return (
    <Switch
      isSelected={source.enabled}
      // Focusable with its reason, as a switch locked by a rule (concept 28 LS-21).
      isLocked={enableLocked(source)}
      aria-describedby={describedBy}
      onChange={onChange}
    >
      {label}
    </Switch>
  );
}
