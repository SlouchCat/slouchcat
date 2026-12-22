import { expect, type Locator, type Page } from '@playwright/test';

/** Accessible-ish description of the focused element, for assertions and failure messages. */
export async function focused(
  page: Page,
): Promise<{ tag: string; name: string; href: string | null }> {
  return page.evaluate(() => {
    const element = document.activeElement;
    if (!element || element === document.body) return { tag: 'body', name: '', href: null };
    const label = element instanceof HTMLInputElement ? element.labels?.[0]?.textContent : null;
    const name = element.getAttribute('aria-label') ?? label ?? '';
    return {
      tag: element.tagName.toLowerCase(),
      name: (name || element.textContent || '').trim().replace(/\s+/g, ' '),
      href: element.getAttribute('href'),
    };
  });
}

/**
 * P-15: the focused element shows a ring (computed outline is not `none` and wider than 0). A
 * react-aria checkbox or radio keeps the focus on its visually hidden input and draws the ring on
 * the label it marks `data-focus-visible`; that ring counts too.
 */
export async function expectVisibleFocus(page: Page): Promise<void> {
  const outline = await page.evaluate(() => {
    const element = document.activeElement;
    if (!element || element === document.body) return null;
    const ring = (candidate: Element) => {
      const style = getComputedStyle(candidate);
      return { style: style.outlineStyle, width: parseFloat(style.outlineWidth) };
    };
    const own = ring(element);
    if (own.style !== 'none' && own.width > 0) return own;
    const wrapper = element.closest('[data-focus-visible]');
    return wrapper ? ring(wrapper) : own;
  });
  expect(outline, 'an element has focus').not.toBeNull();
  expect(outline?.style).not.toBe('none');
  expect(outline?.width ?? 0).toBeGreaterThan(0);
}

/** Expects `locator` to have focus and a visible ring. */
export async function expectFocusOn(page: Page, locator: Locator): Promise<void> {
  await expect(locator).toBeFocused();
  await expectVisibleFocus(page);
}

/**
 * Presses Tab (or Shift+Tab with `key`) until `locator` has focus; fails after `max` presses.
 * Checks the ring on the way.
 */
export async function tabTo(
  page: Page,
  locator: Locator,
  max = 40,
  key: 'Tab' | 'Shift+Tab' = 'Tab',
): Promise<void> {
  const seen: string[] = [];
  for (let presses = 0; presses < max; presses += 1) {
    await page.keyboard.press(key);
    if (await locator.evaluate((element) => element === document.activeElement)) {
      await expectVisibleFocus(page);
      return;
    }
    const now = await focused(page);
    seen.push(`${now.tag}:${now.name}`);
  }
  throw new Error(
    `${key} did not reach the element within ${max} presses: ${seen.slice(0, 12).join(' | ')} ... ${seen.slice(-4).join(' | ')}`,
  );
}

/** Marks the last element of the page's Tab sequence with `data-e2e-last-tabbable`. */
async function markLastTabbable(page: Page): Promise<void> {
  await page.evaluate(() => {
    document.querySelector('[data-e2e-last-tabbable]')?.removeAttribute('data-e2e-last-tabbable');
    // The first summary of a <details> is a Tab stop of its own in both browsers. Left out, the
    // server log's summary at the end of /admin/server stood after the mark: Chromium went on to
    // the browser UI, headless Firefox stayed on the summary and never reached the mark.
    const candidates = document.querySelectorAll<HTMLElement>(
      'a[href], button, input, select, textarea, [tabindex], details > summary:first-of-type',
    );
    const tabbable = [...candidates].filter((element) => {
      if (element.tabIndex < 0 || element.matches(':disabled')) return false;
      if (element instanceof HTMLInputElement && element.type === 'radio' && !element.checked) {
        return false;
      }
      // A folded react-aria panel is `hidden="until-found"`: laid out, but never a Tab stop.
      if (element.closest('[hidden], [inert]')) return false;
      return (
        element.checkVisibility({ visibilityProperty: true }) && element.getClientRects().length > 0
      );
    });
    tabbable.at(-1)?.setAttribute('data-e2e-last-tabbable', '');
  });
}

/**
 * No focus trap (P-15): from the current position, Tab must reach the last element of the page's
 * Tab sequence and then leave the page (Chromium moves focus to the browser UI, headless Firefox
 * keeps it on the last element) or wrap around. A trap cycles inside a region instead.
 *
 * The body is the end only once Tab was pressed. Before the first press it is where a walk
 * starts (after `resetFocus`, on a page that just loaded): taken for the end there, the check
 * returned without a single key. A page without any Tab stop has the focus on the body after
 * the first press and passes.
 *
 * A toolbar is one Tab stop. react-aria moves the focus to its last button on Tab and lets the
 * browser go on from there; headless Firefox has nowhere to go at the end of a page and comes back,
 * and react-aria then restores the button that had the focus. So a toolbar that holds the last
 * element is the end as a whole.
 */
export async function expectNoFocusTrap(page: Page, max = 80): Promise<void> {
  // A closing react-aria dialog stays in the DOM while its overlay plays the exit animation
  // (`data-exiting`), focusable buttons and all. Marked then, its last button became the end of
  // the page and was gone a moment later; headless Firefox stopped on the real last element and
  // never reached the mark (admin-podcasts.spec, focus on the h1 right after a delete).
  await expect(page.locator('[data-exiting]')).toHaveCount(0);
  await markLastTabbable(page);
  const seen: string[] = [];
  for (let presses = 0; ; presses += 1) {
    const at = await page.evaluate(() => {
      const active = document.activeElement;
      if (active?.hasAttribute('data-e2e-last-tabbable')) return 'last';
      const toolbar = active?.closest('[role="toolbar"]');
      if (toolbar?.querySelector('[data-e2e-last-tabbable]')) return 'last';
      return !active || active === document.body ? 'body' : 'inside';
    });
    if (at === 'last' || (at === 'body' && presses > 0)) return;
    if (presses === max) break;
    await page.keyboard.press('Tab');
    const now = await focused(page);
    seen.push(`${now.tag}:${now.name}`);
  }
  throw new Error(
    `Tab did not reach the end of the page within ${max} presses: ${seen.slice(-10).join(' | ')}`,
  );
}

/**
 * Starts keyboard navigation from the top of the document, as after a fresh page load. A blur
 * alone is not enough: both browsers keep the sequential focus navigation starting point at the
 * element that had the focus (or where it stood, once it is gone), so after a click on a form's
 * submit button Tab would carry on from the form. Chromium wraps around at the end of the page,
 * headless Firefox stays on the last element, which is how the folders dialog test of the admin
 * libraries page missed the card above the form in Firefox. Focusing and removing a probe at the
 * very start of the body moves the starting point there in both browsers.
 */
export async function resetFocus(page: Page): Promise<void> {
  await page.evaluate(() => {
    (document.activeElement as HTMLElement | null)?.blur();
    const probe = document.createElement('span');
    probe.tabIndex = -1;
    document.body.prepend(probe);
    probe.focus({ preventScroll: true });
    probe.blur();
    probe.remove();
    window.scrollTo(0, 0);
  });
}
