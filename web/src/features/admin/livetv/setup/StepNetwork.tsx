import type { ComponentType } from 'react';
import type { LiveListsSaved } from './queries';

interface StepNetworkProps {
  sourceId: number;
  save?: () => Promise<LiveListsSaved>;
  onDone: () => void;
}

/** Package W2 replaces this file: step 4, saving, the grants and the test of the reception. */
export const StepNetwork: ComponentType<StepNetworkProps> = () => null;
