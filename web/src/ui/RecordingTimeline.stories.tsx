import type { Meta, StoryObj } from '@storybook/react-vite';
import { RecordingTimeline } from './RecordingTimeline';

// A made-up recording of 1 h 54 min (14 section 3.9): 2 minutes pre-roll, 10 minutes post-roll.
const MINUTE = 60_000;
const start = Date.UTC(2026, 10, 22, 18, 13);
const coreStart = start + 2 * MINUTE;
const coreEnd = coreStart + 102 * MINUTE;
const end = coreEnd + 10 * MINUTE;

const meta = {
  title: 'UI/RecordingTimeline',
  component: RecordingTimeline,
  args: {
    label: 'Vollständig aufgenommen',
    start,
    end,
    coreStart,
    coreEnd,
    gaps: [],
    startText: '19:13',
    endText: '21:07',
    legend: { padding: 'Vorlauf und Nachlauf', gap: 'Lücke' },
  },
  decorators: [
    (Story) => (
      <div style={{ width: '32rem' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof RecordingTimeline>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Recorded without a gap: the programme in the accent, pre- and post-roll lighter. */
export const Complete: Story = {};

/** «Unvollständig: 2 Lücken, zusammen 6 Minuten»: each gap hatched, the legend names it. */
export const WithGaps: Story = {
  args: {
    label: '2 Lücken, zusammen 6 Minuten',
    gaps: [
      { from: start + 28 * MINUTE, to: start + 31 * MINUTE },
      { from: start + 45 * MINUTE, to: start + 48 * MINUTE },
    ],
    middleText: '2 Lücken schraffiert',
  },
};

/** A recording without pre- and post-roll (a manual time): no lighter ends, no legend entry. */
export const NoPadding: Story = {
  args: { coreStart: undefined, coreEnd: undefined, gaps: [{ from: start + 60 * MINUTE }] },
};
