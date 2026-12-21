import styles from './Skeleton.module.css';

interface SkeletonProps {
  /** `fill`: as large as its box, for a place whose size the holder gives (a part of a grid). */
  shape?: 'poster' | 'line' | 'title' | 'hero' | 'block' | 'avatar' | 'fill';
}

/** Placeholder with the final size of the content, so loading never shifts the layout. */
export function Skeleton({ shape = 'line' }: SkeletonProps) {
  return <span aria-hidden="true" className={`${styles.skeleton} ${styles[shape]}`} />;
}
