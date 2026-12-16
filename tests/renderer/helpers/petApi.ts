import { vi } from 'vitest';
import type { PetControls } from '../../../site/PetApp';
export function testPetApi() {
  return {
    onPetStateUpdated: vi.fn(() => vi.fn()),
    wavePet: vi.fn(async () => undefined),
    startPetDrag: vi.fn(async () => undefined),
    stopPetDrag: vi.fn(async () => undefined)
  } satisfies PetControls;
}
