import manifest from '../assets/pet/youyu/spritesheet-manifest.json';
import type { DesktopPetState } from '../../shared/ipc';

type AtlasName = 'main' | 'extra';

type ManifestRow = {
  row: number;
  frames: number;
  sourceKeys: string[];
  profiles: string[];
};

type PetFrames = {
  state: DesktopPetState;
  atlas: AtlasName;
  row: number;
  frameIndexes: number[];
  frames: number;
  fps: number;
  loop: boolean;
  frameWidth: number;
  frameHeight: number;
  atlasColumns: number;
  atlasRows: number;
};

const atlasColumns = 8;

type StateConfig = {
  atlas: AtlasName;
  rowKey: string;
  frameIndexes: number[];
  fps: number;
  loop: boolean;
};

const stateConfig: Record<DesktopPetState, StateConfig> = {
  idle: { atlas: 'main', rowKey: 'idle', frameIndexes: [0, 1, 5, 1], fps: 4, loop: true },
  walkRight: { atlas: 'main', rowKey: 'walkRight', frameIndexes: [0, 1, 2, 3, 4, 5], fps: 9, loop: true },
  walkLeft: { atlas: 'main', rowKey: 'walkLeft', frameIndexes: [0, 1, 2, 3, 4, 5], fps: 9, loop: true },
  wave: { atlas: 'main', rowKey: 'wave', frameIndexes: [0, 1, 2, 3, 4, 5], fps: 7, loop: false },
  jump: { atlas: 'main', rowKey: 'jump', frameIndexes: [0, 1, 2, 3, 4, 5], fps: 8, loop: false },
  liftHold: { atlas: 'main', rowKey: 'drag', frameIndexes: [1], fps: 1, loop: true },
  drag: { atlas: 'main', rowKey: 'drag', frameIndexes: [0, 1, 2, 3, 4, 5], fps: 7, loop: true },
  sleepWake: { atlas: 'main', rowKey: 'sleepWake', frameIndexes: [1, 2, 3, 2, 1], fps: 5, loop: false },
  focusWait: { atlas: 'main', rowKey: 'focusWait', frameIndexes: [0, 1, 2, 3], fps: 5, loop: true },
  happy: { atlas: 'main', rowKey: 'happy', frameIndexes: [4, 5, 4], fps: 4, loop: true },
  edgeLeft: { atlas: 'extra', rowKey: 'edgePeek', frameIndexes: [0], fps: 1, loop: true },
  edgeRight: { atlas: 'extra', rowKey: 'edgePeek', frameIndexes: [0], fps: 1, loop: true },
  edgeLeftBlink: { atlas: 'extra', rowKey: 'edgeBlink', frameIndexes: [0, 1, 2], fps: 6, loop: false },
  edgeRightBlink: { atlas: 'extra', rowKey: 'edgeBlink', frameIndexes: [0, 1, 2], fps: 6, loop: false },
  edgeLeftSleep: { atlas: 'extra', rowKey: 'edgeSleep', frameIndexes: [0], fps: 1, loop: true },
  edgeRightSleep: { atlas: 'extra', rowKey: 'edgeSleep', frameIndexes: [0], fps: 1, loop: true },
  topSleep: { atlas: 'main', rowKey: 'sleepWake', frameIndexes: [3], fps: 1, loop: true },
  bottomSleep: { atlas: 'main', rowKey: 'sleepWake', frameIndexes: [3], fps: 1, loop: true },
  bottomDizzy: { atlas: 'extra', rowKey: 'fallRecover', frameIndexes: [3, 4], fps: 5, loop: false },
  bottomAngry: { atlas: 'extra', rowKey: 'annoyed', frameIndexes: [3, 4], fps: 5, loop: false },
  fallRecover: { atlas: 'extra', rowKey: 'fallRecover', frameIndexes: [0, 1, 2, 3, 4], fps: 7, loop: false },
  annoyed: { atlas: 'extra', rowKey: 'annoyed', frameIndexes: [0, 1, 3, 4, 5], fps: 5, loop: true },
  comfortSad: { atlas: 'extra', rowKey: 'comfortSad', frameIndexes: [0, 1, 2, 3, 4, 5], fps: 5, loop: true },
  rewardObserve: { atlas: 'extra', rowKey: 'rewardObserve', frameIndexes: [2, 3, 4, 3], fps: 5, loop: true }
};

const animations = new Map<DesktopPetState, PetFrames>();

export function getPetFrames(state: DesktopPetState): PetFrames {
  const existing = animations.get(state);
  if (existing) return existing;

  const config = stateConfig[state];
  const rows = manifest.atlases[config.atlas].rows as Record<string, ManifestRow>;
  const atlasRows = Math.max(...Object.values(rows).map((candidate) => candidate.row)) + 1;
  const row = rows[config.rowKey];

  if (!row) {
    throw new Error(`Missing pet animation row: ${config.atlas}.${config.rowKey}`);
  }

  const frameIndexes = config.frameIndexes.filter((frameIndex) => frameIndex >= 0 && frameIndex < row.frames);
  if (frameIndexes.length === 0) {
    throw new Error(`Missing safe pet animation frames: ${config.atlas}.${config.rowKey}`);
  }

  const animation = {
    state,
    atlas: config.atlas,
    row: row.row,
    frameIndexes,
    frames: frameIndexes.length,
    fps: config.fps,
    loop: config.loop,
    frameWidth: manifest.frame.width,
    frameHeight: manifest.frame.height,
    atlasColumns,
    atlasRows
  };
  animations.set(state, animation);
  return animation;
}

export const petStates = Object.keys(stateConfig) as DesktopPetState[];

type AmbientStep = {
  state: DesktopPetState;
  durationMs: number;
};

export function getAmbientSteps(baseState: DesktopPetState): AmbientStep[] {
  if (baseState === 'happy') {
    return [
      { state: 'happy', durationMs: 3600 },
      { state: 'rewardObserve', durationMs: 2400 },
      { state: 'focusWait', durationMs: 2200 },
      { state: 'idle', durationMs: 2600 },
      { state: 'wave', durationMs: 1800 }
    ];
  }

  if (baseState === 'comfortSad') {
    return [
      { state: 'comfortSad', durationMs: 3600 },
      { state: 'focusWait', durationMs: 2200 },
      { state: 'rewardObserve', durationMs: 2200 }
    ];
  }

  if (baseState === 'focusWait') {
    return [
      { state: 'focusWait', durationMs: 3000 },
      { state: 'rewardObserve', durationMs: 2400 },
      { state: 'idle', durationMs: 2600 }
    ];
  }

  return [
    { state: 'idle', durationMs: 3600 },
    { state: 'happy', durationMs: 2600 },
    { state: 'rewardObserve', durationMs: 2400 },
    { state: 'focusWait', durationMs: 2500 },
    { state: 'wave', durationMs: 1800 }
  ];
}

export function isDockHoldState(state: DesktopPetState): boolean {
  return (
    state === 'edgeLeft' ||
    state === 'edgeRight' ||
    state === 'edgeLeftBlink' ||
    state === 'edgeRightBlink' ||
    state === 'edgeLeftSleep' ||
    state === 'edgeRightSleep' ||
    state === 'topSleep' ||
    state === 'bottomSleep' ||
    state === 'bottomDizzy' ||
    state === 'bottomAngry'
  );
}
