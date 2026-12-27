export function combine(options: { directory: string; releaseDir: string; version: string }): Promise<string>;
export const releaseSha256ManifestName: 'SHA256SUMS.txt';
export function createReleaseSha256Manifest(options: {
  releaseDir: string;
  publicKey?: string;
  version: string;
  signingKey?: import('node:crypto').KeyObject;
  expectedSource?: string;
  deltas?: Map<string, { from: string; size: number; sha256: string }>;
}): Promise<{ manifestPath: string; assetCount: number }>;
export function verifyReleaseSha256Manifest(options: {
  releaseDir: string;
  publicKey?: string;
  version: string;
}): Promise<{ manifestPath: string; assetCount: number }>;
