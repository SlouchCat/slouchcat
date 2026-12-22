import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, renderApp, signedIn, type Routes } from '@/test/api';
import { noGuideData } from '@/test/liveTv';
import type {
  LiveGrant,
  LiveGrantOverview,
  LiveGrantProposal,
  LiveMulticast,
  LiveSource,
} from './queries';

// Network grants of live TV (concept 31, 8.4, 8.5 and 11.6): a source that needs multicast groups
// or addresses in the home network shows a proposal per kind after «Hinzufügen», each saying what
// it opens before «Freigeben»; «Quellen» names a source that waits or a network fault in one
// sentence; «Einstellungen» lists the grants with «Entziehen».

/** The check waits for typing to pause (PROBE_DELAY_MS); the answer comes after it. */
const AFTER_PAUSE = { timeout: 3000 };

const multicastSource: LiveSource = {
  id: 7,
  kind: 'multicast',
  name: 'Kabel Multicast',
  origin: 'udp://239.1.1.1',
  channelId: 70,
  state: 'idle',
  createdAt: '2026-12-10T10:00:00Z',
  slots: 1,
  slotsInUse: 0,
  lockSeconds: 0,
  channelCount: 1,
  onlyAtHome: false,
  userAgent: 'Slouchcat/1.59.0',
};

const multicastProposal: LiveGrantProposal = {
  sourceId: 7,
  kind: 'multicast',
  summary: '239.1.1.1',
  count: 1,
  items: [{ target: '239.1.1.1', port: 5000, scheme: 'udp', channels: 1 }],
};

const localProposal: LiveGrantProposal = {
  sourceId: 7,
  kind: 'local',
  summary: '192.168.1.20',
  count: 2,
  items: [
    { target: '192.168.1.20', port: 8080, scheme: 'http', path: '/live/eins.ts', channels: 1 },
    { target: '192.168.1.20', port: 8080, scheme: 'http', path: '/live/zwei.ts', channels: 1 },
  ],
};

const missing: LiveMulticast = {
  companion: 'missing',
  interfaces: [],
  configured: 'unknown',
  switch: { state: 'missing' },
};

const noContent = () => new Response(null, { status: 204 });

/** A server whose proposals go once decided; `extra` adds or replaces routes. */
function server(proposals: LiveGrantProposal[], extra: Routes = {}, multicast = missing) {
  const overview: LiveGrantOverview = { proposals: [...proposals], grants: [] };
  const sources: LiveSource[] = [];
  const routes: Routes = {
    ...signedIn,
    ...noGuideData,
    'GET /admin/live/sources': () => json({ sources }),
    'POST /admin/live/sources/probe': () =>
      json({ kind: 'multicast', grantsNeeded: { multicast: 1, local: 0 } }),
    'POST /admin/live/sources': () => {
      sources.push(multicastSource);
      return json(multicastSource, 201);
    },
    'GET /admin/live/grants': () => json(overview),
    'GET /admin/live/multicast': () => json(multicast),
    'POST /admin/live/sources/7/grants': (call) => {
      const { kind } = call.body as { kind: string };
      overview.proposals = overview.proposals.filter((proposal) => proposal.kind !== kind);
      return noContent();
    },
    ...extra,
  };
  return { ...mockApi(routes), overview, sources };
}

async function addMulticast() {
  renderApp('/admin/tv?tab=programmdaten');
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Programmquelle hinzufügen' }));
  const dialog = await screen.findByRole('dialog', { name: 'Quelle hinzufügen' });
  await user.type(within(dialog).getByRole('textbox', { name: /^Name/ }), 'Kabel Multicast');
  await user.type(
    within(dialog).getByRole('textbox', { name: /^Adresse oder Datei/ }),
    'udp://@239.1.1.1:5000',
  );
  return { user, dialog };
}

const decisions = (calls: { method: string; path: string; body: unknown }[]) =>
  calls.filter((call) => call.path === '/admin/live/sources/7/grants').map((call) => call.body);

/** After the network step: the step «ist hinzugefügt» (package 14.5); «Schliessen» ends the dialog. */
async function closeDone(user: ReturnType<typeof userEvent.setup>) {
  const done = await screen.findByRole('dialog', { name: '«Kabel Multicast» ist hinzugefügt' });
  await user.click(within(done).getByRole('button', { name: 'Schliessen' }));
}

describe('the network grants of live TV', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('asks for the grant after «Hinzufügen» and says what it opens before «Freigeben»', async () => {
    const { calls } = server([multicastProposal]);
    const { user, dialog } = await addMulticast();
    expect(
      await within(dialog).findByText(
        'Erkannt: ein Multicast-Stream mit einem Sender. Nach dem Hinzufügen fragt Slouchcat nach der Freigabe für 1 Multicast-Gruppe.',
        {},
        AFTER_PAUSE,
      ),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));

    const step = await screen.findByRole('dialog', {
      name: 'Netzwerkfreigabe für Kabel Multicast',
    });
    const intro = within(step).getByText(/^Kabel Multicast ist hinzugefügt\. /);
    await waitFor(() => expect(intro).toHaveFocus());
    const proposal = within(step).getByRole('region', { name: 'Multicast-Gruppen' });
    expect(
      within(proposal).getByText(
        'Freigeben öffnet 1 Multicast-Gruppe: 239.1.1.1, Port 5000, für 1 Sender.',
      ),
    ).toBeVisible();
    // Without the companion a grant brings nothing; the step says so above the proposals, and
    // without an updater it offers the steps by hand.
    const question = await within(step).findByText('Diese Quelle braucht den Multicast-Begleiter');
    expect(question).toBeVisible();
    expect(question.compareDocumentPosition(proposal)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);

    // «Details» says why and what the grant allows, and lists the group.
    const details = within(proposal).getByRole('button', { name: 'Details' });
    expect(details).toHaveAttribute('aria-expanded', 'false');
    await user.click(details);
    expect(details).toHaveAttribute('aria-expanded', 'true');
    expect(within(proposal).getByText('udp://@239.1.1.1:5000')).toBeVisible();

    // Tab from the sentence reaches the way to the companion, then «Freigeben».
    intro.focus();
    await user.tab();
    expect(within(step).getByRole('button', { name: 'Schritte von Hand' })).toHaveFocus();
    await user.tab();
    const grant = within(proposal).getByRole('button', { name: 'Freigeben' });
    expect(grant).toHaveFocus();
    await user.keyboard('{Enter}');
    await closeDone(user);
    expect(
      await screen.findByText(
        'Kabel Multicast ist hinzugefügt. Die Multicast-Gruppen von Kabel Multicast sind freigegeben.',
      ),
    ).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(decisions(calls)).toEqual([{ kind: 'multicast', decision: 'grant' }]);
  });

  it('shows an address in the home network apart from the groups, with port and path', async () => {
    const { calls } = server([multicastProposal, localProposal]);
    const { user, dialog } = await addMulticast();
    await within(dialog).findByText(/^Erkannt: /, {}, AFTER_PAUSE);
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    const step = await screen.findByRole('dialog', {
      name: 'Netzwerkfreigabe für Kabel Multicast',
    });
    const local = within(step).getByRole('region', { name: 'Adressen im Heimnetz' });
    // Each address stands above the buttons, not only under «Details».
    expect(within(local).getByText('http://192.168.1.20:8080/live/eins.ts')).toBeVisible();
    expect(within(local).getByText('http://192.168.1.20:8080/live/zwei.ts')).toBeVisible();
    expect(
      within(local).getByText(
        'Freigeben öffnet 2 Adressen im Heimnetz, jede genau mit ihrem Port und Pfad, für 2 Sender:',
      ),
    ).toBeVisible();

    // Refusing the addresses leaves the groups open; the dialog stays for them.
    await user.click(within(local).getByRole('button', { name: 'Ablehnen' }));
    await waitFor(() =>
      expect(within(step).queryByRole('region', { name: 'Adressen im Heimnetz' })).toBeNull(),
    );
    expect(within(step).getByRole('region', { name: 'Multicast-Gruppen' })).toBeVisible();
    await user.click(within(step).getByRole('button', { name: 'Später entscheiden' }));
    await closeDone(user);
    expect(
      await screen.findByText(
        'Kabel Multicast ist hinzugefügt. Die Adressen im Heimnetz von Kabel Multicast sind abgelehnt; ihre Sender bleiben aus.',
      ),
    ).toBeInTheDocument();
    expect(decisions(calls)).toEqual([{ kind: 'local', decision: 'refuse' }]);
  });

  it('grants a group on the interface the administrator picks', async () => {
    const { calls } = server(
      [{ ...multicastProposal, interface: 'eth0' }],
      {},
      {
        companion: 'running',
        interfaces: [
          { name: 'eth0', isDefault: true },
          { name: 'eth1', isDefault: false },
        ],
        configured: 'yes',
        switch: { state: 'ready' },
      },
    );
    const { user, dialog } = await addMulticast();
    await within(dialog).findByText(/^Erkannt: /, {}, AFTER_PAUSE);
    await user.click(within(dialog).getByRole('button', { name: 'Hinzufügen' }));
    const proposal = await screen.findByRole('region', { name: 'Multicast-Gruppen' });
    const select = await within(proposal).findByRole('combobox', { name: 'Schnittstelle' });
    expect(
      within(proposal).getByText(
        'Freigeben öffnet 1 Multicast-Gruppe: 239.1.1.1, Port 5000, über Schnittstelle eth0, für 1 Sender.',
      ),
    ).toBeVisible();
    expect(screen.queryByText('Diese Quelle braucht den Multicast-Begleiter')).toBeNull();
    await user.selectOptions(select, 'eth1');
    expect(within(proposal).getByText(/über Schnittstelle eth1, für 1 Sender\.$/)).toBeVisible();
    await user.click(within(proposal).getByRole('button', { name: 'Freigeben' }));
    await closeDone(user);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(decisions(calls)).toEqual([{ kind: 'multicast', decision: 'grant', interface: 'eth1' }]);
  });

  it('names a waiting source and a network fault in «Quellen», each in one sentence', async () => {
    const other: LiveSource = {
      ...multicastSource,
      id: 8,
      name: 'Zweite Gruppe',
      state: 'disturbed',
      problem: 'companion_missing',
    };
    const { sources, calls } = server([multicastProposal]);
    sources.push(multicastSource, other);
    renderApp('/admin/tv?tab=quellen');
    const user = userEvent.setup();
    expect(
      await screen.findByText('Kabel Multicast wartet auf eine Netzwerkfreigabe'),
    ).toBeVisible();
    expect(screen.getByText('Zweite Gruppe: Multicast-Begleiter fehlt')).toBeVisible();
    expect(
      screen.getByText(
        'Der Multicast-Begleiter antwortet nicht. Ohne den Updater richtest du ihn von Hand ein. Hast du das schon, nennt docker compose logs multicast den Grund.',
      ),
    ).toBeVisible();

    await user.click(screen.getByRole('button', { name: 'Freigabe für Kabel Multicast ansehen' }));
    const dialog = await screen.findByRole('dialog', {
      name: 'Netzwerkfreigabe für Kabel Multicast',
    });
    await user.click(within(dialog).getByRole('button', { name: 'Freigeben' }));
    expect(
      await screen.findByText('Die Multicast-Gruppen von Kabel Multicast sind freigegeben.'),
    ).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(screen.queryByText('Kabel Multicast wartet auf eine Netzwerkfreigabe')).toBeNull();
    expect(decisions(calls)).toEqual([{ kind: 'multicast', decision: 'grant' }]);
  });

  it('revokes a grant after asking, and lifts a refusal at once, in «Einstellungen»', async () => {
    const granted: LiveGrant = {
      id: 31,
      sourceId: 7,
      kind: 'multicast',
      state: 'granted',
      target: '239.1.1.1',
      port: 5000,
      scheme: 'udp',
      interface: 'eth0',
      decidedBy: 'owner@example.test',
      decidedAt: '2026-12-10T10:05:00Z',
    };
    const refused: LiveGrant = {
      id: 32,
      sourceId: 7,
      kind: 'local',
      state: 'refused',
      target: '192.168.1.20',
      port: 8080,
      scheme: 'http',
      path: '/live/eins.ts',
      decidedAt: '2026-12-10T10:06:00Z',
    };
    const { overview, sources, calls } = server([], {
      'GET /admin/live/settings': () =>
        json({
          lingerSeconds: 60,
          maxWarm: 8,
          maxConversions: 2,
          homeNetworks: [],
          zapping: 'both',
          pauseMinutes: 30,
          pauseBudgetGb: 10,
          pauseStore: { dir: '/cache/live-pause', state: 'ok', usedBytes: 0, active: 0 },
        }),
      'DELETE /admin/live/grants/*': (call) => {
        const id = Number(call.path.split('/').at(-1));
        overview.grants = overview.grants.filter((grant) => grant.id !== id);
        return noContent();
      },
    });
    overview.grants.push(granted, refused);
    sources.push(multicastSource);
    renderApp('/admin/tv?tab=einstellungen');
    const user = userEvent.setup();
    // The companion is missing while a multicast grant exists.
    expect(
      await screen.findByText('Freigegebene Sender brauchen den Multicast-Begleiter'),
    ).toBeVisible();
    const group = await screen.findByRole('button', { name: /^Kabel Multicast/ });
    expect(group).toHaveAttribute('aria-expanded', 'false');
    await user.click(group);
    const table = screen.getByRole('table', { name: 'Freigaben von Kabel Multicast' });
    expect(
      within(table).getByRole('rowheader', { name: 'udp://@239.1.1.1:5000 über eth0' }),
    ).toBeVisible();

    await user.click(
      within(table).getByRole('button', {
        name: 'Freigabe udp://@239.1.1.1:5000 über eth0 entziehen',
      }),
    );
    const confirm = await screen.findByRole('alertdialog', {
      name: 'Freigabe udp://@239.1.1.1:5000 über eth0 entziehen?',
    });
    await user.click(within(confirm).getByRole('button', { name: 'Entziehen' }));
    expect(
      await screen.findByText('Die Freigabe udp://@239.1.1.1:5000 über eth0 ist entzogen.'),
    ).toBeInTheDocument();

    await user.click(
      screen.getByRole('button', {
        name: 'Ablehnung http://192.168.1.20:8080/live/eins.ts aufheben',
      }),
    );
    expect(
      await screen.findByText(
        'Die Ablehnung http://192.168.1.20:8080/live/eins.ts ist aufgehoben; das Ziel steht wieder im Vorschlag.',
      ),
    ).toBeInTheDocument();
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(calls.filter((call) => call.method === 'DELETE').map((call) => call.path)).toEqual([
      '/admin/live/grants/31',
      '/admin/live/grants/32',
    ]);
    expect(await screen.findByText('Noch keine Freigabe.')).toBeVisible();
  });
});
