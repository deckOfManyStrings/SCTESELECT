/** The product mark: a feed line with one cue raised out of it, drawn in
 *  the accent. */
export function Mark({ size = 22 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true">
      <rect x="2" y="15" width="20" height="2" rx="1" fill="currentColor" opacity="0.45" />
      <rect x="9" y="5" width="6" height="12" rx="1.5" fill="var(--accent)" />
    </svg>
  );
}
