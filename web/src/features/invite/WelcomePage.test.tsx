import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, session, signedIn, type Routes } from '@/test/api';
import { homePage } from '@/test/fixtures';

const PUBLIC = 'https://medien.example.org';
const share = {
  publicUrl: PUBLIC,
  serverKey: 'mQ5YKpcxgnLxrP3PcQ48kjQEuGa521-PYab4aQTP1H4',
};
const routes = (extra: Routes = {}): Routes => ({
  ...signedIn,
  'GET /server/share': () => json(share),
  'GET /home': () => json(homePage),
  ...extra,
});
const panel = () => screen.getByRole('region', { name: 'App auf dem Handy einrichten' });
const goOn = () => screen.getByRole('link', { name: 'Weiter zu Slouchcat' });
const IPHONE =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Mobile/15E148 Safari/604.1';

/** A narrow touch screen. */
const onPhone = () =>
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: query.includes('coarse'),
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }));

describe('«Zugang erstellt» (concept 35, 5.1)', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('shows the code with the steps on a computer and leads to the start page', async () => {
    mockApi(routes());
    const { router } = renderApp('/welcome');
    const user = userEvent.setup();
    expect(await screen.findByRole('heading', { level: 1 })).toHaveTextContent(
      'Dein Zugang ist erstellt',
    );
    expect(
      await screen.findByRole('img', { name: `QR-Code mit der Adresse ${PUBLIC}` }),
    ).toBeVisible();
    const steps = within(panel()).getAllByRole('listitem');
    expect(steps).toHaveLength(3);
    expect(steps[1]).toHaveTextContent('diesen Code scannen');
    expect(within(panel()).getByText(/Auf dem iPhone/)).toBeVisible();
    // The administration's link is not for the invited person.
    expect(within(panel()).queryByRole('link')).toBeNull();
    await user.click(goOn());
    await waitFor(() => expect(router.state.location.pathname).toBe('/'));
  });

  it('works without a chosen profile and sends a visitor to the sign-in', async () => {
    mockApi(routes({ 'GET /auth/session': () => json({ ...session, profile: undefined }) }));
    const first = renderApp('/welcome');
    expect(await screen.findByRole('img', { name: /^QR-Code/ })).toBeVisible();
    first.unmount();
    mockApi({
      'GET /auth/session': () => problem(401, 'unauthenticated'),
      'GET /setup': () => json({ setupRequired: false }),
    });
    const { router } = renderApp('/welcome');
    await waitFor(() => expect(router.state.location.pathname).toBe('/login'));
  });

  it('on a phone: the way on first, the address to type, the code folded away', async () => {
    onPhone();
    mockApi(routes());
    renderApp('/welcome');
    const address = await screen.findByLabelText('Adresse des Servers');
    expect(address).toHaveValue(PUBLIC);
    expect(goOn().compareDocumentPosition(address)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    expect(within(panel()).getAllByRole('listitem')[1]).toHaveTextContent('Adresse des Servers');
    expect(screen.queryByRole('img', { name: /^QR-Code/ })).toBeNull();
    expect(screen.getByRole('button', { name: 'QR-Code trotzdem zeigen' })).toHaveAttribute(
      'aria-expanded',
      'false',
    );
    expect(screen.queryByText(/Auf dem iPhone/)).toBeNull();
  });

  it('on an iPhone it says that the app is for Android', async () => {
    onPhone();
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(IPHONE);
    mockApi(routes());
    renderApp('/welcome');
    expect(await screen.findByText(/Auf dem iPhone benutzt du Slouchcat im Browser/)).toBeVisible();
  });

  it('lets the user go on when the address does not load, and asks again on request', async () => {
    let fail = true;
    mockApi(
      routes({
        'GET /server/share': () => (fail ? problem(500, 'internal') : json(share)),
      }),
    );
    renderApp('/welcome');
    const user = userEvent.setup();
    const retry = await screen.findByRole('button', { name: 'Erneut versuchen' });
    expect(goOn()).toHaveAttribute('href', '/');
    fail = false;
    await user.click(retry);
    expect(await screen.findByRole('img', { name: /^QR-Code/ })).toBeVisible();
  });
});
