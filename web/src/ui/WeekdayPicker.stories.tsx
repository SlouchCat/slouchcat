import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { WeekdayPicker } from './WeekdayPicker';

function Picker({ days, errorMessage }: { days: number[]; errorMessage?: string }) {
  const [value, setValue] = useState(days);
  return (
    <WeekdayPicker
      label="Wochentage"
      value={value}
      onChange={setValue}
      errorMessage={value.length === 0 ? errorMessage : undefined}
    />
  );
}

const meta = {
  title: 'UI/WeekdayPicker',
  component: WeekdayPicker,
  args: { label: 'Wochentage', value: [1, 2, 3, 4, 5], onChange: () => undefined },
  render: () => <Picker days={[1, 2, 3, 4, 5]} />,
} satisfies Meta<typeof WeekdayPicker>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Monday to Friday chosen, as the schedule «Abends» of LA-09 starts. */
export const Default: Story = {};

/** No day chosen: the group says why it is not valid. */
export const Empty: Story = {
  render: () => <Picker days={[]} errorMessage="Wähle mindestens einen Tag." />,
};

/** Tab enters at Monday, → moves to Tuesday, Space takes it out of the choice; the ring shows. */
export const ArrowAndSpace: Story = { tags: ['press:Tab+ArrowRight+Space'] };
