import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { CellMenu } from './CellMenu';
import { Chip } from './Chip';

/**
 * A cell of the programme guide (concept 32, E-M1): Enter or a click opens the choice at the
 * cell, «Schauen» first and focused, the recording's actions below.
 */
function GuideCell() {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const [picked, setPicked] = useState('');
  return (
    <div style={{ paddingBottom: '18rem' }}>
      <div
        role="gridcell"
        tabIndex={0}
        aria-label="Stadtgeschichten, 21:00–21:45, Geplant"
        style={{
          inlineSize: '14rem',
          padding: 'var(--sc-space-2)',
          borderRadius: 'var(--sc-radius-sm)',
          backgroundColor: 'var(--sc-color-surface-2)',
        }}
        onClick={(event) => setAnchor(event.currentTarget)}
        onKeyDown={(event) => {
          if (event.key === 'Enter') setAnchor(event.currentTarget);
        }}
      >
        Stadtgeschichten
      </div>
      <p>{picked}</p>
      {anchor && (
        <CellMenu
          anchor={anchor}
          label="Auswahl: Stadtgeschichten"
          head={
            <>
              <strong>Stadtgeschichten</strong>
              <span>Kanal Vellen · Heute 21:00–21:45</span>
              <span>
                <Chip tone="warning" icon="clock">
                  Geplant
                </Chip>
              </span>
            </>
          }
          items={[
            { id: 'watch', label: 'Schauen', description: 'Kanal Vellen live', icon: 'play' },
            { id: 'open', label: 'Aufnahme öffnen', description: 'Geplant', icon: 'chevronRight' },
            {
              id: 'cancel',
              label: 'Aufnahme absagen',
              description: 'Ohne weitere Rückfrage',
              icon: 'close',
              danger: true,
            },
          ]}
          onAction={setPicked}
          onClose={() => setAnchor(null)}
        />
      )}
    </div>
  );
}

const meta = {
  title: 'UI/CellMenu',
  component: GuideCell,
} satisfies Meta<typeof GuideCell>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Closed: Story = {};

/** Opened from the keyboard: «Schauen» has the focus, the actions below, the danger in red. */
export const Open: Story = { tags: ['press:Tab+Enter'] };
