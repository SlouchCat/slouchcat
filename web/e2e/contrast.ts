import type { Page } from '@playwright/test';

// The contrast (WCAG 2.x) of what lies over a moving picture, measured in the painted page. The
// picture is made here, not taken from media: white is the worst case for light text on a scrim,
// the mixed one has hard edges in saturated colours, the dark one is the everyday case.

export const PICTURES = {
  bright: 'rgb(255 255 255)',
  mixed:
    'repeating-linear-gradient(60deg, rgb(255 255 255) 0 40px, rgb(255 235 0) 40px 80px, ' +
    'rgb(0 235 255) 80px 120px, rgb(255 0 60) 120px 160px, rgb(10 10 30) 160px 200px)',
  dark: 'rgb(0 0 0)',
};

/** Puts a picture over the video, under everything the player draws on it. */
export async function showPicture(page: Page, picture: keyof typeof PICTURES): Promise<void> {
  await page.locator('video').evaluate((video, background) => {
    document.querySelector('[data-test-picture]')?.remove();
    const cover = document.createElement('div');
    cover.dataset.testPicture = '';
    cover.style.cssText = `position: absolute; inset: 0; background: ${background}`;
    video.after(cover);
  }, PICTURES[picture]);
}

/** Something drawn in one colour: a fill, or the colour of a pattern or a border. */
export interface Part {
  name: string;
  selector: string;
  property: 'background-color' | 'background-image' | 'border-top-color';
  /**
   * The parts it touches. A part with a ring of its own (an outline) is told from that ring
   * instead, and the ring is the edge of its neighbours.
   */
  touches?: string[];
}

export interface Contrast {
  name: string;
  kind: 'text' | 'icon' | 'part';
  /** The smallest ratio over every pixel behind it. */
  ratio: number;
}

/**
 * The contrast of every text and icon inside `root` and of the named parts, each against every
 * pixel behind it: the page is painted once more without them, so their ground is what is left.
 */
export async function contrastsIn(page: Page, root: string, parts: Part[]): Promise<Contrast[]> {
  // Without transitions the colours read below are the final ones.
  const still = await page.addStyleTag({
    content: `${root} * { transition: none !important; }`,
  });
  const hide = await page.addStyleTag({
    content: [
      // The focus ring is no ground.
      `${root} * { color: transparent !important; outline-color: transparent !important; }`,
      ...parts.map(({ selector }) => `${selector} { visibility: hidden !important; }`),
    ].join('\n'),
  });
  const ground = (await page.screenshot({ animations: 'disabled' })).toString('base64');
  await hide.evaluate((style: HTMLElement) => style.remove());

  const rows = await page.evaluate(
    async ({ ground, root, parts }) => {
      type Rgb = [number, number, number];
      const bytes = Uint8Array.from(atob(ground), (char) => char.charCodeAt(0));
      const image = await createImageBitmap(new Blob([bytes], { type: 'image/png' }));
      const canvas = new OffscreenCanvas(image.width, image.height);
      const context = canvas.getContext('2d')!;
      context.drawImage(image, 0, 0);
      const scale = image.width / innerWidth;

      const luminance = (colour: Rgb) => {
        const [r, g, b] = colour.map((value) => {
          const channel = value / 255;
          return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4;
        });
        return 0.2126 * r + 0.7152 * g + 0.0722 * b;
      };
      const contrast = (a: Rgb, b: Rgb) => {
        const [light, dark] = [luminance(a), luminance(b)].sort((x, y) => y - x);
        return (light + 0.05) / (dark + 0.05);
      };
      /** The first rgb() or rgba() colour of a computed value, over an opaque ground. */
      const over = (value: string, below: Rgb): Rgb | null => {
        const found = [...value.matchAll(/rgba?\(([^)]+)\)/g)]
          .map((match) => match[1].split(/[\s,/]+/).map(Number))
          .find(([, , , alpha = 1]) => alpha > 0);
        if (!found) return null;
        const alpha = found[3] ?? 1;
        return below.map((channel, i) => found[i] * alpha + channel * (1 - alpha)) as Rgb;
      };
      const pixels = function* (rect: DOMRect): Generator<Rgb> {
        const x = Math.max(0, Math.floor(rect.x * scale));
        const y = Math.max(0, Math.floor(rect.y * scale));
        const width = Math.min(canvas.width - x, Math.ceil(rect.width * scale));
        const height = Math.min(canvas.height - y, Math.ceil(rect.height * scale));
        if (width <= 0 || height <= 0) return;
        const { data } = context.getImageData(x, y, width, height);
        for (let i = 0; i < data.length; i += 4) yield [data[i], data[i + 1], data[i + 2]];
      };
      const worst = (rects: Iterable<DOMRect>, ratioOver: (below: Rgb) => number) => {
        let ratio = Infinity;
        for (const rect of rects) {
          for (const pixel of pixels(rect)) ratio = Math.min(ratio, ratioOver(pixel));
        }
        return Math.round(ratio * 100) / 100;
      };
      const against = (colour: string) => (below: Rgb) =>
        contrast(over(colour, below) ?? below, below);

      const result: { name: string; kind: 'text' | 'icon' | 'part'; ratio: number }[] = [];
      const container = document.querySelector(root)!;
      const shown = (element: Element) =>
        element.checkVisibility({ visibilityProperty: true }) &&
        element.getBoundingClientRect().width > 1;
      const walker = document.createTreeWalker(container, NodeFilter.SHOW_TEXT);
      for (let node = walker.nextNode(); node; node = walker.nextNode()) {
        const name = node.textContent!.trim();
        const element = node.parentElement!;
        if (!name || !shown(element)) continue;
        const range = document.createRange();
        range.selectNodeContents(node);
        const box = element.getBoundingClientRect();
        // An ellipsis cuts the text at its box.
        const rects = [...range.getClientRects()].map((rect) => {
          const right = Math.min(rect.right, Math.max(box.right, rect.left));
          return new DOMRect(rect.x, rect.y, right - rect.x, rect.height);
        });
        const ratio = worst(rects, against(getComputedStyle(element).color));
        result.push({ name, kind: 'text', ratio });
      }
      for (const icon of container.querySelectorAll('svg')) {
        if (!shown(icon)) continue;
        const name = icon.closest('button')?.getAttribute('aria-label') ?? 'icon';
        const ratio = worst([icon.getBoundingClientRect()], against(getComputedStyle(icon).color));
        result.push({ name, kind: 'icon', ratio });
      }

      const colourOf = (part: (typeof parts)[number]) => {
        const element = document.querySelector(part.selector);
        return element ? getComputedStyle(element).getPropertyValue(part.property) : null;
      };
      const ringOf = (part: (typeof parts)[number]) => {
        const element = document.querySelector(part.selector);
        const style = element && getComputedStyle(element);
        return style && style.outlineStyle !== 'none' ? style.outlineColor : null;
      };
      for (const part of parts) {
        const colour = colourOf(part);
        if (!colour) continue;
        const rects = [...document.querySelectorAll(part.selector)].map((element) =>
          element.getBoundingClientRect(),
        );
        const ring = ringOf(part);
        result.push({
          name: ring ? `${part.name} / its ring` : `${part.name} / picture`,
          kind: 'part',
          ratio: worst(rects, (below) => {
            const edge = ring ? (over(ring, below) ?? below) : below;
            return contrast(over(colour, edge) ?? edge, edge);
          }),
        });
        for (const name of part.touches ?? []) {
          const other = parts.find((entry) => entry.name === name)!;
          const otherColour = colourOf(other);
          if (!otherColour) continue;
          result.push({
            name: ring ? `ring of ${part.name} / ${name}` : `${part.name} / ${name}`,
            kind: 'part',
            ratio: worst(rects, (below) => {
              const neighbour = over(otherColour, below) ?? below;
              const edge = over(ring ?? colour, neighbour) ?? neighbour;
              return contrast(edge, neighbour);
            }),
          });
        }
      }
      return result;
    },
    { ground, root, parts },
  );
  await still.evaluate((style: HTMLElement) => style.remove());
  return rows;
}
