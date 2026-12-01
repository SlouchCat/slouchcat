import type { Meta, StoryObj } from '@storybook/react-vite';
import { LiveSeekBar } from './LiveSeekBar';

// Tuned in at 20:03, live is 20:41 (the example of concept 28, 14 section 4.7); the clock has its
// own zone, so a baseline never depends on the machine.
const at = (time: string) => Date.parse(`2026-11-28T${time}+01:00`);
const clock = (ms: number) =>
  new Intl.DateTimeFormat('de-CH', { timeStyle: 'short', timeZone: 'Europe/Zurich' }).format(ms);

const noop = () => undefined;

const meta = {
  title: 'UI/LiveSeekBar',
  component: LiveSeekBar,
  args: {
    label: 'Zeitversatz',
    valueText: '20:41, live',
    start: at('20:03:00'),
    live: at('20:41:00'),
    position: at('20:41:00'),
    clock,
    startText: 'seit 20:03',
    liveText: 'Live 20:41',
    onSeek: noop,
    onStep: noop,
    onLive: noop,
  },
  decorators: [
    (Story) => (
      <div style={{ width: '48rem', maxWidth: '100%', paddingTop: '5rem' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof LiveSeekBar>;

export default meta;
type Story = StoryObj<typeof meta>;

/** At the live edge, without programme data. */
export const Live: Story = {};

/** Behind live: a programme began before the window (the stub) and one inside it (the mark). */
export const Shifted: Story = {
  args: {
    valueText: '20:28, 12 Minuten 30 Sekunden zeitversetzt',
    position: at('20:28:30'),
    marks: [{ at: at('20:10:00'), label: 'ab 20:10 Beispielshow' }],
    programme: { title: 'Beispielshow', time: '20:10' },
    next: { title: 'Spätnachrichten', time: '22:00 (später)' },
  },
};

/** The programme of the position began before the own tuning: hatched, and it says so. */
export const ProgrammeBeforeStart: Story = {
  args: {
    position: at('20:20:00'),
    valueText: '20:20, 21 Minuten zeitversetzt',
    programme: { title: 'Der lange Beispielfilm', time: '19:30' },
    next: { title: 'Spätnachrichten', time: '22:00 (später)' },
    unavailableText: 'Vor 20:03 nicht verfügbar',
  },
};

/** The longest time shift is reached, or the server shortened the buffer: the start moves on. */
export const Shortened: Story = {
  args: {
    start: at('19:41:00'),
    position: at('19:52:00'),
    valueText: '19:52, 49 Minuten zeitversetzt',
    startText: 'ab 19:41 (höchstens 1 Std.)',
  },
};

/** Until the first picture: an empty track of the same height, without any time. */
export const Waiting: Story = {
  args: { isDisabled: true, start: 0, live: 0, position: 0, valueText: 'Testkanal wird geladen' },
};

/** The first second after tuning: no window yet, the thumb is at live. */
export const JustTuned: Story = {
  args: { start: at('20:41:00'), startText: 'seit 20:41' },
};

/** By keyboard: the focus ring, and the field with the time and the programme of the position. */
export const Focused: Story = {
  tags: ['press:Tab'],
  args: { ...Shifted.args, programmeAt: () => 'Beispielshow' },
};

/** On a phone the titles give way, the times and the length of the bar do not. */
export const Phone: Story = {
  args: { ...Shifted.args, ...ProgrammeBeforeStart.args },
  decorators: [
    (Story) => (
      <div style={{ width: '20rem' }}>
        <Story />
      </div>
    ),
  ],
};
