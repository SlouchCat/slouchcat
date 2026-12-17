import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, signedIn, type Routes } from '@/test/api';
import { filterGroups } from './GroupsTab';
import type { LiveAdminGroup } from './queries';

// «Gruppen» in /admin/tv (concept 31 packages 10, 12 and 14, mockup «Gruppen»): the groups in the
// order of the administration with their place, origin and channels; search, «Herkunft» and
// «Alle / Eingeblendete / Ausgeblendete / Leere» in the browser; a selection over every hit with
// the bar (hide, show, delete after a dry run); arrows only in the unfiltered list, «Verschieben …»
// to a place by number; a refusal below its row; the list as one Tab stop.

const groups: LiveAdminGroup[] = [
  { id: 4, name: 'Schweiz', channelCount: 3, hidden: false, recreatedBy: 0 },
  { id: 7, name: 'Sport', channelCount: 1, hidden: false, recreatedBy: 1, originSourceId: 3 },
  { id: 2, name: 'Nachrichten', channelCount: 0, hidden: true, recreatedBy: 0, originSourceId: 3 },
];

const routes = (extra: Routes = {}): Routes => ({
  ...signedIn,
  'GET /admin/live/sources': () => json({ sources: [{ id: 3, name: 'Anbieter Nord' }] }),
  'GET /admin/live/groups': () => json({ groups }),
  ...extra,
});

/** The names of the rows: the row header holds the place, the name and the origin. */
const names = (table: HTMLElement) =>
  within(table)
    .getAllByRole('rowheader')
    .map((cell) =>
      (cell.textContent ?? '').replace(/^\d+/, '').replace(/(Ausgeblendet)?(eigene|aus «.*»)$/, ''),
    );

const many = (count: number): LiveAdminGroup[] =>
  Array.from({ length: count }, (_, index) => ({
    id: 100 + index,
    name: `Gruppe ${String(index + 1).padStart(3, '0')}`,
    channelCount: index % 3,
    hidden: false,
    recreatedBy: 0,
  }));

describe('filterGroups', () => {
  it('searches all words, by origin and by what is shown', () => {
    expect(filterGroups(groups, { q: 'sch', origin: '', show: 'all' }).map((g) => g.id)).toEqual([
      4,
    ]);
    expect(filterGroups(groups, { q: '', origin: 'own', show: 'all' }).map((g) => g.id)).toEqual([
      4,
    ]);
    expect(filterGroups(groups, { q: '', origin: '3', show: 'all' }).map((g) => g.id)).toEqual([
      7, 2,
    ]);
    expect(filterGroups(groups, { q: '', origin: '', show: 'hidden' }).map((g) => g.id)).toEqual([
      2,
    ]);
    expect(filterGroups(groups, { q: '', origin: '', show: 'shown' }).map((g) => g.id)).toEqual([
      4, 7,
    ]);
    expect(filterGroups(groups, { q: '', origin: '', show: 'empty' }).map((g) => g.id)).toEqual([
      2,
    ]);
    expect(filterGroups(groups, { q: 'sport xyz', origin: '', show: 'all' })).toEqual([]);
  });
});

// The window of «Gruppen» (100 in the product), made small for the test of the rows beyond it:
// the window works the same at any size, and 100 drawn rows, each drawn again on every key, made
// the test slow in jsdom (round 6b).
const groupsWindow = vi.hoisted(() => ({ size: 100 }));
vi.mock('./queries', async (importOriginal) => {
  const original = await importOriginal<typeof import('./queries')>();
  return {
    ...original,
    get GROUPS_WINDOW() {
      return groupsWindow.size;
    },
  };
});

describe('admin live TV groups (concept 31 packages 10 and 14)', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    groupsWindow.size = 100;
  });

  it('lists the groups in the order of the server with place, origin and channels', async () => {
    mockApi(routes());
    renderApp('/admin/tv?tab=gruppen');
    expect(await screen.findByRole('tab', { name: 'Gruppen' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    expect(names(table)).toEqual(['Schweiz', 'Sport', 'Nachrichten']);
    const row = within(table)
      .getByRole('rowheader', { name: /^Schweiz/ })
      .closest('tr')!;
    expect(within(row).getByRole('cell', { name: '3' })).toBeVisible();
    expect(within(row).getByText('eigene')).toBeVisible();
    expect(within(table).getAllByText('aus «Anbieter Nord»')).toHaveLength(2);
    expect(within(row).getByRole('button', { name: 'Schweiz nach oben' })).toBeDisabled();
    expect(within(table).getByRole('button', { name: 'Nachrichten nach unten' })).toBeDisabled();
    expect(screen.getByText('3 Gruppen')).toBeVisible();
    expect(screen.getByRole('radio', { name: /^Ausgeblendete 1/ })).toBeVisible();
    expect(screen.getByRole('radio', { name: /^Alle 3/ })).toBeVisible();
    expect(screen.getByRole('radio', { name: /^Leere 1/ })).toBeVisible();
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

  it('filters by search, origin and what is shown; the arrows wait for the whole list', async () => {
    mockApi(routes());
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    await user.selectOptions(screen.getByRole('combobox', { name: 'Herkunft' }), '3');
    expect(names(table)).toEqual(['Sport', 'Nachrichten']);
    expect(screen.getByText('von 3', { exact: false })).toBeVisible();
    expect(
      screen.getByText('Pfeile gehen in der ungefilterten Liste; «Verschieben …» geht immer.'),
    ).toBeVisible();
    expect(within(table).getByRole('button', { name: 'Sport nach unten' })).toBeDisabled();
    await user.click(screen.getByRole('radio', { name: /^Ausgeblendete/ }));
    expect(names(table)).toEqual(['Nachrichten']);
    await user.click(screen.getByRole('radio', { name: /^Alle/ }));
    await user.selectOptions(screen.getByRole('combobox', { name: 'Herkunft' }), '');
    await user.type(screen.getByRole('searchbox', { name: 'Gruppen suchen' }), 'xyz');
    expect(await screen.findByText('Keine Gruppe passt.')).toBeVisible();
  });

  it('moves a group by arrow to its place; the focus stays on the arrow', async () => {
    let stored = groups;
    const { calls } = mockApi(
      routes({
        'GET /admin/live/groups': () => json({ groups: stored }),
        'PUT /admin/live/groups/4/position': () => {
          stored = [groups[1]!, groups[0]!, groups[2]!];
          return new Response(null, { status: 204 });
        },
      }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    await user.click(within(table).getByRole('button', { name: 'Schweiz nach unten' }));
    expect(names(table)).toEqual(['Sport', 'Schweiz', 'Nachrichten']);
    expect(within(table).getByRole('button', { name: 'Schweiz nach unten' })).toHaveFocus();
    expect(await screen.findByText('Schweiz steht jetzt an Stelle 2.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({ position: 2 });
  });

  it('puts the order back and names the refusal below its row until closed', async () => {
    mockApi(
      routes({
        'PUT /admin/live/groups/7/position': () =>
          problem(422, 'validation_failed', { errors: [{ field: 'position', code: 'invalid' }] }),
      }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    await user.click(within(table).getByRole('button', { name: 'Sport nach oben' }));
    await waitFor(() => expect(names(table)[1]).toMatch(/^Sport/));
    const row = within(table).getByRole('rowheader', { name: /^Sport/ });
    const alert = await within(row).findByRole('alert');
    await user.click(within(alert).getByRole('button', { name: 'Schliessen' }));
    expect(within(row).queryByRole('alert')).toBeNull();
  });

  it('moves a group to a place by number with «Verschieben …»', async () => {
    const { calls } = mockApi(
      routes({ 'PUT /admin/live/groups/2/position': () => new Response(null, { status: 204 }) }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole('button', { name: 'Verschieben: Nachrichten, jetzt an Stelle 3' }),
    );
    const dialog = await screen.findByRole('dialog', { name: '«Nachrichten» verschieben' });
    expect(within(dialog).getByText('Jetzt an Stelle 3 von 3.')).toBeVisible();
    const field = within(dialog).getByRole('textbox', { name: /^An Stelle/ });
    expect(within(dialog).getByRole('button', { name: 'An Stelle 3 verschieben' })).toBeDisabled();
    await user.clear(field);
    await user.type(field, '9');
    expect(within(dialog).getByText('Eine ganze Zahl von 1 bis 3.')).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Ganz nach oben' }));
    expect(field).toHaveValue('1');
    expect(within(dialog).getByText('Danach zwischen dem Anfang und «Schweiz».')).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'An Stelle 1 verschieben' }));
    expect(await screen.findByText('Nachrichten steht jetzt an Stelle 1.')).toBeInTheDocument();
    expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({ position: 1 });
  });

  it('renames a group; a name another group has stays at the field', async () => {
    let tries = 0;
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/groups/7': () => {
          tries += 1;
          return tries === 1
            ? problem(422, 'validation_failed', { errors: [{ field: 'name', code: 'taken' }] })
            : json({ ...groups[1], name: 'Sport HD' });
        },
      }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Umbenennen: Sport' }));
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
            : json({ id: 9, name: 'Kinder', channelCount: 0, hidden: false, recreatedBy: 0 }, 201);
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

  it('deletes one group after its dry run: channels stay, the source makes it again', async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/groups/delete': (call) => {
          const body = call.body as { ids: number[]; dryRun?: boolean };
          return json({
            deleted: body.dryRun ? 0 : 1,
            channels: 1,
            orphans: 1,
            recreated: ['Sport'],
            recreatedCount: 1,
            becomeVisible: 0,
          });
        },
      }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Löschen: Sport' }));
    const dialog = await screen.findByRole('dialog', { name: 'Sport löschen?' });
    expect(
      await within(dialog).findByText(
        '1 Sender bleibt im Angebot; er steht danach nur nicht mehr in dieser Gruppe.',
      ),
    ).toBeVisible();
    expect(
      within(dialog).getByText(
        '1 Sender steht danach in keiner Gruppe mehr und ist nur noch unter «Alle» zu finden.',
      ),
    ).toBeVisible();
    expect(
      within(dialog).getByText(/^«Sport» kommt aus einer gewählten Gruppe der Quelle\./),
    ).toBeVisible();
    expect(within(dialog).queryByText(/für Zuschauer sichtbar/)).toBeNull();
    expect(calls.filter((call) => call.method === 'POST').map((call) => call.body)).toEqual([
      { ids: [7], dryRun: true },
    ]);
    await user.click(within(dialog).getByRole('button', { name: 'Löschen' }));
    expect(await screen.findByText('1 Gruppe gelöscht.')).toBeInTheDocument();
    expect(calls.filter((call) => call.method === 'POST').at(-1)?.body).toEqual({ ids: [7] });
  });

  it('keeps a refused deletion in its dialog until closed', async () => {
    mockApi(
      routes({
        'POST /admin/live/groups/delete': (call) =>
          (call.body as { dryRun?: boolean }).dryRun
            ? json({
                deleted: 0,
                channels: 0,
                orphans: 0,
                recreated: [],
                recreatedCount: 0,
                becomeVisible: 0,
              })
            : problem(500, 'internal'),
      }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Löschen: Nachrichten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Nachrichten löschen?' });
    expect(await within(dialog).findByText('In der Gruppe ist kein Sender.')).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Löschen' }));
    const alert = await within(dialog).findByRole('alert');
    await user.click(within(alert).getByRole('button', { name: 'Schliessen' }));
    expect(within(dialog).queryByRole('alert')).toBeNull();
  });

  it('selects every hit and hides them by ids; a filter change drops what no longer fits', async () => {
    const { calls } = mockApi(
      routes({
        'PATCH /admin/live/groups': (call) =>
          json({ updated: (call.body as { ids: number[] }).ids.length }),
      }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    await user.click(screen.getByRole('checkbox', { name: 'Alle 3 Treffer auswählen' }));
    const bar = screen.getByRole('region', { name: 'Aktionen für die ausgewählten Gruppen' });
    expect(within(bar).getByText('3 Gruppen ausgewählt')).toBeVisible();
    // Sport out of the selection, then the filter «Ausgeblendete»: Schweiz falls out.
    await user.click(within(table).getByRole('checkbox', { name: 'Sport auswählen' }));
    expect(within(bar).getByText('2 Gruppen ausgewählt')).toBeVisible();
    await user.click(screen.getByRole('radio', { name: /^Ausgeblendete/ }));
    expect(
      screen.getByText('1 ausgewählte Gruppe passt nicht zum neuen Filter und ist abgewählt.'),
    ).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'Einblenden' }));
    expect(await screen.findByText('1 Gruppe eingeblendet.')).toBeInTheDocument();
    // At the bottom, in the bar's place and its status (said once), replacing the line of the
    // dropped group: not in the page's line above the tabs (Marco's decision of 17 December 2026).
    const status = document.querySelector('[data-bulk-dock] p[role="status"]');
    expect(status).toHaveTextContent('1 Gruppe eingeblendet.');
    expect(screen.getAllByText('1 Gruppe eingeblendet.')).toHaveLength(1);
    expect(
      screen.queryByText('1 ausgewählte Gruppe passt nicht zum neuen Filter und ist abgewählt.'),
    ).toBeNull();
    const dock = status!.closest('[data-bulk-dock]') as HTMLElement;
    await user.click(within(dock).getByRole('button', { name: 'Schliessen' }));
    expect(status).toHaveTextContent('');
    // The focus goes to the list (no row stands in jsdom's window: its Tab stop, without a
    // scroll), never to the search or the h1 at the top of the page.
    await waitFor(() => expect(document.activeElement?.closest('tbody')).not.toBeNull());
    expect(table).toContainElement(document.activeElement as HTMLElement);
    expect(calls.find((call) => call.method === 'PATCH')?.body).toEqual({
      ids: [2],
      hidden: false,
    });
    expect(screen.queryByRole('region', { name: 'Aktionen für die ausgewählten Gruppen' })).toBe(
      null,
    );
  });

  it('keeps a refused bulk action in the bar until closed', async () => {
    mockApi(routes({ 'PATCH /admin/live/groups': () => problem(500, 'internal') }));
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    await user.click(within(table).getByRole('checkbox', { name: 'Schweiz auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Ausblenden' }));
    const bar = screen.getByRole('region', { name: 'Aktionen für die ausgewählten Gruppen' });
    expect(await within(bar).findByText('Die Aktion ist abgelehnt.')).toBeVisible();
    await user.click(within(bar).getByRole('button', { name: 'Schliessen' }));
    expect(within(bar).queryByText('Die Aktion ist abgelehnt.')).toBeNull();
  });

  it('deletes the selection after the dry run names the groups a source makes again', async () => {
    const { calls } = mockApi(
      routes({
        'POST /admin/live/groups/delete': (call) =>
          json({
            deleted: (call.body as { dryRun?: boolean }).dryRun ? 0 : 2,
            channels: 4,
            orphans: 0,
            recreated: ['Sport'],
            recreatedCount: 1,
            becomeVisible: 3,
          }),
      }),
    );
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    await user.click(within(table).getByRole('checkbox', { name: 'Schweiz auswählen' }));
    await user.click(within(table).getByRole('checkbox', { name: 'Sport auswählen' }));
    await user.click(screen.getByRole('button', { name: 'Löschen …' }));
    const dialog = await screen.findByRole('dialog', { name: '2 Gruppen löschen?' });
    expect(
      await within(dialog).findByText(
        '4 Sender bleiben im Angebot; sie stehen danach nur nicht mehr in diesen Gruppen.',
      ),
    ).toBeVisible();
    expect(within(dialog).getByText(/^1 davon kommen aus gewählten Gruppen/)).toBeVisible();
    expect(
      within(dialog).getByText(
        '3 Sender waren nur in ausgeblendeten Gruppen und werden für Zuschauer sichtbar.',
      ),
    ).toBeVisible();
    expect(within(dialog).getByText('«Sport»')).toBeVisible();
    // The name stands under the bullet of the groups the source makes again.
    expect(within(dialog).getByText('«Sport»').parentElement?.closest('li')).toHaveTextContent(
      /^1 davon kommen aus gewählten Gruppen/,
    );
    await user.click(within(dialog).getByRole('button', { name: '2 löschen' }));
    expect(await screen.findByText('2 Gruppen gelöscht.')).toBeInTheDocument();
    expect(calls.filter((call) => call.method === 'POST').at(-1)?.body).toEqual({ ids: [4, 7] });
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
    await waitFor(() => expect(sport).toBeChecked());

    // Refused: the switch goes back to what the server has, the refusal stands below the row.
    await user.click(within(table).getByRole('switch', { name: 'Sport ausgeblendet' }));
    const row = within(table).getByRole('rowheader', { name: /^Sport/ });
    expect(await within(row).findByRole('alert')).toBeVisible();
    await waitFor(() =>
      expect(within(table).getByRole('switch', { name: 'Sport ausgeblendet' })).toBeChecked(),
    );
  });

  it('is one Tab stop; End reaches the last group beyond the drawn rows', async () => {
    groupsWindow.size = 20;
    const lots = many(50);
    mockApi(routes({ 'GET /admin/live/groups': () => json({ groups: lots }) }));
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    expect(within(table).getAllByRole('rowheader')).toHaveLength(20);
    // Only the first row's controls are in the Tab order.
    const first = within(table).getByRole('checkbox', { name: 'Gruppe 001 auswählen' });
    const second = within(table).getByRole('checkbox', { name: 'Gruppe 002 auswählen' });
    expect(first).not.toHaveAttribute('tabindex', '-1');
    expect(second).toHaveAttribute('tabindex', '-1');
    act(() => first.focus());
    await user.keyboard('{End}');
    const last = await within(table).findByRole('checkbox', { name: 'Gruppe 050 auswählen' });
    await waitFor(() => expect(last).toHaveFocus());
    expect(last).not.toHaveAttribute('tabindex', '-1');
    await user.keyboard('{Home}');
    await waitFor(() => expect(first).toHaveFocus());
  });

  // Apart from the long list above: selecting by keys needs a few rows, not 130 drawn ones that
  // each key press draws anew (round 6).
  it('selects with Space and up to the row chosen last with Shift+Space', async () => {
    mockApi(routes({ 'GET /admin/live/groups': () => json({ groups: many(5) }) }));
    renderApp('/admin/tv?tab=gruppen');
    const user = userEvent.setup();
    const table = await screen.findByRole('table', { name: 'Gruppen' });
    act(() => within(table).getByRole('checkbox', { name: 'Gruppe 001 auswählen' }).focus());
    await user.keyboard(' ');
    await user.keyboard('{ArrowDown}{ArrowDown}');
    await user.keyboard('{Shift>} {/Shift}');
    expect(screen.getByText('3 Gruppen ausgewählt')).toBeVisible();
  });
});
