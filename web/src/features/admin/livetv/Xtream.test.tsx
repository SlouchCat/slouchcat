import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Routes } from '@/test/api';
import { noGuideData } from '@/test/liveTv';
import type { LiveSource } from './queries';
import { sameOrigin } from './SourceDialog';

// Xtream logins in the TV administration (concept 31, section 10, 11.6, K31-F-05, plan B.18 and
// B.20): «Xtream-Zugang eingeben» with server, user and a write-only password; a check that finds a
// login in an address proposes server and user, clears the field and sends the address with
// `asXtream`; the password never stands anywhere but in its own password field. In «Quellen» a
// login shows its user, state, end and the provider's connections, warns before its end and for
// plain HTTP, and «Anmeldung prüfen» logs in by hand.

const AFTER_PAUSE = { timeout: 3000 };
const SECRET = 's3cret-test';

const login: LiveSource = {
  id: 5,
  kind: 'xtream',
  name: 'Anbieter',
  origin: 'http://panel.example:8080',
  state: 'idle',
  createdAt: '2026-12-10T10:00:00Z',
  slots: 2,
  slotsInUse: 0,
  lockSeconds: 0,
  channelCount: 120,
  onlyAtHome: false,
  userAgent: 'Slouchcat/1.59.0',
  xtream: {
    status: 'active',
    username: 'user',
    expiresAt: new Date(Date.now() + 5 * 24 * 60 * 60 * 1000).toISOString(),
    maxConnections: 2,
    activeConnections: 1,
    httpOnly: true,
    server: 'http://panel.example:8080/portal',
  },
};

const routes = (sources: LiveSource[], extra: Routes = {}): Routes => ({
  ...signedIn,
  ...noGuideData,
  'GET /admin/live/sources': () => json({ sources }),
  ...extra,
});

async function openAdd() {
  renderApp('/admin/tv?tab=programmdaten');
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Programmquelle hinzufügen' }));
  const dialog = await screen.findByRole('dialog', { name: 'Quelle hinzufügen' });
  return { user, dialog };
}

/** The document without the password fields: the only place a password may stand. */
const outsidePasswordFields = () => {
  const copy = document.body.cloneNode(true) as HTMLElement;
  copy.querySelectorAll('input[type="password"]').forEach((input) => input.remove());
  return copy.outerHTML;
};

describe('Xtream logins in the TV administration', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('proposes a login found in an address without its password and adds it with asXtream', async () => {
    const { calls } = mockApi(
      routes([], {
        'POST /admin/live/sources/probe': () =>
          json({ kind: 'xtream', xtream: { server: 'http://panel.example', username: 'user' } }),
        'POST /admin/live/sources': () => json(login, 201),
      }),
    );
    const { user, dialog } = await openAdd();
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Anbieter');
    const address = within(dialog).getByRole('textbox', { name: /^Adresse oder Datei/ });
    await user.type(address, `http://panel.example/get.php?username=user&password=${SECRET}`);
    // An address with a password is checked once the focus leaves the field.
    await user.tab();
    expect(await within(dialog).findByText('Xtream-Zugang erkannt', {}, AFTER_PAUSE)).toBeVisible();
    expect(
      within(dialog).getByText(/^Server http:\/\/panel\.example, Benutzer user\. /),
    ).toBeVisible();
    // The field is cleared of the address with the password; it is nowhere in the document.
    expect(address).toHaveValue('');
    expect(document.body.outerHTML).not.toContain(SECRET);
    expect(window.location.href).not.toContain(SECRET);

    // A login has no count before «Hinzufügen»: «Auswählen …» is preselected, and says why.
    expect(
      within(dialog).getByText(
        'Wie viele Sender es sind, zeigt sich erst danach; darum ist «Auswählen …» vorgewählt.',
      ),
    ).toBeVisible();
    expect(within(dialog).getByRole('radio', { name: /^Auswählen …/ })).toBeChecked();
    await user.click(within(dialog).getByRole('radio', { name: /^Alles übernehmen/ }));
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    const done = await screen.findByRole('dialog', { name: '«Anbieter» ist hinzugefügt' });
    await user.click(within(done).getByRole('button', { name: 'Schliessen' }));
    expect(await screen.findByText('Anbieter ist hinzugefügt.')).toBeInTheDocument();
    const created = calls.filter(
      (call) => call.method === 'POST' && call.path === '/admin/live/sources',
    );
    expect(created.map((call) => call.body)).toEqual([
      {
        name: 'Anbieter',
        address: `http://panel.example/get.php?username=user&password=${SECRET}`,
        asXtream: true,
        take: 'all',
      },
    ]);
    expect(document.body.outerHTML).not.toContain(SECRET);
  });

  it('discards a found login and takes a new address', async () => {
    mockApi(
      routes([], {
        'POST /admin/live/sources/probe': () =>
          json({ kind: 'xtream', xtream: { server: 'http://panel.example', username: 'user' } }),
      }),
    );
    const { user, dialog } = await openAdd();
    const address = within(dialog).getByRole('textbox', { name: /^Adresse oder Datei/ });
    await user.type(address, `http://panel.example/get.php?username=user&password=${SECRET}`);
    // An address with a password is checked once the focus leaves the field.
    await user.tab();
    await within(dialog).findByText('Xtream-Zugang erkannt', {}, AFTER_PAUSE);
    await user.click(within(dialog).getByRole('button', { name: 'Verwerfen' }));
    expect(within(dialog).queryByText('Xtream-Zugang erkannt')).toBeNull();
    expect(address).toHaveFocus();
  });

  it('adds a login from its three fields; a refused login names the class above the form', async () => {
    const { calls } = mockApi(
      routes([], {
        'POST /admin/live/sources': () => problem(422, 'login_failed'),
      }),
    );
    const { user, dialog } = await openAdd();
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Anbieter');
    await user.click(within(dialog).getByRole('button', { name: 'Xtream-Zugang eingeben' }));
    const server = within(dialog).getByRole('textbox', { name: /^Server/ });
    await waitFor(() => expect(server).toHaveFocus());
    expect(within(dialog).queryByRole('textbox', { name: /^Adresse/ })).toBeNull();
    await user.type(server, 'http://panel.example:8080');
    await user.type(within(dialog).getByRole('textbox', { name: /^Benutzer/ }), 'user');
    const password = within(dialog).getByLabelText(/^Passwort/);
    expect(password).toHaveAttribute('type', 'password');
    await user.type(password, SECRET);
    await user.click(within(dialog).getByRole('radio', { name: /^Alles übernehmen/ }));
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    expect(
      await within(dialog).findByText(
        'Anmeldung fehlgeschlagen: Der Anbieter lehnt Benutzer oder Passwort ab.',
      ),
    ).toBeVisible();
    expect(calls.filter((call) => call.path === '/admin/live/sources/probe')).toHaveLength(0);
    expect(
      calls.find((call) => call.method === 'POST' && call.path === '/admin/live/sources')?.body,
    ).toEqual({
      name: 'Anbieter',
      xtream: { server: 'http://panel.example:8080', username: 'user', password: SECRET },
      take: 'all',
    });
    expect(outsidePasswordFields()).not.toContain(SECRET);

    // Back to the address: the password goes with the fields.
    await user.click(within(dialog).getByRole('button', { name: 'Adresse oder Datei eingeben' }));
    await waitFor(() =>
      expect(within(dialog).getByRole('textbox', { name: /^Adresse oder Datei/ })).toHaveFocus(),
    );
    expect(document.body.outerHTML).not.toContain(SECRET);
  });

  it('shows the state of a login in «Quellen» and checks it by hand', async () => {
    const { calls } = mockApi(
      routes([login], {
        'POST /admin/live/sources/5/refresh': () => json({ added: 1, changed: 0, missing: 0 }),
      }),
    );
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Quellen' });
    const row = within(table).getByRole('row', { name: /Anbieter/ });
    expect(row).toHaveTextContent('Xtream-Zugang');
    expect(row).toHaveTextContent(/Benutzer user · Angemeldet · bis .+ · 1 von 2 Verbindungen/);
    expect(screen.getByText('Xtream-Zugang Anbieter')).toBeVisible();
    expect(
      screen.getByText(/^Der Zugang läuft am .+ ab\. Der Anbieter spricht nur HTTP: /),
    ).toBeVisible();
    // Nothing logs in by itself: the button does.
    expect(calls.filter((call) => call.path.endsWith('/refresh'))).toHaveLength(0);
    await user.click(screen.getByRole('button', { name: 'Anmeldung von Anbieter prüfen' }));
    expect(
      await screen.findByText(
        'Anbieter ist abgeglichen: 1 neu, 0 geändert, 0 fehlen in der Quelle.',
      ),
    ).toBeInTheDocument();
    expect(calls.filter((call) => call.path === '/admin/live/sources/5/refresh')).toHaveLength(1);
  });

  it('edits a login with a write-only password: empty keeps the stored one', async () => {
    const { calls } = mockApi(
      routes([{ ...login, xtream: { ...login.xtream!, status: 'login_failed' } }], {
        'PATCH /admin/live/sources/5': () => json(login),
      }),
    );
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    expect(
      await screen.findByText(/^Der Anbieter lehnt Benutzer oder Passwort ab\. /),
    ).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Anbieter bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Quelle bearbeiten' });
    await user.click(within(dialog).getByRole('button', { name: /^Xtream-Zugang/ }));
    // The stored server with its path, not only the origin.
    expect(within(dialog).getByRole('textbox', { name: /^Server/ })).toHaveValue(
      'http://panel.example:8080/portal',
    );
    expect(within(dialog).getByRole('textbox', { name: /^Benutzer/ })).toHaveValue('user');
    const password = within(dialog).getByLabelText(/^Passwort/);
    expect(password).toHaveValue('');
    await user.type(password, 'pw-FAKE');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Anbieter ist gespeichert.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
      xtream: {
        server: 'http://panel.example:8080/portal',
        username: 'user',
        password: 'pw-FAKE',
      },
    });
  });

  // The server keeps the stored password only for the same origin (scheme, host, port with the
  // scheme's default; xtream.go sameOrigin) and answers 422 on xtream.password otherwise.
  async function editServer(server: string) {
    const api = mockApi(routes([login], { 'PATCH /admin/live/sources/5': () => json(login) }));
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Anbieter bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Quelle bearbeiten' });
    await user.click(within(dialog).getByRole('button', { name: /^Xtream-Zugang/ }));
    const field = within(dialog).getByRole('textbox', { name: /^Server/ });
    await user.clear(field);
    await user.type(field, server);
    const password = within(dialog).getByLabelText(/^Passwort/);
    return { ...api, user, dialog, password };
  }

  it.each(['http://panel.example:8080/other', 'HTTP://Panel.Example:8080/portal'])(
    'keeps the stored password for the same server (%s)',
    async (server) => {
      const { calls, user, dialog, password } = await editServer(server);
      expect(password).not.toBeRequired();
      expect(password).toHaveAccessibleDescription(/^Leer lassen, um das gespeicherte Passwort/);
      await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
      expect(await screen.findByText('Anbieter ist gespeichert.')).toBeInTheDocument();
      expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
        xtream: { server, username: 'user' },
      });
    },
  );

  it.each([
    ['another host', 'http://other.example:8080/portal'],
    ['another port', 'http://panel.example:8081/portal'],
    ['another scheme', 'https://panel.example:8080/portal'],
    ['the default port', 'http://panel.example/portal'],
  ])('wants the password again for %s', async (_case, server) => {
    const { calls, user, dialog, password } = await editServer(server);
    expect(password).toBeRequired();
    expect(password).toHaveAccessibleDescription(/^Für einen anderen Server gib das Passwort neu/);
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(password).toHaveAttribute('aria-invalid', 'true');
    expect(within(dialog).getByText('Pflichtfeld.')).toBeVisible();
    expect(calls.some((call) => call.method === 'PATCH')).toBe(false);
    await user.type(password, 'pw-FAKE');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Anbieter ist gespeichert.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
      xtream: { server, username: 'user', password: 'pw-FAKE' },
    });
  });
});

describe('sameOrigin', () => {
  it.each([
    ['http://host', 'http://host:80', true],
    ['https://host/a', 'https://host:443/b', true],
    ['http://Host:8080', 'http://host:8080/x', true],
    ['http://host', 'https://host', false],
    ['http://host:8080', 'http://host:8081', false],
    ['http://host', 'http://other', false],
    ['http://host:443', 'https://host', false],
    ['panel', 'http://panel', false],
    ['', 'http://panel', false],
  ])('%s and %s: %s', (a, b, same) => {
    expect(sameOrigin(a, b)).toBe(same);
  });
});
