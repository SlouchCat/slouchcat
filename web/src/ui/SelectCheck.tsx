import { Checkbox } from 'react-aria-components';
import { Icon } from './Icon';
import styles from './SelectCheck.module.css';

interface SelectCheckProps {
  /** Spoken name ("Select <title>"); the box has no visible label of its own. */
  label: string;
  isSelected: boolean;
  onChange: (selected: boolean) => void;
  /** While the choice is sent: the box keeps its state and cannot be toggled. */
  isDisabled?: boolean;
  /** Some but not all rows chosen (a header box, role checkbox with aria-checked=mixed). */
  isIndeterminate?: boolean;
  /** Out of the Tab order (a row of a list with one Tab stop); arrows still reach it. */
  excludeFromTabOrder?: boolean;
}

/**
 * The checkbox of one row in a table of records (DataTable, the maintenance page): Space
 * toggles, Tab moves on, and the table's ↑/↓ move to the box of the next or previous row.
 */
export function SelectCheck({
  label,
  isSelected,
  onChange,
  isDisabled,
  isIndeterminate,
  excludeFromTabOrder,
}: SelectCheckProps) {
  return (
    <Checkbox
      aria-label={label}
      isSelected={isSelected}
      onChange={onChange}
      isDisabled={isDisabled}
      isIndeterminate={isIndeterminate}
      excludeFromTabOrder={excludeFromTabOrder}
      className={styles.check}
    >
      <span className={styles.box} aria-hidden="true">
        {isIndeterminate ? <span className={styles.dash} /> : <Icon name="check" size="sm" />}
      </span>
    </Checkbox>
  );
}
