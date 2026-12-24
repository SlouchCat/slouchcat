import type { Invitation, InvitationCreated, InvitationRequest } from '@slouchcat/api-client';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api, request } from '@/api/client';
import { formErrors } from '@/api/errors';
import { useRatingSystem } from '@/app/session';
import { paths } from '@/app/paths';
import { formatDateTime } from '@/lib/format';
import { formText } from '@/lib/form';
import { useTransientMutation } from '@/lib/useTransientMutation';
import { Chip, Notice, Text, TextLink } from '@/ui';
import {
  AriaButton,
  CopyField,
  DataTable,
  DisclosureGroup,
  Form,
  FormDialog,
  RadioGroup,
  Switch,
  TextField,
  focusOnMount,
  type DataColumn,
} from '@/ui/aria';
import { NO_AGE_LIMIT, ratingLabel, ratingOf, ratingOptions } from '../../shared/choices';
import { LibraryChoice, type LibrarySelection } from '../../shared/LibraryChoice';
import {
  describeLibraries,
  libraryIdsOf,
  type LibraryOption,
} from '../../shared/useLibraryOptions';
import { ServerShareCode } from '../../shared/ServerShareCode';
import {
  wishLimitFieldNames,
  WishLimitFields,
  wishLimitDraftOf,
  wishLimitRequestOf,
  wishNumbersValid,
  type WishLimitDraft,
} from '../../shared/WishLimitFields';
import { invitationsQuery, seerrStatusQuery, wishSettingsQuery } from '../queries';
import { invitationLink, useInvitationAddress, type InvitationAddress } from './invitationLink';
import { ServerCodeIntro } from './ServerCodeIntro';
import styles from './Accounts.module.css';
import { intlLocale } from '@/i18n';

const stateTone = {
  open: 'success',
  used: 'info',
  expired: 'neutral',
  revoked: 'warning',
} as const;

/** The note of an invitation, or «Ohne Notiz». */
export const invitationNote = (t: TFunction, invitation: Invitation) =>
  invitation.note || t('admin.accounts.invitations.noNote');

/**
 * The link of a just created invitation: shown once, with a copy button. It appears when the
 * server's public address is known (or could not be read) and never changes after that (concept
 * 35, section 6). The server code below it is for the phone app and does not replace the link.
 */
function CreatedLink({
  created,
  address,
  onDone,
}: {
  created: InvitationCreated;
  address: InvitationAddress | null;
  onDone: () => void;
}) {
  const { t } = useTranslation();

  if (!address) {
    return (
      // The submit button is gone: the focus waits here until the link takes it.
      <p role="status" tabIndex={-1} ref={focusOnMount} className={styles.status}>
        {t('admin.accounts.invitations.created.preparing')}
      </p>
    );
  }
  return (
    <div className={styles.form}>
      <Notice tone="warning">{t('admin.accounts.invitations.created.once')}</Notice>
      <CopyField
        label={t('admin.accounts.invitations.created.label')}
        value={invitationLink(address, created.url)}
        copyLabel={t('admin.accounts.invitations.created.copy')}
        copiedMessage={t('admin.accounts.invitations.created.copied')}
        copyFailedMessage={t('admin.accounts.invitations.created.copyFailed')}
        primary
        takesFocus
      />
      {address.source === 'own' && (
        <Notice
          tone="warning"
          actions={
            // In a new tab: leaving the page would lose the link, which is shown only here.
            <TextLink href={paths.adminIntegrations} external>
              {t('ui.serverCode.setPublicUrl')}
            </TextLink>
          }
        >
          {t('admin.accounts.invitations.created.ownAddress')}
        </Notice>
      )}
      {address.source === 'failed' && (
        <Notice tone="warning">{t('admin.accounts.invitations.created.addressFailed')}</Notice>
      )}
      <DisclosureGroup title={t('admin.accounts.serverCode.title')}>
        <div className={styles.form}>
          <p>{t('admin.accounts.serverCode.notTheLink')}</p>
          <ServerShareCode
            settingsHref={paths.adminIntegrations}
            settingsNewTab
            // With the own address in the link, the notice above has said it already.
            ownHint={address.source !== 'own'}
          >
            {(hasCode) => <ServerCodeIntro hasCode={hasCode} />}
          </ServerShareCode>
        </div>
      </DisclosureGroup>
      <div className={styles.dialogActions}>
        <AriaButton variant="ghost" onPress={onDone}>
          {t('admin.accounts.invitations.created.dismiss')}
        </AriaButton>
      </div>
    </div>
  );
}

function InvitationForm({
  options,
  onCreated,
}: {
  options: readonly LibraryOption[];
  onCreated: (created: InvitationCreated) => void;
}) {
  const { t } = useTranslation();
  const ratingSystem = useRatingSystem();
  const queryClient = useQueryClient();
  const [rating, setRating] = useState('18');
  const [selection, setSelection] = useState<LibrarySelection>({ all: true, ids: [] });
  // The wishes (concept 25): only once Seerr is set up; the switch starts from «Neue Konten
  // dürfen anfordern», the limit from «Standard».
  const seerr = useQuery(seerrStatusQuery);
  const wishSettings = useQuery(wishSettingsQuery);
  const wishes =
    seerr.data && seerr.data.state !== 'not_configured' ? wishSettings.data : undefined;
  const [canRequest, setCanRequest] = useState<boolean | undefined>(undefined);
  // «Darf fernsehen» (concept 31 section 14): a guest account starts without TV.
  const [liveTv, setLiveTv] = useState(false);
  const [wishLimit, setWishLimit] = useState<WishLimitDraft | undefined>(undefined);
  // An invitation with an age limit never gives the right (ADR 0045): off and locked, not sent.
  const restricted = ratingOf(rating) < NO_AGE_LIMIT;
  const requestRight = !restricted && (canRequest ?? wishes?.newAccountsCanRequest ?? false);
  const limit = wishLimit ?? (wishes && wishLimitDraftOf(undefined, wishes.defaultLimit));

  // The answer holds the one-time link: it must not stay in the mutation cache.
  const create = useTransientMutation(
    (body: InvitationRequest): Promise<InvitationCreated> =>
      request(api.POST('/admin/invitations', { body })),
    async (created) => {
      onCreated(created);
      await queryClient.invalidateQueries({ queryKey: invitationsQuery.queryKey });
    },
  );
  // The server names the numbers `wishLimit.movie.limit` …; the fields are `invitationLimit.…`.
  const errors = create.error
    ? formErrors(t, create.error, wishLimitFieldNames('wishLimit.', 'invitationLimit'))
    : null;

  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const note = formText(data, 'note');
    if (wishes && limit?.mode === 'custom' && !wishNumbersValid(limit)) return;
    void create.run({
      ...(note ? { note } : {}),
      maxRating: ratingOf(rating),
      allLibraries: selection.all,
      libraryIds: selection.all ? [] : libraryIdsOf(selection.ids),
      // Off is the server's default; only «on» is sent.
      ...(liveTv ? { liveTv } : {}),
      ...(wishes && limit
        ? {
            ...(restricted ? {} : { canRequest: requestRight }),
            wishLimit: wishLimitRequestOf(limit),
          }
        : {}),
    });
  };

  return (
    <Form onSubmit={onSubmit} validationErrors={errors?.fields}>
      <div className={styles.form}>
        {errors?.form && <Notice tone="danger">{errors.form}</Notice>}
        <TextField
          name="note"
          label={t('admin.accounts.invitations.note')}
          description={t('admin.accounts.invitations.noteHint')}
          maxLength={120}
          autoComplete="off"
        />
        <RadioGroup
          name="maxRating"
          label={t('admin.accounts.invitations.form.rating')}
          value={rating}
          onChange={setRating}
          options={ratingOptions(t, ratingSystem)}
        />
        <LibraryChoice
          label={t('admin.accounts.invitations.form.libraries')}
          value={selection}
          onChange={setSelection}
          options={options}
        />
        {wishes && limit && (
          <fieldset className={styles.fieldset}>
            <legend>{t('admin.accounts.wishes.title')}</legend>
            <Switch
              name="canRequest"
              isSelected={requestRight}
              isDisabled={restricted}
              onChange={setCanRequest}
            >
              {t('admin.accounts.wishes.canRequest')}
            </Switch>
            {restricted && (
              <Text tone="secondary" variant="caption">
                {t('admin.accounts.invitations.canRequestRestricted')}
              </Text>
            )}
            <WishLimitFields
              value={limit}
              onChange={setWishLimit}
              defaults={wishes.defaultLimit}
              name="invitationLimit"
            />
            {wishes.provisionAccounts && (
              <Notice live={false}>{t('admin.accounts.invitations.seerrHint')}</Notice>
            )}
          </fieldset>
        )}
        <fieldset className={styles.fieldset}>
          <legend>{t('admin.accounts.liveTv.title')}</legend>
          <Switch name="liveTv" isSelected={liveTv} onChange={setLiveTv}>
            {t('admin.accounts.liveTv.label')}
          </Switch>
          <Text tone="secondary" variant="caption">
            {t('admin.accounts.liveTv.invitationHelp')}
          </Text>
        </fieldset>
        <div className={styles.dialogActions}>
          <AriaButton type="submit" variant="primary" icon="plus" isPending={create.isPending}>
            {create.isPending
              ? t('admin.accounts.invitations.creating')
              : t('admin.accounts.invitations.create')}
          </AriaButton>
        </div>
      </div>
    </Form>
  );
}

/**
 * "Konto einladen" (K-6, KON-1): the one way a new account comes into being (ADR 0014, no
 * self-registration). The form becomes the created link, which is shown this once and then
 * closes with the dialog.
 */
export function InviteDialog({
  options,
  onCreated,
  onClose,
}: {
  options: readonly LibraryOption[];
  onCreated: () => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [created, setCreated] = useState<InvitationCreated | null>(null);
  // Asked as the dialog opens, so the answer is usually there before the link is needed.
  const address = useInvitationAddress(created !== null);

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={
        created && address
          ? t('admin.accounts.invitations.created.title')
          : t('admin.accounts.invitations.invite')
      }
      description={t('admin.accounts.invitations.intro')}
    >
      {created ? (
        <CreatedLink created={created} address={address} onDone={onClose} />
      ) : (
        <InvitationForm
          options={options}
          onCreated={(next) => {
            setCreated(next);
            onCreated();
          }}
        />
      )}
    </FormDialog>
  );
}

/**
 * The invitation links (K-6, KON-5) in the tab «Einladungen»: note, state, rating, libraries and
 * until when it is valid or who accepted it; an open one can be revoked (the page asks). The
 * account an invitation produced is a row of the tab «Konten».
 */
export function InvitationsTable({
  invitations,
  options,
  onRevoke,
}: {
  invitations: readonly Invitation[];
  options: readonly LibraryOption[];
  onRevoke: (invitation: Invitation) => void;
}) {
  const { t, i18n } = useTranslation();
  const ratingSystem = useRatingSystem();
  const noteId = (invitation: Invitation) => `invitation-${invitation.id}`;
  const columns: DataColumn<Invitation>[] = [
    {
      key: 'note',
      header: t('admin.accounts.invitations.columns.note'),
      rowHeader: true,
      cell: (invitation) => (
        <span id={noteId(invitation)} className={invitation.note ? styles.strong : styles.muted}>
          {invitationNote(t, invitation)}
        </span>
      ),
    },
    {
      key: 'state',
      header: t('admin.accounts.invitations.columns.state'),
      cell: (invitation) => (
        <Chip tone={stateTone[invitation.state]}>
          {t(`admin.accounts.invitations.state.${invitation.state}`)}
        </Chip>
      ),
    },
    {
      key: 'rating',
      header: t('admin.accounts.invitations.columns.rating'),
      cell: (invitation) => (
        <span className={styles.nowrap}>{ratingLabel(t, invitation.maxRating, ratingSystem)}</span>
      ),
    },
    {
      key: 'libraries',
      header: t('admin.accounts.invitations.columns.libraries'),
      cell: (invitation) => describeLibraries(t, invitation, options),
    },
    {
      key: 'detail',
      header: t('admin.accounts.invitations.columns.detail'),
      cell: (invitation) =>
        invitation.state === 'used' && invitation.usedByEmail
          ? t('admin.accounts.invitations.usedBy', { email: invitation.usedByEmail })
          : t('admin.accounts.invitations.expires', {
              date: formatDateTime(invitation.expiresAt, intlLocale(i18n.language)),
            }),
    },
    {
      key: 'actions',
      header: t('admin.accounts.invitations.columns.actions'),
      hideHeader: true,
      align: 'end',
      // Only an open link can be revoked (KON-5).
      cell: (invitation) =>
        invitation.state === 'open' && (
          <AriaButton
            variant="dangerQuiet"
            aria-describedby={noteId(invitation)}
            onPress={() => onRevoke(invitation)}
          >
            {t('admin.accounts.invitations.revoke.action')}
          </AriaButton>
        ),
    },
  ];
  return (
    <DataTable
      caption={t('admin.accounts.invitations.list')}
      columns={columns}
      rows={invitations}
      rowKey={(invitation) => String(invitation.id)}
    />
  );
}
