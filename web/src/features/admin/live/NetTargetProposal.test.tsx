import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, type Routes } from '@/test/api';
import { ProposalButton } from './NetTargetProposal';
import type { LiveNetTargetProposal, LiveSource } from './types';

// The dialog «Vorschlag» (contract 1.55.0, ninth addendum to question 37, 15 LA-03): the server
// computes the fixed targets, the administrator accepts them with one confirmation. Invented
// multicast groups of MCAST-TEST-NET (233.252.0.0/24) only.

const PROPOSAL = '/admin/live/sources/7/net-target-proposal';
const ACCEPT = `${PROPOSAL}/accept`;

const source = (patch: Partial<LiveSource> = {}) =>
  ({
    id: 7,
    name: 'Multicast Beispiel',
    kind: 'm3u_url',
    enabled: true,
    counts: { channels: 40, active: 40, groups: 1, missing: 0, orphans: 0, notPermitted: 40 },
    localNotAllowed: [{ network: '233.252.0.0/28', port: 5510, scheme: 'udp', entries: 40 }],
    ...patch,
  }) as unknown as LiveSource;

const proposal = (patch: Partial<LiveNetTargetProposal> = {}): LiveNetTargetProposal => ({
  targets: [
    {
      protocol: 'udp',
      address: '233.252.0.0',
      prefixLength: 28,
      portFrom: 5510,
      portTo: 5510,
      addressCount: 16,
      portCount: 1,
      entries: 30,
    },
    {
      protocol: 'udp',
      address: '233.252.0.16',
      prefixLength: 28,
      portFrom: 5510,
      portTo: 5510,
      addressCount: 16,
      portCount: 1,
      entries: 6,
    },
  ],
  uncovered: [
    { protocol: 'udp', network: '233.252.0.240/28', port: 5510, entries: 4, reason: 'gateway' },
  ],
  totals: { networks: 2, addresses: 32, entries: 36, uncoveredEntries: 4, withoutNetwork: 2 },
  existingTargets: 1,
  maxTargets: 16,
  listFromInternet: true,
  interfaceMissing: false,
  token: 'token-1',
  expiresAt: Date.now() + 600_000,
  ...patch,
});

/** The source after the acceptance: nothing waits any more. */
const accepted = source({
  counts: {
    channels: 40,
    active: 40,
    groups: 1,
    missing: 0,
    orphans: 0,
    orphanFavorites: 0,
    notPermitted: 0,
  },
  localNotAllowed: [],
});

function renderButton(routes: Routes, at: Partial<LiveSource> = {}) {
  const api = mockApi({
    'GET /admin/live/overview': () =>
      json({
        network: {
          mode: 'own',
          interfaces: [{ name: 'eth1', addresses: ['192.0.2.10'], multicast: true }],
        },
      }),
    ...routes,
  });
  const onDone = vi.fn();
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={queryClient}>
      <ProposalButton source={source(at)} onDone={onDone} />
    </QueryClientProvider>,
  );
  /** The accept requests: their body and the `confirm` they sent. */
  const accepts = () =>
    api.fetchMock.mock.calls
      .map(([request]) => request)
      .filter((request) => new URL(request.url).pathname.endsWith('/accept'))
      .map((request) => new URL(request.url).searchParams.get('confirm'));
  const bodies = () => api.calls.filter((call) => call.path === ACCEPT).map((call) => call.body);
  return { ...api, onDone, accepts, bodies };
}

const open = async () => {
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Diese Ziele freigeben' }));
  const dialog = await screen.findByRole('dialog', {
    name: 'Feste Ziele für «Multicast Beispiel» freigeben',
  });
  return { user, dialog };
};

const confirmation = (dialog: HTMLElement) =>
  within(dialog).getByRole('checkbox', { name: /^Mit dieser Freigabe darf Slouchcat/ });

describe('ProposalButton (dialog «Vorschlag»)', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('opens with the numbers of the proposal, its networks, what it does not cover and V-3', async () => {
    renderButton({ [`GET ${PROPOSAL}`]: () => json(proposal()) });
    const { dialog } = await open();
    const lead = within(dialog).getByText(
      '2 Netze, 32 Adressen, 36 Einträge; danach 3 von 16 Zielen.',
    );
    await waitFor(() => expect(lead).toHaveFocus());
    const rows = within(dialog).getAllByRole('listitem');
    expect(rows[0]).toHaveTextContent('UDP/RTP · 233.252.0.0/28 · Port 551030 Einträge');
    expect(rows[1]).toHaveTextContent('UDP/RTP · 233.252.0.16/28 · Port 55106 Einträge');
    expect(
      within(dialog).getByText('4 Einträge liegen in Netzen, die der Vorschlag nicht deckt.'),
    ).toBeVisible();
    expect(within(dialog).getByText(/^2 Einträge haben keine Adresse/)).toBeVisible();
    // The networks with their reason are folded while something is proposed.
    expect(within(dialog).getByRole('button', { name: /Netze und Gründe/ })).toHaveAttribute(
      'aria-expanded',
      'false',
    );
    // The warning for UDP above the confirmation, which counts what it covers and names the
    // provider of a list from the internet.
    expect(
      within(dialog).getByText('Ein Gerät im Heimnetz kann diesen Sender fälschen'),
    ).toBeVisible();
    expect(confirmation(dialog)).toHaveAccessibleDescription(
      /^Ich gebe 2 Netze mit zusammen 32 Adressen frei, jedes mit einem Port\..*Der Anbieter dieser Liste/,
    );
    expect(within(dialog).queryByLabelText(/Schnittstelle/)).not.toBeInTheDocument();
  });

  it('asks for the confirmation first, then accepts with the token and the viewers', async () => {
    const { accepts, bodies, onDone } = renderButton(
      {
        [`GET ${PROPOSAL}`]: () => json(proposal()),
        [`POST ${ACCEPT}`]: () => json(accepted),
      },
      { running: { viewers: 2, recordings: 0 } },
    );
    const { user, dialog } = await open();
    expect(
      within(dialog).getByText(/^Über diese Quelle laufen gerade 2 Zuschauer\./),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Vorschlag annehmen' }));
    expect(confirmation(dialog)).toHaveFocus();
    expect(
      within(dialog).getByText(
        'Bestätige die neuen Ziele. Ohne Bestätigung speichert Slouchcat sie nicht.',
      ),
    ).toBeVisible();
    expect(accepts()).toEqual([]);

    await user.click(confirmation(dialog));
    await user.click(within(dialog).getByRole('button', { name: 'Vorschlag annehmen' }));
    await waitFor(() =>
      expect(onDone).toHaveBeenCalledWith(
        '2 Netze für «Multicast Beispiel» freigegeben.',
        expect.objectContaining({ id: 7 }),
      ),
    );
    expect(accepts()).toEqual(['2']);
    expect(bodies()).toEqual([{ token: 'token-1' }]);
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  });

  it('reads a changed proposal again, says so and asks for a new confirmation', async () => {
    let read = 0;
    let tries = 0;
    const { bodies } = renderButton({
      [`GET ${PROPOSAL}`]: () => {
        read += 1;
        return json(proposal({ token: `token-${read}` }));
      },
      [`POST ${ACCEPT}`]: () => {
        tries += 1;
        return tries === 1 ? problem(409, 'live_conflict', { reason: 'changed' }) : json(accepted);
      },
    });
    const { user, dialog } = await open();
    await user.click(confirmation(dialog));
    await user.click(within(dialog).getByRole('button', { name: 'Vorschlag annehmen' }));
    expect(
      await within(dialog).findByText(/^Die Ziele oder die gesperrten Einträge der Quelle/),
    ).toBeVisible();
    await waitFor(() => expect(read).toBe(2));
    expect(confirmation(dialog)).not.toBeChecked();
    await user.click(confirmation(dialog));
    await user.click(within(dialog).getByRole('button', { name: 'Vorschlag annehmen' }));
    await waitFor(() => expect(bodies()).toEqual([{ token: 'token-1' }, { token: 'token-2' }]));
  });

  it('reads an expired proposal again (422 token)', async () => {
    let read = 0;
    renderButton({
      [`GET ${PROPOSAL}`]: () => {
        read += 1;
        return json(proposal());
      },
      [`POST ${ACCEPT}`]: () =>
        problem(422, 'validation_failed', { errors: [{ field: 'token', code: 'invalid' }] }),
    });
    const { user, dialog } = await open();
    await user.click(confirmation(dialog));
    await user.click(within(dialog).getByRole('button', { name: 'Vorschlag annehmen' }));
    expect(
      await within(dialog).findByText(/^Ein Vorschlag gilt 10 Minuten und nur einmal\./),
    ).toBeVisible();
    await waitFor(() => expect(read).toBe(2));
  });

  it('names the viewers of now after 409 confirm_running and sends their number', async () => {
    let tries = 0;
    const { accepts } = renderButton({
      [`GET ${PROPOSAL}`]: () => json(proposal()),
      [`POST ${ACCEPT}`]: () => {
        tries += 1;
        return tries === 1
          ? problem(409, 'live_conflict', { reason: 'confirm_running', viewers: 3 } as never)
          : json(accepted);
      },
    });
    const { user, dialog } = await open();
    await user.click(confirmation(dialog));
    await user.click(within(dialog).getByRole('button', { name: 'Vorschlag annehmen' }));
    expect(
      await within(dialog).findByText(
        'Jetzt laufen 3 Zuschauer über diese Quelle. Prüfe und bestätige noch einmal.',
      ),
    ).toBeVisible();
    expect(confirmation(dialog)).toBeChecked();
    await user.click(within(dialog).getByRole('button', { name: 'Vorschlag annehmen' }));
    await waitFor(() => expect(accepts()).toEqual(['0', '3']));
  });

  it('asks for the interface and says a refusal at its field (422 interface_missing)', async () => {
    let tries = 0;
    const { bodies } = renderButton({
      [`GET ${PROPOSAL}`]: () => json(proposal({ interfaceMissing: true })),
      [`POST ${ACCEPT}`]: () => {
        tries += 1;
        return tries === 1
          ? problem(422, 'validation_failed', {
              errors: [{ field: 'enabled', code: 'interface_missing' }],
            })
          : json(accepted);
      },
    });
    const { user, dialog } = await open();
    const field = within(dialog).getByRole('combobox', {
      name: 'Schnittstelle für UDP, RTP und Multicast',
    });
    expect(within(dialog).getByText('Keine Schnittstelle gewählt')).toBeVisible();
    await user.click(confirmation(dialog));
    await user.click(within(dialog).getByRole('button', { name: 'Vorschlag annehmen' }));
    expect(
      await within(dialog).findByText(
        'Wähle zuerst eine Schnittstelle. Ohne Schnittstelle empfängt die Quelle nichts über UDP, RTP oder Multicast.',
      ),
    ).toBeVisible();
    await waitFor(() => expect(field).toHaveFocus());
    await user.selectOptions(field, 'eth1');
    await user.click(within(dialog).getByRole('button', { name: 'Vorschlag annehmen' }));
    await waitFor(() =>
      expect(bodies()).toEqual([
        { token: 'token-1' },
        { token: 'token-1', listenInterface: 'eth1' },
      ]),
    );
  });

  it('says why there is nothing to propose and only closes', async () => {
    renderButton({
      [`GET ${PROPOSAL}`]: () =>
        json(
          proposal({
            targets: [],
            token: undefined,
            expiresAt: undefined,
            existingTargets: 16,
            uncovered: [
              {
                protocol: 'udp',
                network: '233.252.1.0/28',
                port: 5510,
                entries: 4,
                reason: 'limit',
              },
            ],
            totals: {
              networks: 0,
              addresses: 0,
              entries: 0,
              uncoveredEntries: 4,
              withoutNetwork: 0,
            },
          }),
        ),
    });
    const { dialog } = await open();
    expect(
      within(dialog).getByText(/^Nichts vorzuschlagen: Die Quelle hat schon alle 16 Ziele\./),
    ).toBeVisible();
    // Open when nothing is proposed: the networks and why.
    expect(within(dialog).getByRole('button', { name: /Netze und Gründe/ })).toHaveAttribute(
      'aria-expanded',
      'true',
    );
    expect(within(dialog).getByText(/Grenze von 16 Zielen je Quelle erreicht\./)).toBeVisible();
    expect(within(dialog).queryByRole('button', { name: 'Vorschlag annehmen' })).toBeNull();
    expect(within(dialog).queryByRole('checkbox')).toBeNull();
    expect(within(dialog).getByRole('link', { name: 'Ziele von Hand eintragen' })).toHaveAttribute(
      'href',
      '/admin/live/sources/7#heimnetz',
    );
    expect(within(dialog).getByRole('button', { name: 'Schliessen' })).toBeVisible();
  });

  it('says a failed reading in the dialog with «Erneut versuchen»', async () => {
    let read = 0;
    renderButton({
      [`GET ${PROPOSAL}`]: () => {
        read += 1;
        return read === 1 ? problem(500, 'internal') : json(proposal());
      },
    });
    const { user, dialog } = await open();
    await user.click(within(dialog).getByRole('button', { name: 'Erneut versuchen' }));
    expect(
      await within(dialog).findByText('2 Netze, 32 Adressen, 36 Einträge; danach 3 von 16 Zielen.'),
    ).toBeVisible();
  });
});
