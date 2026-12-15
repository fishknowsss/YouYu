import { memo, useLayoutEffect, useRef } from 'react';
import type { CSSProperties } from 'react';
import type { DesktopPetState } from '../../shared/ipc';
import '../styles/pet.css';
import { getPetAnimation } from '../pet/atlas';

type PetSpriteProps = {
  state: DesktopPetState;
  scale?: number;
  animated: boolean;
  className?: string;
};

export const PetSprite = memo(function PetSprite({ state, scale = 0.78, animated, className = '' }: PetSpriteProps) {
  const animation = getPetAnimation(state);
  const sprite = useRef<HTMLSpanElement>(null);
  const showsSideSleepZs = state === 'edgeLeftSleep' || state === 'edgeRightSleep';

  const width = animation.frameWidth * scale;

  // Only touch the sprite offset at its original 4–9 fps. React owns state changes.
  useLayoutEffect(() => {
    const node = sprite.current;
    if (!node || !animated || animation.frames <= 1) return;
    const { frameIndexes, frames, loop, fps } = animation;
    const delay = 1000 / fps;
    let frame = 0;
    const step = () => {
      frame = (frame + 1) % frames;
      node.style.backgroundPositionX = String(-frameIndexes[frame] * width) + 'px';
      if (loop || frame < frames - 1) timer = window.setTimeout(step, delay);
    };
    let timer = window.setTimeout(step, delay);
    return () => {
      window.clearTimeout(timer);
      node.style.removeProperty('background-position-x');
    };
  }, [animation, animated, width]);

  const frameIndex = animation.frameIndexes[0];
  const style = {
    '--pet-scale': `${scale}`,
    '--pet-width': `${animation.frameWidth * scale}px`,
    '--pet-height': `${animation.frameHeight * scale}px`,
    '--pet-atlas-width': `${animation.frameWidth * animation.atlasColumns * scale}px`,
    '--pet-atlas-height': `${animation.frameHeight * animation.atlasRows * scale}px`,
    '--pet-frame-x': `${frameIndex * width * -1}px`,
    '--pet-row-y': `${animation.row * animation.frameHeight * scale * -1}px`,
    backgroundImage: `url(${animation.imageUrl})`
  } as CSSProperties & Record<string, string | number>;

  const classNames = ['pet-sprite', `pet-sprite-${state}`, animated ? '' : 'pet-sprite-static', className]
    .filter(Boolean)
    .join(' ');

  return (
    <span ref={sprite} className={classNames} style={style} aria-hidden="true">
      {showsSideSleepZs ? (
        <span className="pet-side-sleep-zs">
          <span className="pet-side-sleep-z">
            <span className="pet-side-sleep-z-glyph">Z</span>
          </span>
          <span className="pet-side-sleep-z">
            <span className="pet-side-sleep-z-glyph">Z</span>
          </span>
          <span className="pet-side-sleep-z">
            <span className="pet-side-sleep-z-glyph">Z</span>
          </span>
        </span>
      ) : null}
    </span>
  );
});
