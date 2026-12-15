export type WindowsSigningTarget = { role: string; path: string };
export type AuthenticodeRecord = WindowsSigningTarget & {
  status: string;
  subject?: string;
  thumbprint?: string;
  timestampSubject?: string;
};

export const windowsTimestampServer: string;
export function createWindowsPowerShellEnvironment(
  source?: NodeJS.ProcessEnv | Record<string, string | undefined>
): NodeJS.ProcessEnv;
export function assertWindowsSigningEnvironment(env: NodeJS.ProcessEnv | Record<string, string | undefined>): {
  required: boolean;
  publisherName?: string;
};
export function createWindowsSigningTargets(directory: string, installer: string): WindowsSigningTarget[];
export function inspectAuthenticodeTargets(targets: WindowsSigningTarget[]): AuthenticodeRecord[];
export function validateAuthenticodeRecords(
  records: AuthenticodeRecord[],
  options: { expectedPublisher?: string }
): { signerThumbprint: string | undefined; targetCount: number };
export function windowsSigner(
  directory: string,
  installer: string
): { sign(role: 'mihomo-core' | 'application' | 'installer'): void; verify(): void };
