import type { AdminAccount } from '@slouchcat/api-client';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { problemMessage } from '@/api/errors';
import { Notice, Text } from '@/ui';
import { StatusRegion, Switch, useStatusMessage } from '@/ui/aria';
import { accountsQuery, setAccountLiveTv } from '../queries';
import styles from './Accounts.module.css';

/**
 * The block «Fernsehen» of an administrator (concept 31 section 14), beside «Wünsche»: the TV right
 * of the account, saved at once like the request right (AdminWishesBlock). It caps every profile of
 * the account; which profiles watch TV, the account's primary profile chooses.
 */
export function AdminLiveTvBlock({ account }: { account: AdminAccount }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [message, say] = useStatusMessage();
  const save = useMutation({
    mutationFn: (liveTv: boolean) => setAccountLiveTv(account.id, liveTv),
    onMutate: () => say(null),
    onSuccess: async (_data, liveTv) => {
      await queryClient.invalidateQueries({ queryKey: accountsQuery.queryKey });
      say(
        t(liveTv ? 'admin.accounts.liveTv.savedOn' : 'admin.accounts.liveTv.savedOff', {
          email: account.email,
        }),
      );
    },
  });
  const selected = save.isPending ? (save.variables ?? false) : (account.liveTv ?? false);
  return (
    <section
      className={styles.block}
      aria-label={t('admin.accounts.liveTv.of', { email: account.email })}
    >
      <h3 className={styles.blockTitle}>{t('admin.accounts.liveTv.title')}</h3>
      <Switch name="liveTv" isSelected={selected} onChange={(next) => save.mutate(next)}>
        {t('admin.accounts.liveTv.label')}
      </Switch>
      <Text tone="secondary" variant="caption">
        {t('admin.accounts.liveTv.help')}
      </Text>
      {save.error ? (
        <Notice tone="danger">{problemMessage(t, save.error)}</Notice>
      ) : (
        <StatusRegion message={message} />
      )}
    </section>
  );
}
