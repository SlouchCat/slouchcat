import type { Meta, StoryObj } from '@storybook/react-vite';
import { useRef, useState } from 'react';
import { ContextMenu } from './ContextMenu';

// The context menu of a programme cell (concept 28, 14 section 4.1), open at its anchor.
function Example() {
  const anchor = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(true);
  return (
    <div style={{ padding: 'var(--sc-space-6)', minHeight: '16rem' }}>
      <button ref={anchor} type="button" onClick={() => setOpen(true)}>
        Beispielshow, 20:10–22:00
      </button>
      <ContextMenu
        anchor={anchor}
        isOpen={open}
        onOpenChange={setOpen}
        label="Aktionen für Beispielshow"
        items={[
          { id: 'watch', label: 'Einschalten', icon: 'play' },
          { id: 'details', label: 'Details', icon: 'info' },
          { id: 'remind', label: 'Erinnern', icon: 'reminder' },
          { id: 'channel', label: 'Senderprogramm', icon: 'list' },
        ]}
        onAction={() => undefined}
      />
    </div>
  );
}

const meta = { title: 'UI/ContextMenu', component: Example } satisfies Meta<typeof Example>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Open at its anchor, the first entry focused. */
export const Open: Story = {};
