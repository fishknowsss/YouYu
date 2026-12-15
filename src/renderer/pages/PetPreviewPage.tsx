import { useState } from 'react';
import type { DesktopPetState } from '../../shared/ipc';
import { PetSprite } from '../components/PetSprite';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { petStates } from '../pet/atlas';
import { usePetMotion } from '../pet/motion';

const stateLabels: Record<DesktopPetState, string> = {
  idle: '待机',
  walkRight: '右移',
  walkLeft: '左移',
  wave: '挥手',
  jump: '跳起',
  liftHold: '提起',
  drag: '拖拽',
  sleepWake: '困醒',
  focusWait: '等待',
  happy: '开心',
  edgeLeft: '左贴',
  edgeRight: '右贴',
  edgeLeftBlink: '左眨',
  edgeRightBlink: '右眨',
  edgeLeftSleep: '左睡',
  edgeRightSleep: '右睡',
  topSleep: '倒睡',
  bottomSleep: '趴睡',
  bottomDizzy: '晕倒',
  bottomAngry: '生气',
  fallRecover: '落地',
  annoyed: '不悦',
  comfortSad: '低落',
  rewardObserve: '观察'
};

const stateHints: Record<DesktopPetState, string> = {
  idle: '自然停留',
  walkRight: '向右游动',
  walkLeft: '向左游动',
  wave: '挥手打招呼',
  jump: '轻盈跳起',
  liftHold: '提起拉伸',
  drag: '悬空摆动',
  sleepWake: '困意苏醒',
  focusWait: '安静等候',
  happy: '开心晃动',
  edgeLeft: '贴靠左缘',
  edgeRight: '贴靠右缘',
  edgeLeftBlink: '左侧眨眼',
  edgeRightBlink: '右侧眨眼',
  edgeLeftSleep: '左侧入睡',
  edgeRightSleep: '右侧入睡',
  topSleep: '顶栏倒睡',
  bottomSleep: '底栏趴睡',
  bottomDizzy: '落地微晕',
  bottomAngry: '醒来气鼓鼓',
  fallRecover: '落地回稳',
  annoyed: '略显不悦',
  comfortSad: '安静低落',
  rewardObserve: '端详星星'
};

const edgeLeftStates = new Set<DesktopPetState>(['edgeLeft', 'edgeLeftBlink', 'edgeLeftSleep']);
const edgeRightStates = new Set<DesktopPetState>(['edgeRight', 'edgeRightBlink', 'edgeRightSleep']);

export function PetPreviewPage() {
  const motion = usePetMotion();
  const [selectedState, setSelectedState] = useState<DesktopPetState>(petStates[0] ?? 'idle');

  return (
    <div className="workspace pet-preview-page mac-pet-gallery-page">
      <WorkspaceHeader title="桌宠预览" description={`共 ${petStates.length} 个状态`} />

      <section className="pet-preview-layout mac-pet-gallery-layout">
        <div className="pet-preview-grid mac-pet-gallery-grid" aria-label="桌宠状态">
          {petStates.map((state) => {
            const active = selectedState === state;
            const edgeClass = edgeLeftStates.has(state)
              ? ' is-edge-left'
              : edgeRightStates.has(state)
                ? ' is-edge-right'
                : state === 'topSleep'
                  ? ' is-edge-top'
                  : '';
            return (
              <button
                key={state}
                type="button"
                className={`pet-preview-card mac-pet-card${edgeClass}${active ? ' active' : ''}`}
                aria-label={stateLabels[state]}
                aria-pressed={active}
                onClick={() => setSelectedState(state)}
              >
                <span className="pet-preview-stage mac-pet-stage">
                  <PetSprite state={state} scale={0.33} animated={active && motion} />
                </span>
                <span className="mac-pet-meta">
                  <strong className="mac-pet-name">{stateLabels[state]}</strong>
                  <span className="mac-pet-hint">{stateHints[state]}</span>
                </span>
              </button>
            );
          })}
        </div>
      </section>
    </div>
  );
}
