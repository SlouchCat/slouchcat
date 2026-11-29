import type { Profile } from '@slouchcat/api-client';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { json, mockApi, renderApp, signedIn, type Routes } from '@/test/api';
import { accountLibraries, profiles } from '@/test/fixtures';

// LS-21 (concept 28, 14 section 1.3, AK-L-218): the block «Live-TV» of the profile form with its
// switch; a profile with an age limit gets it only after an explicit «yes» and always sees that
// live TV checks no age ratings; the account's cap locks the switch with its reason.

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
    expect(within(dialog).getByRole('switch', { name: 'Live-TV' })).toBeDisabled();
    expect(
      within(dialog).getByText(
        'Für dein Konto nicht freigeschaltet. Das kann der Server-Admin ändern.',
      ),
    ).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Speichern' }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(calls.find((call) => call.method === 'PATCH')?.body).not.toHaveProperty('canLiveTv');
  });
});
