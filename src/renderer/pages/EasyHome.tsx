import { useEffect, useId, useRef, useState } from 'react';
import { DesktopMaterial } from '../desktop/Material';
import type { AppSnapshot, MihomoMode } from '../../shared/ipc';
import {
  classifySubscriptionURL,
  hasActiveSubscriptionSource,
  validSubscriptionURL,
  clipboardNodeLinks
} from '../../shared/subscription';
import { updatePresentation } from '../desktop/updatePresentation';
import { UpdateDetail, UpdateProgress } from '../desktop/UpdateControl';
import { BrandMark } from '../components/BrandMark';
import { NodeNameWithFlag } from '../components/FlagIcon';
import { powerAction, connectionLabel, isDirectMode } from '../desktop/PowerButton';
import { EasyNodes } from './EasyNodes';
import { EasySettings } from './EasySettings';
import type { OperationKind } from '../actionMessages';
import type { ConnectionPhase, HomeProps } from './Home';

const easyConnectionLabels: Record<ConnectionPhase, string> = {
  starting: '正在连接',
  running: '已连接',
  stopping: '正在关闭',
  stopped: '未连接',
  failed: '待恢复网络'
};

const easyModeLabels: Record<MihomoMode, string> = {
  rule: '规则',
  global: '全局',
  direct: '直连'
};

export function EasyHome(props: HomeProps) {
  const hintId = useId();
  const [urlDraft, setUrlDraft] = useState('');
  const [onboardingError, setOnboardingError] = useState('');
  const [powerHovered, setPowerHovered] = useState(false);
  const urlInputRef = useRef<HTMLInputElement>(null);

  const [panel, setPanel] = useState<'home' | 'settings' | 'nodes'>('home');
  const [dismissed, setDismissed] = useState<typeof props.message>();
  const gear = useRef<HTMLButtonElement>(null);
  const capsule = useRef<HTMLButtonElement>(null);
  const summary = useRef<HTMLButtonElement>(null);
  const retry = useRef<HTMLButtonElement>(null);
  const actions = props.compact;
  const running = props.snapshot.status === 'running';
  const failed = props.snapshot.status === 'failed';
  const starting = props.busy && props.operationKind === 'start' && !running;
  const stopping = props.busy && props.operationKind === 'stop';
  const hasSource = hasActiveSubscriptionSource(props.snapshot);
  const showOnboarding = !hasSource && !failed && !running;
  const action = powerAction(props.snapshot.status, props.busy, props.operationKind);
  const direct = isDirectMode(props.snapshot);
  const panelsEnabled = !!actions && !failed && !showOnboarding;
  const settings = panelsEnabled && panel === 'settings';
  const nodes = panelsEnabled && panel === 'nodes';
  const showMessage = !failed && props.message !== dismissed;

  const currentNode =
    running && direct
      ? '直连'
      : !running && props.snapshot.strategy === 'auto'
        ? '自动节点'
        : props.snapshot.currentNode?.trim() || '自动节点';
  const canPick = props.snapshot.nodes.length > 0;
  const nodeTitle = running
    ? props.snapshot.nodeListUnavailable
      ? '暂时无法读取出口'
      : currentNode
    : canPick
      ? currentNode
      : '选择节点';
  const returnTo = useRef<HTMLButtonElement | null>(null);
  function closePanel() {
    returnTo.current = nodes ? capsule.current : gear.current;
    setPanel('home');
  }
  useEffect(() => {
    if (!panelsEnabled) {
      if (panel !== 'home') setPanel('home');
      if (failed) retry.current?.focus({ preventScroll: true });
      return;
    }
    if (panel === 'home') {
      returnTo.current?.focus({ preventScroll: true });
      returnTo.current = null;
      return;
    }
    if (panel === 'settings' && gear.current?.matches(':focus-visible'))
      summary.current?.focus({ preventScroll: true });
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.isComposing && !e.defaultPrevented && !document.querySelector('dialog[open]')) {
        e.preventDefault();
        returnTo.current = panel === 'nodes' ? capsule.current : gear.current;
        setPanel('home');
      }
    };
    document.addEventListener('keydown', key);
    return () => document.removeEventListener('keydown', key);
  }, [panelsEnabled, panel, failed]);

  const currentDelay =
    !running || props.snapshot.nodeListUnavailable || direct
      ? undefined
      : props.snapshot.nodeHealth?.delayStatus === 'measured' && typeof props.snapshot.nodeHealth.delay === 'number'
        ? props.snapshot.nodeHealth.delay
        : props.snapshot.nodes.find((node) => node.active || node.name === currentNode)?.delay;
  const nextLabel = direct ? '直连模式' : '下次连接';
  const liveLabel =
    connectionLabel(props.snapshot) === '仅本地端口'
      ? '仅本地端口'
      : direct
        ? '本机网络'
        : easyModeLabels[props.snapshot.mode];
  const modeLabel = running ? liveLabel : canPick ? nextLabel : '';
  const hoverHint = running ? '点击断开' : !showOnboarding && !failed && !starting && !stopping ? '点击连接' : '';
  const primaryLabel = failed
    ? stopping
      ? '恢复中'
      : '重试恢复'
    : action === 'cancel'
      ? '取消连接'
      : action === 'stop'
        ? '停止使用'
        : action === 'start'
          ? '一键连接'
          : props.busyLabel || '处理中';
  const connectionPhase: ConnectionPhase = starting
    ? 'starting'
    : stopping && (running || failed)
      ? 'stopping'
      : failed
        ? 'failed'
        : running
          ? 'running'
          : 'stopped';
  const boardClassName = [
    'home-board',
    'easy-board',
    showOnboarding ? 'is-onboarding' : '',
    running ? 'is-running' : '',
    failed && !starting ? 'is-failed' : '',
    starting ? 'is-starting' : '',
    stopping ? 'is-stopping' : ''
  ]
    .filter(Boolean)
    .join(' ');
  const powerButtonClassName = [
    'easy-power-button',
    running ? 'running' : failed && !starting ? 'failed' : 'idle',
    starting ? 'starting' : '',
    stopping ? 'stopping' : ''
  ]
    .filter(Boolean)
    .join(' ');

  function submitOnboardingUrl() {
    const trimmed = urlDraft.trim();
    if (!trimmed) {
      setOnboardingError('请粘贴订阅地址');
      urlInputRef.current?.focus();
      return;
    }
    if (!validSubscriptionURL(trimmed)) {
      if (classifySubscriptionURL(trimmed) === 'local-or-http') {
        setOnboardingError('内网或 HTTP 地址请在「设置 → 订阅」确认');
      } else {
        setOnboardingError('请填写有效的 HTTPS 订阅地址');
      }
      urlInputRef.current?.focus();
      return;
    }
    setOnboardingError('');
    props.onQuickStart(trimmed);
  }

  async function handleReadClipboard() {
    if (props.busy) return;
    if (!navigator.clipboard?.readText) {
      setOnboardingError('当前环境不支持读取剪贴板，请直接粘贴');
      urlInputRef.current?.focus();
      return;
    }
    try {
      const raw = (await navigator.clipboard.readText()).trim();
      if (!raw) {
        setOnboardingError('剪贴板为空');
        urlInputRef.current?.focus();
        return;
      }
      const firstLine =
        raw
          .split(/\r?\n/)
          .find((line) => line.trim())
          ?.trim() ?? '';
      if (validSubscriptionURL(firstLine)) {
        setUrlDraft(firstLine);
        setOnboardingError('');
        props.onQuickStart(firstLine);
        return;
      }
      if (classifySubscriptionURL(firstLine) === 'local-or-http') {
        setUrlDraft(firstLine);
        setOnboardingError('内网或 HTTP 地址请在「设置 → 订阅」确认');
        return;
      }
      const links = clipboardNodeLinks(raw);
      if (links) {
        setOnboardingError('');
        props.onOpenSubscription?.('manual', links);
        return;
      }
      setOnboardingError('剪贴板中未识别到有效订阅地址或节点链接');
      urlInputRef.current?.focus();
    } catch {
      setOnboardingError('无法读取剪贴板，请手动粘贴到输入框');
      urlInputRef.current?.focus();
    }
  }

  function handlePrimaryAction() {
    if (action === 'stop' || action === 'recover' || action === 'cancel') {
      props.onStop();
      return;
    }
    if (showOnboarding) {
      submitOnboardingUrl();
      return;
    }
    props.onStart();
  }

  function handleOnboardingSubmit(event: React.FormEvent) {
    event.preventDefault();
    if (props.busy) return;
    submitOnboardingUrl();
  }

  return (
    <div className="workspace easy-workspace">
      <section
        className={boardClassName}
        data-panel={settings ? 'settings' : nodes ? 'nodes' : 'home'}
        onClick={(e) => {
          if (nodes && !(e.target as HTMLElement).closest('button,.easy-picker,.easy-notice-stack')) closePanel();
        }}
      >
        <div className="launch-panel">
          <button
            className={powerButtonClassName}
            data-connection-phase={connectionPhase}
            aria-label={primaryLabel}
            disabled={!action || settings}
            aria-hidden={settings || undefined}
            title={hoverHint || primaryLabel}
            onClick={handlePrimaryAction}
            onPointerEnter={() => setPowerHovered(true)}
            onPointerLeave={() => setPowerHovered(false)}
            onFocus={() => setPowerHovered(true)}
            onBlur={() => setPowerHovered(false)}
          >
            <span className="startup-mark">
              <BrandMark size="lg" />
            </span>
          </button>
          {showOnboarding ? (
            <form className="easy-onboarding-card" onSubmit={handleOnboardingSubmit} noValidate>
              <p id={hintId} className="easy-onboarding-title">
                {onboardingError ? (
                  <span className="easy-onboarding-error" role="alert">
                    {onboardingError}
                  </span>
                ) : (
                  '添加订阅后即可连接'
                )}
              </p>
              <div className="easy-onboarding-input-row">
                <input
                  ref={urlInputRef}
                  name="easy-subscription-url"
                  type="url"
                  inputMode="url"
                  autoComplete="off"
                  spellCheck={false}
                  aria-label="订阅地址"
                  aria-describedby={hintId}
                  placeholder="粘贴订阅地址 https://..."
                  value={urlDraft}
                  disabled={props.busy}
                  onChange={(event) => {
                    setOnboardingError('');
                    setUrlDraft(event.target.value);
                  }}
                />
                <button
                  type="button"
                  className="easy-clipboard-btn"
                  disabled={props.busy}
                  title="读取剪贴板中的订阅或节点链接"
                  aria-label="读取剪贴板订阅"
                  onClick={() => void handleReadClipboard()}
                >
                  识别剪贴板
                </button>
              </div>
              <div className="easy-onboarding-actions">
                <button type="submit" className="wide-button" disabled={props.busy}>
                  {starting ? '连接中' : '保存并连接'}
                </button>
                {props.onOpenSubscription && (
                  <button
                    type="button"
                    className="secondary-button"
                    disabled={props.busy}
                    onClick={() => props.onOpenSubscription?.('manual')}
                  >
                    粘贴节点
                  </button>
                )}
              </div>
            </form>
          ) : (
            <>
              <EasyConnectionFeedback phase={connectionPhase} label={connectionLabel(props.snapshot)} />
              {!failed && (
                <div className="easy-node-anchor" inert={settings}>
                  <button
                    type="button"
                    ref={capsule}
                    className="easy-status-capsule"
                    aria-expanded={nodes}
                    aria-label={`选择节点，${running ? '当前出口' : '预选'} ${nodeTitle}${currentDelay ? `，延迟 ${currentDelay} 毫秒` : ''}，${modeLabel}`}
                    disabled={!panelsEnabled || starting || stopping}
                    inert={nodes}
                    onClick={() => {
                      setDismissed(props.message);
                      setPanel('nodes');
                    }}
                  >
                    <NodeNameWithFlag name={nodeTitle} size="sm" className="easy-status-node" />
                    {typeof currentDelay === 'number' && currentDelay > 0 && (
                      <span className="easy-status-delay">{currentDelay} ms</span>
                    )}
                    {modeLabel && <span className="easy-status-mode">{modeLabel}</span>}
                    <svg
                      width="14"
                      height="14"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="2.4"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      aria-hidden="true"
                    >
                      <path d="m6.8 9.3 5.2 5.2 5.2-5.2" />
                    </svg>
                  </button>
                  {nodes && (
                    <EasyNodes actions={actions} snapshot={props.snapshot} busy={props.busy} close={closePanel} />
                  )}
                </div>
              )}
              <span className={`easy-hover-hint${powerHovered && hoverHint ? ' is-visible' : ''}`} aria-hidden="true">
                {hoverHint}
              </span>
            </>
          )}
        </div>
        {panelsEnabled && (
          <>
            <EasySettings
              open={settings}
              powerRef={summary}
              actions={actions}
              snapshot={props.snapshot}
              currentNode={nodeTitle}
              busy={props.busy}
              onMode={props.onModeChange}
              status={running ? connectionLabel(props.snapshot) : easyConnectionLabels[connectionPhase]}
              powerLabel={action === 'stop' ? '断开' : action === 'start' ? '连接' : primaryLabel}
              onPower={action ? handlePrimaryAction : undefined}
            />
            <button
              ref={gear}
              type="button"
              className={settings ? 'easy-gear wide-button' : 'easy-gear'}
              aria-label={settings ? '完成' : '设置'}
              aria-expanded={settings}
              inert={nodes}
              onClick={() => {
                if (settings) closePanel();
                else {
                  setDismissed(props.message);
                  setPanel('settings');
                }
              }}
            >
              {settings ? (
                '完成'
              ) : (
                <svg
                  width="20"
                  height="20"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.65"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                  aria-hidden="true"
                >
                  <path
                    d="M10 3.3a1.2 1.2 0 0 1 1.2-1h1.6a1.2 1.2 0 0 1 1.2 1l.3 1.3 2 .9 1.2-.7a1.2 1.2 0 0 1 1.55.2l1 1a1.2 1.2 0 0 1 .2 1.55l-.7 1.2.9 2 1.25.3a1.2 1.2 0 0 1 1 1.2v1.5a1.2 1.2 0 0 1-1 1.2l-1.25.3-.9 2 .7 1.2a1.2 1.2 0 0 1-.2 1.55l-1 1a1.2 1.2 0 0 1-1.55.2l-1.2-.7-2 .9-.3 1.3a1.2 1.2 0 0 1-1.2 1h-1.6a1.2 1.2 0 0 1-1.2-1l-.3-1.3-2-.9-1.2.7a1.2 1.2 0 0 1-1.55-.2l-1-1a1.2 1.2 0 0 1-.2-1.55l.7-1.2-.9-2-1.25-.3a1.2 1.2 0 0 1-1-1.2v-1.5a1.2 1.2 0 0 1 1-1.2l1.25-.3.9-2-.7-1.2A1.2 1.2 0 0 1 3.95 6l1-1a1.2 1.2 0 0 1 1.55-.2l1.2.7 2-.9Z"
                    transform="translate(1.2 .3) scale(.9)"
                  />
                  <circle cx="12" cy="12" r="3.3" />
                </svg>
              )}
            </button>
          </>
        )}
        {failed && (
          <div className="easy-recover" role="alert">
            <strong>系统网络待恢复</strong>
            <p>{props.message.tone === 'error' ? props.message.text : '请先恢复系统网络，完成后保持未连接'}</p>
            <button ref={retry} className="wide-button" disabled={!action} onClick={handlePrimaryAction}>
              {primaryLabel}
            </button>
          </div>
        )}
        <div className="easy-notice-stack">
          {showMessage && props.message.notice && props.message.text && (
            <aside
              className="easy-info-notice"
              data-youyu-floating=""
              role="status"
              aria-live="polite"
              aria-atomic="true"
            >
              <DesktopMaterial kind="floating" />
              <strong>{props.message.text}</strong>
            </aside>
          )}
          {showMessage && props.message.tone === 'error' && props.message.text && (
            <aside className="easy-error-notice" data-youyu-floating="" role="alert" aria-atomic="true">
              <DesktopMaterial kind="floating" />
              <button className="easy-dismiss" aria-label="关闭提示" onClick={() => setDismissed(props.message)}>
                ×
              </button>
              <div className="easy-error-copy">
                <strong>{props.message.text}</strong>
                {props.message.detail && <span className="easy-error-detail">{props.message.detail}</span>}
              </div>
              {props.message.repairable !== false && (
                <button disabled={props.busy} onClick={props.onRepair}>
                  修复
                </button>
              )}
            </aside>
          )}
          {!failed && !nodes && !settings && (
            <EasyUpdateNotice
              snapshot={props.snapshot}
              busy={props.busy}
              operationKind={props.operationKind}
              onCheckUpdate={props.onCheckUpdate}
              onInstallUpdate={props.onInstallUpdate}
            />
          )}
        </div>
      </section>
    </div>
  );
}

function EasyConnectionFeedback({ phase, label }: { phase: ConnectionPhase; label: string }) {
  return (
    <span className={`easy-connection-feedback is-${phase}`} role="status" aria-live="polite" aria-atomic="true">
      <span className="easy-connection-visual" aria-hidden="true">
        <svg viewBox="0 0 24 24" focusable="false">
          <circle className="easy-status-loader" cx="12" cy="12" r="8.5" pathLength="100" />
          <path className="easy-status-check" d="m5.5 12.5 4.25 4.25L18.5 7.5" pathLength="1" />
          <g className="easy-status-power">
            <path d="M12 2.75v8.5" />
            <path d="M6.4 6.7a8 8 0 1 0 11.2 0" pathLength="1" />
          </g>
          <g className="easy-status-off">
            <path d="M12 2.75v8.5" />
            <path d="M6.4 6.7a8 8 0 1 0 11.2 0" pathLength="1" />
          </g>
          <path className="easy-status-failure" d="m7 7 10 10M17 7 7 17" pathLength="1" />
        </svg>
      </span>
      <span className="easy-connection-announcement">{phase === 'running' ? label : easyConnectionLabels[phase]}</span>
    </span>
  );
}

function EasyUpdateNotice({
  snapshot,
  busy,
  operationKind,
  onCheckUpdate,
  onInstallUpdate
}: {
  snapshot: AppSnapshot;
  busy: boolean;
  operationKind?: OperationKind;
  onCheckUpdate?: () => void;
  onInstallUpdate: () => void;
}) {
  const state = updatePresentation(snapshot.update, busy, operationKind);
  const { visible, active, ready, failed, installing, label, text } = state;
  if (!visible) return null;
  const status =
    state.full && !snapshot.update.message
      ? ['正在下载', state.version, !state.indeterminate && state.progress + '%'].filter(Boolean).join(' ')
      : text;

  return (
    <aside
      className="easy-update-notice"
      role="status"
      aria-live="polite"
      aria-atomic="true"
      aria-busy={active}
      data-youyu-floating=""
    >
      <DesktopMaterial kind="floating" />
      <div className="easy-update-copy">
        <div>
          <span>软件更新</span>
          <UpdateDetail state={state} />
        </div>
        <div>
          <strong title={text}>{status}</strong>
          <UpdateProgress state={state} />
        </div>
      </div>
      <div className="easy-update-action">
        {active && <span className="update-activity-spinner" aria-hidden="true" />}
        {failed && !active ? (
          <button className="wide-button" disabled={busy || !onCheckUpdate} onClick={onCheckUpdate}>
            重新检查
          </button>
        ) : ready ? (
          <button className="wide-button" disabled={busy} onClick={onInstallUpdate}>
            {label}
          </button>
        ) : (
          <span className="easy-update-state">{installing ? '即将重启' : label}</span>
        )}
      </div>
    </aside>
  );
}
