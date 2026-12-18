import { render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useSegmentsFit } from './useSegmentsFit';

// «Gruppen» (QA N10, review L-4): the segments with their counts on one line where they fit,
// else a list of radios; new counts are measured anew, also while the list is shown.

/** A row 250 px wide with the RadioGroup's structure; each label as wide as its `width`. */
function Probe({ labels }: { labels: readonly { text: string; width: number }[] }) {
  const [fits, ref] = useSegmentsFit(labels.map((label) => label.text).join('\n'));
  return (
    <div data-row="">
      <div ref={ref}>
        <div role="radiogroup" aria-orientation={fits ? 'horizontal' : 'vertical'}>
          <div>
            {labels.map((label) => (
              <label key={label.text} data-width={label.width}>
                <input type="radio" name="show" />
                {label.text}
              </label>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
}

const orientation = () => screen.getByRole('radiogroup').getAttribute('aria-orientation');

describe('useSegmentsFit', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        disconnect() {}
      },
    );
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (
      this: HTMLElement,
    ) {
      return this.hasAttribute('data-row') ? 250 : 0;
    });
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (
      this: HTMLElement,
    ) {
      return new DOMRect(0, 0, Number(this.dataset.width ?? 0), 20);
    });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('turns segments that do not fit into a list, and back when shorter counts fit', () => {
    const wide = [
      { text: 'Alle (1000)', width: 100 },
      { text: 'Ausgeblendete (300)', width: 100 },
      { text: 'Leere (200)', width: 100 },
    ];
    const { rerender } = render(<Probe labels={wide} />);
    // 300 px of segments in a row of 250: the list.
    expect(orientation()).toBe('vertical');

    // Shorter counts while the list shows: measured anew as segments (180 px), they fit. The old
    // width of 300 px would have kept the list.
    rerender(
      <Probe
        labels={[
          { text: 'Alle (9)', width: 60 },
          { text: 'Ausgeblendete (3)', width: 60 },
          { text: 'Leere (2)', width: 60 },
        ]}
      />,
    );
    expect(orientation()).toBe('horizontal');

    // Longer again: the list.
    rerender(<Probe labels={wide} />);
    expect(orientation()).toBe('vertical');
  });
});
