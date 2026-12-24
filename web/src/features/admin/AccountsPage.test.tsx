import type { AdminAccount, Invitation } from '@slouchcat/api-client';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';
import { afterEach, describe, expect, it, onTestFinished, vi } from 'vitest';
import { accountLibraries, profiles } from '@/test/fixtures';
import { json, mockApi, problem, renderApp, session, signedIn, type Routes } from '@/test/api';
import { fill } from '@/test/fill';
import { findAdminTabs } from '@/test/admin';

// A-2 with ADR 0014 and concept 12 (variant C with KP-1): every account in one table with its
// role and the owner badge, each row folding out. The signed-in account changes its own e-mail
// and password and manages its profiles in its fold-out; the administration changes the access
// of the others inline, and the owner alone appoints and demotes. The page shows or hides
// buttons, the server decides - every test that checks a hidden button also checks that no
// request went out.

const owner: AdminAccount = {
  id: 1,
  email: 'owner@example.test',
  role: 'admin',
  isOwner: true,
  maxRating: 18,
  allLibraries: true,
  libraryIds: [],
  profiles: [
    { id: 1, name: 'Marco', maxRating: 18, isPrimary: true },
    { id: 2, name: 'Kinder', maxRating: 6, isPrimary: false },
  ],
  lastSeenAt: '2026-10-21T08:30:00Z',
  createdAt: '2026-10-01T10:00:00Z',
  limits: {},
  channels: [
    { channel: 'email', enabled: true },
    { channel: 'push', enabled: true },
    { channel: 'telegram', enabled: false },
  ],
};

const guest: AdminAccount = {
  id: 7,
  email: 'gast@example.test',
  role: 'user',
  isOwner: false,
  maxRating: 12,
  allLibraries: false,
  libraryIds: [1],
  profiles: [{ id: 9, name: 'Lena', maxRating: 12, isPrimary: true }],
  createdAt: '2026-10-10T10:00:00Z',
  limits: { maxStreams: 2 },
  channels: [{ channel: 'email', enabled: false }],
};

const helper: AdminAccount = {
  ...guest,
  id: 8,
  email: 'admin2@example.test',
  role: 'admin',
  maxRating: 18,
  allLibraries: true,
  libraryIds: [],
  profiles: [
    { id: 11, name: 'Sandra', maxRating: 18, isPrimary: true },
    { id: 12, name: 'Kino', maxRating: 16, isPrimary: false },
  ],
  limits: {},
};

const invitation = (overrides: Partial<Invitation> = {}): Invitation => ({
  id: 1,
  note: 'Oma',
  state: 'open',
  maxRating: 12,
  allLibraries: true,
  libraryIds: [],
  createdAt: '2026-10-19T10:00:00Z',
  expiresAt: '2026-10-26T10:00:00Z',
  ...overrides,
});

const SERVER_KEY = 'mQ5YKpcxgnLxrP3PcQ48kjQEuGa521-PYab4aQTP1H4';
const PUBLIC = 'https://medien.example.org';

const routes = (extra: Routes = {}): Routes => ({
  ...signedIn,
  'GET /libraries': () => json(accountLibraries),
  'GET /admin/accounts': () => json([owner, guest]),
  'GET /admin/invitations': () => json([]),
  'GET /profiles': () => json(profiles),
  'GET /server/share': () => json({ serverKey: SERVER_KEY }),
  ...extra,
});

const table = () => screen.getByRole('table', { name: 'Konten' });
const rowOf = (email: string) =>
  within(table()).getByRole('rowheader', { name: email }).closest('tr')!;
const toggleOf = (email: string) => within(rowOf(email)).getByRole('button', { name: email });
/** The fold-out of a row: the cell the row's button controls. */
const foldOut = (email: string) =>
  document.getElementById(toggleOf(email).getAttribute('aria-controls')!)!;

/** Opens «Weitere Aktionen» of an account's row and returns the menu (S-6). */
async function openMenu(user: UserEvent, email: string) {
  await user.click(
    within(rowOf(email)).getByRole('button', { name: `Weitere Aktionen für ${email}` }),
  );
  return screen.findByRole('menu');
}

/** Picks `item` from «Weitere Aktionen» of an account's row. */
async function pick(user: UserEvent, email: string, item: string) {
  await user.click(within(await openMenu(user, email)).getByRole('menuitem', { name: item }));
}

/** Opens the row of `email` (a click on its e-mail) and returns its fold-out. */
async function openRow(user: UserEvent, email: string) {
  await user.click(toggleOf(email));
  expect(toggleOf(email)).toHaveAttribute('aria-expanded', 'true');
  return foldOut(email);
}

async function openOwn() {
  const user = userEvent.setup();
  renderApp('/admin/accounts');
  await screen.findByRole('table', { name: 'Konten' });
  const own = await openRow(user, 'owner@example.test');
  const form = within(own).getByRole('region', { name: 'Konto ändern' });
  return { user, form };
}

describe('admin accounts (A-2, KP-1)', { timeout: 15_000 }, () => {
  afterEach(() => vi.unstubAllGlobals());

  it('lists every account with role, rating, libraries, profiles and channels', async () => {
    mockApi(routes());
    renderApp('/admin/accounts');
    expect(await screen.findByRole('heading', { level: 1, name: 'Konten' })).toBeVisible();
    await screen.findByRole('table', { name: 'Konten' });
    expect(
      within(table())
        .getAllByRole('columnheader')
        .map((cell) => cell.textContent),
    ).toEqual(['E-Mail', 'Rolle', 'Zugriff', 'Profile', 'Zuletzt gesehen', 'Kanäle', 'Aktionen']);
    const cells = (email: string) =>
      within(rowOf(email))
        .getAllByRole('cell')
        .map((cell) => cell.textContent);
    expect(cells('owner@example.test')).toEqual([
      'AdministratorBesitzer',
      // Without Seerr the access names no wish state.
      'FSK 18Alle Bibliotheken',
      'Marco (Hauptprofil), Kinder',
      expect.stringMatching(/2026/) as string,
      'E-MailWeb-Push',
      '',
    ]);
    expect(cells('gast@example.test')).toEqual([
      'Konto',
      'FSK 121 Bibliothek',
      'Lena (Hauptprofil)',
      'Noch nie',
      'Keine',
      '',
    ]);
    expect(within(rowOf('owner@example.test')).getByText('Besitzer')).toBeVisible();
    // Another account has «Weitere Aktionen»; the own row (the owner) has none (ADR 0014).
    expect(
      within(rowOf('gast@example.test')).getByRole('button', {
        name: 'Weitere Aktionen für gast@example.test',
      }),
    ).toBeVisible();
    expect(
      within(rowOf('owner@example.test')).queryByRole('button', { name: /Weitere/ }),
    ).toBeNull();
    // Every row folds out on its e-mail; all start closed.
    expect(toggleOf('owner@example.test')).toHaveAttribute('aria-expanded', 'false');
    expect(toggleOf('gast@example.test')).toHaveAttribute('aria-expanded', 'false');
  });

  it('an unknown ?tab= shows «Konten» and leaves the address', async () => {
    mockApi(routes());
    const { router } = renderApp('/admin/accounts?tab=nothing');
    expect(await screen.findByRole('tab', { name: /^Konten/ })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    await waitFor(() => expect(router.state.location.search).toEqual({}));
  });

  it('shows four numbers above the tabs: accounts, administrators, profiles, open invitations', async () => {
    mockApi(
      routes({
        'GET /admin/accounts': () => json([owner, helper, guest]),
        'GET /admin/invitations': () =>
          json([
            invitation({ id: 1, expiresAt: '2026-10-28T10:00:00Z' }),
            invitation({ id: 2, expiresAt: '2026-10-25T10:00:00Z' }),
            invitation({ id: 3, state: 'used' }),
          ]),
      }),
    );
    renderApp('/admin/accounts');
    const strip = await screen.findByRole('group', { name: 'Zusammenfassung' });
    const tiles = within(strip)
      .getAllByRole('term')
      .map((term) => [term.textContent, term.nextElementSibling?.textContent]);
    expect(tiles).toEqual([
      ['Konten', '3'],
      ['Administratoren', '2'],
      ['Profile', '5'],
      ['Offene Einladungen', '2'],
    ]);
    expect(within(strip).getByText('davon 1 Besitzer')).toBeVisible();
    expect(within(strip).getByText('2 eigene')).toBeVisible();
    expect(within(strip).getByText(/^Nächste gültig bis 25\.10\.2026/)).toBeVisible();
    // The tabs carry their numbers.
    expect(screen.getByRole('tab', { name: 'Konten 3 Konten' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    expect(screen.getByRole('tab', { name: 'Einladungen 2 offen' })).toBeVisible();
  });

  it('folds the own account out into «Konto ändern» and «Meine Profile», nothing to appoint or remove', async () => {
    mockApi(routes());
    const { form } = await openOwn();
    const own = foldOut('owner@example.test');
    expect(within(form).getByRole('textbox', { name: 'E-Mail-Adresse' })).toHaveValue(
      'owner@example.test',
    );
    // The own profiles with every action (PRO-1 to PRO-3), names below the h3 (S-3).
    const mine = within(own).getByRole('region', { name: 'Meine Profile' });
    expect(within(mine).getByRole('heading', { level: 3, name: 'Meine Profile' })).toBeVisible();
    expect(within(mine).getByRole('button', { name: 'Profil hinzufügen' })).toBeVisible();
    const marco = await within(mine).findByRole('article', { name: 'Marco' });
    expect(within(marco).queryByRole('heading')).toBeNull();
    expect(within(marco).getByRole('button', { name: 'Bearbeiten' })).toBeVisible();
    expect(within(mine).getByRole('article', { name: 'Lena' })).toBeVisible();
    // The owner's own row offers neither a role action nor a removal: it is protected.
    expect(within(own).queryByRole('button', { name: /ernennen|entziehen|entfernen/ })).toBeNull();
    expect(
      within(rowOf('owner@example.test')).queryByRole('button', { name: /Weitere/ }),
    ).toBeNull();
  });

  it('folds another account out into its access and profile names; appoint and remove in the menu', async () => {
    mockApi(routes({ 'GET /admin/accounts': () => json([owner, helper, guest]) }));
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();

    const other = await openRow(user, 'gast@example.test');
    expect(
      within(other).getByRole('region', { name: 'Zugriff von gast@example.test' }),
    ).toBeVisible();
    const names = within(other).getByRole('region', { name: 'Profile von gast@example.test' });
    expect(within(names).getByText('Lena (Hauptprofil)')).toBeVisible();
    expect(within(names).getByText('Profile verwaltet jedes Konto selbst.')).toBeVisible();
    expect(within(names).queryByRole('button')).toBeNull();
    expect(within(other).queryByRole('region', { name: 'Konto ändern' })).toBeNull();
    // The fold-out keeps only the buttons of its form; appoint and remove are in the menu, the
    // removal under «Gefahr».
    expect(
      within(other)
        .getAllByRole('button')
        .map((button) => button.textContent),
    ).toEqual(['Zugriff speichern']);
    let menu = await openMenu(user, 'gast@example.test');
    expect(
      within(menu)
        .getAllByRole('menuitem')
        .map((item) => item.textContent),
    ).toEqual(['Zum Administrator ernennen', 'Konto entfernen']);
    expect(within(menu).getByText('Gefahr')).toBeVisible();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());

    // Another administrator: no access form (fixed at 18 and all libraries), the hint instead.
    const admin = await openRow(user, 'admin2@example.test');
    expect(within(admin).queryByRole('region', { name: /^Zugriff von/ })).toBeNull();
    expect(
      within(admin).getByText(/hat immer die Stufe «ab 18» und alle Bibliotheken/),
    ).toBeVisible();
    expect(within(admin).getByText('Sandra (Hauptprofil)')).toBeVisible();
    expect(within(admin).getByText('Kino')).toBeVisible();
    menu = await openMenu(user, 'admin2@example.test');
    expect(
      within(menu)
        .getAllByRole('menuitem')
        .map((item) => item.textContent),
    ).toEqual(['Rolle entziehen', 'Konto entfernen']);
  });

  it('changes the access of an account inline: rating, libraries and the three W-8 caps', async () => {
    const { calls } = mockApi(
      routes({ 'PATCH /admin/accounts/7': () => new Response(null, { status: 204 }) }),
    );
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();

    const other = await openRow(user, 'gast@example.test');
    const form = within(other).getByRole('region', { name: 'Zugriff von gast@example.test' });
    expect(within(form).getByRole('radio', { name: 'FSK 12' })).toBeChecked();
    expect(within(form).getByRole('checkbox', { name: 'Filme' })).toBeChecked();
    expect(within(form).getByText('Gilt für alle Profile dieses Kontos.')).toBeVisible();
    // W-8 is an account cap; the watch time is a profile setting and has no place here.
    expect(within(form).queryByLabelText('Schauzeit pro Tag (Minuten)')).not.toBeInTheDocument();
    expect(within(form).queryByRole('button', { name: 'Verwerfen' })).toBeNull();
    await user.click(within(form).getByRole('radio', { name: 'FSK 6' }));
    await user.click(within(form).getByRole('radio', { name: '480p' }));
    expect(within(form).getByRole('button', { name: 'Verwerfen' })).toBeVisible();
    await user.click(within(form).getByRole('button', { name: 'Zugriff speichern' }));
    expect(await screen.findByText('Zugriff von gast@example.test gespeichert.')).toBeVisible();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
      maxRating: 6,
      allLibraries: false,
      libraryIds: [1],
      limits: { maxHeight: 480, maxStreams: 2 },
    });
    // The draft is spent: «Verwerfen» goes, the focus stays on the save button.
    await waitFor(() =>
      expect(within(form).queryByRole('button', { name: 'Verwerfen' })).toBeNull(),
    );
    expect(within(form).getByRole('button', { name: 'Zugriff speichern' })).toHaveFocus();
  });

  it('«Zugriff speichern» without a change sends nothing and keeps the focus', async () => {
    const { calls } = mockApi(routes());
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();
    const other = await openRow(user, 'gast@example.test');
    const form = within(other).getByRole('region', { name: 'Zugriff von gast@example.test' });
    const save = within(form).getByRole('button', { name: 'Zugriff speichern' });
    await user.click(save);
    expect(save).toHaveFocus();
    expect(calls.some((call) => call.method === 'PATCH')).toBe(false);
  });

  it('keeps an access change made while its save waits for the server', async () => {
    let release = () => undefined as void;
    const answered = new Promise<void>((resolve) => {
      release = resolve;
    });
    const { calls } = mockApi(
      routes({
        'PATCH /admin/accounts/7': async () => {
          await answered;
          return new Response(null, { status: 204 });
        },
      }),
    );
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();
    const other = await openRow(user, 'gast@example.test');
    const form = within(other).getByRole('region', { name: 'Zugriff von gast@example.test' });
    await user.click(within(form).getByRole('radio', { name: 'FSK 6' }));
    await user.click(within(form).getByRole('button', { name: 'Zugriff speichern' }));
    await waitFor(() => expect(calls.some((call) => call.method === 'PATCH')).toBe(true));
    // Chosen while the save runs: it stays a draft once the answer is there.
    await user.click(within(form).getByRole('radio', { name: '480p' }));
    release();
    expect(await screen.findByText('Zugriff von gast@example.test gespeichert.')).toBeVisible();
    expect(within(form).getByRole('radio', { name: '480p' })).toBeChecked();
    expect(within(form).getByRole('button', { name: 'Verwerfen' })).toBeVisible();
  });

  it('keeps an unsaved access over folding and tabs, asks before leaving, and discards', async () => {
    const { calls } = mockApi(routes());
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();
    const access = () =>
      within(foldOut('gast@example.test')).getByRole('region', {
        name: 'Zugriff von gast@example.test',
      });

    await openRow(user, 'gast@example.test');
    await user.click(within(access()).getByRole('radio', { name: 'FSK 16' }));
    // Folding the row away and out again, and another tab and back: the draft stays (S-17).
    await user.click(toggleOf('gast@example.test'));
    await openRow(user, 'gast@example.test');
    expect(within(access()).getByRole('radio', { name: 'FSK 16' })).toBeChecked();
    await user.click(screen.getByRole('tab', { name: /^Einladungen/ }));
    await user.click(screen.getByRole('tab', { name: /^Konten/ }));
    expect(within(access()).getByRole('radio', { name: 'FSK 16' })).toBeChecked();

    // Leaving the page with the draft asks; staying keeps it.
    await user.click(within(await findAdminTabs()).getByRole('link', { name: /^Geräte/ }));
    const leave = await screen.findByRole('alertdialog', {
      name: 'Seite mit ungespeicherten Änderungen verlassen?',
    });
    await user.click(within(leave).getByRole('button', { name: 'Auf der Seite bleiben' }));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
    expect(screen.getByRole('heading', { level: 1, name: 'Konten' })).toBeVisible();

    // «Verwerfen» takes the stored values back; nothing was sent.
    await user.click(within(access()).getByRole('button', { name: 'Verwerfen' }));
    expect(within(access()).getByRole('radio', { name: 'FSK 12' })).toBeChecked();
    expect(within(access()).queryByRole('button', { name: 'Verwerfen' })).toBeNull();
    expect(within(access()).getByRole('button', { name: 'Zugriff speichern' })).toHaveFocus();
    expect(calls.some((call) => call.method === 'PATCH')).toBe(false);
  });

  it('appoints and removes, and says what the server answered', async () => {
    let roleAnswer = () => new Response(null, { status: 204 });
    let listed = [owner, guest];
    const { calls } = mockApi(
      routes({
        'GET /admin/accounts': () => json(listed),
        'PUT /admin/accounts/7/role': () => roleAnswer(),
        'DELETE /admin/accounts/7': () => {
          listed = [owner];
          return new Response(null, { status: 204 });
        },
      }),
    );
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();
    await pick(user, 'gast@example.test', 'Zum Administrator ernennen');
    const confirm = await screen.findByRole('alertdialog', {
      name: 'gast@example.test zum Administrator ernennen?',
    });
    expect(confirm).toHaveTextContent('«ab 18»');
    await user.click(within(confirm).getByRole('button', { name: 'Ernennen' }));
    await waitFor(() =>
      expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({ role: 'admin' }),
    );
    expect(await screen.findByText('gast@example.test ist jetzt Administrator.')).toBeVisible();
    // The confirmation hands the focus back to the menu button of the row.
    const more = within(rowOf('gast@example.test')).getByRole('button', {
      name: 'Weitere Aktionen für gast@example.test',
    });
    await waitFor(() => expect(more).toHaveFocus());

    // The server has the last word: a refusal is shown, not swallowed.
    roleAnswer = () => problem(409, 'last_admin');
    await pick(user, 'gast@example.test', 'Zum Administrator ernennen');
    const again = await screen.findByRole('alertdialog', {
      name: 'gast@example.test zum Administrator ernennen?',
    });
    await user.click(within(again).getByRole('button', { name: 'Ernennen' }));
    expect(
      await screen.findByText('Das ist der letzte Administrator. Ernenne zuerst einen zweiten.'),
    ).toBeVisible();

    await pick(user, 'gast@example.test', 'Konto entfernen');
    const removal = await screen.findByRole('alertdialog', {
      name: 'Konto gast@example.test entfernen?',
    });
    expect(removal).toHaveTextContent('enden sofort');
    await user.click(within(removal).getByRole('button', { name: 'Konto entfernen' }));
    await waitFor(() => expect(calls.some((call) => call.method === 'DELETE')).toBe(true));
    expect(await screen.findByText('Konto gast@example.test entfernt.')).toBeVisible();
    // The row went with its buttons: the h1 takes the focus (ALL-2).
    await waitFor(() =>
      expect(within(table()).queryByRole('rowheader', { name: 'gast@example.test' })).toBeNull(),
    );
    await waitFor(() =>
      expect(screen.getByRole('heading', { level: 1, name: 'Konten' })).toHaveFocus(),
    );
  });

  it('hides the role actions from an administrator that is not the owner', async () => {
    const { calls } = mockApi(
      routes({
        'GET /auth/session': () =>
          json({ ...session, account: { ...session.account, isOwner: false } }),
      }),
    );
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();
    const other = await openRow(user, 'gast@example.test');
    // Access and removal stay: they are administration, not ownership.
    expect(
      within(other).getByRole('region', { name: 'Zugriff von gast@example.test' }),
    ).toBeVisible();
    const menu = await openMenu(user, 'gast@example.test');
    expect(
      within(menu)
        .getAllByRole('menuitem')
        .map((item) => item.textContent),
    ).toEqual(['Konto entfernen']);
    expect(calls.some((call) => call.method === 'PUT')).toBe(false);
  });

  it('changes the e-mail with the current password; the session follows', async () => {
    const changed = { ...session, account: { ...session.account, email: 'neu@example.test' } };
    const { calls } = mockApi(routes({ 'PUT /auth/account': () => json(changed) }));
    const { user, form } = await openOwn();
    const email = within(form).getByRole('textbox', { name: 'E-Mail-Adresse' });
    expect(email).toHaveValue('owner@example.test');
    await fill(user, email, 'neu@example.test');
    await fill(user, within(form).getByLabelText(/^Aktuelles Passwort/), 'geheim-0123456');
    await user.click(within(form).getByRole('button', { name: 'Speichern' }));

    expect(await screen.findByText('Dein Konto ist gespeichert.')).toBeVisible();
    const put = calls.find((call) => call.method === 'PUT' && call.path === '/auth/account');
    expect(put?.body).toEqual({ email: 'neu@example.test', currentPassword: 'geheim-0123456' });
    // The draft is spent: the current password is empty again, the focus stays on the button.
    await waitFor(() => expect(within(form).getByLabelText(/^Aktuelles Passwort/)).toHaveValue(''));
    expect(within(form).getByRole('button', { name: 'Speichern' })).toHaveFocus();
  });

  it('keeps what is typed into the own account while its save waits for the server', async () => {
    let release = () => undefined as void;
    const answered = new Promise<void>((resolve) => {
      release = resolve;
    });
    const changed = { ...session, account: { ...session.account, email: 'neu@example.test' } };
    const { calls } = mockApi(
      routes({
        'PUT /auth/account': async () => {
          await answered;
          return json(changed);
        },
      }),
    );
    const { user, form } = await openOwn();
    const email = within(form).getByRole('textbox', { name: 'E-Mail-Adresse' });
    await fill(user, email, 'neu@example.test');
    await fill(user, within(form).getByLabelText(/^Aktuelles Passwort/), 'geheim-0123456');
    await user.click(within(form).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(calls.some((call) => call.method === 'PUT')).toBe(true));
    // Typed while the save runs: it stays a draft once the answer is there.
    await user.type(email, 'x');
    release();
    expect(await screen.findByText('Dein Konto ist gespeichert.')).toBeVisible();
    expect(email).toHaveValue('neu@example.testx');
    expect(within(form).getByRole('button', { name: 'Verwerfen' })).toBeVisible();
    // The kept draft holds no password: the sent one is used up.
    expect(within(form).getByLabelText(/^Aktuelles Passwort/)).toHaveValue('');
  });

  it('sends a new password only with a matching repeat of at least 10 characters', async () => {
    const { calls } = mockApi(routes({ 'PUT /auth/account': () => json(session) }));
    const { user, form } = await openOwn();
    await fill(user, within(form).getByLabelText('Neues Passwort'), 'kurz');
    await fill(user, within(form).getByLabelText(/^Aktuelles Passwort/), 'geheim-0123456');
    await user.click(within(form).getByRole('button', { name: 'Speichern' }));
    expect(await within(form).findByText('Mindestens 10 Zeichen.')).toBeVisible();

    const fresh = within(form).getByLabelText('Neues Passwort');
    await fill(user, fresh, 'neues-passwort-42');
    await fill(
      user,
      within(form).getByLabelText('Neues Passwort wiederholen'),
      'neues-passwort-43',
    );
    await user.click(within(form).getByRole('button', { name: 'Speichern' }));
    expect(await within(form).findByText('Die Passwörter stimmen nicht überein.')).toBeVisible();
    expect(calls.some((call) => call.method === 'PUT')).toBe(false);

    const repeat = within(form).getByLabelText('Neues Passwort wiederholen');
    await fill(user, repeat, 'neues-passwort-42');
    await user.click(within(form).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Dein Konto ist gespeichert.')).toBeVisible();
    expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({
      currentPassword: 'geheim-0123456',
      newPassword: 'neues-passwort-42',
    });
  });

  it('says so when nothing changed, without asking the server', async () => {
    const { calls } = mockApi(routes());
    const { user, form } = await openOwn();
    await fill(user, within(form).getByLabelText(/^Aktuelles Passwort/), 'geheim-0123456');
    await user.click(within(form).getByRole('button', { name: 'Speichern' }));
    expect(
      await within(form).findByText('Ändere die E-Mail-Adresse oder gib ein neues Passwort ein.'),
    ).toBeVisible();
    expect(calls.some((call) => call.method === 'PUT')).toBe(false);
  });

  it('shows a wrong current password and a taken e-mail at their fields', async () => {
    let answer = problem(401, 'invalid_credentials');
    mockApi(routes({ 'PUT /auth/account': () => answer }));
    const { user, form } = await openOwn();
    const email = within(form).getByRole('textbox', { name: 'E-Mail-Adresse' });
    await fill(user, email, 'gast@example.test');
    await fill(user, within(form).getByLabelText(/^Aktuelles Passwort/), 'falsch-0123456');
    await user.click(within(form).getByRole('button', { name: 'Speichern' }));
    expect(await within(form).findByText('Das aktuelle Passwort stimmt nicht.')).toBeVisible();
    expect(within(form).getByLabelText(/^Aktuelles Passwort/)).toHaveAttribute(
      'aria-invalid',
      'true',
    );

    // The field stays marked until it changes; the next try goes with the right password.
    answer = problem(409, 'email_taken');
    const current = within(form).getByLabelText(/^Aktuelles Passwort/);
    await fill(user, current, 'geheim-0123456');
    // The verdict was about the old value: editing removes it, so Enter submits again.
    expect(within(form).queryByText('Das aktuelle Passwort stimmt nicht.')).toBeNull();
    expect(current).not.toHaveAttribute('aria-invalid', 'true');
    await user.click(within(form).getByRole('button', { name: 'Speichern' }));
    expect(
      await within(form).findByText('Diese E-Mail-Adresse gehört schon zu einem anderen Konto.'),
    ).toBeVisible();
    expect(email).toHaveAttribute('aria-invalid', 'true');
    // «Verwerfen» takes the stored address back.
    await user.click(within(form).getByRole('button', { name: 'Verwerfen' }));
    expect(within(form).getByRole('textbox', { name: 'E-Mail-Adresse' })).toHaveValue(
      'owner@example.test',
    );
  });

  it('opens the own account at «Meine Profile» from `?item=me`; an unknown item leaves the address', async () => {
    mockApi(routes());
    const { router } = renderApp('/admin/accounts?item=me#meine-profile');
    await screen.findByRole('table', { name: 'Konten' });
    await waitFor(() =>
      expect(toggleOf('owner@example.test')).toHaveAttribute('aria-expanded', 'true'),
    );
    expect(toggleOf('gast@example.test')).toHaveAttribute('aria-expanded', 'false');
    const mine = within(foldOut('owner@example.test')).getByRole('region', {
      name: 'Meine Profile',
    });
    expect(mine).toHaveAttribute('id', 'meine-profile');
    expect(await within(mine).findByRole('article', { name: 'Lena' })).toBeVisible();
    // The area's tabs mark «Konten»: the profiles are a part of it.
    const tabs = await findAdminTabs();
    expect(within(tabs).getByRole('link', { name: /^Konten/ })).toHaveAttribute(
      'aria-current',
      'page',
    );

    await act(() => router.navigate({ href: '/admin/accounts?item=999&tab=bogus' }));
    await waitFor(() => expect(router.state.location.search).toEqual({}));
    expect(within(await findAdminTabs()).getByRole('link', { name: /^Konten/ })).toHaveAttribute(
      'aria-current',
      'page',
    );
    expect(screen.getByRole('tab', { name: /^Konten/ })).toHaveAttribute('aria-selected', 'true');
  });

  it('manages the own profiles in «Konten»: create in the dialog, the table follows', async () => {
    let listed = profiles;
    let accounts = [owner, guest];
    const { calls } = mockApi(
      routes({
        'GET /profiles': () => json(listed),
        'GET /admin/accounts': () => json(accounts),
        'POST /profiles': () => {
          const created = { ...profiles[1]!, id: 7, name: 'Kind', isPrimary: false };
          listed = [...profiles, created];
          accounts = [
            {
              ...owner,
              profiles: [
                ...owner.profiles,
                { id: 7, name: 'Kind', maxRating: 12, isPrimary: false },
              ],
            },
            guest,
          ];
          return json(created, 201);
        },
      }),
    );
    renderApp('/admin/accounts?item=me');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();
    const mine = await waitFor(() =>
      within(foldOut('owner@example.test')).getByRole('region', { name: 'Meine Profile' }),
    );
    await within(mine).findByRole('article', { name: 'Lena' });
    await user.click(within(mine).getByRole('button', { name: 'Profil hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Neues Profil' });
    await fill(user, within(dialog).getByLabelText('Name'), 'Kind');
    await user.click(within(dialog).getByRole('button', { name: 'Profil anlegen' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.method === 'POST')?.body).toMatchObject({ name: 'Kind' });
    expect(await within(mine).findByRole('article', { name: 'Kind' })).toBeVisible();
    await waitFor(() =>
      expect(within(rowOf('owner@example.test')).getAllByRole('cell')[2]).toHaveTextContent(
        'Marco (Hauptprofil), Kinder, Kind',
      ),
    );
  });

  it('clears the passwords when the own row folds away; the typed e-mail stays', async () => {
    mockApi(routes());
    const { user, form } = await openOwn();
    const email = within(form).getByRole('textbox', { name: 'E-Mail-Adresse' });
    await fill(user, email, 'neu@example.test');
    await fill(user, within(form).getByLabelText('Neues Passwort'), 'neues-passwort-42');
    await fill(
      user,
      within(form).getByLabelText('Neues Passwort wiederholen'),
      'neues-passwort-42',
    );
    await fill(user, within(form).getByLabelText(/^Aktuelles Passwort/), 'geheim-0123456');

    await user.click(toggleOf('owner@example.test'));
    const again = within(await openRow(user, 'owner@example.test')).getByRole('region', {
      name: 'Konto ändern',
    });
    expect(within(again).getByRole('textbox', { name: 'E-Mail-Adresse' })).toHaveValue(
      'neu@example.test',
    );
    expect(within(again).getByLabelText('Neues Passwort')).toHaveValue('');
    expect(within(again).queryByLabelText('Neues Passwort wiederholen')).toBeNull();
    expect(within(again).getByLabelText(/^Aktuelles Passwort/)).toHaveValue('');
    // The e-mail is still a draft.
    expect(within(again).getByRole('button', { name: 'Verwerfen' })).toBeVisible();
  });

  it('empties the password fields after a save and keeps no password in the mutation cache', async () => {
    const { calls } = mockApi(routes({ 'PUT /auth/account': () => json(session) }));
    const { queryClient } = renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();
    const form = within(await openRow(user, 'owner@example.test')).getByRole('region', {
      name: 'Konto ändern',
    });
    await fill(user, within(form).getByLabelText('Neues Passwort'), 'neues-passwort-42');
    await fill(
      user,
      within(form).getByLabelText('Neues Passwort wiederholen'),
      'neues-passwort-42',
    );
    await fill(user, within(form).getByLabelText(/^Aktuelles Passwort/), 'geheim-0123456');
    await user.click(within(form).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Dein Konto ist gespeichert.')).toBeVisible();
    expect(calls.some((call) => call.method === 'PUT')).toBe(true);
    await waitFor(() => expect(within(form).getByLabelText('Neues Passwort')).toHaveValue(''));
    expect(within(form).queryByLabelText('Neues Passwort wiederholen')).toBeNull();
    expect(within(form).getByLabelText(/^Aktuelles Passwort/)).toHaveValue('');
    const cached = JSON.stringify(
      queryClient
        .getMutationCache()
        .getAll()
        .map((mutation) => mutation.state.variables ?? null),
    );
    expect(cached).not.toContain('geheim-0123456');
    expect(cached).not.toContain('neues-passwort-42');
  });

  it('shows the tabs when only the account list failed, with its error and retry in «Konten»', async () => {
    let fail = true;
    mockApi(
      routes({
        'GET /admin/accounts': () => (fail ? problem(500, 'internal') : json([owner, guest])),
        'GET /admin/invitations': () => json([invitation()]),
      }),
    );
    renderApp('/admin/accounts');
    const user = userEvent.setup();
    const panel = await screen.findByRole('tabpanel', { name: /^Konten/ });
    const retry = await within(panel).findByRole('button', { name: 'Erneut versuchen' });
    expect(screen.getByRole('tab', { name: /^Einladungen/ })).toHaveTextContent('1 offen');
    fail = false;
    await user.click(retry);
    expect(await screen.findByRole('table', { name: 'Konten' })).toBeVisible();
  });

  it('is for administrators only', async () => {
    const { calls } = mockApi({
      ...signedIn,
      'GET /auth/session': () =>
        json({ ...session, account: { ...session.account, role: 'user', isOwner: false } }),
    });
    renderApp('/admin/accounts');
    expect(await screen.findByText('Nur für Administratoren')).toBeVisible();
    expect(calls.some((call) => call.path.startsWith('/admin/'))).toBe(false);
  });
});

// K-6 with ADR 0014: an account comes into being through an invitation and nothing else, so the
// one button that creates one sits in the page header, and the links it produced in their tab.
describe('invitations (K-6, KON-1, KON-5)', { timeout: 15_000 }, () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  const invitationTable = () => screen.getByRole('table', { name: 'Bestehende Einladungen' });

  it('creates an invitation in the dialog and shows the full link once, with a copy button', async () => {
    const created = {
      ...invitation({
        id: 2,
        note: 'Tante Rosa',
        maxRating: 16,
        allLibraries: false,
        libraryIds: [2],
      }),
      url: '/invite/geheimes-token',
      token: 'geheimes-token',
    };
    let listed: Invitation[] = [];
    const { calls } = mockApi({
      ...routes(),
      'GET /admin/invitations': () => json(listed),
      'POST /admin/invitations': () => {
        listed = [created];
        return json(created, 201);
      },
    });
    const { queryClient } = renderApp('/admin/accounts');
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, 'writeText');

    const invite = await screen.findByRole('button', { name: 'Konto einladen' });
    await waitFor(() => expect(invite).toBeEnabled());
    await user.click(invite);
    const dialog = await screen.findByRole('dialog', { name: 'Konto einladen' });
    await fill(user, within(dialog).getByLabelText(/Für wen ist der Link/), 'Tante Rosa');
    await user.click(within(dialog).getByRole('radio', { name: 'FSK 16' }));
    await user.click(within(dialog).getByRole('radio', { name: 'Auswahl' }));
    await user.click(within(dialog).getByRole('checkbox', { name: 'Serien' }));
    await user.click(within(dialog).getByRole('button', { name: 'Einladung erstellen' }));

    const link = await within(dialog).findByLabelText('Einladungslink');
    expect(link).toHaveValue(`${window.location.origin}/invite/geheimes-token`);
    expect(link).toHaveAttribute('readonly');
    expect(within(dialog).getByText(/nur dieses eine Mal angezeigt/)).toBeVisible();
    expect(calls.find((call) => call.method === 'POST')?.body).toEqual({
      note: 'Tante Rosa',
      maxRating: 16,
      allLibraries: false,
      libraryIds: [2],
    });
    // The one-time link lives in the dialog only, never in the mutation cache.
    await waitFor(() =>
      expect(
        JSON.stringify(
          queryClient
            .getMutationCache()
            .getAll()
            .map((mutation) => mutation.state),
        ),
      ).not.toContain('/invite/'),
    );

    await user.click(within(dialog).getByRole('button', { name: 'Link kopieren' }));
    expect(writeText).toHaveBeenCalledWith(`${window.location.origin}/invite/geheimes-token`);
    expect(await within(dialog).findByText('Link kopiert.')).toBeVisible();

    // "Fertig" closes the dialog onto its button; the new row is in the tab «Einladungen», the
    // link itself is not part of it.
    await user.click(within(dialog).getByRole('button', { name: 'Fertig' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Konto einladen' })).toHaveFocus(),
    );
    expect(screen.getByRole('tab', { name: /^Einladungen/ })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    expect(await within(invitationTable()).findByText('Tante Rosa')).toBeVisible();
    expect(within(invitationTable()).queryByText(/geheimes-token/)).not.toBeInTheDocument();
  });

  it('selects the link for Ctrl+C when the clipboard is not available', async () => {
    mockApi({
      ...routes(),
      'POST /admin/invitations': () =>
        json({ ...invitation(), url: '/invite/abc', token: 'abc' }, 201),
    });
    renderApp('/admin/accounts');
    const user = userEvent.setup();
    vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(new Error('not allowed'));

    const invite = await screen.findByRole('button', { name: 'Konto einladen' });
    await waitFor(() => expect(invite).toBeEnabled());
    await user.click(invite);
    await user.click(await screen.findByRole('button', { name: 'Einladung erstellen' }));
    await user.click(await screen.findByRole('button', { name: 'Link kopieren' }));
    expect(await screen.findByText(/Kopieren nicht möglich/)).toBeVisible();
    expect(screen.getByLabelText('Einladungslink')).toHaveFocus();
  });

  /** Creates an invitation through the dialog with the public address answered by `share`. */
  async function invite(share: Routes[string], { fakeTimers = false } = {}) {
    mockApi(
      routes({
        'GET /server/share': share,
        'POST /admin/invitations': () =>
          json({ ...invitation(), url: '/invite/abc', token: 'abc' }, 201),
      }),
    );
    const view = renderApp('/admin/accounts');
    const user = userEvent.setup();
    const button = await screen.findByRole('button', { name: 'Konto einladen' });
    await waitFor(() => expect(button).toBeEnabled());
    await user.click(button);
    const dialog = await screen.findByRole('dialog', { name: 'Konto einladen' });
    // Only from here on: the deadline of the link starts with the created invitation.
    if (fakeTimers) vi.useFakeTimers({ shouldAdvanceTime: true });
    await user.click(within(dialog).getByRole('button', { name: 'Einladung erstellen' }));
    return { ...view, user, dialog };
  }

  it('the link takes the public address, although the page is open at another one (concept 35)', async () => {
    const { dialog, user } = await invite(() => json({ publicUrl: PUBLIC, serverKey: SERVER_KEY }));
    expect(await within(dialog).findByLabelText('Einladungslink')).toHaveValue(
      `${PUBLIC}/invite/abc`,
    );
    expect(within(dialog).queryByText(/gerade verbunden/)).toBeNull();
    // The server code is folded away and says that it is not the link.
    const toggle = within(dialog).getByRole('button', { name: 'Server-Code für die Handy-App' });
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    await user.click(toggle);
    expect(
      within(dialog).getByRole('img', { name: `QR-Code mit der Adresse ${PUBLIC}` }),
    ).toBeVisible();
    // The dialog says what happened, and above the code that it is not the link.
    expect(dialog).toHaveAccessibleName('Einladung erstellt');
    const notTheLink = within(dialog).getByText(/ersetzt den Einladungslink nicht/);
    expect(notTheLink).toBeVisible();
    expect(
      notTheLink.compareDocumentPosition(within(dialog).getByRole('img', { name: /^QR-Code/ })),
    ).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    expect(within(dialog).getByText(/scannt diesen Code in der Slouchcat-App/)).toBeVisible();
  });

  it('without a public address the link takes the own one, with the hint and the way to set it', async () => {
    const { dialog, user, router } = await invite(() => json({ serverKey: SERVER_KEY }));
    expect(await within(dialog).findByLabelText('Einladungslink')).toHaveValue(
      `${window.location.origin}/invite/abc`,
    );
    expect(within(dialog).getByText(/über die du gerade verbunden bist/)).toBeVisible();
    // In a new tab: leaving the page would lose the link.
    const settings = within(dialog).getByRole('link', { name: 'Öffentliche Adresse eintragen' });
    expect(settings).toHaveAttribute('href', '/admin/integrations');
    expect(settings).toHaveAttribute('target', '_blank');
    await user.click(settings);
    expect(router.state.location.pathname).toBe('/admin/accounts');
    expect(within(dialog).getByLabelText('Einladungslink')).toHaveValue(
      `${window.location.origin}/invite/abc`,
    );
  });

  it('a failed answer gives the own address with a warning; a later answer does not swap the link', async () => {
    let fail = true;
    const { dialog, queryClient } = await invite(() =>
      fail ? problem(500, 'internal') : json({ publicUrl: PUBLIC, serverKey: SERVER_KEY }),
    );
    const own = `${window.location.origin}/invite/abc`;
    const link = await within(dialog).findByLabelText('Einladungslink');
    expect(link).toHaveValue(own);
    expect(within(dialog).getByText(/liess sich nicht laden/)).toBeVisible();
    fail = false;
    await act(() => queryClient.refetchQueries({ queryKey: ['server-share'] }));
    expect(queryClient.getQueryData(['server-share'])).toMatchObject({ publicUrl: PUBLIC });
    expect(link).toHaveValue(own);
  });

  it('shows no link before the address is known', async () => {
    let answer: (response: Response) => void = () => undefined;
    const { dialog } = await invite(() => new Promise<Response>((resolve) => (answer = resolve)));
    const waiting = await within(dialog).findByText('Der Link wird vorbereitet …');
    await waitFor(() => expect(waiting).toHaveFocus());
    expect(within(dialog).queryByLabelText('Einladungslink')).toBeNull();
    answer(json({ publicUrl: PUBLIC, serverKey: SERVER_KEY }));
    const link = await within(dialog).findByLabelText('Einladungslink');
    expect(link).toHaveValue(`${PUBLIC}/invite/abc`);
    expect(link).toHaveFocus();
  });

  it('an answer that never comes: after five seconds the link takes the own address for good', async () => {
    let answer: (response: Response) => void = () => undefined;
    const { dialog } = await invite(() => new Promise<Response>((resolve) => (answer = resolve)), {
      fakeTimers: true,
    });
    await within(dialog).findByText('Der Link wird vorbereitet …');
    expect(dialog).toHaveAccessibleName('Konto einladen');
    await act(() => vi.advanceTimersByTimeAsync(4000));
    expect(within(dialog).queryByLabelText('Einladungslink')).toBeNull();
    await act(() => vi.advanceTimersByTimeAsync(1000));
    const link = within(dialog).getByLabelText('Einladungslink');
    const own = `${window.location.origin}/invite/abc`;
    expect(link).toHaveValue(own);
    expect(link).toHaveFocus();
    expect(dialog).toHaveAccessibleName('Einladung erstellt');
    expect(within(dialog).getByText(/liess sich nicht laden/)).toBeVisible();
    await act(async () => {
      answer(json({ publicUrl: PUBLIC, serverKey: SERVER_KEY }));
      await vi.advanceTimersByTimeAsync(100);
    });
    expect(link).toHaveValue(own);
  });

  it('after a failed answer the code says itself that it carries the own address', async () => {
    // A page at localhost has no address for a code: this one is open in the home network.
    const { jsdom } = globalThis as unknown as {
      jsdom: { reconfigure: (settings: { url: string }) => void };
    };
    const before = window.location.href;
    jsdom.reconfigure({ url: 'http://192.168.1.20:8096/' });
    onTestFinished(() => jsdom.reconfigure({ url: before }));
    let fail = true;
    const { dialog, user } = await invite(() => {
      if (!fail) return json({ serverKey: SERVER_KEY });
      fail = false;
      return problem(500, 'internal');
    });
    await within(dialog).findByText(/liess sich nicht laden/);
    await user.click(within(dialog).getByRole('button', { name: 'Server-Code für die Handy-App' }));
    expect(
      await within(dialog).findByRole('img', {
        name: 'QR-Code mit der Adresse http://192.168.1.20:8096',
      }),
    ).toBeVisible();
    expect(within(dialog).getByText(/über die du gerade verbunden bist/)).toBeVisible();
    // The way to set a public one opens in a new tab here too.
    expect(
      within(dialog).getByRole('link', { name: 'Öffentliche Adresse eintragen' }),
    ).toHaveAttribute('target', '_blank');
  });

  it('«Server-Code zeigen» never shows an answer from before, nor scanning without a code', async () => {
    let answer: (response: Response) => void = () => undefined;
    mockApi(
      routes({
        'GET /server/share': () => new Promise<Response>((resolve) => (answer = resolve)),
      }),
    );
    const { queryClient } = renderApp('/admin/accounts');
    queryClient.setQueryData(['server-share'], {
      publicUrl: 'https://alt.example.org',
      serverKey: SERVER_KEY,
    });
    const user = userEvent.setup();
    const button = await screen.findByRole('button', { name: 'Server-Code zeigen' });
    await user.click(button);
    const dialog = await screen.findByRole('dialog', { name: 'Server-Code für die Handy-App' });
    expect(within(dialog).queryByRole('img')).toBeNull();
    await act(async () => {
      answer(problem(500, 'internal'));
      await Promise.resolve();
    });
    const retry = await within(dialog).findByRole('button', { name: 'Erneut versuchen' });
    expect(within(dialog).queryByRole('img')).toBeNull();
    await user.click(retry);
    await act(async () => {
      answer(json({ publicUrl: PUBLIC, serverKey: '' }));
      await Promise.resolve();
    });
    expect(await within(dialog).findByLabelText('Adresse des Servers')).toHaveValue(PUBLIC);
    expect(within(dialog).getByText(/trägt diese Adresse in der Slouchcat-App ein/)).toBeVisible();
    expect(within(dialog).queryByText(/scannt diesen Code/)).toBeNull();
  });

  it('«Server-Code zeigen» opens the code and gives the focus back', async () => {
    mockApi(
      routes({ 'GET /server/share': () => json({ publicUrl: PUBLIC, serverKey: SERVER_KEY }) }),
    );
    renderApp('/admin/accounts');
    const user = userEvent.setup();
    const button = await screen.findByRole('button', { name: 'Server-Code zeigen' });
    await user.click(button);
    const dialog = await screen.findByRole('dialog', { name: 'Server-Code für die Handy-App' });
    expect(await within(dialog).findByRole('img', { name: /^QR-Code/ })).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Schliessen' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await waitFor(() => expect(button).toHaveFocus());
  });

  it('lists invitations with their state and revokes an open one after confirmation', async () => {
    let listed = [
      invitation(),
      invitation({ id: 2, note: 'Max', state: 'used', usedByEmail: 'max@example.test' }),
      invitation({ id: 3, note: undefined, state: 'expired' }),
      invitation({ id: 4, note: 'Alt', state: 'revoked' }),
    ];
    const { calls } = mockApi({
      ...routes({ 'GET /admin/invitations': () => json(listed) }),
      'DELETE /admin/invitations/1': () => {
        listed = listed.map((item) => (item.id === 1 ? { ...item, state: 'revoked' } : item));
        return new Response(null, { status: 204 });
      },
    });
    renderApp('/admin/accounts?tab=invitations');
    const user = userEvent.setup();

    const list = await screen.findByRole('table', { name: 'Bestehende Einladungen' });
    expect(
      within(list)
        .getAllByRole('columnheader')
        .map((cell) => cell.textContent),
    ).toEqual([
      'Notiz',
      'Zustand',
      'Altersstufe',
      'Bibliotheken',
      'Gültig bis / angenommen',
      'Aktionen',
    ]);
    expect(within(list).getByText('Offen')).toBeVisible();
    expect(within(list).getByText('Benutzt')).toBeVisible();
    expect(within(list).getByText('Abgelaufen')).toBeVisible();
    expect(within(list).getByText('Widerrufen', { selector: 'span' })).toBeVisible();
    expect(within(list).getByText('Angenommen von max@example.test')).toBeVisible();
    expect(within(list).getByText('Ohne Notiz')).toBeVisible();
    // Only the open invitation can be revoked.
    expect(within(list).getAllByRole('button', { name: 'Widerrufen' })).toHaveLength(1);

    await user.click(within(list).getByRole('button', { name: 'Widerrufen' }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Einladung widerrufen?' });
    await user.click(within(dialog).getByRole('button', { name: 'Widerrufen' }));
    await waitFor(() => expect(calls.some((call) => call.method === 'DELETE')).toBe(true));
    expect(await screen.findByText('Einladung «Oma» widerrufen.')).toBeVisible();
    await waitFor(() =>
      expect(within(invitationTable()).queryByRole('button', { name: 'Widerrufen' })).toBeNull(),
    );
    // Its button went: the h1 takes the focus.
    await waitFor(() =>
      expect(screen.getByRole('heading', { level: 1, name: 'Konten' })).toHaveFocus(),
    );
  });

  it('offers no invitation while the library list is missing, so no right is widened', async () => {
    const { calls } = mockApi({
      ...routes({ 'GET /libraries': () => problem(500, 'internal') }),
      'POST /admin/invitations': () => json({ ...invitation(), url: '/invite/x', token: 'x' }, 201),
    });
    renderApp('/admin/accounts');

    expect(await screen.findByText('Die Bibliotheken konnten nicht geladen werden.')).toBeVisible();
    expect(await screen.findByRole('button', { name: 'Konto einladen' })).toBeDisabled();
    // Nor an access form: a missing list never reads as «no restriction».
    await screen.findByRole('table', { name: 'Konten' });
    const other = await openRow(userEvent.setup(), 'gast@example.test');
    expect(within(other).queryByRole('region', { name: /^Zugriff von/ })).toBeNull();
    expect(calls.some((call) => call.method === 'POST' || call.method === 'PATCH')).toBe(false);
  });
});

describe('admin accounts › wishes (concept 25, M-26)', { timeout: 15_000 }, () => {
  afterEach(() => vi.unstubAllGlobals());

  const wishSettings = {
    enabled: true,
    allowMovies: true,
    allowShows: true,
    fromSearch: true,
    fromDetail: true,
    alreadyRequested: 'join',
    unmapped: 'fallback',
    newAccountsCanRequest: true,
    allowWithdraw: true,
    pinExternalHideTitle: true,
    provisionAccounts: true,
    syncPassword: true,
    defaultLimit: { movie: { limit: 10, days: 7 }, tv: { limit: 5, days: 7 } },
  };
  const effective = { movie: { limit: 10, days: 7 }, tv: { limit: 5, days: 7 } };
  // A guest with the right has no age limit (ADR 0045).
  const wishGuest: AdminAccount = {
    ...guest,
    maxRating: 18,
    canRequest: true,
    wishState: 'allowed',
    wishLimit: { mode: 'default', effective, seerrAdmin: false },
    seerrUser: {
      id: 4,
      displayName: 'grosseltern',
      state: 'created',
      passwordState: 'synced',
    },
  };
  const wishRoutes = (extra: Routes = {}): Routes =>
    routes({
      'GET /admin/accounts': () =>
        json([
          {
            ...owner,
            canRequest: true,
            wishState: 'mapping_missing',
            wishLimit: { mode: 'default', effective, seerrAdmin: true },
            seerrUser: {
              id: 1,
              displayName: 'seerr-admin',
              state: 'linked',
              passwordState: 'admin',
              linkedBy: 'admin',
              linkedAt: '2026-11-17T08:00:00Z',
            },
          },
          wishGuest,
        ]),
      'GET /admin/wishes/settings': () => json(wishSettings),
      'GET /admin/seerr/status': () =>
        json({
          state: 'connected',
          instanceChanged: false,
          tested: true,
          counts: { open: 0, queued: 0, unmapped: 0 },
          log: [],
        }),
      ...extra,
    });

  it('names the wish state per account and the Seerr user with the way to change it', async () => {
    mockApi(wishRoutes());
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    expect(within(rowOf('gast@example.test')).getByText('Erlaubt')).toBeVisible();
    expect(within(rowOf('owner@example.test')).getByText('Ohne Seerr-Benutzer')).toBeVisible();
    const other = await openRow(userEvent.setup(), 'gast@example.test');
    expect(
      within(other).getByText(/Seerr-Benutzer: grosseltern · eröffnet · Passwort abgeglichen/),
    ).toBeVisible();
    expect(within(other).getByRole('link', { name: 'Ändern' })).toHaveAttribute(
      'href',
      '/admin/wishes?tab=seerr-benutzer&item=7',
    );
    expect(document.body.textContent).not.toContain('{{');
  });

  it('saves the request right with «Zugriff» and an own limit afterwards', async () => {
    const { calls } = mockApi(
      wishRoutes({
        'PATCH /admin/accounts/7': () => new Response(null, { status: 204 }),
        'PUT /admin/accounts/7/wish-limit': () =>
          json({
            mode: 'custom',
            movie: { limit: 3, days: 14 },
            tv: { limit: 5, days: 7 },
            effective,
            seerrAdmin: false,
          }),
      }),
    );
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();
    const other = await openRow(user, 'gast@example.test');
    const form = within(other).getByRole('region', { name: 'Zugriff von gast@example.test' });
    // «Standard» names the default of the wish settings.
    expect(
      await within(form).findByText(/Wie unter Wünsche › Einstellungen: 10 Filme \/ 7 Tage/),
    ).toBeVisible();
    await user.click(within(form).getByRole('switch', { name: 'Darf Titel anfordern' }));
    expect(
      within(form).getByText('Die Rechte von «grosseltern» in Seerr werden angepasst.'),
    ).toBeVisible();
    await user.click(within(form).getByRole('radio', { name: 'Eigenes' }));
    await fill(user, within(form).getByLabelText('Filme: Anzahl'), '3');
    await fill(user, within(form).getByLabelText('Filme: Tage'), '14');
    await user.click(within(form).getByRole('button', { name: 'Zugriff speichern' }));
    expect(await screen.findByText('Zugriff von gast@example.test gespeichert.')).toBeVisible();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toMatchObject({
      canRequest: false,
    });
    expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({
      mode: 'custom',
      movie: { limit: 3, days: 14 },
      tv: { limit: 5, days: 7 },
    });
  });

  it('locks the request right of an account with an age limit and shows it coming back (ADR 0045)', async () => {
    const { calls } = mockApi(
      wishRoutes({
        'GET /admin/accounts': () =>
          json([owner, { ...wishGuest, maxRating: 12, canRequest: false }]),
        'PATCH /admin/accounts/7': () => new Response(null, { status: 204 }),
      }),
    );
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();
    const other = await openRow(user, 'gast@example.test');
    const form = within(other).getByRole('region', { name: 'Zugriff von gast@example.test' });
    const right = within(form).getByRole('switch', { name: 'Darf Titel anfordern' });
    expect(right).toBeDisabled();
    expect(right).not.toBeChecked();
    expect(
      within(form).getByText(/Konten mit Altersgrenze dürfen keine Titel anfordern/),
    ).toBeVisible();
    await user.click(within(form).getByRole('radio', { name: 'FSK 18' }));
    expect(right).toBeChecked();
    expect(right).toBeDisabled();
    expect(
      within(form).getByText(/Ohne Altersgrenze darf das Konto wieder anfordern/),
    ).toBeVisible();
    await user.click(within(form).getByRole('button', { name: 'Zugriff speichern' }));
    expect(await screen.findByText('Zugriff von gast@example.test gespeichert.')).toBeVisible();
    const body = calls.find((call) => call.method === 'PATCH')?.body;
    expect(body).toMatchObject({ maxRating: 18 });
    expect(body).not.toHaveProperty('canRequest');
  });

  it('a refused limit after a saved access names only the limit, at its field', async () => {
    let stored = wishGuest;
    const { calls } = mockApi(
      wishRoutes({
        'GET /admin/accounts': () => json([owner, stored]),
        'PATCH /admin/accounts/7': () => {
          stored = { ...stored, maxRating: 6 };
          return new Response(null, { status: 204 });
        },
        'PUT /admin/accounts/7/wish-limit': () =>
          problem(422, 'validation_failed', {
            errors: [{ field: 'movie.days', code: 'out_of_range' }],
          }),
      }),
    );
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();
    const other = await openRow(user, 'gast@example.test');
    const form = within(other).getByRole('region', { name: 'Zugriff von gast@example.test' });
    await user.click(within(form).getByRole('radio', { name: 'FSK 6' }));
    await user.click(within(form).getByRole('radio', { name: 'Eigenes' }));
    await fill(user, within(form).getByLabelText('Filme: Tage'), '30');
    await user.click(within(form).getByRole('button', { name: 'Zugriff speichern' }));
    expect(
      await within(form).findByText(/^Der Zugriff ist gespeichert, das Wunschlimit nicht:/),
    ).toBeVisible();
    await waitFor(() =>
      expect(within(form).getByLabelText('Filme: Tage')).toHaveAttribute('aria-invalid', 'true'),
    );
    // The access is stored: the PATCH did not carry the unchanged request right.
    expect(calls.find((call) => call.method === 'PATCH')?.body).not.toHaveProperty('canRequest');
    await waitFor(() => expect(within(form).getByRole('radio', { name: 'FSK 6' })).toBeChecked());
    expect(within(form).getByLabelText('Filme: Tage')).toHaveValue('30');
  });

  it('an administrator has only the request right, at once; the limit is fixed', async () => {
    const helperWish: AdminAccount = {
      ...helper,
      canRequest: true,
      wishLimit: { mode: 'default', effective, seerrAdmin: false },
    };
    const { calls } = mockApi(
      wishRoutes({
        'GET /admin/accounts': () => json([owner, helperWish]),
        'PATCH /admin/accounts/8': () => new Response(null, { status: 204 }),
      }),
    );
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();
    const other = await openRow(user, 'admin2@example.test');
    const block = within(other).getByRole('region', { name: 'Wünsche von admin2@example.test' });
    expect(
      within(block).getByText(/Bei Administratoren lässt es sich hier nicht ändern/),
    ).toBeVisible();
    expect(within(block).queryByRole('radio', { name: 'Eigenes' })).toBeNull();
    await user.click(within(block).getByRole('switch', { name: 'Darf Titel anfordern' }));
    expect(
      await within(block).findByText('admin2@example.test darf keine Titel mehr anfordern.'),
    ).toBeVisible();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ canRequest: false });
  });

  it('the own account says what a new password does in Seerr', async () => {
    mockApi(wishRoutes());
    const { form } = await openOwn();
    expect(
      within(form).getByText(
        /Dein Passwort in Seerr bleibt, wie es ist: Du bist dort Administrator/,
      ),
    ).toBeVisible();
  });

  it('the invitation takes the request right, the limit and says the account opens in Seerr', async () => {
    const { calls } = mockApi(
      wishRoutes({
        'POST /admin/invitations': () =>
          json({ invitation: invitation(), url: '/invite/t', token: 't' }, 201),
      }),
    );
    renderApp('/admin/accounts');
    const user = userEvent.setup();
    const invite = await screen.findByRole('button', { name: 'Konto einladen' });
    await waitFor(() => expect(invite).toBeEnabled());
    await user.click(invite);
    const dialog = await screen.findByRole('dialog', { name: 'Konto einladen' });
    const right = await within(dialog).findByRole('switch', { name: 'Darf Titel anfordern' });
    // The switch starts from «Neue Konten dürfen anfordern».
    expect(right).toBeChecked();
    expect(
      within(dialog).getByText(/Beim Annehmen eröffnet Slouchcat das Konto auch in Seerr/),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('radio', { name: 'Unbegrenzt' }));
    await user.click(within(dialog).getByRole('button', { name: 'Einladung erstellen' }));
    await within(dialog).findByLabelText('Einladungslink');
    expect(calls.find((call) => call.method === 'POST')?.body).toMatchObject({
      canRequest: true,
      wishLimit: { mode: 'unlimited' },
    });
  });

  it('an invitation with an age limit gives no request right (ADR 0045)', async () => {
    const { calls } = mockApi(
      wishRoutes({
        'POST /admin/invitations': () =>
          json({ invitation: invitation(), url: '/invite/t', token: 't' }, 201),
      }),
    );
    renderApp('/admin/accounts');
    const user = userEvent.setup();
    const invite = await screen.findByRole('button', { name: 'Konto einladen' });
    await waitFor(() => expect(invite).toBeEnabled());
    await user.click(invite);
    const dialog = await screen.findByRole('dialog', { name: 'Konto einladen' });
    const right = await within(dialog).findByRole('switch', { name: 'Darf Titel anfordern' });
    await user.click(within(dialog).getByRole('radio', { name: 'FSK 12' }));
    expect(right).toBeDisabled();
    expect(right).not.toBeChecked();
    expect(
      within(dialog).getByText(
        'Eine Einladung mit Altersgrenze gibt kein Recht, Titel anzufordern.',
      ),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Einladung erstellen' }));
    await within(dialog).findByLabelText('Einladungslink');
    const body = calls.find((call) => call.method === 'POST')?.body;
    expect(body).toMatchObject({ maxRating: 12, wishLimit: { mode: 'default' } });
    expect(body).not.toHaveProperty('canRequest');
  });

  it('an invitation with a wrong own number stops at the field; a number the server refuses stands there', async () => {
    const { calls } = mockApi(
      wishRoutes({
        'POST /admin/invitations': () =>
          problem(422, 'validation_failed', {
            errors: [{ field: 'wishLimit.tv.days', code: 'out_of_range' }],
          }),
      }),
    );
    renderApp('/admin/accounts');
    const user = userEvent.setup();
    const invite = await screen.findByRole('button', { name: 'Konto einladen' });
    await waitFor(() => expect(invite).toBeEnabled());
    await user.click(invite);
    const dialog = await screen.findByRole('dialog', { name: 'Konto einladen' });
    await user.click(await within(dialog).findByRole('radio', { name: 'Eigenes' }));
    const count = within(dialog).getByLabelText('Filme: Anzahl');
    await fill(user, count, '500');
    await user.click(within(dialog).getByRole('button', { name: 'Einladung erstellen' }));
    // The form's validation stops it: the wrong field says why and takes the focus (m14).
    await waitFor(() => expect(count).toHaveFocus());
    expect(count).toHaveAttribute('aria-invalid', 'true');
    expect(calls.some((call) => call.method === 'POST')).toBe(false);
    await fill(user, count, '5');
    await user.click(within(dialog).getByRole('button', { name: 'Einladung erstellen' }));
    const days = within(dialog).getByLabelText('Staffeln: Tage');
    await waitFor(() => expect(days).toHaveAttribute('aria-invalid', 'true'));
  });
});

describe('admin accounts › recordings (concept 32, 14.7)', { timeout: 15_000 }, () => {
  afterEach(() => vi.unstubAllGlobals());

  const recordingsOf = (recordings: number, usedBytes: number) => () =>
    json([
      {
        accountId: guest.id,
        email: guest.email,
        quotaGb: 50,
        quotaCustom: false,
        usedBytes,
        recordings,
        rules: 0,
      },
    ]);

  it('«Konto entfernen» names the recordings that go with the account', async () => {
    mockApi(routes({ 'GET /admin/live/recordings/accounts': recordingsOf(3, 4 * 2 ** 30) }));
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();
    await pick(user, 'gast@example.test', 'Konto entfernen');
    const removal = await screen.findByRole('alertdialog', {
      name: 'Konto gast@example.test entfernen?',
    });
    expect(
      await within(removal).findByText(
        /^Dazu werden 3 Aufnahmen des Kontos mit 4.* im Aufnahmeordner gelöscht\. Laufende Aufnahmen enden sofort\.$/,
      ),
    ).toBeVisible();
  });

  it('says that the account has no recordings, and nothing without an answer', async () => {
    mockApi(routes({ 'GET /admin/live/recordings/accounts': recordingsOf(0, 0) }));
    const { unmount } = renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    let user = userEvent.setup();
    await pick(user, 'gast@example.test', 'Konto entfernen');
    let removal = await screen.findByRole('alertdialog', {
      name: 'Konto gast@example.test entfernen?',
    });
    expect(await within(removal).findByText('Das Konto hat keine Aufnahmen.')).toBeVisible();
    unmount();

    // Without recordings in this installation the server answers 404: the dialog says what it
    // said before.
    mockApi(routes());
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    user = userEvent.setup();
    await pick(user, 'gast@example.test', 'Konto entfernen');
    removal = await screen.findByRole('alertdialog', {
      name: 'Konto gast@example.test entfernen?',
    });
    expect(removal).toHaveTextContent('enden sofort');
    expect(within(removal).queryByText(/Aufnahme/)).toBeNull();
  });

  it('says that its recordings go too when their reading failed and a folder is set (W-4)', async () => {
    const settings = (folder: boolean) => () =>
      json({
        folder: folder
          ? { rootId: 'srv', rootPath: '/srv', rel: 'Aufnahmen', path: '/srv/Aufnahmen' }
          : undefined,
        state: folder ? 'ok' : 'unset',
        checks: [],
        warnings: [],
        quotaDefaultGb: 50,
        usedBytes: 0,
      });
    const failed = () => problem(500, 'internal_error');
    mockApi(
      routes({
        'GET /admin/live/recordings/accounts': failed,
        'GET /admin/live/recordings/settings': settings(true),
      }),
    );
    const { unmount } = renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    let user = userEvent.setup();
    await pick(user, 'gast@example.test', 'Konto entfernen');
    let removal = await screen.findByRole('alertdialog', {
      name: 'Konto gast@example.test entfernen?',
    });
    expect(
      await within(removal).findByText(
        'Aufnahmen des Kontos im Aufnahmeordner werden ebenfalls gelöscht.',
      ),
    ).toBeVisible();
    unmount();

    // Without a folder there are no recordings to lose: the dialog says what it said before.
    mockApi(
      routes({
        'GET /admin/live/recordings/accounts': failed,
        'GET /admin/live/recordings/settings': settings(false),
      }),
    );
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    user = userEvent.setup();
    await pick(user, 'gast@example.test', 'Konto entfernen');
    removal = await screen.findByRole('alertdialog', {
      name: 'Konto gast@example.test entfernen?',
    });
    expect(removal).toHaveTextContent('enden sofort');
    expect(within(removal).queryByText(/Aufnahme/)).toBeNull();
  });

  it('opens a question that loses something on «Abbrechen» (W-4)', async () => {
    mockApi(routes());
    renderApp('/admin/accounts');
    await screen.findByRole('table', { name: 'Konten' });
    const user = userEvent.setup();
    await pick(user, 'gast@example.test', 'Konto entfernen');
    const removal = await screen.findByRole('alertdialog', {
      name: 'Konto gast@example.test entfernen?',
    });
    await waitFor(() =>
      expect(within(removal).getByRole('button', { name: 'Abbrechen' })).toHaveFocus(),
    );
    await user.keyboard('{Escape}');
    await pick(user, 'gast@example.test', 'Zum Administrator ernennen');
    const raise = await screen.findByRole('alertdialog', {
      name: 'gast@example.test zum Administrator ernennen?',
    });
    await waitFor(() =>
      expect(within(raise).getByRole('button', { name: 'Ernennen' })).toHaveFocus(),
    );
  });
});
