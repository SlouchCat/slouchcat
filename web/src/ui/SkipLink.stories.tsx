import type { Meta, StoryObj } from '@storybook/react-vite';
import { SkipLink } from './SkipLink';

const meta = {
  title: 'UI/SkipLink',
  component: SkipLink,
  args: { href: '#content', children: 'Zum Inhalt' },
} satisfies Meta<typeof SkipLink>;

export default meta;
type Story = StoryObj<typeof meta>;

/** As the keyboard finds it: the first Tab of the page shows the link. */
export const Focused: Story = { tags: ['press:Tab'] };
