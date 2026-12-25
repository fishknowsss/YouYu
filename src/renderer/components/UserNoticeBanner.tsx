import { DesktopMaterial } from '../desktop/Material';
import { useEffect, useState } from 'react';
import type { UserNotice } from '../../shared/ipc';

const maximumTimerDelayMs = 2_147_000_000;

type NoticeProps = {
  notice?: UserNotice;
  onAcknowledge: (revision: number) => boolean | Promise<boolean>;
  variant?: 'desktop' | 'main';
};

export function UserNoticeBanner(props: NoticeProps) {
  return props.notice ? <NoticeCard key={props.notice.revision} {...props} notice={props.notice} /> : null;
}

function NoticeCard({ notice, onAcknowledge, variant = 'desktop' }: NoticeProps & { notice: UserNotice }) {
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');
  const [currentTime, setCurrentTime] = useState(Date.now);

  useEffect(() => {
    const expiresAt = Date.parse(notice.expiresAt);
    if (!Number.isFinite(expiresAt) || expiresAt <= Date.now()) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const schedule = () => {
      const remaining = expiresAt - Date.now();
      if (remaining <= 0) {
        setCurrentTime(expiresAt);
        return;
      }
      timer = setTimeout(schedule, Math.min(remaining, maximumTimerDelayMs));
    };
    schedule();
    return () => {
      if (timer) clearTimeout(timer);
    };
  }, [notice]);

  const expiresAt = Date.parse(notice.expiresAt);
  if (!Number.isFinite(expiresAt) || expiresAt <= currentTime) return null;
  const revision = notice.revision;

  async function acknowledge() {
    if (submitting) return;
    setError('');
    setSubmitting(true);
    try {
      const accepted = await onAcknowledge(revision);
      if (!accepted) {
        setError('确认失败，请重试');
        setSubmitting(false);
      }
    } catch {
      setError('确认失败，请重试');
      setSubmitting(false);
    }
  }

  const warning = notice.tone === 'warning';
  return (
    <div className={`user-notice-layer ${variant}`}>
      <section
        className={`user-notice-banner ${warning ? 'warning' : 'info'}`}
        role={warning ? 'alert' : 'status'}
        aria-live={warning ? 'assertive' : 'polite'}
        aria-labelledby="user-notice-title"
        aria-describedby="user-notice-message"
        data-youyu-floating=""
      >
        {variant === 'desktop' && <DesktopMaterial kind="panel" />}
        <span className="user-notice-mark" aria-hidden="true">
          {warning ? '!' : 'i'}
        </span>
        <div className="user-notice-copy">
          <strong id="user-notice-title">{warning ? '重要通知' : '通知'}</strong>
          <p id="user-notice-message">{notice.message}</p>
        </div>
        <div className="user-notice-actions">
          {error && (
            <span className="user-notice-error" role="alert">
              {error}
            </span>
          )}
          <button
            type="button"
            className="user-notice-confirm"
            disabled={submitting}
            onClick={() => void acknowledge()}
          >
            {submitting ? '确认中' : '知道了'}
          </button>
        </div>
      </section>
    </div>
  );
}
