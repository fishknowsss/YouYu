import { getActionErrorMessage as formatSharedActionErrorMessage } from '../shared/userFacingCopy';

export async function withTimeout<T>(
  promise: Promise<T>,
  timeoutMs: number,
  operation = '操作',
  onTimeout?: () => void,
  signal?: AbortSignal
): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let abortHandler: (() => void) | undefined;
  try {
    const racers: Promise<T>[] = [
      promise,
      new Promise<T>((_resolve, reject) => {
        timer = setTimeout(() => {
          try {
            onTimeout?.();
          } catch {
            // The timeout result must not depend on best-effort cancellation.
          }
          reject(new ActionTimeoutError(operation));
        }, timeoutMs);
      })
    ];
    if (signal) {
      racers.push(
        new Promise<T>((_resolve, reject) => {
          abortHandler = () => reject(toAbortError(signal.reason));
          if (signal.aborted) {
            abortHandler();
            return;
          }
          signal.addEventListener('abort', abortHandler, { once: true });
        })
      );
    }
    return await Promise.race(racers);
  } finally {
    if (timer) clearTimeout(timer);
    if (signal && abortHandler) signal.removeEventListener('abort', abortHandler);
  }
}

function toAbortError(reason: unknown): Error {
  return reason instanceof Error ? reason : new Error('operation canceled');
}

export function getActionErrorMessage(error: unknown): string {
  return formatSharedActionErrorMessage(error);
}

export class ActionTimeoutError extends Error {
  constructor(readonly operation: string) {
    super(`operation timed out: ${operation}`);
    this.name = 'ActionTimeoutError';
  }
}
