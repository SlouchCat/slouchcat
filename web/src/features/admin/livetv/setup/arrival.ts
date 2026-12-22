// Between step 1 and the steps with an address of their own the page changes, and with it the
// frame that would take the focus to the new title. The step that leads on says so here; a page
// opened by an address, a link or a reload finds nothing and leaves the focus alone.

/** Longer than reading the source of a step takes; past it the mark belongs to nothing any more. */
const VALID_MS = 30_000;

let markedAt: number | null = null;

export const markArrival = (): void => {
  markedAt = performance.now();
};

/** Whether the frame that stands now was led to by a step; asking takes the mark away. */
export function takeArrival(): boolean {
  const isLed = markedAt !== null && performance.now() - markedAt < VALID_MS;
  markedAt = null;
  return isLed;
}
