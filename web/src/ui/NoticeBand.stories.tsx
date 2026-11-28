import type { Meta, StoryObj } from '@storybook/react-vite';
import { NoticeBand } from './NoticeBand';

const meta = {
  title: 'UI/NoticeBand',
  component: NoticeBand,
  args: {
    title: 'Testbetrieb',
    children:
      'Dieser Server ist eine Kopie. Er verschickt nichts und ändert nichts in Seerr, Radarr und Sonarr.',
  },
} satisfies Meta<typeof NoticeBand>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Over every page of the administration of a copy (concept 29, 8.3). */
export const Default: Story = {};

/** A phone-wide column: the sentence wraps, the icon stays at the first line. */
export const Wrapping: Story = {
  decorators: [
    (Story) => (
      <div style={{ width: '20rem' }}>
        <Story />
      </div>
    ),
  ],
};

/** In the administration's compact density, as it stands over its pages. */
export const AdminCompact: Story = { globals: { density: 'compact' } };
