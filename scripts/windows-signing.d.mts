export type WindowsSigningTarget = { role: string; path: string };
export type AuthenticodeRecord = WindowsSigningTarget & {
  status: string;
  subject?: string;
  thumbprint?: string;
  timestampSubject?: string;
};

export function createWindowsPowerShellEnvironment(
  source?: NodeJS.ProcessEnv | Record<string, string | undefined>
): NodeJS.ProcessEnv;
export function createWindowsSigningTargets(directory: string, installer: string): WindowsSigningTarget[];
export function inspectAuthenticodeTargets(
  targets: WindowsSigningTarget[],
  buildInstaller: () => void
): Promise<AuthenticodeRecord[]>;
export function verifyUnsignedTargets(targets: WindowsSigningTarget[], records: AuthenticodeRecord[]): void;
