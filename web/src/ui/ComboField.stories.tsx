import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { ComboField, type ComboFieldItem } from './ComboField';

// Sample groups of a big source: a few named ones and hundreds more.
const named = ['Sport Alpin', 'Kino', 'Nachrichten', 'Kinder', 'Dokumentationen', 'Musik'];
const groups: ComboFieldItem[] = [
  ...named.map((name, i) => ({ id: `n${i}`, label: name })),
  { id: 'hidden', label: 'Regional', detail: '(ausgeblendet)' },
  ...Array.from({ length: 460 }, (_, i) => ({
    id: `g${i}`,
    label: `Anbieter Nord ${String(i + 1).padStart(3, '0')}`,
  })),
].sort((a, b) => a.label.localeCompare(b.label, 'de'));

const fixed = (typed: string): ComboFieldItem[] =>
  typed
    ? groups.some((g) => g.label.toLowerCase() === typed.toLowerCase())
      ? []
      : [{ id: `new:${typed}`, label: `Neue Gruppe «${typed}»` }]
    : [
        { id: 'newask', label: 'Neue Gruppe … (Namen tippen)' },
        { id: 'none', label: 'Keine Gruppe (nur in «Alle»)' },
      ];

function Demo({ initial = null }: { initial?: string | null }) {
  const [value, setValue] = useState<string | null>(initial);
  return (
    <div style={{ maxWidth: '24rem', minHeight: '24rem' }}>
      <ComboField
        label="Zu Gruppe"
        description="Gruppe suchen oder neuen Namen tippen."
        placeholder="Gruppe suchen oder neuen Namen tippen"
        items={groups}
        fixedItems={fixed}
        value={value}
        onChange={setValue}
        promptIds={['newask']}
        openLabel="Alle Gruppen zeigen"
        emptyLabel="Keine Gruppe passt."
        moreLabel={(n) => `${n} weitere; tippe weiter.`}
        limit={8}
      />
    </div>
  );
}

const meta = {
  title: 'UI/ComboField',
  component: ComboField,
  args: {
    label: 'Zu Gruppe',
    items: groups,
    value: null,
    onChange: () => undefined,
    openLabel: 'Alle Gruppen zeigen',
    emptyLabel: 'Keine Gruppe passt.',
    moreLabel: (n: number) => `${n} weitere; tippe weiter.`,
  },
  render: () => <Demo />,
} satisfies Meta<typeof ComboField>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Empty: the field asks for a group or a new name. */
export const Empty: Story = {};

/** A group chosen: the field shows its name. */
export const Chosen: Story = { render: () => <Demo initial="n0" /> };

/**
 * Opened with the arrow: «Neue Gruppe …» and «Keine Gruppe» on top, then the first groups of
 * hundreds and the count of the rest; the ring marks the entry the arrows are on.
 */
export const OpenWithManyGroups: Story = { tags: ['press:Tab+ArrowDown+ArrowDown'] };

/** Typed «kin»: the new group with that name first, then the matching groups. */
export const Typed: Story = { tags: ['press:Tab+k+i+n'] };

/** Nothing matches but the new group. */
export const OnlyNewGroup: Story = { tags: ['press:Tab+x+y+z'] };

/** In the administration's density. */
export const Compact: Story = {
  globals: { density: 'compact' },
  render: () => <Demo initial="n2" />,
  tags: ['press:Tab+ArrowDown'],
};
