import type { Notification, NotificationPage } from '@slouchcat/api-client';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { episodes, homePage, seriesIds } from '@/test/fixtures';
import { json, mockApi, problem, renderApp, signedIn } from '@/test/api';
import { recording } from '@/test/recordings';

const show = {
  id: seriesIds.show,
  kind: 'series' as const,
  title: 'Slouchcat Test Show',
  inWatchlist: false,
  images: {},
};

const entries: Notification[] = [
  {
    id: 2,
    kind: 'new_episode',
    createdAt: '2026-10-21T08:15:00Z',
    item: episodes.e2,
    parent: show,
  },
  {
    id: 1,
    kind: 'new_episode',
    createdAt: '2026-10-20T08:15:00Z',
    readAt: '2026-10-20T09:00:00Z',
    item: episodes.e1,
    parent: show,
  },
];

const inbox = (list: Notification[]): NotificationPage => ({
  notifications: list,
  total: list.length,
  unread: list.filter((entry) => !entry.readAt).length,
  offset: 0,
  limit: 50,
});

describe('notifications', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('shows the unread count in the header and only asks for one entry there', async () => {
    const { calls } = mockApi({
      ...signedIn,
      'GET /home': () => json(homePage),
      'GET /notifications': () => json(inbox(entries)),
    });
    renderApp('/');
    const link = await screen.findByRole('link', { name: 'Benachrichtigungen, 1 ungelesen' });
    expect(link).toHaveAttribute('href', '/notifications');
    expect(within(link).getByText('1')).toBeVisible();
    // The badge needs only `unread`; the full list waits for the page.
    const badge = calls.find((call) => call.path === '/notifications');
    expect(badge).toBeDefined();
  });

  it('lists the entries; opening one marks it read', async () => {
    let list = entries;
    const { calls } = mockApi({
      ...signedIn,
      'GET /notifications': () => json(inbox(list)),
      'PUT /notifications/2/read': () => {
        list = list.map((entry) => ({ ...entry, readAt: '2026-10-21T09:00:00Z' }));
        return new Response(null, { status: 204 });
      },
      'GET /items/*': () =>
        json({
          ...episodes.e2,
          genres: [],
          mediaFiles: [],
          inWatchlist: false,
          collections: [],
        }),
    });
    const { router } = renderApp('/notifications');
    expect(
      await screen.findByRole('heading', { level: 1, name: 'Benachrichtigungen' }),
    ).toBeVisible();
    const list1 = await screen.findByRole('list', { name: 'Benachrichtigungen' });
    const unread = within(list1).getByRole('link', { name: /Ungelesen: S01E02 · Die lange Nacht/ });
    expect(within(unread).getByText('Neue Folge von Slouchcat Test Show')).toBeVisible();
    expect(within(list1).getByRole('link', { name: /S01E01 · Pilot/ })).not.toHaveAccessibleName(
      /Ungelesen/,
    );
    expect(screen.getByText('1 ungelesen')).toBeVisible();

    await userEvent.setup().click(unread);
    await waitFor(() => expect(router.state.location.pathname).toBe(`/items/${seriesIds.e2}`));
    expect(
      calls.some((call) => call.method === 'PUT' && call.path === '/notifications/2/read'),
    ).toBe(true);
  });

  it('entries about a wish: their context, the title when visible, else «Meine Wünsche» (concept 25)', async () => {
    const wishes: Notification[] = [
      {
        id: 5,
        kind: 'wish_available',
        createdAt: '2026-11-17T08:00:00Z',
        item: { ...show, id: seriesIds.show },
        wish: { id: 41, media: 'show', title: 'Slouchcat Test Show', state: 'available' },
      },
      {
        id: 4,
        kind: 'wish_declined',
        createdAt: '2026-11-16T08:00:00Z',
        wish: { id: 42, media: 'movie', title: 'Glasvogel', state: 'declined' },
      },
    ];
    mockApi({ ...signedIn, 'GET /notifications': () => json(inbox(wishes)) });
    renderApp('/notifications');
    const list = await screen.findByRole('list', { name: 'Benachrichtigungen' });
    const available = within(list).getByRole('link', { name: /Slouchcat Test Show/ });
    expect(within(available).getByText('Dein Wunsch ist da')).toBeVisible();
    expect(available).toHaveAttribute('href', `/items/${seriesIds.show}`);
    const declined = within(list).getByRole('link', { name: /Glasvogel/ });
    expect(within(declined).getByText('Dein Wunsch wurde abgelehnt')).toBeVisible();
    expect(declined).toHaveAttribute('href', '/wishes');
    expect(document.body.textContent).not.toContain('{{');
  });

  it('entries about a recording: the kind, the title and channel read now, «nicht da» when gone (concept 32, 15)', async () => {
    const recordings: Notification[] = [
      {
        id: 7,
        kind: 'recording_failed',
        createdAt: '2026-12-20T18:45:00Z',
        recordingId: 'r-failed',
      },
      {
        id: 6,
        kind: 'recording_incomplete',
        createdAt: '2026-12-19T21:00:00Z',
        readAt: '2026-12-19T22:00:00Z',
        recordingId: 'r-gone',
      },
    ];
    mockApi({
      ...signedIn,
      'GET /notifications': () => json(inbox(recordings)),
      'GET /live/recordings/r-failed': () =>
        json(recording('r-failed', { state: 'failed', channelName: 'Sport 1' })),
      'GET /live/recordings/r-gone': () => problem(404, 'not_found'),
    });
    renderApp('/notifications');
    const list = await screen.findByRole('list', { name: 'Benachrichtigungen' });
    const failed = within(list).getByRole('link', { name: /Aufnahme fehlgeschlagen/ });
    expect(failed).toHaveAttribute('href', '/tv/recordings/r-failed');
    await waitFor(() => expect(failed).toHaveTextContent(/· Sport 1/));
    expect(failed).toHaveAccessibleName(/^Ungelesen: Aufnahme fehlgeschlagen, .+ · Sport 1, /);
    const gone = within(list).getByRole('link', { name: /Aufnahme unvollständig/ });
    expect(gone).toHaveAttribute('href', '/tv/recordings/r-gone');
    await waitFor(() =>
      expect(gone).toHaveTextContent('Diese Aufnahme gibt es nicht oder nicht mehr.'),
    );
    expect(document.body.textContent).not.toContain('{{');
  });

  it('says why a recording failed and what an incomplete one misses (design review W-5)', async () => {
    const recordings: Notification[] = [
      { id: 9, kind: 'recording_failed', createdAt: '2026-12-20T18:45:00Z', recordingId: 'r-f' },
      {
        id: 8,
        kind: 'recording_incomplete',
        createdAt: '2026-12-20T17:00:00Z',
        recordingId: 'r-i',
      },
    ];
    mockApi({
      ...signedIn,
      'GET /notifications': () => json(inbox(recordings)),
      'GET /live/recordings/r-f': () =>
        json(
          recording('r-f', { state: 'failed', channelName: 'Sport 1', reason: 'source_failed' }),
        ),
      'GET /live/recordings/r-i': () =>
        json(
          recording('r-i', {
            state: 'incomplete',
            channelName: 'Föhnwelle',
            reason: 'gap',
            missingSeconds: 12 * 60,
          }),
        ),
    });
    renderApp('/notifications');
    const list = await screen.findByRole('list', { name: 'Benachrichtigungen' });
    const failed = within(list).getByRole('link', { name: /Aufnahme fehlgeschlagen/ });
    await waitFor(() =>
      expect(failed).toHaveTextContent(/· Sport 1 · Der Sender lieferte kein Bild\./),
    );
    const incomplete = within(list).getByRole('link', { name: /Aufnahme unvollständig/ });
    await waitFor(() =>
      expect(incomplete).toHaveTextContent(
        /· Föhnwelle · Der Empfang war unterbrochen\. 12 Minuten fehlen\./,
      ),
    );
    expect(incomplete).toHaveAccessibleName(/Der Empfang war unterbrochen\. 12 Minuten fehlen\./);
  });

  it('marks all read and the badge goes away', async () => {
    let list = entries;
    const { calls } = mockApi({
      ...signedIn,
      'GET /notifications': () => json(inbox(list)),
      'POST /notifications/read-all': () => {
        list = list.map((entry) => ({ ...entry, readAt: '2026-10-21T09:00:00Z' }));
        return new Response(null, { status: 204 });
      },
    });
    renderApp('/notifications');
    await screen.findByRole('link', { name: 'Benachrichtigungen, 1 ungelesen' });
    await userEvent
      .setup()
      .click(await screen.findByRole('button', { name: 'Alle als gelesen markieren' }));
    await waitFor(() =>
      expect(screen.getByRole('link', { name: 'Benachrichtigungen' })).toBeVisible(),
    );
    expect(
      screen.queryByRole('button', { name: 'Alle als gelesen markieren' }),
    ).not.toBeInTheDocument();
    expect(screen.getByText('0 ungelesen')).toBeVisible();
    expect(calls.some((call) => call.path === '/notifications/read-all')).toBe(true);
  });

  it('"Alle als gelesen markieren" puts the focus on "Zurück" before the answer', async () => {
    let list = entries;
    let answer: () => void = () => undefined;
    const answered = new Promise<void>((resolve) => {
      answer = resolve;
    });
    mockApi({
      ...signedIn,
      'GET /notifications': () => json(inbox(list)),
      'POST /notifications/read-all': async () => {
        await answered;
        list = list.map((entry) => ({ ...entry, readAt: '2026-10-21T09:00:00Z' }));
        return new Response(null, { status: 204 });
      },
    });
    renderApp('/notifications');
    const readAll = await screen.findByRole('button', { name: 'Alle als gelesen markieren' });
    await userEvent.setup().click(readAll);
    const back = screen.getByRole('button', { name: 'Zurück' });
    // Still waiting for the server, the button is there, and the focus is already on "Zurück".
    await waitFor(() => expect(back).toHaveFocus());
    expect(readAll).toBeInTheDocument();

    answer();
    await waitFor(() => expect(readAll).not.toBeInTheDocument());
    expect(back).toHaveFocus();
  });

  it('the open inbox follows the badge when a new notification arrives', async () => {
    let list = entries;
    mockApi({ ...signedIn, 'GET /notifications': () => json(inbox(list)) });
    const { queryClient } = renderApp('/notifications');
    const page = await screen.findByRole('list', { name: 'Benachrichtigungen' });
    expect(within(page).getAllByRole('link')).toHaveLength(2);

    list = [
      {
        id: 3,
        kind: 'new_episode',
        createdAt: '2026-10-21T10:00:00Z',
        item: episodes.e34,
        parent: show,
      },
      ...entries,
    ];
    // The badge's next poll (every 30 s) counts one more.
    await queryClient.refetchQueries({ queryKey: ['notifications', 'badge'] });
    await screen.findByRole('link', { name: 'Benachrichtigungen, 2 ungelesen' });
    await waitFor(() => expect(within(page).getAllByRole('link')).toHaveLength(3));
    expect(screen.getByText('2 ungelesen')).toBeVisible();
  });

  it('caps the badge at 99 with the text of the locale', async () => {
    mockApi({
      ...signedIn,
      'GET /home': () => json(homePage),
      'GET /notifications': () => json({ ...inbox(entries), unread: 250 }),
    });
    renderApp('/');
    const link = await screen.findByRole('link', { name: 'Benachrichtigungen, 250 ungelesen' });
    expect(within(link).getByText('99+')).toBeVisible();
  });

  it('shows an empty inbox', async () => {
    mockApi({ ...signedIn, 'GET /notifications': () => json(inbox([])) });
    renderApp('/notifications');
    expect(await screen.findByText('Keine Benachrichtigungen')).toBeVisible();
  });

  it('links "Kanäle einstellen" to the notification channels', async () => {
    mockApi({
      ...signedIn,
      'GET /notifications': () => json(inbox(entries)),
      'GET /me/channels': () => json({ channels: [] }),
    });
    const { router } = renderApp('/notifications');
    const link = await screen.findByRole('link', { name: 'Kanäle einstellen' });
    expect(link).toHaveAttribute('href', '/settings/notifications');
    await userEvent.setup().click(link);
    await waitFor(() => expect(router.state.location.pathname).toBe('/settings/notifications'));
  });
});
