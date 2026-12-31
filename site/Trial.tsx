import { useEffect, useState, useRef, useLayoutEffect, useCallback } from 'react';
import { createRoot } from 'react-dom/client';
import type { YouYuApi, AppSnapshot, MihomoMode } from '../src/shared/ipc';
import { NodeNameWithFlag } from '../src/renderer/components/FlagIcon';
import { applyTheme } from '../src/renderer/desktop/appearance';
import { mountPet } from './pet';
import './trial.css';

type Point = { x: number; y: number };
const modes = [
  ['rule', '规则'],
  ['global', '全局'],
  ['direct', '直连']
] as const;
const glyphs = {
  power: 'M12 2v10 M6 5a9 9 0 1 0 12 0',
  nodes: 'M4 8h16l-4-4 M20 16H4l4 4',
  window: 'M4 4h16q2 0 2 2v12q0 2-2 2H4q-2 0-2-2V6q0-2 2-2M2 9h20M9 9v11',
  hide: 'M3 3l18 18 M9 5.5A11 11 0 0 1 22 12l-3 4 M15.4 18.4A11 11 0 0 1 2 12l3-4 M10 10a3 3 0 0 0 4 4',
  next: 'M9 5l7 7-7 7',
  back: 'M15 5l-7 7 7 7',
  check: 'M4 12l5 5L20 6',
  test: 'M2 12h5l3-8 4 16 3-8h5',
  auto: 'M12 2l2.3 7.7L22 12l-7.7 2.3L12 22l-2.3-7.7L2 12l7.7-2.3Z'
};
function Icon({ name }: { name: keyof typeof glyphs }) {
  return (
    <svg
      width="16"
      height="16"
      aria-hidden="true"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.75"
      strokeLinecap="round"
      strokeLinejoin="round"
      viewBox="0 0 24 24"
    >
      <path d={glyphs[name]} />
    </svg>
  );
}
function ModeTrack({ mode, commit }: { mode: MihomoMode; commit: (m: MihomoMode) => void }) {
  const [preview, show] = useState<number>();
  const selected = modes.findIndex(([m]) => m === mode);
  const hit = (element: HTMLDivElement, x: number, y: number) => {
    const r = element.getBoundingClientRect();
    if (x < r.left || x >= r.right || y < r.top || y >= r.bottom) return;
    return Math.min(2, Math.max(0, Math.floor((3 * (x - r.left - 3)) / (r.width - 6))));
  };
  const change = (i: number) => {
    if (i !== selected) commit(modes[i][0]);
  };
  return (
    <div
      className="quick-track"
      role="radiogroup"
      aria-label="代理模式"
      onPointerDown={(e) => {
        if (e.button !== 0 || !e.isPrimary) return;
        e.currentTarget.setPointerCapture(e.pointerId);
        show(hit(e.currentTarget, e.clientX, e.clientY));
      }}
      onPointerMove={(e) => {
        if (e.currentTarget.hasPointerCapture(e.pointerId)) show(hit(e.currentTarget, e.clientX, e.clientY));
      }}
      onPointerUp={(e) => {
        if (!e.currentTarget.hasPointerCapture(e.pointerId)) return;
        const i = hit(e.currentTarget, e.clientX, e.clientY);
        show(undefined);
        if (i !== undefined) change(i);
      }}
      onLostPointerCapture={() => show(undefined)}
      onPointerCancel={() => show(undefined)}
    >
      <i style={{ transform: 'translateX(' + (preview ?? selected) * 100 + '%)' }} />
      {modes.map(([m, label], i) => (
        <button
          key={m}
          role="radio"
          type="button"
          aria-checked={m === mode}
          className={(preview ?? selected) === i ? 'picked' : ''}
          onClick={(e) => {
            if (!e.detail) change(i);
          }}
          onKeyDown={(e) => {
            if (!['ArrowRight', 'ArrowLeft'].includes(e.key)) return;
            e.preventDefault();
            e.stopPropagation();
            const next = (i + (e.key === 'ArrowRight' ? 1 : 2)) % 3;
            e.currentTarget.parentElement!.querySelectorAll('button')[next].focus();
            change(next);
          }}
        >
          {label}
        </button>
      ))}
    </div>
  );
}

function QuickMenu({
  at,
  s,
  api,
  close,
  hide,
  home
}: {
  at: Point;
  s: AppSnapshot;
  api: YouYuApi;
  close: () => void;
  hide: () => void;
  home: () => void;
}) {
  const [nodes, drill] = useState(false);
  // Keep the tapped row under the pointer until the return slide finishes.
  const [pinned, pin] = useState(s.currentNode);
  const openNodes = () => {
    pin(s.currentNode);
    drill(true);
  };
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const panel = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const back = useRef<HTMLButtonElement>(null);
  const visited = useRef(false);
  const running = s.status === 'running';
  const hasNodes = running && s.mode !== 'direct' && s.nodes.length > 0;
  const sorted = [...s.nodes].sort(
    (a, b) =>
      Number(b.favorite) - Number(a.favorite) ||
      Number(b.name === pinned) - Number(a.name === pinned) ||
      (a.delay ?? Infinity) - (b.delay ?? Infinity)
  );
  const fastest = Math.min(...sorted.map((n) => n.delay ?? Infinity));
  const delay = sorted.find((n) => n.name === s.currentNode)?.delay;
  const height = hasNodes ? 268 : running ? 214 : 172;
  useLayoutEffect(() => {
    if (nodes && !hasNodes) drill(false);
    if (nodes) {
      visited.current = true;
      list.current?.scrollTo(0, 0);
      back.current?.focus({ preventScroll: true });
    } else if (visited.current) trigger.current?.focus({ preventScroll: true });
    else panel.current?.querySelector('button')?.focus({ preventScroll: true });
  }, [nodes, hasNodes]);
  useEffect(() => {
    const outside = (e: PointerEvent) => {
      if (!panel.current?.contains(e.target as Node) && !(e.target as Element).closest('[data-quick]')) close();
    };
    const escape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        if (nodes) drill(false);
        else {
          close();
          document.querySelector<HTMLElement>('[data-quick]')?.focus({ preventScroll: true });
        }
      }
    };
    window.addEventListener('pointerdown', outside, true);
    window.addEventListener('keydown', escape, true);
    window.addEventListener('blur', close);
    window.addEventListener('resize', close);
    return () => {
      window.removeEventListener('pointerdown', outside, true);
      window.removeEventListener('keydown', escape, true);
      window.removeEventListener('blur', close);
      window.removeEventListener('resize', close);
    };
  }, [close, nodes]);
  async function run(action: () => Promise<unknown>, goBack = false) {
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      await action();
      if (goBack) drill(false);
    } catch (e) {
      setError(e instanceof Error ? e.message : '请重试');
    } finally {
      setBusy(false);
    }
  }
  const place = (p: number, size: number, max: number) =>
    Math.max(8, Math.min(max - size - 8, p + size + 6 <= max - 8 ? p + 6 : p - size - 6));
  const left = place(at.x, 278, innerWidth),
    top = place(at.y, 268, innerHeight);
  return (
    <div
      className={'quick-menu' + (nodes ? ' in-nodes' : '')}
      role="group"
      ref={panel}
      aria-label="桌宠快捷菜单"
      style={{ left, top, height }}
      onContextMenu={(e) => e.preventDefault()}
      onKeyDown={(e) => {
        if (nodes && e.key === 'ArrowLeft') {
          e.preventDefault();
          drill(false);
          return;
        }
        if (!['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(e.key)) return;
        e.preventDefault();
        const buttons = Array.from(
          panel.current!.querySelectorAll<HTMLButtonElement>('.quick-page:not([inert]) button:enabled')
        );
        const i = buttons.indexOf(document.activeElement as HTMLButtonElement);
        const next =
          e.key === 'Home'
            ? 0
            : e.key === 'End'
              ? buttons.length - 1
              : (i + (e.key === 'ArrowUp' ? -1 : 1) + buttons.length) % buttons.length;
        buttons[next]?.focus();
      }}
    >
      <div className="quick-panes">
        <div className="quick-page" inert={nodes}>
          <div className="quick-summary">
            <div>
              <i className={running ? 'online' : ''} />
              <b>{running ? '已连接' : '未连接'}</b>
              <small>{s.features.tunEnabled ? 'TUN' : ''}</small>
            </div>
            {hasNodes && (
              <div>
                <NodeNameWithFlag name={s.currentNode} size="md" />
                <small>{delay ? delay + ' ms' : ''}</small>
              </div>
            )}
          </div>
          <hr />
          <button
            className={running ? 'quick-stop' : ''}
            onClick={() => void run(() => (running ? api.stop() : api.start()))}
          >
            <Icon name="power" />
            {running ? '停止代理' : '启动代理'}
          </button>
          {hasNodes && (
            <button
              ref={trigger}
              aria-controls="quick-nodes"
              aria-expanded={nodes}
              onClick={openNodes}
              onKeyDown={(e) => {
                if (e.key === 'ArrowRight') openNodes();
              }}
            >
              <Icon name="nodes" />
              切换节点
              <span className="quick-spacer" />
              <Icon name="next" />
            </button>
          )}
          {running && <ModeTrack mode={s.mode} commit={(mode) => void run(() => api.setMode(mode))} />}
          <hr />
          <button
            onClick={() => {
              home();
              close();
            }}
          >
            <Icon name="window" />
            打开界面
          </button>
          <button onClick={hide}>
            <Icon name="hide" />
            隐藏桌宠
          </button>
        </div>
        <div id="quick-nodes" className="quick-page quick-list" inert={!nodes}>
          <button className="quick-back" ref={back} onClick={() => drill(false)}>
            <Icon name="back" />
            切换节点<small>返回</small>
          </button>
          <hr />
          <div className="quick-scroll" ref={list}>
            <button onClick={() => void run(() => api.selectBestAutoNode(), true)}>
              <Icon name="auto" />
              自动节点{s.strategy === 'auto' && <Icon name="check" />}
            </button>
            <button disabled={busy} onClick={() => void run(() => api.testAllNodes(undefined, () => {}))}>
              <Icon name="test" />
              {busy ? '测速中…' : '全部测速'}
            </button>
            <hr />
            {sorted.map((n) => (
              <button
                key={n.name}
                className="quick-node"
                aria-pressed={s.strategy === 'manual' && s.currentNode === n.name}
                onClick={() => void run(() => api.selectNode(n.name), true)}
              >
                <NodeNameWithFlag name={n.name} size="md" showFallback />
                {n.delay === fastest && <small>最快</small>}
                <small>{n.delay ? n.delay + ' ms' : '—'}</small>
                <span className="quick-check">
                  {s.strategy === 'manual' && s.currentNode === n.name && <Icon name="check" />}
                </span>
              </button>
            ))}
          </div>
        </div>
      </div>
      {error && (
        <div className="quick-error" role="alert" onClick={() => setError('')}>
          {error}
        </div>
      )}
    </div>
  );
}
function Trial({ api, initial }: { api: YouYuApi; initial: AppSnapshot }) {
  const [snapshot, setSnapshot] = useState(initial);
  const [dark, setDark] = useState(document.documentElement.dataset.theme === 'dark');
  const [hidden, setHidden] = useState(false);
  const [at, setPoint] = useState<Point>();
  const menuOpen = useRef(false);
  const pet = useRef<ReturnType<typeof mountPet> | undefined>(undefined);
  const close = useCallback(() => {
    menuOpen.current = false;
    setPoint(undefined);
  }, []);
  const open = useCallback((point: Point) => {
    menuOpen.current = true;
    setPoint(point);
  }, []);
  const hide = useCallback(() => {
    close();
    setHidden(true);
  }, [close]);
  const home = useCallback(() => window.__youyuDemoNavigate?.('advanced', 'home'), []);
  useEffect(() => api.onSnapshotUpdated(setSnapshot), [api]);
  useLayoutEffect(() => {
    const layout = () =>
      document.documentElement.style.setProperty(
        '--trial-scale',
        String(Math.min(1, (innerWidth - 28) / 900, Math.max(0.3, (innerHeight - 130) / 600)))
      );
    layout();
    window.addEventListener('resize', layout);
    return () => window.removeEventListener('resize', layout);
  }, []);
  useEffect(() => {
    if (hidden) return;
    const host = document.createElement('div');
    host.id = 'trial-pet';
    document.body.append(host);
    const mounted = mountPet(host, {
      origin: {
        x: Math.min(innerWidth - 94, innerWidth / 2 + 545),
        y: Math.min(innerHeight - 97, innerHeight / 2 + 208)
      },
      running: initial.status === 'running',
      onReturn: hide,
      quick: { open, active: () => menuOpen.current, home }
    });
    pet.current = mounted;
    return () => {
      pet.current = undefined;
      mounted();
    };
  }, [hidden, hide, home, open, initial.status]);
  useEffect(() => {
    pet.current?.setRunning(snapshot.status === 'running');
  }, [snapshot.status, hidden]);
  useEffect(() => {
    const link = () => {
      const key = location.hash.slice(1);
      window.__youyuDemoNavigate?.('advanced', key === 'traffic' || key === 'connections' ? key : 'home');
    };
    window.addEventListener('hashchange', link);
    return () => window.removeEventListener('hashchange', link);
  }, []);
  return (
    <>
      <div className="trial-header">
        <strong>
          YouYu <span>桌面体验</span>
        </strong>
        <nav>
          <button onClick={home}>首页</button>
          <button onClick={() => window.__youyuDemoNavigate?.('advanced', 'traffic')}>流量</button>
          <button onClick={() => window.__youyuDemoNavigate?.('advanced', 'connections')}>连接</button>
          <button
            data-quick=""
            aria-expanded={!!at}
            onClick={() => {
              if (at) {
                close();
                return;
              }
              if (pet.current) return pet.current.showMenu();
              if (hidden) setHidden(false);
              open({
                x: Math.min(innerWidth - 8, innerWidth / 2 + 510),
                y: Math.min(innerHeight - 8, innerHeight / 2 + 225)
              });
            }}
          >
            桌宠菜单
          </button>
          <button
            onClick={() => {
              applyTheme(dark ? 'light' : 'dark');
              setDark(!dark);
              document.dispatchEvent(new Event('youyu:theme-change'));
            }}
          >
            {dark ? '浅色外观' : '深色外观'}
          </button>
        </nav>
      </div>
      <p className="trial-help">右键点小鱿鱼换节点，拖动滑块切换模式。这里用的是示例数据，不会更改你的网络。</p>
      {at && <QuickMenu key={at.x + ':' + at.y} s={snapshot} at={at} api={api} close={close} hide={hide} home={home} />}
    </>
  );
}

export async function mountTrial(api: YouYuApi) {
  const holder = document.createElement('div');
  holder.className = 'trial-tools';
  document.body.append(holder);
  const initial = await api.getSnapshot();
  createRoot(holder).render(<Trial api={api} initial={initial} />);
}
