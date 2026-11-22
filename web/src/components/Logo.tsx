// SPDX-License-Identifier: AGPL-3.0-or-later
/**
 * Logo A, "Hub": a node at the centre, four roads to the edges — the place
 * from which every cluster is seen. Dark tile and violet mark in both
 * themes, like the rest of the family's tiles.
 */
export function Logo({ size = 30, className = '' }: { size?: number; className?: string }) {
  return (
    <svg viewBox="0 0 32 32" width={size} height={size} className={className} role="img" aria-label="KubeMaze">
      <rect x="0.5" y="0.5" width="31" height="31" rx="6.5" fill="var(--color-logo-tile)" stroke="var(--color-logo-edge)" />
      <g
        transform="translate(4 4) scale(0.923)"
        fill="none"
        stroke="var(--color-logo)"
        strokeWidth="2.4"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        <rect x="2.5" y="2.5" width="21" height="21" rx="6" />
        <path d="M13 2.5V8.5 M23.5 13H17.5 M13 23.5V17.5 M2.5 13H8.5" />
        <rect x="8.5" y="8.5" width="9" height="9" rx="2.5" />
      </g>
    </svg>
  )
}
