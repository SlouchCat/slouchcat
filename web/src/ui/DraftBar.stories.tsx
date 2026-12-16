import type { Meta, StoryObj } from '@storybook/react-vite';
import { DraftBar } from './DraftBar';

const meta = {
  title: 'UI/DraftBar',
  component: DraftBar,
  args: {
    label: 'Entwurf der Senderliste',
    draft: {
      headline: '14 kommen dazu, 2 fallen weg',
      short: '14 dazu, 2 weg',
      status: 'noch nicht übernommen',
      details: '«CH: Sport Alpin» alle ausser 1, neue kommen dazu · «DE: Kino» nur markierte (3)',
    },
    emptyText: 'Kein Entwurf. Markieren und Wählen ändert das Angebot erst mit «Übernehmen».',
    showChanges: { label: 'Nur Änderungen zeigen', onPress: () => undefined },
    discard: { label: 'Verwerfen', onPress: () => undefined },
    apply: { label: 'Übernehmen …', onPress: () => undefined },
    moreLabel: 'Mehr',
  },
  decorators: [
    (Story) => (
      <div style={{ maxWidth: '64rem' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof DraftBar>;

export default meta;
type Story = StoryObj<typeof meta>;

/**
 * A draft: the numbers in bold, the words below, «Nur Änderungen zeigen», «Verwerfen» and
 * «Übernehmen …». Below 700 px of the window the bar is fixed to the bottom edge, one line, the
 * rest behind «Mehr» (the screenshots run at 1280 px; sc-shot shows the phone).
 */
export const WithDraft: Story = {};

/** No draft: one quiet sentence at the end of the page, no buttons. */
export const WithoutDraft: Story = { args: { draft: null } };

/** Applying: «Verwerfen» waits, the main action shows its progress. */
export const Applying: Story = {
  args: { apply: { label: 'Wird übernommen …', onPress: () => undefined, isPending: true } },
};

/** The focus ring on «Nur Änderungen zeigen». */
export const Focused: Story = { tags: ['press:Tab'] };

/** In the administration's density. */
export const Compact: Story = { globals: { density: 'compact' } };
