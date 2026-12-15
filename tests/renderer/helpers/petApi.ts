import { vi } from 'vitest';
import type { DesktopPetApi } from '../../../src/shared/ipc';
export function testPetApi() {
  return {
    onPetStateUpdated: vi.fn(() => vi.fn()),
    setPetMousePassthrough: vi.fn(async () => undefined),
    wavePet: vi.fn(async () => undefined),
    startPetDrag: vi.fn(async () => undefined),
    stopPetDrag: vi.fn(async () => undefined),
    showMainWindow: vi.fn(async () => undefined)
  } satisfies DesktopPetApi;
}
