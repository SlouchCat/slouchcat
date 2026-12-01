import type { Profile } from '@slouchcat/api-client';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, renderApp, session, signedIn, type Routes } from '@/test/api';
import { accountLibraries, profiles } from '@/test/fixtures';

// LS-21 in stage 5 (concept 28, 14 section 1.3, AK-L-160 UI part, AK-L-146 UI part): the switch
// «Aufnahmen» of the profile form between «Live-TV» and «Timeshift», only with «Live-TV» and under
// its own cap of the account; the dialog that deletes a profile names number and size of its
// recordings (DR-04, numbers only); the link «Aufnahmen meiner Profile» (LS-14) for the primary
// profile with profiles with an age limit (`SessionInfo.live.profileRecordings`).

const routes = (list: Profile[], extra: Routes = {}): Routes => ({
  ...signedIn,
  'GET /profiles': () => json(list),
  'GET /libraries': () => json(accountLibraries),
  ...extra,
});

async function openLena(list: Profile[], extra: Routes = {}) {
  const api = mockApi(routes(list, extra));
  renderApp('/settings/profiles');
  const user = userEvent.setup();
  const lena = await screen.findByRole('article', { name: 'Lena' });
  await user.click(within(lena).getByRole('button', { name: 'Bearbeiten' }));
  const dialog = await screen.findByRole('dialog', { name: 'Profil bearbeiten' });
  await user.click(within(dialog).getByRole('button', { name: /Live-TV/ }));
  return { ...api, user, dialog, lena };
}

describe('profile form: recordings', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('switches «Aufnahmen» and sends only what was switched', async () => {
    const lena = {
      ...profiles[1]!,
      canLiveTv: true,
      canLiveTimeshift: false,
      canLiveRecord: false,
    };
    const { calls, user, dialog } = await openLena([profiles[0]!, lena], {
      'PATCH /profiles/2': () => json(lena),
    });
    expect(dialog).toHaveTextContent('Live-TV: an · Aufnahmen: aus · Timeshift: aus');
    // In the order of the concept: Live-TV, Aufnahmen, Timeshift (14 section 1.3).
    const names = within(dialog)
      .getAllByRole('switch')
      .map((entry) => entry.getAttribute('name'));
    expect(names.slice(-3)).toEqual(['canLiveTv', 'canLiveRecord', 'canLiveTimeshift']);
    const toggle = within(dialog).getByRole('switch', { name: 'Aufnahmen' });
    expect(toggle).toHaveAccessibleDescription(
      'Sendungen aufnehmen. Aufnahmen belegen Speicher des Kontos.',
    );
    await user.click(toggle);
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(dialog).toHaveTextContent('Aufnahmen: an');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    const body = calls.find((call) => call.method === 'PATCH')?.body;
    expect(body).toMatchObject({ canLiveRecord: true });
    expect(body).not.toHaveProperty('canLiveTv');
    expect(body).not.toHaveProperty('canLiveTimeshift');
  });

  it('locks «Aufnahmen» without «Live-TV» and under its own cap, with the reason', async () => {
    const lena = { ...profiles[1]!, canLiveTv: true, canLiveRecord: true };
    const { calls, user, dialog } = await openLena([profiles[0]!, lena], {
      'PATCH /profiles/2': () => json(lena),
    });
    const toggle = within(dialog).getByRole('switch', { name: 'Aufnahmen' });
    expect(toggle).toBeChecked();
    await user.click(within(dialog).getByRole('switch', { name: 'Live-TV' }));
    expect(toggle).toHaveAttribute('aria-disabled', 'true');
    expect(toggle).not.toBeChecked();
    expect(toggle).toHaveAccessibleDescription('Zuerst Live-TV einschalten.');
    await user.click(toggle);
    expect(toggle).not.toBeChecked();
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.method === 'PATCH')?.body).not.toHaveProperty('canLiveRecord');
  });

  it('locks «Aufnahmen» under the cap of the account and leaves «Live-TV» free', async () => {
    const { dialog } = await openLena([
      profiles[0]!,
      { ...profiles[1]!, canLiveTv: true, canLiveRecord: true, liveCapped: ['recordings'] },
    ]);
    expect(within(dialog).getByRole('switch', { name: 'Live-TV' })).toBeEnabled();
    const toggle = within(dialog).getByRole('switch', { name: 'Aufnahmen' });
    expect(toggle).toHaveAttribute('aria-disabled', 'true');
    expect(toggle).not.toBeChecked();
    expect(toggle).toHaveAccessibleDescription(
      'Für dein Konto nicht freigeschaltet. Das kann der Server-Admin ändern.',
    );
  });

  it('shows no «Aufnahmen» on a server that does not know it', async () => {
    const { dialog } = await openLena([profiles[0]!, { ...profiles[1]!, canLiveTv: true }]);
    expect(within(dialog).queryByRole('switch', { name: 'Aufnahmen' })).toBeNull();
  });
});

describe('profile list: recordings', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('names number and size of the recordings before a profile is deleted', async () => {
    mockApi(
      routes(profiles, {
        'GET /profiles/2/live-usage': () => json({ recordings: 3, bytes: 12_400_000_000 }),
      }),
    );
    renderApp('/settings/profiles');
    const user = userEvent.setup();
    const lena = await screen.findByRole('article', { name: 'Lena' });
    await user.click(within(lena).getByRole('button', { name: 'Weitere Aktionen für Lena' }));
    await user.click(
      within(await screen.findByRole('menu')).getByRole('menuitem', { name: 'Löschen' }),
    );
    const confirm = await screen.findByRole('alertdialog', { name: 'Profil „Lena“ löschen?' });
    expect(confirm).toHaveTextContent(
      'Auch seine 3 Aufnahmen (12.4 GB) werden gelöscht; laufende Aufnahmen enden vorher.',
    );
  });

  it('says nothing of recordings when the profile has none or the server knows none', async () => {
    mockApi(
      routes(profiles, { 'GET /profiles/2/live-usage': () => json({ recordings: 0, bytes: 0 }) }),
    );
    renderApp('/settings/profiles');
    const user = userEvent.setup();
    const lena = await screen.findByRole('article', { name: 'Lena' });
    await user.click(within(lena).getByRole('button', { name: 'Weitere Aktionen für Lena' }));
    await user.click(
      within(await screen.findByRole('menu')).getByRole('menuitem', { name: 'Löschen' }),
    );
    const confirm = await screen.findByRole('alertdialog', { name: 'Profil „Lena“ löschen?' });
    expect(confirm).not.toHaveTextContent('Aufnahme');
  });

  it('links «Aufnahmen meiner Profile» (LS-14) only with profiles with an age limit', async () => {
    mockApi(
      routes(profiles, {
        'GET /auth/session': () =>
          json({
            ...session,
            live: { tv: false, reason: 'account_not_allowed', profileRecordings: true },
          }),
      }),
    );
    renderApp('/settings/profiles');
    expect(await screen.findByRole('link', { name: 'Aufnahmen meiner Profile' })).toHaveAttribute(
      'href',
      '/live/recordings/profiles',
    );
  });

  it('has no link without them', async () => {
    mockApi(routes(profiles));
    renderApp('/settings/profiles');
    await screen.findByRole('article', { name: 'Lena' });
    expect(screen.queryByRole('link', { name: 'Aufnahmen meiner Profile' })).toBeNull();
  });
});
