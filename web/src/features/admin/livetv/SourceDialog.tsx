import { useMutation, useQuery } from '@tanstack/react-query';
import { useEffect, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { fieldMessage, formErrors } from '@/api/errors';
import { isApiError } from '@/api/client';
import { paths } from '@/app/paths';
import { AppLink, Notice, SelectField, Text, VisuallyHidden } from '@/ui';
import { AriaButton, DisclosureGroup, Form, FormDialog, Switch, TextField } from '@/ui/aria';
import styles from './LiveTv.module.css';
import {
  createLiveSource,
  liveSourcesQuery,
  probeLiveSource,
  updateLiveSource,
  type LiveProbe,
  type LiveSource,
  type LiveSourceUpdate,
} from './queries';
import { hasSlots, inRange, slotsInRange, slotsUpdate } from './slots';
import { errorVerdict, probeVerdict, type Verdict } from './verdict';

/** Typing waits this long before the address is checked (at most 10 checks a minute, B.17). */
export const PROBE_DELAY_MS = 700;

/** An address worth checking: a scheme and something after it. */
const CHECKABLE = /^[a-z][a-z0-9+.-]*:\/\/\S+$/i;

/**
 * An address with a login in it: a user (and password) before the host (`user:secret@host`; not
 * the empty one of multicast, `udp://@group`) or a `password=` parameter (Xtream's `get.php`).
 * A half-typed password would reach the provider as a failed login, again and again while
 * typing, so such an address is checked only once the focus leaves its field.
 */
export const hasLogin = (address: string): boolean =>
  /^[a-z][a-z0-9+.-]*:\/\/[^/?#@]+@/i.test(address) || /[?&;]password=/i.test(address);

/** The lock time a source may have (contract 1.59.0); its slots are in `slots.ts`. */
const LOCK_MAX = 30;
/** The longest identifier (User-Agent) towards the provider. */
const USER_AGENT_MAX = 256;

/** The last check of an address, kept with the address it answers. */
type ProbeState =
  | { address: string; state: 'checking' }
  | { address: string; state: 'done'; result: LiveProbe }
  | { address: string; state: 'failed'; error: unknown };

interface SourceDialogProps {
  /** The source to edit; none adds a programme source. */
  source?: LiveSource;
  onClose: () => void;
  /** The source as the server stored it. */
  onSaved: (source: LiveSource) => void;
}

/**
 * Whether two server addresses have the same scheme, host and port, a missing port being the
 * scheme's (server/internal/live/xtream.go, sameOrigin): the server keeps the stored password of
 * an Xtream source only for the same origin and wants a new one otherwise.
 */
export function sameOrigin(a: string, b: string): boolean {
  let first: URL;
  let second: URL;
  try {
    first = new URL(a.trim());
    second = new URL(b.trim());
  } catch {
    return false;
  }
  if (first.host === '') return false;
  const port = (url: URL) => url.port || (url.protocol === 'https:' ? '443' : '80');
  return (
    first.protocol === second.protocol &&
    first.hostname === second.hostname &&
    port(first) === port(second)
  );
}

/** A list from a file: no address, so nothing is fetched (B.19). */
const isFileList = (source: LiveSource) => source.kind === 'list' && source.origin === '';

/**
 * «Quelle bearbeiten» (concept 31, 9.1 and 11.6) and «Programmquelle hinzufügen» of «Programmdaten».
 * A source with channels is added in the guided steps (concept 34, /admin/tv/neu); the dialog says
 * so when the address turns out to be one. The address is checked by itself once typing pauses (an
 * address with a login once the focus leaves its field, hasLogin), and one sentence under it says
 * what it is or why it cannot become a source. It is never shown again: editing leaves it empty,
 * and an empty field keeps the stored one. A list from a file gets a new version from its row in
 * «Quellen». «Empfangsplätze» (collapsed) holds the slots, the lock time and «teilt Plätze mit»
 * (5.6).
 *
 * The login of an Xtream source (section 10, B.18) stands in fields of its own; the password is
 * write-only throughout.
 *
 * «Heimnetz und Kennung» (collapsed, 8.6 and 10.2): «Nur im Heimnetz» (the help names the
 * provider's terms) and the identifier (User-Agent) towards the provider; empty is the server's
 * default.
 */
export function SourceDialog({ source, onClose, onSaved }: SourceDialogProps) {
  const { t } = useTranslation();
  const [name, setName] = useState(source?.name ?? '');
  const [address, setAddress] = useState('');
  const [probe, setProbe] = useState<ProbeState | null>(null);
  // The stored login of an Xtream source (K31-F-05): the stored server with its path, the user; the
  // password write-only.
  const isXtream = source?.kind === 'xtream';
  const loginServer = source?.xtream?.server ?? source?.origin ?? '';
  const loginUser = source?.xtream?.username ?? '';
  const [server, setServer] = useState(loginServer);
  const [username, setUsername] = useState(loginUser);
  const [password, setPassword] = useState('');
  // Another server than the stored one needs the password again (the server keeps it only for
  // the same origin and answers 422 on xtream.password otherwise).
  const otherServer = isXtream && !sameOrigin(server, loginServer);
  const [slots, setSlots] = useState(source ? String(source.slots) : '');
  const [lock, setLock] = useState(source ? String(source.lockSeconds) : '');
  const [shares, setShares] = useState(
    source?.sharesSlotsWith === undefined ? '' : String(source.sharesSlotsWith),
  );
  const [onlyAtHome, setOnlyAtHome] = useState(source?.onlyAtHome ?? false);
  const [userAgent, setUserAgent] = useState(source?.userAgent ?? '');
  const sources = useQuery(liveSourcesQuery);
  // An address field exists for a new source and for a source with an address of its own; a list
  // from a file has none (its new version is a new file).
  const hasAddress = !source || (source.origin !== '' && ['stream', 'list'].includes(source.kind));
  const typed = address.trim();

  // The address whose field the focus left: an address with a login is checked then (hasLogin).
  const [left, setLeft] = useState<string | null>(null);
  const withLogin = hasLogin(typed);
  const leftNow = withLogin && left === typed;

  // The check runs by itself once typing pauses, an address with a login only once the focus
  // left its field (at once then); a newer address aborts the older check, and an answer counts
  // only for the address it was asked for.
  useEffect(() => {
    if (!CHECKABLE.test(typed)) return undefined;
    if (withLogin && !leftNow) return undefined;
    const wait = leftNow ? 0 : PROBE_DELAY_MS;
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      setProbe({ address: typed, state: 'checking' });
      probeLiveSource(typed, controller.signal).then(
        (result) => {
          if (controller.signal.aborted) return;
          setProbe({ address: typed, state: 'done', result });
        },
        (error: unknown) => {
          if (!controller.signal.aborted) setProbe({ address: typed, state: 'failed', error });
        },
      );
    }, wait);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [leftNow, typed, withLogin]);
  const current = probe?.address === typed ? probe : null;
  const recognised = current?.state === 'done' ? current.result : undefined;
  // Channels come in through the guided steps; this dialog adds programme data only.
  const isOther = !source && recognised !== undefined && recognised.kind !== 'guide';

  const save = useMutation({
    mutationFn: async (): Promise<LiveSource | null> => {
      const trimmedName = name.trim();
      if (!source) {
        // Sent before the check answered: what it is decides first.
        const result = recognised ?? (await probeLiveSource(typed));
        if (result.kind !== 'guide') {
          setProbe({ address: typed, state: 'done', result });
          return null;
        }
        return createLiveSource({
          name: trimmedName,
          address: typed,
          ...(userAgent.trim() ? { userAgent: userAgent.trim() } : {}),
        });
      }
      const body: LiveSourceUpdate = {};
      if (trimmedName !== source.name) body.name = trimmedName;
      if (typed) body.address = typed;
      // New login fields log in first; an empty password keeps the stored one (same server only).
      if (isXtream && (server.trim() !== loginServer || username !== loginUser || password)) {
        body.xtream = { server: server.trim(), username, ...(password ? { password } : {}) };
      }
      // An emptied field goes back to the default of the kind, to learning, to own slots.
      const newSlots = slotsUpdate(slots, source);
      if (newSlots !== undefined) body.slots = newSlots;
      if (lock.trim() !== String(source.lockSeconds)) body.lockSeconds = Number(lock.trim() || 0);
      if (shares !== (source.sharesSlotsWith === undefined ? '' : String(source.sharesSlotsWith))) {
        body.sharesSlotsWith = Number(shares || 0);
      }
      if (onlyAtHome !== source.onlyAtHome) body.onlyAtHome = onlyAtHome;
      // An emptied identifier goes back to the server's default.
      if (userAgent.trim() !== source.userAgent) body.userAgent = userAgent.trim();
      return updateLiveSource(source.id, body);
    },
    onSuccess: (saved) => {
      if (saved) onSaved(saved);
    },
  });

  // A refusal that names a class stands at the address as the same sentence the check gives; for
  // a login it stands above the form.
  const refusal = save.error ? errorVerdict(t, save.error) : null;
  const errors = save.error && !refusal ? formErrors(t, save.error) : null;
  const fields = {
    ...errors?.fields,
    ...(refusal && !isXtream ? { address: refusal.text } : {}),
  };
  const formError = errors?.form ?? (refusal && isXtream ? refusal.text : null);

  const reset = () => {
    // A server error sits on its field until the value changes (CreateStationDialog).
    if (save.error) save.reset();
  };
  const change = (set: (value: string) => void) => (value: string) => {
    set(value);
    reset();
  };
  const onSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    // A second Enter while the first save runs would store the source twice.
    if (save.isPending || isOther) return;
    save.mutate();
  };

  const verdict = verdictOf();
  function verdictOf(): Verdict | null {
    if (!current || isOther) return null;
    if (current.state === 'checking') return { tone: 'info', text: t('admin.tv.verdict.checking') };
    if (current.state === 'done') return probeVerdict(t, current.result);
    const known = errorVerdict(t, current.error);
    if (known) return known;
    const field =
      isApiError(current.error) &&
      current.error.problem?.errors?.find((entry) => entry.field === 'address');
    return {
      tone: 'danger',
      text: field ? fieldMessage(t, field.code) : t('admin.tv.verdict.failed'),
    };
  }

  const others = (sources.data ?? []).filter(
    (other) => other.id !== source?.id && other.kind !== 'guide',
  );
  // A new source is a programme source, which receives no channels.
  const showSlots = source !== undefined && hasSlots(source);
  // A programme source has no channels to keep at home; a list from a file fetches nothing, so it
  // has no identifier (a new upload is a file as well).
  const showHome = source !== undefined && source.kind !== 'guide';
  const showUserAgent = !(source && isFileList(source));

  return (
    <FormDialog
      isOpen
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t(source ? 'admin.tv.dialog.editTitle' : 'admin.tv.dialog.createTitle')}
    >
      <Form className={styles.form} onSubmit={onSubmit} validationErrors={fields}>
        {formError && <Notice tone="danger">{formError}</Notice>}
        <TextField
          name="name"
          label={t('admin.tv.dialog.name')}
          description={t('admin.tv.sourceForm.nameHelp')}
          value={name}
          onChange={change(setName)}
          isRequired
          maxLength={100}
          autoComplete="off"
          validate={(value) => (value.trim() ? null : t('errors.field.required'))}
        />
        {hasAddress && (
          <TextField
            name="address"
            // Text with the URL keyboard: the browser's own URL check would stand in for the
            // server's texts (invalid_address, scheme_not_supported).
            type="text"
            inputMode="url"
            label={t('admin.tv.dialog.address')}
            description={
              source
                ? `${t('admin.tv.dialog.addressHelp')} ${t('admin.tv.dialog.addressEditHelp')}`
                : t('admin.tv.dialog.guideHelp')
            }
            value={address}
            onChange={change(setAddress)}
            onBlur={() => setLeft(typed)}
            autoComplete="off"
            spellCheck="false"
            mono
            isRequired={!source}
            maxLength={2048}
            validate={(value) => (source || value.trim() ? null : t('errors.field.required'))}
          />
        )}
        <div aria-live="polite">
          {save.isPending && <VisuallyHidden>{t('admin.tv.dialog.saving')}</VisuallyHidden>}
          {verdict && (
            <Notice tone={verdict.tone} live={false}>
              {verdict.text}
            </Notice>
          )}
          {isOther && (
            <Notice
              tone="info"
              live={false}
              title={t('admin.tv.dialog.channelsTitle')}
              actions={
                <AppLink href={paths.adminTvNew}>{t('admin.tv.dialog.channelsLink')}</AppLink>
              }
            >
              {t('admin.tv.dialog.channelsBody')}
            </Notice>
          )}
        </div>
        {isXtream && (
          <DisclosureGroup title={t('admin.tv.xtream.section')}>
            <LoginFields
              server={server}
              username={username}
              password={password}
              onServer={change(setServer)}
              onUsername={change(setUsername)}
              onPassword={change(setPassword)}
              passwordRule={otherServer ? 'otherServer' : 'keep'}
            />
          </DisclosureGroup>
        )}
        {showSlots && (
          <DisclosureGroup title={t('admin.tv.dialog.slotsSection')}>
            <div className={styles.form}>
              <TextField
                name="slots"
                label={t('admin.tv.dialog.slots')}
                description={t('admin.tv.dialog.slotsHelp')}
                inputMode="numeric"
                value={slots}
                onChange={change(setSlots)}
                validate={(value) => (slotsInRange(value) ? null : t('admin.tv.dialog.slotsRange'))}
              />
              <TextField
                name="lockSeconds"
                label={t('admin.tv.dialog.lock')}
                description={t('admin.tv.dialog.lockHelp')}
                inputMode="numeric"
                value={lock}
                onChange={change(setLock)}
                validate={(value) =>
                  inRange(value, 0, LOCK_MAX) ? null : t('admin.tv.dialog.lockRange')
                }
              />
              <SelectField
                label={t('admin.tv.dialog.shares')}
                value={shares}
                options={[
                  { value: '', label: t('admin.tv.dialog.sharesNone') },
                  ...others.map((other) => ({ value: String(other.id), label: other.name })),
                ]}
                onChange={(value) => {
                  setShares(value);
                  reset();
                }}
              />
              <Text tone="secondary">{t('admin.tv.dialog.sharesHelp')}</Text>
            </div>
          </DisclosureGroup>
        )}
        {(showHome || showUserAgent) && (
          <DisclosureGroup
            title={t('admin.tv.dialog.homeSection')}
            count={
              showHome
                ? t(onlyAtHome ? 'admin.tv.dialog.homeOn' : 'admin.tv.dialog.homeOff')
                : undefined
            }
          >
            <div className={styles.form}>
              {showHome && (
                <div className={styles.switchField}>
                  <Switch
                    isSelected={onlyAtHome}
                    onChange={(on) => {
                      setOnlyAtHome(on);
                      reset();
                    }}
                  >
                    {t('admin.tv.dialog.onlyAtHome')}
                  </Switch>
                  <Text variant="caption" tone="secondary">
                    {t('admin.tv.dialog.onlyAtHomeHelp')}
                  </Text>
                </div>
              )}
              {showUserAgent && (
                <TextField
                  name="userAgent"
                  label={t('admin.tv.dialog.userAgent')}
                  description={t('admin.tv.dialog.userAgentHelp')}
                  value={userAgent}
                  onChange={change(setUserAgent)}
                  autoComplete="off"
                  spellCheck="false"
                  mono
                  maxLength={USER_AGENT_MAX}
                />
              )}
            </div>
          </DisclosureGroup>
        )}
        <div className={styles.dialogActions}>
          <AriaButton variant="ghost" onPress={onClose}>
            {t('common.cancel')}
          </AriaButton>
          {/* Disabled while it saves, not `isPending`: react-aria would announce the button by its
              id, and the button is gone with the dialog a moment later, which leaves an image
              without a name in the announcer (axe role-img-alt). The label changes, the live
              region above says it, and onSubmit takes no second press (Enter in a field). */}
          <AriaButton
            type="submit"
            variant="primary"
            icon={source ? undefined : 'plus'}
            isDisabled={save.isPending || isOther}
          >
            {save.isPending
              ? t('admin.tv.dialog.saving')
              : t(source ? 'admin.tv.dialog.save' : 'admin.tv.dialog.create')}
          </AriaButton>
        </div>
      </Form>
    </FormDialog>
  );
}

interface LoginFieldsProps {
  server: string;
  username: string;
  password: string;
  onServer: (value: string) => void;
  onUsername: (value: string) => void;
  onPassword: (value: string) => void;
  /**
   * Editing keeps the stored password when the field stays empty; another server than the stored
   * one needs it again.
   */
  passwordRule: 'keep' | 'otherServer';
}

/**
 * The three fields of an Xtream login (10.3, K31-F-05): the server as typed, the user, and the
 * password, which is write-only: it stands only in its own password field, is never filled in
 * from the server and never goes into an address, a text or the router.
 */
function LoginFields({
  server,
  username,
  password,
  onServer,
  onUsername,
  onPassword,
  passwordRule,
}: LoginFieldsProps) {
  const { t } = useTranslation();
  const required = passwordRule !== 'keep';
  const passwordHelp = {
    keep: 'admin.tv.xtream.passwordKeep',
    otherServer: 'admin.tv.xtream.passwordOtherServer',
  } as const;
  const needed = (value: string) => (value.trim() ? null : t('errors.field.required'));
  return (
    <div className={styles.form}>
      <TextField
        name="xtream.server"
        type="text"
        inputMode="url"
        label={t('admin.tv.xtream.server')}
        description={t('admin.tv.xtream.serverHelp')}
        value={server}
        onChange={onServer}
        autoComplete="off"
        spellCheck="false"
        mono
        isRequired
        maxLength={2048}
        validate={needed}
      />
      <TextField
        name="xtream.username"
        label={t('admin.tv.xtream.username')}
        value={username}
        onChange={onUsername}
        autoComplete="off"
        spellCheck="false"
        isRequired
        maxLength={256}
        validate={needed}
      />
      <TextField
        name="xtream.password"
        type="password"
        label={t('admin.tv.xtream.password')}
        description={t(passwordHelp[passwordRule])}
        value={password}
        onChange={onPassword}
        autoComplete="new-password"
        isRequired={required}
        maxLength={256}
        validate={required ? needed : undefined}
      />
    </div>
  );
}
