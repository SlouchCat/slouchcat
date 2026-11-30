import type { Profile } from '@slouchcat/api-client';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { json, mockApi, renderApp, signedIn, type Routes } from '@/test/api';
import { accountLibraries, profiles } from '@/test/fixtures';

// LS-21 (concept 28, 14 section 1.3, AK-L-218): the block «Live-TV» of the profile form with its
// switch; a profile with an age limit gets it only after an explicit «yes» and always sees that
// live TV checks no age ratings; the account's cap locks the switch with its reason. Since stage 4
// the switch «Timeshift», only with «Live-TV» and under its own cap.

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
  return { ...api, user, dialog };
}

describe('profile form: live TV', () => {
  it('asks before a profile with an age limit gets live TV and sends the switch', async () => {
    const lena = { ...profiles[1]!, canLiveTv: false };
    const { calls, user, dialog } = await openLena([profiles[0]!, lena], {
      'PATCH /profiles/2': () => json({ ...lena, canLiveTv: true }),
    });
    expect(
      within(dialog).getByText(/Slouchcat prüft keine Altersfreigaben von Sendern oder Sendungen/),
    ).toBeVisible();
    const toggle = within(dialog).getByRole('switch', { name: 'Live-TV' });
    expect(toggle).not.toBeChecked();
    await user.click(toggle);
    const confirm = await screen.findByRole('alertdialog', {
      name: 'Live-TV für Lena einschalten?',
    });
    expect(confirm).toHaveTextContent(
      'Lena sieht dann alle Sender und Sendungen ohne Altersprüfung.',
    );
    await user.click(within(confirm).getByRole('button', { name: 'Einschalten' }));
    await waitFor(() => expect(toggle).toBeChecked());
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.method === 'PATCH')?.body).toMatchObject({ canLiveTv: true });
  });

  it('keeps the switch off when the question is cancelled', async () => {
    const { user, dialog } = await openLena([profiles[0]!, { ...profiles[1]!, canLiveTv: false }]);
    const toggle = within(dialog).getByRole('switch', { name: 'Live-TV' });
    await user.click(toggle);
    const confirm = await screen.findByRole('alertdialog');
    await user.click(within(confirm).getByRole('button', { name: 'Abbrechen' }));
    expect(toggle).not.toBeChecked();
  });

  it('locks the switch under the account cap and names it', async () => {
    const { dialog, calls, user } = await openLena(
      [profiles[0]!, { ...profiles[1]!, canLiveTv: true, liveCapped: ['tv'] }],
      { 'PATCH /profiles/2': () => json(profiles[1]!) },
    );
    // Locked, but focusable with its reason (LS-21); a press changes nothing.
    const toggle = within(dialog).getByRole('switch', { name: 'Live-TV' });
    expect(toggle).toHaveAttribute('aria-disabled', 'true');
    expect(toggle).not.toBeDisabled();
    expect(toggle).toHaveAccessibleDescription(
      'Für dein Konto nicht freigeschaltet. Das kann der Server-Admin ändern.',
    );
    await user.click(toggle);
    expect(toggle).not.toBeChecked();
    expect(screen.queryByRole('alertdialog')).toBeNull();
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.method === 'PATCH')?.body).not.toHaveProperty('canLiveTv');
  });

  it('switches «Timeshift» and sends only what was switched', async () => {
    const lena = { ...profiles[1]!, canLiveTv: true, canLiveTimeshift: false };
    const { calls, user, dialog } = await openLena([profiles[0]!, lena], {
      'PATCH /profiles/2': () => json(lena),
    });
    expect(dialog).toHaveTextContent('Live-TV: an · Timeshift: aus');
    const toggle = within(dialog).getByRole('switch', { name: 'Timeshift' });
    expect(toggle).not.toBeChecked();
    expect(
      within(dialog).getByText('Live-TV anhalten und zurückspulen, bis zum eigenen Einschalten.'),
    ).toBeVisible();
    await user.click(toggle);
    // No age question: timeshift shows nothing live TV does not show.
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(dialog).toHaveTextContent('Timeshift: an');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    const body = calls.find((call) => call.method === 'PATCH')?.body;
    expect(body).toMatchObject({ canLiveTimeshift: true });
    expect(body).not.toHaveProperty('canLiveTv');
  });

  it('locks «Timeshift» without «Live-TV» and keeps its value', async () => {
    const lena = { ...profiles[1]!, canLiveTv: true, canLiveTimeshift: true };
    const { calls, user, dialog } = await openLena([profiles[0]!, lena], {
      'PATCH /profiles/2': () => json(lena),
    });
    const toggle = within(dialog).getByRole('switch', { name: 'Timeshift' });
    expect(toggle).toBeChecked();
    await user.click(within(dialog).getByRole('switch', { name: 'Live-TV' }));
    // Locked, but focusable with its reason (LS-21); a press changes nothing.
    expect(toggle).toHaveAttribute('aria-disabled', 'true');
    expect(toggle).not.toBeDisabled();
    expect(toggle).not.toBeChecked();
    expect(toggle).toHaveAccessibleDescription('Zuerst Live-TV einschalten.');
    await user.click(toggle);
    expect(toggle).not.toBeChecked();
    expect(within(dialog).getByText('Zuerst Live-TV einschalten.')).toBeVisible();
    expect(dialog).toHaveTextContent('Live-TV: aus · Timeshift: aus');
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    const body = calls.find((call) => call.method === 'PATCH')?.body;
    expect(body).toMatchObject({ canLiveTv: false });
    expect(body).not.toHaveProperty('canLiveTimeshift');
  });

  it('locks «Timeshift» under its own cap and leaves «Live-TV» free', async () => {
    const { dialog } = await openLena([
      profiles[0]!,
      { ...profiles[1]!, canLiveTv: true, canLiveTimeshift: true, liveCapped: ['timeshift'] },
    ]);
    expect(within(dialog).getByRole('switch', { name: 'Live-TV' })).toBeEnabled();
    const toggle = within(dialog).getByRole('switch', { name: 'Timeshift' });
    expect(toggle).toHaveAttribute('aria-disabled', 'true');
    expect(toggle).not.toBeDisabled();
    expect(toggle).not.toBeChecked();
    expect(toggle).toHaveAccessibleDescription(
      'Für dein Konto nicht freigeschaltet. Das kann der Server-Admin ändern.',
    );
  });

  it('shows no «Timeshift» on a server that does not know it', async () => {
    const { dialog } = await openLena([profiles[0]!, { ...profiles[1]!, canLiveTv: true }]);
    expect(within(dialog).queryByRole('switch', { name: 'Timeshift' })).toBeNull();
    expect(dialog).not.toHaveTextContent('Timeshift');
  });
});
