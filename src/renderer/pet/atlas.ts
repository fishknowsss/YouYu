import mainAtlasUrl from '../assets/pet/youyu/main-spritesheet.webp';
import extraAtlasUrl from '../assets/pet/youyu/extra-spritesheet.webp';
import type { DesktopPetState } from '../../shared/ipc';
import { getPetFrames } from './model';

export { petStates } from './model';

export type PetAnimation = ReturnType<typeof getPetFrames> & { imageUrl: string };

const animations = new Map<DesktopPetState, PetAnimation>();
const atlasUrls = { main: mainAtlasUrl, extra: extraAtlasUrl };

let previewPrepared = false;
export function preparePetPreview() {
  if (previewPrepared || !Image.prototype.decode) return;
  previewPrepared = true;
  for (const url of Object.values(atlasUrls)) {
    const image = new Image();
    image.decoding = 'async';
    image.src = url;
    void image.decode().catch(() => {
      previewPrepared = false;
    });
  }
}

export function getPetAnimation(state: DesktopPetState): PetAnimation {
  const current = animations.get(state);
  if (current) return current;
  const frames = getPetFrames(state);
  const animation = { ...frames, imageUrl: atlasUrls[frames.atlas] };
  animations.set(state, animation);
  return animation;
}
export function getPetAnimationDurationMs(state: DesktopPetState): number {
  const animation = getPetAnimation(state);
  return Math.ceil((animation.frames / animation.fps) * 1000);
}
