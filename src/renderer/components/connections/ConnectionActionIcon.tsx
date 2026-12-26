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
          <path d="M2.5 8h10.5" />
          <path d="M9.2 4.3 13 8l-3.8 3.7" />
        </>
      )}
      {kind === 'PROXY' && (
        <>
          <path d="M8 1.8 13.5 4v3.8c0 3.3-2.3 5.7-5.5 6.5-3.2-.8-5.5-3.2-5.5-6.5V4L8 1.8Z" />
          <path d="M5.6 8h4.6" />
          <path d="M8.4 6.1 10.3 8 8.4 9.9" />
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
