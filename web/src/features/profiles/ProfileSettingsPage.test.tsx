import { screen, waitFor, within } from '@testing-library/react';
import userEvent, { type UserEvent } from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { accountLibraries, profiles, ratingSystemOf } from '@/test/fixtures';
import { json, mockApi, problem, renderApp, session, signedIn, type Routes } from '@/test/api';

const manage: Routes = {
  ...signedIn,
  'GET /profiles': () => json(profiles),
  'GET /libraries': () => json(accountLibraries),
};

/** Opens «Weitere Aktionen» of a profile card (S-6: PIN and deletion live there). */
async function openMenu(user: UserEvent, card: HTMLElement, name: string) {
  await user.click(within(card).getByRole('button', { name: `Weitere Aktionen für ${name}` }));
  return screen.findByRole('menu');
}

describe('profile settings page', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('lists every profile with rating, language, PIN and libraries', async () => {
    mockApi(manage);
    renderApp('/settings/profiles');

    const user = userEvent.setup();
    expect(await screen.findByRole('heading', { level: 1, name: 'Profile' })).toBeVisible();
    const marco = await screen.findByRole('article', { name: 'Marco' });
    expect(within(marco).getByRole('heading', { level: 2, name: 'Marco' })).toBeVisible();
    expect(within(marco).getByText('Hauptprofil')).toBeVisible();
    expect(within(marco).getByText('FSK 18')).toBeVisible();
    expect(within(marco).getByText('Alle Bibliotheken')).toBeVisible();
    // Two buttons on the card, the rest in the menu (S-6).
    expect(within(marco).getByRole('button', { name: 'Bearbeiten' })).toBeVisible();
    expect(within(marco).getByRole('button', { name: 'Schauzeit anzeigen' })).toBeVisible();
    // The primary profile cannot be deleted.
    let menu = await openMenu(user, marco, 'Marco');
    expect(
      within(menu)
        .getAllByRole('menuitem')
        .map((item) => item.textContent),
    ).toEqual(['PIN setzen']);
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('menu')).not.toBeInTheDocument());

    const lena = screen.getByRole('article', { name: 'Lena' });
    expect(within(lena).getByText('FSK 12')).toBeVisible();
    expect(within(lena).getByText('English')).toBeVisible();
    expect(within(lena).getByText('PIN')).toBeVisible();
    expect(within(lena).getByText('Filme')).toBeVisible();
    menu = await openMenu(user, lena, 'Lena');
    expect(
      within(menu)
        .getAllByRole('menuitem')
        .map((item) => item.textContent),
    ).toEqual(['PIN ändern', 'PIN entfernen', 'Löschen']);
    // The deletion stands apart, under «Gefahr».
    expect(within(menu).getByText('Gefahr')).toBeVisible();
  });

  it('recommends a PIN for the primary profile while a profile has an age limit (E-9)', async () => {
    mockApi(manage);
    renderApp('/settings/profiles');
    const user = userEvent.setup();
    // Marco (primary) has no PIN, Lena is FSK 12.
    expect(await screen.findByText('PIN für das Hauptprofil empfohlen')).toBeVisible();
    await user.click(screen.getByRole('button', { name: 'PIN setzen' }));
    expect(await screen.findByRole('dialog', { name: 'PIN für Marco' })).toBeVisible();
  });

  it('recommends no PIN when the primary profile has one or no profile has an age limit', async () => {
    for (const list of [
      profiles.map((p) => (p.isPrimary ? { ...p, hasPin: true } : p)),
      profiles.map((p) => ({ ...p, maxRating: 18 })),
    ]) {
      mockApi({ ...manage, 'GET /profiles': () => json(list) });
      const { unmount } = renderApp('/settings/profiles');
      expect(await screen.findByRole('article', { name: 'Marco' })).toBeVisible();
      expect(screen.queryByText('PIN für das Hauptprofil empfohlen')).toBeNull();
      unmount();
      vi.unstubAllGlobals();
    }
  });

  it('gives a non-primary profile a notice instead of the management', async () => {
    const { calls } = mockApi({
      ...signedIn,
      'GET /auth/session': () =>
        json({ ...session, profile: { ...session.profile!, id: 2, isPrimary: false } }),
    });
    renderApp('/settings/profiles');
    expect(await screen.findByText('Nur im Hauptprofil')).toBeVisible();
    expect(screen.getByRole('link', { name: 'Profil wechseln' })).toHaveAttribute(
      'href',
      '/profiles',
    );
    expect(calls.some((call) => call.path === '/profiles')).toBe(false);
  });

  it('creates a profile from the dialog with the chosen settings', async () => {
    const { calls } = mockApi({
      ...manage,
      'POST /profiles': () => json({ ...profiles[1]!, id: 7, name: 'Kind' }, 201),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();

    await user.click(await screen.findByRole('button', { name: 'Profil hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Neues Profil' });
    expect(within(dialog).getByLabelText('Name')).toHaveFocus();

    await user.type(within(dialog).getByLabelText('Name'), 'Kind');
    await user.click(within(dialog).getByRole('radio', { name: 'FSK 6' }));
    await user.click(within(dialog).getByRole('radio', { name: 'English' }));
    await user.click(within(dialog).getByRole('radio', { name: 'Türkis' }));
    await user.click(within(dialog).getByRole('radio', { name: 'Auswahl' }));
    await user.click(within(dialog).getByRole('checkbox', { name: 'Serien' }));
    await user.type(within(dialog).getByLabelText(/^PIN/), '4321');
    // W-8 and K-5: the limits go as one object; an empty field means no limit.
    await user.click(within(dialog).getByRole('radio', { name: '720p' }));
    await user.type(within(dialog).getByLabelText('Bandbreite (kbit/s)'), '4000');
    await user.type(within(dialog).getByLabelText('Schauzeit pro Tag (Minuten)'), '60');
    await user.click(within(dialog).getByRole('button', { name: 'Profil anlegen' }));

    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.method === 'POST')?.body).toEqual({
      name: 'Kind',
      maxRating: 6,
      language: 'en',
      accent: 'teal',
      allLibraries: false,
      libraryIds: [2],
      limits: { maxHeight: 720, maxBitrateKbps: 4000, watchLimitMinutes: 60 },
      pin: '4321',
    });
  });

  it('the primary profile sets «Darf Titel anfordern» while wishes are on; the account caps it', async () => {
    const wishes = { enabled: true, canRequest: true, movies: true, shows: true };
    const { calls } = mockApi({
      ...manage,
      'GET /auth/session': () => json({ ...session, wishes }),
      'POST /profiles': () => json({ ...profiles[1]!, id: 7, name: 'Kind' }, 201),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Profil hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Neues Profil' });
    const right = within(dialog).getByRole('switch', { name: 'Darf Titel anfordern' });
    // Without an age limit a further profile starts with the right (ADR 0045); it can go.
    expect(right).toBeChecked();
    await user.type(within(dialog).getByLabelText('Name'), 'Kind');
    await user.click(right);
    expect(right).not.toBeChecked();
    await user.click(within(dialog).getByRole('button', { name: 'Profil anlegen' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.method === 'POST')?.body).toMatchObject({
      canRequest: false,
    });
  });

  it('locks «Darf Titel anfordern» off while the chosen rating is an age limit (ADR 0045)', async () => {
    const wishes = { enabled: true, canRequest: true, movies: true, shows: true };
    const { calls } = mockApi({
      ...manage,
      'GET /auth/session': () => json({ ...session, wishes }),
      'POST /profiles': () => json({ ...profiles[1]!, id: 7, name: 'Kind' }, 201),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Profil hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Neues Profil' });
    const right = within(dialog).getByRole('switch', { name: 'Darf Titel anfordern' });
    await user.type(within(dialog).getByLabelText('Name'), 'Kind');
    await user.click(within(dialog).getByRole('radio', { name: 'FSK 12' }));
    expect(right).toBeDisabled();
    expect(right).not.toBeChecked();
    expect(
      within(dialog).getByText(/Profile mit Altersgrenze dürfen keine Titel anfordern/),
    ).toBeVisible();
    // Back to 18: the switch is free again with the choice it had.
    await user.click(within(dialog).getByRole('radio', { name: 'FSK 18' }));
    expect(right).toBeEnabled();
    expect(right).toBeChecked();
    await user.click(within(dialog).getByRole('radio', { name: 'FSK 12' }));
    await user.click(within(dialog).getByRole('button', { name: 'Profil anlegen' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    // The server sets the right from the rating: the form sends none.
    expect(calls.find((call) => call.method === 'POST')?.body).not.toHaveProperty('canRequest');
  });

  it('shows the right coming back when an age limit is lifted, without sending the old value', async () => {
    const wishes = { enabled: true, canRequest: true, movies: true, shows: true };
    const { calls } = mockApi({
      ...manage,
      'GET /auth/session': () => json({ ...session, wishes }),
      'PATCH /profiles/2': () => json({ ...profiles[1]!, maxRating: 18, canRequest: true }),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();
    const lena = await screen.findByRole('article', { name: 'Lena' });
    await user.click(within(lena).getByRole('button', { name: 'Bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Profil bearbeiten' });
    const right = within(dialog).getByRole('switch', { name: 'Darf Titel anfordern' });
    // Lena has «FSK 12»: off and locked.
    expect(right).toBeDisabled();
    expect(right).not.toBeChecked();
    await user.click(within(dialog).getByRole('radio', { name: 'FSK 18' }));
    expect(right).toBeChecked();
    expect(right).toBeDisabled();
    expect(
      within(dialog).getByText(/Ohne Altersgrenze darf das Profil wieder anfordern/),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    const body = calls.find((call) => call.method === 'PATCH')?.body;
    expect(body).toMatchObject({ maxRating: 18 });
    expect(body).not.toHaveProperty('canRequest');
  });

  it('locks «Darf Titel anfordern» with the reason when the account has no right', async () => {
    mockApi({
      ...manage,
      'GET /auth/session': () =>
        json({
          ...session,
          wishes: {
            enabled: true,
            canRequest: false,
            reason: 'account_not_allowed',
            movies: false,
            shows: false,
          },
        }),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Profil hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Neues Profil' });
    expect(within(dialog).getByRole('switch', { name: 'Darf Titel anfordern' })).toBeDisabled();
    expect(within(dialog).getByText(/Dieses Konto darf keine Titel anfordern/)).toBeVisible();
  });

  it('locks the switch when the server refuses the right of the account (m8)', async () => {
    // The editor's session names a higher-ranked reason than the account's.
    const wishes = {
      enabled: true,
      canRequest: false,
      reason: 'profile_not_allowed',
      movies: false,
      shows: false,
    };
    mockApi({
      ...manage,
      'GET /auth/session': () => json({ ...session, wishes }),
      'POST /profiles': () =>
        problem(422, 'validation_failed', {
          errors: [{ field: 'canRequest', code: 'account_not_allowed' }],
        }),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Profil hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Neues Profil' });
    const right = within(dialog).getByRole('switch', { name: 'Darf Titel anfordern' });
    await user.type(within(dialog).getByLabelText('Name'), 'Kind');
    // The new profile starts with the right (ADR 0045), so the form sends it.
    expect(right).toBeChecked();
    await user.click(within(dialog).getByRole('button', { name: 'Profil anlegen' }));
    await waitFor(() => expect(right).toBeDisabled());
    expect(right).not.toBeChecked();
    expect(within(dialog).getByText(/Dieses Konto darf keine Titel anfordern/)).toBeVisible();
  });

  it('shows no request right while wishes are off', async () => {
    mockApi(manage);
    renderApp('/settings/profiles');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Profil hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Neues Profil' });
    expect(within(dialog).queryByRole('switch', { name: 'Darf Titel anfordern' })).toBeNull();
  });

  it('offers only ratings up to the ceiling of a guest account', async () => {
    mockApi({
      ...manage,
      'GET /auth/session': () =>
        json({
          account: {
            ...session.account,
            role: 'user',
            isOwner: false,
            maxRating: 12,
            allLibraries: false,
            libraryIds: [3],
          },
          profile: session.profile,
          ratingSystem: session.ratingSystem,
        }),
      'GET /libraries': () => json([{ id: 3, name: 'Kinder', kind: 'video' }]),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();

    await user.click(await screen.findByRole('button', { name: 'Profil hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Neues Profil' });
    expect(within(dialog).getByRole('radio', { name: 'FSK 12' })).toBeEnabled();
    expect(within(dialog).getByRole('radio', { name: 'FSK 16' })).toBeDisabled();
    expect(within(dialog).getByRole('radio', { name: 'FSK 18' })).toBeDisabled();
    // A guest picks among the libraries of its own account.
    await user.click(within(dialog).getByRole('radio', { name: 'Auswahl' }));
    expect(within(dialog).getByRole('checkbox', { name: 'Kinder' })).toBeVisible();
  });

  it('starts a new profile at the guest ceiling even when it is no step of the country (concept 22)', async () => {
    mockApi({
      ...manage,
      'GET /auth/session': () =>
        json({
          account: { ...session.account, role: 'user', isOwner: false, maxRating: 12 },
          profile: session.profile,
          ratingSystem: ratingSystemOf('US'),
        }),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();

    await user.click(await screen.findByRole('button', { name: 'Profil hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Neues Profil' });
    // 12 is no US step: it is offered as «ab 12» and chosen; PG-13 lies above the ceiling.
    expect(within(dialog).getByRole('radio', { name: 'ab 12' })).toBeChecked();
    expect(within(dialog).getByRole('radio', { name: 'PG-13' })).toBeDisabled();
    expect(within(dialog).getByRole('radio', { name: 'TV-Y7' })).toBeEnabled();
  });

  it('shows the server limit at the name field', async () => {
    mockApi({
      ...manage,
      'POST /profiles': () =>
        problem(422, 'validation_failed', {
          errors: [{ field: 'name', code: 'too_many_profiles' }],
        }),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();

    await user.click(await screen.findByRole('button', { name: 'Profil hinzufügen' }));
    const dialog = await screen.findByRole('dialog', { name: 'Neues Profil' });
    await user.type(within(dialog).getByLabelText('Name'), 'Elftes{Enter}');
    expect(
      await within(dialog).findByText('Mehr als 10 Profile pro Konto sind nicht möglich.'),
    ).toBeVisible();
    expect(within(dialog).getByLabelText('Name')).toHaveAttribute('aria-invalid', 'true');
  });

  it('offers the metadata language only with a third server language and sends it (ADR 0018)', async () => {
    let lenaStored = profiles[1]!;
    const { calls } = mockApi({
      ...manage,
      'GET /auth/session': () =>
        json({ ...session, availableMetadataLanguages: ['de', 'en', 'ja'] }),
      'GET /profiles': () => json([profiles[0], lenaStored, ...profiles.slice(2)]),
      'PATCH /profiles/2': () => {
        lenaStored = { ...profiles[1]!, metadataLanguage: 'ja' };
        return json(lenaStored);
      },
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();
    const lena = await screen.findByRole('article', { name: 'Lena' });
    await user.click(within(lena).getByRole('button', { name: 'Bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Profil bearbeiten' });
    const field = within(dialog).getByRole('radiogroup', { name: 'Sprache der Beschreibungen' });
    expect(within(field).getByRole('radio', { name: 'Wie Oberfläche' })).toBeChecked();
    // Names in the profile's own language (Lena reads English).
    await user.click(within(field).getByRole('radio', { name: 'Japanese' }));
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.method === 'PATCH')?.body).toMatchObject({
      metadataLanguage: 'ja',
    });
    // Named in the UI language (German here), not in the profile's own language.
    expect(await within(lena).findByText('Sprache der Beschreibungen: Japanisch')).toBeVisible();
  });

  it('hides the metadata language while the server offers only the interface languages', async () => {
    mockApi(manage);
    renderApp('/settings/profiles');
    const user = userEvent.setup();
    const lena = await screen.findByRole('article', { name: 'Lena' });
    await user.click(within(lena).getByRole('button', { name: 'Bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Profil bearbeiten' });
    expect(
      within(dialog).queryByRole('radiogroup', { name: 'Sprache der Beschreibungen' }),
    ).toBeNull();
  });

  it('edits a profile with PATCH and asks before deleting', async () => {
    const { calls } = mockApi({
      ...manage,
      'PATCH /profiles/2': () => json({ ...profiles[1]!, maxRating: 16 }),
      'DELETE /profiles/2': () => new Response(null, { status: 204 }),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();

    const lena = await screen.findByRole('article', { name: 'Lena' });
    await user.click(within(lena).getByRole('button', { name: 'Bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Profil bearbeiten' });
    expect(within(dialog).getByLabelText('Name')).toHaveValue('Lena');
    expect(within(dialog).getByRole('radio', { name: 'FSK 12' })).toBeChecked();
    await user.click(within(dialog).getByRole('radio', { name: 'FSK 16' }));
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.method === 'PATCH')?.body).toMatchObject({
      name: 'Lena',
      maxRating: 16,
      allLibraries: false,
      libraryIds: [1],
    });

    await user.click(
      within(await openMenu(user, lena, 'Lena')).getByRole('menuitem', { name: 'Löschen' }),
    );
    const confirm = await screen.findByRole('alertdialog', { name: 'Profil „Lena“ löschen?' });
    await user.click(within(confirm).getByRole('button', { name: 'Abbrechen' }));
    expect(calls.some((call) => call.method === 'DELETE')).toBe(false);
    await user.click(
      within(await openMenu(user, lena, 'Lena')).getByRole('menuitem', { name: 'Löschen' }),
    );
    await user.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: 'Profil löschen',
      }),
    );
    await waitFor(() => expect(calls.some((call) => call.method === 'DELETE')).toBe(true));
    // The card went with its buttons: the h1 takes the focus (ALL-2).
    await waitFor(() =>
      expect(screen.getByRole('heading', { level: 1, name: 'Profile' })).toHaveFocus(),
    );
  });

  it('treats an edit of the active profile like a switch: catalog cache cleared, session read again', async () => {
    const { calls } = mockApi({
      ...manage,
      'PATCH /profiles/1': () => json({ ...profiles[0]!, maxRating: 12 }),
    });
    const { queryClient } = renderApp('/settings/profiles');
    const user = userEvent.setup();
    queryClient.setQueryData(['item', 'secret'], { id: 'secret' });

    const marco = await screen.findByRole('article', { name: 'Marco' });
    await user.click(within(marco).getByRole('button', { name: 'Bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Profil bearbeiten' });
    await user.click(within(dialog).getByRole('radio', { name: 'FSK 12', hidden: true }));
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());

    expect(queryClient.getQueryData(['item', 'secret'])).toBeUndefined();
    const patchAt = calls.findIndex((call) => call.method === 'PATCH');
    expect(calls.slice(patchAt).some((call) => call.path === '/auth/session')).toBe(true);
  });

  it('sets a PIN with PUT and removes it after confirmation', async () => {
    const { calls } = mockApi({
      ...manage,
      'PUT /profiles/1/pin': () => new Response(null, { status: 204 }),
      'DELETE /profiles/2/pin': () => new Response(null, { status: 204 }),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();

    const marco = await screen.findByRole('article', { name: 'Marco' });
    await user.click(
      within(await openMenu(user, marco, 'Marco')).getByRole('menuitem', { name: 'PIN setzen' }),
    );
    const dialog = await screen.findByRole('dialog', { name: 'PIN für Marco' });
    await user.type(within(dialog).getByLabelText('Neue PIN'), '12345678{Enter}');
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.method === 'PUT')?.body).toEqual({ pin: '12345678' });

    const lena = screen.getByRole('article', { name: 'Lena' });
    await user.click(
      within(await openMenu(user, lena, 'Lena')).getByRole('menuitem', { name: 'PIN entfernen' }),
    );
    await user.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', {
        name: 'PIN entfernen',
      }),
    );
    await waitFor(() =>
      expect(
        calls.some((call) => call.method === 'DELETE' && call.path === '/profiles/2/pin'),
      ).toBe(true),
    );
  });

  it('shows both values where a profile lies above the guest ceiling and rewrites nothing', async () => {
    const { calls } = mockApi({
      ...manage,
      'GET /auth/session': () =>
        json({
          account: {
            ...session.account,
            role: 'user',
            isOwner: false,
            maxRating: 12,
            allLibraries: true,
          },
          profile: session.profile,
          ratingSystem: session.ratingSystem,
        }),
      // The raw value (18) is above the guest ceiling (12): the server caps it in the view.
      'GET /profiles': () => json([profiles[0]]),
      'PATCH /profiles/1': () =>
        problem(422, 'validation_failed', {
          errors: [{ field: 'maxRating', code: 'above_account_limit' }],
        }),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();

    const marco = await screen.findByRole('article', { name: 'Marco' });
    expect(within(marco).getByText('FSK 18 · Konto höchstens FSK 12')).toBeVisible();
    await user.click(within(marco).getByRole('button', { name: 'Bearbeiten' }));
    const dialog = await screen.findByRole('dialog', { name: 'Profil bearbeiten' });
    // The stored value stays selected (shown, not selectable); the form does not clamp it.
    expect(within(dialog).getByRole('radio', { name: 'FSK 18' })).toBeChecked();
    expect(within(dialog).getByRole('radio', { name: 'FSK 18' })).toBeDisabled();
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    expect(
      await within(dialog).findByText('Höher als die Obergrenze dieses Kontos.'),
    ).toBeVisible();
    expect(calls.find((call) => call.method === 'PATCH')?.body).toMatchObject({ maxRating: 18 });
  });

  it('translates the server codes invalid_pin and invalid_value at their fields', async () => {
    mockApi({
      ...manage,
      'PUT /profiles/1/pin': () =>
        problem(422, 'validation_failed', { errors: [{ field: 'pin', code: 'invalid_pin' }] }),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();

    const marco = await screen.findByRole('article', { name: 'Marco' });
    await user.click(
      within(await openMenu(user, marco, 'Marco')).getByRole('menuitem', { name: 'PIN setzen' }),
    );
    const dialog = await screen.findByRole('dialog', { name: 'PIN für Marco' });
    await user.type(within(dialog).getByLabelText('Neue PIN'), '1234{Enter}');
    expect(await within(dialog).findByText('Die PIN besteht aus 4 bis 8 Ziffern.')).toBeVisible();
  });

  describe('library rights are never widened by a missing list', () => {
    it('offers neither create nor edit while the libraries load, and sends nothing', async () => {
      const { calls } = mockApi({
        ...manage,
        // Never answers: the list stays pending.
        'GET /libraries': () => new Promise<Response>(() => undefined) as unknown as Response,
      });
      renderApp('/settings/profiles');

      const lena = await screen.findByRole('article', { name: 'Lena' });
      expect(screen.getByRole('button', { name: 'Profil hinzufügen' })).toBeDisabled();
      expect(within(lena).getByRole('button', { name: 'Bearbeiten' })).toBeDisabled();
      expect(calls.some((call) => call.method === 'POST' || call.method === 'PATCH')).toBe(false);
    });

    it('shows an error instead of the form when the list fails, and recovers on retry', async () => {
      let fail = true;
      mockApi({
        ...manage,
        'GET /libraries': () => (fail ? problem(500, 'internal') : json(accountLibraries)),
      });
      renderApp('/settings/profiles');
      const user = userEvent.setup();

      expect(
        await screen.findByText('Die Bibliotheken konnten nicht geladen werden.'),
      ).toBeVisible();
      expect(screen.getByRole('button', { name: 'Profil hinzufügen' })).toBeDisabled();
      const lena = await screen.findByRole('article', { name: 'Lena' });
      expect(within(lena).getByRole('button', { name: 'Bearbeiten' })).toBeDisabled();

      fail = false;
      await user.click(screen.getByRole('button', { name: 'Erneut versuchen' }));
      await waitFor(() =>
        expect(screen.getByRole('button', { name: 'Profil hinzufügen' })).toBeEnabled(),
      );
    });

    it('keeps the stored restriction when the list is empty', async () => {
      const { calls } = mockApi({
        ...manage,
        'GET /libraries': () => json([]),
        'PATCH /profiles/2': () => json(profiles[1]),
      });
      renderApp('/settings/profiles');
      const user = userEvent.setup();

      const lena = await screen.findByRole('article', { name: 'Lena' });
      await user.click(within(lena).getByRole('button', { name: 'Bearbeiten' }));
      const dialog = await screen.findByRole('dialog', { name: 'Profil bearbeiten' });
      expect(within(dialog).getByRole('radio', { name: 'Auswahl' })).toBeChecked();
      await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
      await waitFor(() => expect(calls.some((call) => call.method === 'PATCH')).toBe(true));
      expect(calls.find((call) => call.method === 'PATCH')?.body).toMatchObject({
        allLibraries: false,
        libraryIds: [1],
      });
    });
  });

  it('keeps the PIN out of the mutation cache once the request settled', async () => {
    mockApi({
      ...manage,
      'PUT /profiles/1/pin': () => new Response(null, { status: 204 }),
      'POST /profiles': () => json({ ...profiles[1]!, id: 9 }, 201),
    });
    const { queryClient } = renderApp('/settings/profiles');
    const user = userEvent.setup();
    const holdsPin = () =>
      queryClient
        .getMutationCache()
        .getAll()
        .some((mutation) => JSON.stringify(mutation.state.variables ?? null).includes('"pin"'));

    const marco = await screen.findByRole('article', { name: 'Marco' });
    await user.click(
      within(await openMenu(user, marco, 'Marco')).getByRole('menuitem', { name: 'PIN setzen' }),
    );
    const dialog = await screen.findByRole('dialog', { name: 'PIN für Marco' });
    await user.type(within(dialog).getByLabelText('Neue PIN'), '2468{Enter}');
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    await waitFor(() => expect(queryClient.getMutationCache().getAll()).toHaveLength(0));
    expect(holdsPin()).toBe(false);

    await user.click(await screen.findByRole('button', { name: 'Profil hinzufügen' }));
    const form = await screen.findByRole('dialog', { name: 'Neues Profil' });
    await user.type(within(form).getByLabelText('Name'), 'Neu');
    await user.type(within(form).getByLabelText(/^PIN/), '1357');
    await user.click(within(form).getByRole('button', { name: 'Profil anlegen' }));
    await waitFor(() => expect(form).not.toBeInTheDocument());
    await waitFor(() => expect(queryClient.getMutationCache().getAll()).toHaveLength(0));
    expect(holdsPin()).toBe(false);
  });
});

// «Darf fernsehen» (concept 31 section 14): the account's own right caps the profile switch.
describe('the live TV switch of a profile', () => {
  afterEach(() => vi.unstubAllGlobals());

  async function editLena(user: UserEvent) {
    const lena = await screen.findByRole('article', { name: 'Lena' });
    await user.click(within(lena).getByRole('button', { name: 'Bearbeiten' }));
    return screen.findByRole('dialog', { name: 'Profil bearbeiten' });
  }

  it('is off and locked up front for an account without the right, and never sent', async () => {
    const { calls } = mockApi({
      ...manage,
      'GET /auth/session': () =>
        json({ ...session, account: { ...session.account, liveTv: false } }),
      'GET /profiles': () => json(profiles.map((p) => ({ ...p, liveTv: true }))),
      'PATCH /profiles/2': () => json(profiles[1]),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();
    const dialog = await editLena(user);
    const tv = within(dialog).getByRole('switch', { name: 'Darf fernsehen' });
    expect(tv).not.toBeChecked();
    expect(tv).toBeDisabled();
    expect(
      within(dialog).getByText(
        'Dieses Konto darf nicht fernsehen. Das Recht setzt ein Administrator unter Konten.',
      ),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.method === 'PATCH')?.body).not.toHaveProperty('liveTv');
  });

  it('can be switched for an account with the right; the server refusal still locks it', async () => {
    mockApi({
      ...manage,
      'GET /auth/session': () =>
        json({ ...session, account: { ...session.account, liveTv: true } }),
      'PATCH /profiles/2': () =>
        problem(422, 'validation_failed', {
          errors: [{ field: 'liveTv', code: 'account_not_allowed' }],
        }),
    });
    renderApp('/settings/profiles');
    const user = userEvent.setup();
    const dialog = await editLena(user);
    const tv = within(dialog).getByRole('switch', { name: 'Darf fernsehen' });
    expect(tv).toBeEnabled();
    expect(within(dialog).getByText('Fernsehen kennt keine Altersfreigaben.')).toBeVisible();
    await user.click(tv);
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    // The right was withdrawn meanwhile: the answer locks the switch.
    await waitFor(() => expect(tv).toBeDisabled());
    expect(tv).not.toBeChecked();
  });
});
