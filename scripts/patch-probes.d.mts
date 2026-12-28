import type { ExecFileOptionsWithBufferEncoding } from 'node:child_process';

export const patchOrigins: readonly string[];

export function verifyPatchOrigins(options: {
  directory: string;
  names: string[];
  rounds?: number;
  expectedVersion?: string;
  expectedDownloadVersion?: string;
  execute?: (
    command: string,
    args: string[],
    options: ExecFileOptionsWithBufferEncoding
  ) => Promise<{ stdout: Buffer; stderr: Buffer }>;
  sleep?: (ms: number) => Promise<void>;
  log?: (line: string) => void;
}): Promise<void>;
export function smokeDownload(
  options: Omit<
    Parameters<typeof verifyPatchOrigins>[0],
    'names' | 'rounds' | 'expectedVersion' | 'expectedDownloadVersion'
  > & { name: string; version: string }
): Promise<void>;
