import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, renderApp, signedIn, type Routes } from '@/test/api';
import { noGuideData } from '@/test/liveTv';
import type { LiveSource } from './queries';
import { sameOrigin } from './SourceDialog';

// Xtream logins in the TV administration (concept 31, section 10, 11.6, K31-F-05, plan B.18 and
// B.20): the password never stands anywhere but in its own password field. In «Quellen» a login
// shows its user, state, end and the provider's connections, warns before its end and for plain
// HTTP, and «Anmeldung prüfen» logs in by hand. Adding a login is step 1 of the guided steps
// (setup/Setup.test.tsx).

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

describe('Xtream logins in the TV administration', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('shows the state of a login in «Quellen» and checks it by hand', async () => {
    const { calls } = mockApi(
      routes([login], {
        'POST /admin/live/sources/5/refresh': () => json({ added: 1, changed: 0, missing: 0 }),
      }),
    );
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Quellen' });
    const row = within(table).getByRole('row', { name: /^Anbieter/ });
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
