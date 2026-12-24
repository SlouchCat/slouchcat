import type { Meta, StoryObj } from '@storybook/react-vite';
import { ServerCode } from './ServerCode';

const PUBLIC = 'https://medien.example.org';
const HOME = 'http://192.168.1.20:8096';

const meta = {
  title: 'UI/ServerCode',
  component: ServerCode,
  args: {
    publicUrl: PUBLIC,
    ownAddress: PUBLIC,
    serverKey: 'mQ5YKpcxgnLxrP3PcQ48kjQEuGa521-PYab4aQTP1H4',
    children: (hasCode) => (
      <p>
        {hasCode
          ? 'Wer schon einen Zugang hat, scannt diesen Code in der Slouchcat-App. Der Server ist dann eingetragen.'
          : 'Wer schon einen Zugang hat, trägt diese Adresse in der Slouchcat-App ein.'}
      </p>
    ),
  },
  decorators: [
    (Story) => (
      <div style={{ maxWidth: '46rem', padding: 'var(--sc-space-6)' }}>
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof ServerCode>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

/** Opened through the home network's address: which of the two addresses goes in? */
export const Choice: Story = { args: { ownAddress: HOME } };

/** «Nur hier im Netz», picked by keyboard, with what it costs later. */
export const LocalOnly: Story = {
  args: { ownAddress: HOME },
  tags: ['press:Tab+ArrowRight'],
};

/** No public address: the code carries the own one; the administration links to where it is set. */
export const OwnAddress: Story = {
  args: { publicUrl: undefined, ownAddress: HOME, settingsHref: '#integrations' },
};

/** Opened through localhost, no public address: nothing another device could reach. */
export const Loopback: Story = {
  args: {
    publicUrl: undefined,
    ownAddress: 'http://localhost:8096',
    settingsHref: '#integrations',
  },
};

/** An address too long for a code is only shown. */
export const TooLong: Story = { args: { publicUrl: `${PUBLIC}/${'pfad/'.repeat(80)}` } };

/** Without a valid key there is no code. */
export const NoKey: Story = { args: { serverKey: '' } };

/** On a phone: the address with its choice, only the code folded away. */
export const AddressFirst: Story = {
  args: {
    variant: 'address',
    ownAddress: HOME,
    children: () => <p>Die Adresse des Servers eintragen.</p>,
  },
  decorators: [
    (Story) => (
      <div style={{ maxWidth: '20rem' }}>
        <Story />
      </div>
    ),
  ],
};

/** On a phone, «Nur hier im Netz» picked: what it costs, below the address. */
export const AddressLocalOnly: Story = {
  ...AddressFirst,
  tags: ['press:Tab+ArrowRight'],
};
