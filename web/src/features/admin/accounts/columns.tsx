import type { AdminAccount, RatingSystem } from '@slouchcat/api-client';
import type { TFunction } from 'i18next';
import type { ReactNode } from 'react';
import { formatDateTime } from '@/lib/format';
import { Chip } from '@/ui';
import type { DataColumn } from '@/ui/aria';
import styles from './Accounts.module.css';
import { ratingLabel } from '../../shared/choices';
import { WishChip } from './wishes';

/** The profile names of an account, the primary one marked, as one line. */
export const profileNames = (t: TFunction, account: AdminAccount) =>
  account.profiles
    .map((profile) =>
      profile.isPrimary ? t('admin.accounts.primaryProfile', { name: profile.name }) : profile.name,
    )
    .join(t('admin.accounts.listSeparator'));

/**
 * The columns of the account table (KON-2, mockup KP-1): the e-mail folds the row out; role with
 * the owner badge, the access (rating, libraries and the request right of concept 25, one line
 * each), profiles (one line, the names in full in the fold-out), last contact and the channels the
 * account switched on; «Weitere Aktionen» of another account last.
 */
export function accountColumns(
  t: TFunction,
  language: string,
  actions: (account: AdminAccount) => ReactNode,
  ratingSystem?: RatingSystem,
): DataColumn<AdminAccount>[] {
  return [
    {
      key: 'email',
      header: t('admin.accounts.columns.email'),
      rowHeader: true,
      cell: (account) => account.email,
    },
    {
      key: 'role',
      header: t('admin.accounts.columns.role'),
      cell: (account) => (
        <span className={styles.chips}>
          <span>{t(`admin.accounts.roles.${account.role}`)}</span>
          {account.isOwner && <Chip tone="info">{t('admin.accounts.ownerBadge')}</Chip>}
        </span>
      ),
    },
    {
      // Rating, libraries and the request right one line each: the fold-out's form «Zugriff»
      // changes all three, and stacked they leave the table room to fit beside the sidebar at
      // desktop width.
      key: 'access',
      header: t('admin.accounts.columns.access'),
      cell: (account) => (
        <span className={styles.stack}>
          <span className={styles.nowrap}>{ratingLabel(t, account.maxRating, ratingSystem)}</span>
          <span>
            {account.allLibraries
              ? t('libraries.all')
              : t('admin.accounts.libraries', { count: account.libraryIds.length })}
          </span>
          {account.wishState && (
            <span className={styles.wrapChip}>
              <WishChip account={account} />
            </span>
          )}
          {/* Live TV (concept 28, LA-22): the switch of the account, only when it is on. */}
          {account.live?.tv && (
            <span className={styles.wrapChip}>
              <Chip tone="outline">{t('admin.accounts.live.chip')}</Chip>
            </span>
          )}
        </span>
      ),
    },
    {
      key: 'profiles',
      header: t('admin.accounts.columns.profiles'),
      cell: (account) => <span className={styles.clip}>{profileNames(t, account)}</span>,
    },
    {
      key: 'lastSeen',
      header: t('admin.accounts.columns.lastSeen'),
      cell: (account) =>
        account.lastSeenAt ? (
          <time dateTime={account.lastSeenAt}>{formatDateTime(account.lastSeenAt, language)}</time>
        ) : (
          <span className={styles.muted}>{t('admin.accounts.neverSeen')}</span>
        ),
    },
    {
      key: 'channels',
      header: t('admin.accounts.columns.channels'),
      cell: (account) => {
        const enabled = account.channels.filter((channel) => channel.enabled);
        return enabled.length === 0 ? (
          <span className={styles.muted}>{t('admin.accounts.noChannels')}</span>
        ) : (
          <span className={styles.chips}>
            {enabled.map(({ channel }) => (
              <Chip key={channel} tone="outline">
                {t(`admin.accounts.channels.${channel}`)}
              </Chip>
            ))}
          </span>
        );
      },
    },
    {
      key: 'actions',
      header: t('admin.accounts.columns.actions'),
      hideHeader: true,
      align: 'end',
      cell: actions,
    },
  ];
}
