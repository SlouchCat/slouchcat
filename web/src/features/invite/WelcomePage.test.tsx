import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, mockApi, problem, renderApp, session, signedIn, type Routes } from '@/test/api';
import { homePage } from '@/test/fixtures';
import { stubScreen } from '@/test/screen';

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

const IPAD =
  'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.0 Safari/605.1.15';
const onPhone = () => stubScreen({ width: 390, height: 844, pointer: 'coarse' });
const onTablet = () => stubScreen({ width: 820, height: 1180, pointer: 'coarse' });
const iosNote = () => screen.queryByText(/Auf iPhone und iPad benutzt du Slouchcat im Browser/);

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
    expect(iosNote()).toBeVisible();
    // At a computer it is about some other phone: last, after the code.
    expect(steps[0]!.compareDocumentPosition(iosNote()!)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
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
    expect(iosNote()).toBeNull();
  });

  it.each([
    ['an iPhone', IPHONE, 5, onPhone],
    ['an iPad, which calls itself a Mac', IPAD, 5, onTablet],
  ])(
    'on %s it says before the steps that the app is for Android',
    async (_name, agent, points, on) => {
      on();
      vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(agent);
      vi.stubGlobal(
        'navigator',
        new Proxy(navigator, {
          get: (target, key) =>
            key === 'maxTouchPoints' ? points : (Reflect.get(target, key) as unknown),
        }),
      );
      mockApi(routes());
      renderApp('/welcome');
      const steps = await within(
        await screen.findByRole('region', { name: /App auf dem Handy/ }),
      ).findAllByRole('listitem');
      expect(screen.getAllByText(/Auf iPhone und iPad/)).toHaveLength(1);
      expect(iosNote()!.compareDocumentPosition(steps[0]!)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    },
  );

  it('a phone on its side counts as a phone, a touch tablet scans like a computer', async () => {
    stubScreen({ width: 844, height: 390, pointer: 'coarse' });
    mockApi(routes());
    const phone = renderApp('/welcome');
    expect(await screen.findByRole('button', { name: 'QR-Code trotzdem zeigen' })).toBeVisible();
    phone.unmount();
    onTablet();
    renderApp('/welcome');
    expect(await screen.findByRole('img', { name: /^QR-Code/ })).toBeVisible();
    expect(screen.queryByRole('button', { name: 'QR-Code trotzdem zeigen' })).toBeNull();
  });

  it('lets the user go on when the address does not load; asking again keeps the focus', async () => {
    let answer: (response: Response) => void = () => undefined;
    mockApi(
      routes({
        'GET /server/share': () => new Promise<Response>((resolve) => (answer = resolve)),
      }),
    );
    renderApp('/welcome');
    const user = userEvent.setup();
    await screen.findByRole('heading', { level: 1 });
    const settle = (response: Response) =>
      act(async () => {
        answer(response);
        await Promise.resolve();
      });
    await settle(problem(500, 'internal'));
    const retry = await screen.findByRole('button', { name: 'Erneut versuchen' });
    expect(goOn()).toHaveAttribute('href', '/');
    // Fails once more: the button stays through the wait, with the focus.
    await user.click(retry);
    expect(retry).toBeInTheDocument();
    expect(retry).toHaveFocus();
    await settle(problem(500, 'internal'));
    await waitFor(() => expect(retry).toBeEnabled());
    expect(retry).toHaveFocus();
    // Then the answer comes: the button goes, the address takes the focus.
    await user.click(retry);
    await settle(json(share));
    expect(await screen.findByRole('img', { name: /^QR-Code/ })).toBeVisible();
    expect(screen.getByLabelText('Adresse des Servers')).toHaveFocus();
  });
});
