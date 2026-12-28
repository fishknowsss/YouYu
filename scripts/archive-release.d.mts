export function syncLegacyMacFeed(
  releaseDir: string,
  targetPath: string,
  releasedAt?: string
): Promise<{
  version: string;
  size: number;
  sha256: string;
  url: string;
  signature: string;
  signed: boolean;
  releasedAt: string;
}>;

export function archiveRelease(options: {
  releaseDir: string;
  publicKey?: string;
  archiveRoot: string;
  version: string;
  retainCount?: number;
  updatesDirectory?: string;
  feedsDirectory?: string;
}): Promise<{ archiveDirectory: string; assetCount: number; removedVersions: string[] }>;
