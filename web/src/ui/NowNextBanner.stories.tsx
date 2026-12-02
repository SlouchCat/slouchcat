import type { Meta, StoryObj } from '@storybook/react-vite';
import { Chip } from './Chip';
import { NowNextBanner } from './NowNextBanner';

const meta = {
  title: 'UI/NowNextBanner',
  component: NowNextBanner,
  args: {
    number: 2,
    name: 'Testkanal Zwei',
    lines: [{ text: 'Keine Programmdaten · Sender läuft trotzdem' }],
  },
} satisfies Meta<typeof NowNextBanner>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Stage 1a: no programme data yet, the channel plays anyway (14 section 4.10). */
export const WithoutProgramme: Story = {};

/** The lines of the programme guide (stage 2). */
export const NowAndNext: Story = {
  args: {
    lines: [
      { label: 'Jetzt', text: '19:00–21:45 Testspiel: Beispiel A – Beispiel B' },
      { label: 'Danach', text: '21:45 Sport kompakt' },
    ],
  },
};

/** A channel without sound says so. */
export const WithNote: Story = { args: { notes: ['Dieser Sender hat keinen Ton.'] } };

/** Tuning to a channel whose sources are off (contract 1.54.0): the logo dimmed. */
export const SourceOff: Story = {
  args: {
    lines: [{ text: 'Keine Programmdaten' }],
    status: {
      kind: 'sourceOff',
      label: 'Ausgeschaltet',
      text: 'Gilt für alle Profile. Der Server-Admin kann das ändern.',
    },
  },
};

/** Tuning to a channel that is not allowed yet: no «Sender läuft trotzdem». */
export const NotPermitted: Story = {
  args: {
    lines: [{ text: 'Keine Programmdaten' }],
    status: {
      kind: 'notPermitted',
      label: 'Noch nicht freigegeben',
      text: 'Gilt für alle Profile. Der Server-Admin kann das ändern.',
    },
  },
};

/** The channel plays from a fallback source (stage 3, LS-07): the sign after the name. */
export const OnFallbackSource: Story = {
  args: {
    lines: [
      { label: 'Jetzt', text: '19:00–21:45 Testspiel: Beispiel A – Beispiel B' },
      { label: 'Danach', text: '21:45 Sport kompakt' },
    ],
    badges: <Chip tone="info">Ersatzquelle</Chip>,
  },
};
