import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Routes } from '@/test/api';
import type { LiveAdminGroup } from './queries';

// «Gruppen» in /admin/tv (concept 31 package 10, 11.6): the groups in the order of the
// administration with their number of channels, the arrows that store the order at once and
// keep the focus, «Umbenennen» and «Gruppe hinzufügen» with the server's refusals at the field,
// «Löschen» after a question that says the channels stay.

const groups: LiveAdminGroup[] = [
  { id: 4, name: 'Schweiz', channelCount: 3, hidden: false, recreatedBy: 0 },
  { id: 7, name: 'Sport', channelCount: 1, hidden: false, recreatedBy: 0 },
  { id: 2, name: 'Nachrichten', channelCount: 0, hidden: false, recreatedBy: 0 },
];

const routes = (extra: Routes = {}): Routes => ({
  ...signedIn,
  'GET /admin/live/sources': () => json({ sources: [] }),
  'GET /admin/live/groups': () => json({ groups }),
  ...extra,
});

const names = (table: HTMLElement) =>
  within(table)
    .getAllByRole('rowheader')
    .map((cell) => cell.textContent);

describe('admin live TV groups (concept 31 package 10)', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('lists the groups in the order of the server with their channels', async () => {
    mockApi(routes());
    renderApp('/admin/tv?tab=gruppen');
    expect(await screen.findByRole('tab', { name: 'Gruppen' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    const tabs = screen.getAllByRole('tab').map((tab) => tab.textContent);
    expect(tabs.indexOf('Gruppen')).toBe(tabs.indexOf('Sender') + 1);
    expect(tabs.indexOf('Programmdaten')).toBe(tabs.indexOf('Gruppen') + 1);
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    expect(names(table)).toEqual(['Schweiz', 'Sport', 'Nachrichten']);
    const row = within(table).getByRole('rowheader', { name: 'Schweiz' }).closest('tr')!;
    expect(within(row).getByText('3 Sender')).toBeVisible();
    expect(within(row).getByRole('button', { name: 'Schweiz nach oben' })).toBeDisabled();
    expect(within(table).getByRole('button', { name: 'Nachrichten nach unten' })).toBeDisabled();
  });

  it('says so without a group', async () => {
    mockApi(routes({ 'GET /admin/live/groups': () => json({ groups: [] }) }));
    renderApp('/admin/tv?tab=gruppen');
    expect(
      await screen.findByText(
        'Noch keine Gruppe. Neue Sender einer Quelle bringen ihre Gruppen mit.',
      ),
    ).toBeVisible();
  });

  it('moves a group and stores the whole order; the focus stays on the arrow', async () => {
    let stored = groups;
    const { calls } = mockApi(
      routes({
        'GET /admin/live/groups': () => json({ groups: stored }),
        'PUT /admin/live/groups/order': (call) => {
          const { groupIds } = call.body as { groupIds: number[] };
          stored = groupIds.map((id) => groups.find((group) => group.id === id)!);
          return new Response(null, { status: 204 });
        },
      }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    const down = within(table).getByRole('button', { name: 'Schweiz nach unten' });
    await user.click(down);
    expect(names(table)).toEqual(['Sport', 'Schweiz', 'Nachrichten']);
    expect(within(table).getByRole('button', { name: 'Schweiz nach unten' })).toHaveFocus();
    expect(await screen.findByText('Schweiz steht jetzt an Stelle 2.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({ groupIds: [7, 4, 2] });
  });

  it('puts the order back with a message when the server refuses it', async () => {
    mockApi(
      routes({
        'PUT /admin/live/groups/order': () =>
          problem(422, 'validation_failed', { errors: [{ field: 'groupIds', code: 'invalid' }] }),
      }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    await user.click(within(table).getByRole('button', { name: 'Sport nach oben' }));
    await waitFor(() => expect(names(table)).toEqual(['Schweiz', 'Sport', 'Nachrichten']));
    expect(await screen.findByRole('alert')).toBeVisible();
  });

  it('renames a group; a name another group has stays at the field', async () => {
    let tries = 0;
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/groups/7': () => {
          tries += 1;
          return tries === 1
            ? problem(422, 'validation_failed', { errors: [{ field: 'name', code: 'taken' }] })
            : json({ id: 7, name: 'Sport HD', channelCount: 1, hidden: false });
        },
      }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Sport umbenennen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Sport umbenennen' });
    const name = within(dialog).getByRole('textbox', { name: /^Name/ });
    expect(name).toHaveValue('Sport');
    await user.clear(name);
    await user.type(name, 'schweiz');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await within(dialog).findByText('Diese Gruppe gibt es schon.')).toBeVisible();
    await user.clear(name);
    await user.type(name, 'Sport HD');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Umbenannt in Sport HD.')).toBeInTheDocument();
    expect(calls.filter((call) => call.method === 'PATCH').map((call) => call.body)).toEqual([
      { name: 'schweiz' },
      { name: 'Sport HD' },
    ]);
  });

  it('adds a group; beyond the limit the server says so at the field', async () => {
    let tries = 0;
    const { calls } = mockApi(
      routes({
        'POST /admin/live/groups': () => {
          tries += 1;
          return tries === 1
            ? problem(422, 'validation_failed', {
                errors: [{ field: 'name', code: 'too_many_groups' }],
              })
            : json({ id: 9, name: 'Kinder', channelCount: 0, hidden: false }, 201);
        },
      }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Gruppe hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Gruppe hinzufügen' });
    const name = within(dialog).getByRole('textbox', { name: /^Name/ });
    expect(name).toHaveFocus();
    await user.type(name, '  Kinder ');
    await user.keyboard('{Enter}');
    expect(await within(dialog).findByText('Mehr als 2000 Gruppen gehen nicht.')).toBeVisible();
    await user.type(name, 'x');
    await user.keyboard('{Backspace}');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(await screen.findByText('Kinder ist hinzugefügt.')).toBeInTheDocument();
    expect(calls.filter((call) => call.method === 'POST').at(-1)?.body).toEqual({
      name: 'Kinder',
    });
  });

  it('deletes a group after a question that says its channels stay', async () => {
    const { calls } = mockApi(
      routes({ 'DELETE /admin/live/groups/4': () => new Response(null, { status: 204 }) }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Schweiz löschen' }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Schweiz löschen?' });
    expect(
      within(dialog).getByText(
        'Die 3 Sender bleiben; sie sind danach nur nicht mehr in dieser Gruppe.',
      ),
    ).toBeVisible();
    expect(calls.some((call) => call.method === 'DELETE')).toBe(false);
    await user.click(within(dialog).getByRole('button', { name: 'Löschen' }));
    expect(await screen.findByText('Schweiz ist gelöscht.')).toBeInTheDocument();
    expect(
      calls.some((call) => call.method === 'DELETE' && call.path === '/admin/live/groups/4'),
    ).toBe(true);
  });

  it('names a group that is gone when deleting it fails', async () => {
    mockApi(routes({ 'DELETE /admin/live/groups/2': () => problem(404, 'not_found') }));
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Nachrichten löschen' }));
    const dialog = await screen.findByRole('alertdialog', { name: 'Nachrichten löschen?' });
    expect(within(dialog).getByText('In der Gruppe ist kein Sender.')).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Löschen' }));
    expect(await screen.findByRole('alert')).toBeVisible();
  });

  it('hides a group at once with its mark; a refusal puts the switch back', async () => {
    let tries = 0;
    let stored = groups;
    const { calls } = mockApi(
      routes({
        'GET /admin/live/groups': () => json({ groups: stored }),
        'PATCH /admin/live/groups/7': (call) => {
          tries += 1;
          if (tries === 2) return problem(500, 'internal');
          const { hidden } = call.body as { hidden: boolean };
          stored = stored.map((group) => (group.id === 7 ? { ...group, hidden } : group));
          return json(stored.find((group) => group.id === 7));
        },
      }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    const sport = within(table).getByRole('switch', { name: 'Sport ausgeblendet' });
    expect(sport).not.toBeChecked();
    await user.click(sport);
    expect(
      await screen.findByText(
        'Sport ist ausgeblendet. Ihre Sender sind aus, solange sie in keiner eingeblendeten Gruppe stehen.',
      ),
    ).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({ hidden: true });
    const row = within(table)
      .getByRole('rowheader', { name: /^Sport/ })
      .closest('tr')!;
    await waitFor(() => expect(within(row).getByText('Ausgeblendet')).toBeVisible());
    expect(sport).toBeChecked();

    // Refused: the switch goes back to what the server has.
    await user.click(within(table).getByRole('switch', { name: 'Sport ausgeblendet' }));
    expect(await screen.findByRole('alert')).toBeVisible();
    await waitFor(() =>
      expect(within(table).getByRole('switch', { name: 'Sport ausgeblendet' })).toBeChecked(),
    );
  });
});
