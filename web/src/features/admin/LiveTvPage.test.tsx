import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Routes } from '@/test/api';
import type { LiveSource } from './livetv/queries';

// /admin/tv (concept 31 package 1, 11.6 «ein Feld»): the TV sources with origin, state and problem
// class, «Quelle hinzufügen» with name and address, editing with an empty address that keeps the
// stored one, removing after a confirmation. The server checks the address; its refusal stands at
// the field.

const sources: LiveSource[] = [
  {
    id: 1,
    kind: 'stream',
    name: 'SRF 1',
    origin: 'https://stream.example',
    channelId: 11,
    state: 'receiving',
    createdAt: '2026-12-10T10:00:00Z',
    slots: 1,
    slotsInUse: 1,
    lockSeconds: 0,
    channelCount: 1,
    onlyAtHome: false,
    userAgent: 'Slouchcat/1.59.0',
  },
  {
    id: 2,
    kind: 'stream',
    name: 'Arte',
    origin: 'http://tv.example:8080',
    channelId: 12,
    state: 'disturbed',
    problem: 'auth_rejected',
    createdAt: '2026-12-10T11:00:00Z',
    slots: 1,
    slotsInUse: 0,
    lockSeconds: 0,
    channelCount: 1,
    onlyAtHome: false,
    userAgent: 'Slouchcat/1.59.0',
  },
];

const routes = (extra: Routes = {}): Routes => ({
  ...signedIn,
  'GET /admin/live/sources': () => json({ sources }),
  ...extra,
});

describe('admin live TV (concept 31 package 1)', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('lists the sources with origin, state and problem, never an address', async () => {
    mockApi(routes());
    renderApp('/admin/tv');
    expect(await screen.findByRole('heading', { level: 1, name: 'Fernsehen' })).toBeVisible();
    const table = await screen.findByRole('table', { name: 'Quellen' });
    const row = within(table).getByRole('rowheader', { name: 'Arte' }).closest('tr')!;
    expect(
      within(row)
        .getAllByRole('cell')
        .map((cell) => cell.textContent),
    ).toEqual(['http://tv.example:8080', 'Gestört', 'Anmeldung abgelehnt', 'BearbeitenEntfernen']);
    const first = within(table).getByRole('rowheader', { name: 'SRF 1' }).closest('tr')!;
    expect(within(first).getByText('Empfängt')).toBeVisible();
    expect(within(first).getByText('Keiner')).toBeVisible();
  });

  it('shows the empty state without a source', async () => {
    mockApi(routes({ 'GET /admin/live/sources': () => json({ sources: [] }) }));
    renderApp('/admin/tv');
    expect(await screen.findByText('Noch keine Quelle.')).toBeVisible();
    expect(screen.queryByRole('table', { name: 'Quellen' })).toBeNull();
  });

  it('adds a source; a local address is refused at the field', async () => {
    let refused = false;
    const { calls } = mockApi(
      routes({
        'POST /admin/live/sources': (call) => {
          const body = call.body as { address: string };
          if (body.address.includes('127.0.0.1')) {
            refused = true;
            return problem(422, 'validation_failed', {
              errors: [{ field: 'address', code: 'local_not_allowed' }],
            });
          }
          return json({ ...sources[0], id: 3, name: 'Neu', state: 'idle' }, 201);
        },
      }),
    );
    renderApp('/admin/tv');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Quelle hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Quelle hinzufügen' });
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Neu');
    const address = within(dialog).getByRole('textbox', { name: /^Adresse/ });
    await user.type(address, 'http://127.0.0.1:9/x.ts');
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    expect(
      await within(dialog).findByText('Adressen im lokalen Netz sind nicht erlaubt.'),
    ).toBeVisible();
    expect(refused).toBe(true);

    await user.clear(address);
    await user.type(address, 'https://stream.example/live.ts');
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    expect(await screen.findByText('Neu ist hinzugefügt.')).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(calls.filter((call) => call.method === 'POST').at(-1)?.body).toEqual({
      name: 'Neu',
      address: 'https://stream.example/live.ts',
    });
  });

  it("leaves the address check to the server: its own texts, not the browser's", async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/sources': () =>
          problem(422, 'validation_failed', {
            errors: [{ field: 'address', code: 'scheme_not_supported' }],
          }),
      }),
    );
    renderApp('/admin/tv');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Quelle hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Quelle hinzufügen' });
    const address = within(dialog).getByRole('textbox', { name: /^Adresse/ });
    expect(address).toHaveAttribute('type', 'text');
    expect(address).toHaveAttribute('inputmode', 'url');
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Eins');
    // Not a URL to the browser either: it reaches the server, whose text stands at the field.
    await user.type(address, 'rtsp tv eins');
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    expect(
      await within(dialog).findByText('Nur Adressen mit http oder https sind möglich.'),
    ).toBeVisible();
    expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1);
  });

  it('sends a source once while its save runs', async () => {
    let answer: (response: Response) => void = () => {};
    const { calls } = mockApi(
      routes({
        'POST /admin/live/sources': () =>
          new Promise<Response>((resolve) => {
            answer = resolve;
          }),
      }),
    );
    renderApp('/admin/tv');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Quelle hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Quelle hinzufügen' });
    await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Eins');
    const address = within(dialog).getByRole('textbox', { name: /^Adresse/ });
    await user.type(address, 'https://203.0.113.10/eins.ts{Enter}');
    await waitFor(() => expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1));
    // A second submit while the first save runs sends nothing (the pending button already blocks a
    // click and Enter; the dialog ignores a submit of the form itself).
    fireEvent.submit(address.closest('form')!);
    expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1);
    answer(json({ ...sources[0], id: 3, name: 'Eins', state: 'idle' }, 201));
    expect(await screen.findByText('Eins ist hinzugefügt.')).toBeInTheDocument();
    expect(calls.filter((call) => call.method === 'POST')).toHaveLength(1);
  });

  it('edits a source: an empty address keeps the stored one', async () => {
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/sources/1': () => json({ ...sources[0], name: 'SRF eins' }),
      }),
    );
    renderApp('/admin/tv');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'SRF 1 bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Quelle bearbeiten' });
    const name = within(dialog).getByRole('textbox', { name: /^Name/ });
    expect(name).toHaveValue('SRF 1');
    expect(within(dialog).getByRole('textbox', { name: /^Adresse/ })).toHaveValue('');
    await user.clear(name);
    await user.type(name, 'SRF eins');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('SRF eins ist gespeichert.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ name: 'SRF eins' });
  });

  it('removes a source after the confirmation', async () => {
    const { calls } = mockApi(
      routes({ 'DELETE /admin/live/sources/2': () => new Response(null, { status: 204 }) }),
    );
    renderApp('/admin/tv');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Arte entfernen' }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Arte entfernen?' });
    expect(calls.some((call) => call.method === 'DELETE')).toBe(false);
    await user.click(within(dialog).getByRole('button', { name: 'Entfernen' }));
    expect(await screen.findByText('Arte ist entfernt.')).toBeInTheDocument();
    expect(
      calls.some((call) => call.method === 'DELETE' && call.path === '/admin/live/sources/2'),
    ).toBe(true);
  });
});
