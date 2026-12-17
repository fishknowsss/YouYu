export function archiveRelease(options: {
  releaseDir: string;
  publicKey?: string;
  archiveRoot: string;
  version: string;
  retainCount?: number;
}): Promise<{ archiveDirectory: string; assetCount: number; removedVersions: string[] }>;
