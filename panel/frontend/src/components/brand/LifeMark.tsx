import { useId } from 'react';

// Same blob-with-hole mark as the Life VPN app, ported from its blobPath (phase 0.6, wobble 0.8).
const MARK_PATH =
  'M60.14 27.66Q61.59 32.00 62.27 37.03Q62.95 42.06 60.56 46.53Q58.16 51.01 53.37 52.91Q48.57 54.81 44.26 55.62Q39.94 56.43 35.97 58.12Q32.00 59.81 27.26 60.50Q22.52 61.18 18.15 59.12Q13.79 57.06 10.51 53.53Q7.24 49.99 4.96 45.76Q2.69 41.52 2.70 36.76Q2.71 32.00 4.83 27.93Q6.95 23.86 8.74 20.13Q10.53 16.40 12.25 11.79Q13.97 7.18 17.85 3.80Q21.74 0.43 26.87 0.68Q32.00 0.93 36.36 3.06Q40.71 5.18 44.56 7.31Q48.40 9.43 51.64 12.41Q54.87 15.38 56.78 19.36Q58.68 23.33 60.14 27.66ZM36.58 18.74a4.71 4.71 0 1 0 9.42 0a4.71 4.71 0 1 0 -9.42 0Z';

export const LIFE_PANEL_NAME = 'Life Panel';

export default function LifeMark({ size = 24, className }: { size?: number; className?: string }) {
  const gradientId = `lp-mark-${useId().replace(/[^a-zA-Z0-9_-]/g, '')}`;
  return (
    <svg
      className={className}
      width={size}
      height={size}
      viewBox="0 0 64 64"
      aria-hidden="true"
      focusable="false"
    >
      <defs>
        <linearGradient id={gradientId} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor="var(--lp-accent-from, #ffa45c)" />
          <stop offset="1" stopColor="var(--lp-accent-to, #ff6a1a)" />
        </linearGradient>
      </defs>
      <path fill={`url(#${gradientId})`} fillRule="evenodd" d={MARK_PATH} />
    </svg>
  );
}
