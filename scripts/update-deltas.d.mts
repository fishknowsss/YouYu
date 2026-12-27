import type { PreparedDeltas } from './release-sha256-manifest.mjs';
export function releaseBases(version: string, raw?: string): string[];
export function preparedDeltas(
  directory: string,
  version: string,
  bases: string[],
  releaseDir?: string
): Promise<PreparedDeltas>;
