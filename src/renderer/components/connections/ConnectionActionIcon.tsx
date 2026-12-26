import { memo } from 'react';
import type { UserRuleAction } from '../../../shared/ipc';

export const ConnectionActionIcon = memo(function ConnectionActionIcon({ kind }: { kind: UserRuleAction | 'CLOSE' }) {
  return (
    <svg
      className="conn-action-icon"
      viewBox="0 0 16 16"
      width="14"
      height="14"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.6"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      {kind === 'DIRECT' && (
        <>
          <circle cx="3.2" cy="8" r="1.5" fill="currentColor" stroke="none" />
          <path d="M5 8h8.2" />
          <path d="M10.1 4.8 13.3 8l-3.2 3.2" />
        </>
      )}
      {kind === 'PROXY' && (
        <>
          <circle cx="8" cy="8" r="5.6" />
          <ellipse cx="8" cy="8" rx="2.5" ry="5.6" />
          <path d="M2.6 8h10.8" />
        </>
      )}
      {kind === 'REJECT' && (
        <>
          <circle cx="8" cy="8" r="5.5" />
          <path d="M4.2 4.2 11.8 11.8" />
        </>
      )}
      {kind === 'CLOSE' && <path d="M4.2 4.2 11.8 11.8M11.8 4.2 4.2 11.8" />}
    </svg>
  );
});
