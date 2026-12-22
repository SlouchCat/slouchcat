import type { ComponentType } from 'react';
import type { LiveEntryRef, LiveSource } from '../queries';
import type { LiveSetup } from './queries';

interface StepGuideProps {
  source: LiveSource;
  setup: LiveSetup;
  refs: LiveEntryRef[];
  onChange: (next: LiveSetup) => void;
}

/** Package W2 replaces this file: step 3, the programme data of the chosen channels. */
export const StepGuide: ComponentType<StepGuideProps> = () => null;
