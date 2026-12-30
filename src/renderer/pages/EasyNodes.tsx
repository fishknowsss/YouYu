import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { AppSnapshot, ProxyNode } from '../../shared/ipc';
import { getDelayButtonState, historyTime } from '../components/NodeList';
import { NodeNameWithFlag } from '../components/FlagIcon';
import { isStrategyGroupNode, sortNodes } from '../desktop/NodeControls';
import { useScrollRef } from '../desktop/scrollbar';
import type { EasyActions } from './Home';

const pitch = 35;
const visible = 7;
const overscan = 5;

type Props = {
  snapshot: AppSnapshot;
  actions: EasyActions;
  busy: boolean;
  close: () => void;
};

function delayLabel(node: ProxyNode, batch: boolean, offline: boolean) {
  const state = getDelayButtonState(node, batch);
  if (!offline) return state;
  const stamp = historyTime(node.delayCheckedAt);
  const title = state.reading ? ['历史延迟', state.reading, stamp].filter(Boolean).join(' ') : '连接后可测速';
  return { ...state, title, ariaLabel: node.name + '，' + title };
}

export function EasyNodes({ snapshot, actions, busy, close }: Props) {
  const [filter, setFilter] = useState('');
  const search = useRef<HTMLInputElement>(null);
  const viewport = useRef<HTMLDivElement>(null);
  const listRef = useScrollRef(viewport);
  const opened = useRef(0);
  const alive = useRef(false);
  const { testingAllNodes: batch, switchingNode, cancelRefresh } = actions;
  const offline = snapshot.status !== 'running';
  const auto = snapshot.strategy === 'auto';
  const unavailable = snapshot.nodeListUnavailable;
  const query = filter.trim().toLowerCase();
  const baseline = batch ? batch.baseline : snapshot.nodes;
  const nodes = useMemo(
    () =>
      sortNodes(
        baseline.filter((n) => !isStrategyGroupNode(n) && n.name.toLowerCase().includes(query)),
        'default'
      ),
    [baseline, query]
  );
  const showAuto = Boolean(baseline.length) && (!query || '自动节点'.includes(query));
  const count = nodes.length + Number(showAuto);
  const [first, setFirst] = useState(0);
  const start = Math.max(0, Math.min(first, count - visible) - overscan);
  const end = Math.min(count, start + visible + 2 * overscan);
  const live = useMemo(() => (batch ? new Map(snapshot.nodes.map((n) => [n.name, n])) : null), [batch, snapshot.nodes]);
  const locked = busy || !!switchingNode || !!unavailable;
  const single = !batch && snapshot.nodes.some((n) => n.testState === 'testing');
  const completed = batch
    ? snapshot.nodes.filter((n) => batch.targets.has(n.name) && (n.testState === 'tested' || n.testState === 'failed'))
        .length
    : 0;
  const focusIndex = useRef<number | null>(null);
  const [initialIndex] = useState(() => (auto ? 0 : nodes.findIndex((n) => n.active) + Number(showAuto)));

  useLayoutEffect(() => {
    opened.current = performance.now();
    alive.current = true;
    search.current?.focus({ preventScroll: true });
    return () => {
      alive.current = false;
    };
  }, []);
  useLayoutEffect(() => {
    const el = viewport.current;
    if (!el) return;
    el.scrollTop = query ? 0 : Math.max(0, initialIndex - 4) * pitch;
    setFirst(Math.floor(el.scrollTop / pitch));
  }, [query, initialIndex]);
  useLayoutEffect(() => {
    if (focusIndex.current === null) return;
    const target = viewport.current?.querySelector<HTMLButtonElement>('[data-choice="' + focusIndex.current + '"]');
    if (target) {
      target.focus({ preventScroll: true });
      focusIndex.current = null;
    }
  });
  async function choose(n?: ProxyNode) {
    if (locked || (!n && (batch || single))) return;
    if (n && n.active && !auto) {
      close();
      return;
    }
    const success = n ? await actions.selectNode(n.name) : await actions.selectStrategy('auto');
    if (success && alive.current) close();
  }
  function onKey(e: React.KeyboardEvent<HTMLDivElement>) {
    if (e.nativeEvent.isComposing) return;
    if (e.key === 'Escape' && filter) {
      e.stopPropagation();
      e.preventDefault();
      setFilter('');
      search.current?.focus();
      return;
    }
    const el = viewport.current;
    if (!el || !count) return;
    const source = e.target as HTMLElement;
    if (source === search.current && query && e.key === 'Enter') {
      e.preventDefault();
      void choose(showAuto ? undefined : nodes[0]);
      return;
    }
    const row = source.closest<HTMLElement>('[data-idx]');
    if (row && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
      e.preventDefault();
      row
        .querySelector<HTMLButtonElement>(e.key === 'ArrowLeft' ? '.easy-choose' : '.easy-delay')
        ?.focus({ preventScroll: true });
      return;
    }
    if (!['ArrowDown', 'ArrowUp'].includes(e.key)) return;
    e.preventDefault();
    const index = row
      ? Number(row.dataset.idx) + (e.key === 'ArrowDown' ? 1 : -1)
      : e.key === 'ArrowDown'
        ? 0
        : count - 1;
    if (index < 0) {
      search.current?.focus();
      return;
    }
    const i = Math.min(count - 1, index);
    el.scrollTop = Math.max((i + 1 - visible) * pitch, Math.min(el.scrollTop, i * pitch));
    const btn = el.querySelector<HTMLButtonElement>('[data-choice="' + i + '"]');
    if (btn) btn.focus({ preventScroll: true });
    else focusIndex.current = i;
    setFirst(Math.floor(el.scrollTop / pitch));
  }
  return (
    <div
      className="easy-picker"
      role="region"
      aria-label="选择节点"
      onKeyDown={onKey}
      onClickCapture={(e) => {
        // A second click on the expanding capsule must never switch a different route.
        if (e.detail > 0 && performance.now() - opened.current < 310) {
          const r = e.currentTarget.getBoundingClientRect();
          if (Math.abs(e.clientY - (r.bottom - 89)) < 22) {
            e.stopPropagation();
            close();
          }
        }
      }}
    >
      <div className="easy-tools">
        <label>
          <svg
            width="16"
            height="16"
            viewBox="0 0 16 16"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.4"
            aria-hidden="true"
          >
            <circle cx="7" cy="7" r="4.5" />
            <path d="m10.5 10.5 3 3" strokeLinecap="round" />
          </svg>
          <input
            ref={search}
            className="node-filter"
            type="search"
            aria-label="搜索节点"
            placeholder="搜索节点"
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            spellCheck={false}
            autoComplete="off"
          />
        </label>
        {offline ? (
          <span>历史延迟</span>
        ) : (
          <button
            type="button"
            className="easy-batch wide-button"
            disabled={!batch && (locked || single || !nodes.length)}
            aria-label={batch ? '停止测速' : (query ? '筛选测速' : '全部测速') + '，' + nodes.length + ' 个节点'}
            onClick={() =>
              batch ? actions.cancelNodeTests() : actions.testAllNodes(query ? nodes.map((n) => n.name) : undefined)
            }
          >
            {batch ? '停止 ' + completed + '/' + batch.targets.size : '测速 ' + nodes.length}
          </button>
        )}
        <button className="easy-fold" aria-label="收起节点" onClick={close}>
          <svg
            width="18"
            height="18"
            viewBox="0 0 24 24"
            stroke="currentColor"
            strokeWidth="2"
            strokeLinecap="round"
            strokeLinejoin="round"
            fill="none"
            aria-hidden="true"
          >
            <path d="m7 5 5 5 5-5M7 19l5-5 5 5" />
          </svg>
        </button>
      </div>
      <div
        className="easy-choices"
        ref={listRef}
        onScroll={(e) => setFirst(Math.floor(e.currentTarget.scrollTop / pitch))}
      >
        {unavailable || !count ? (
          <div className="easy-empty">
            {unavailable
              ? '暂时无法读取节点'
              : query
                ? '没有匹配的节点'
                : offline
                  ? '连接后可加载节点'
                  : '请先更新订阅'}
            {(!query || unavailable) && (
              <button
                className="secondary-button"
                disabled={busy && !cancelRefresh}
                onClick={cancelRefresh ?? (() => actions.updateSubscription())}
              >
                {cancelRefresh ? '取消更新' : '更新订阅'}
              </button>
            )}
          </div>
        ) : (
          <div style={{ height: count * pitch, paddingTop: start * pitch }}>
            {Array.from({ length: end - start }, (_, offset) => {
              const i = start + offset;
              const original = nodes[i - Number(showAuto)];
              const n = original && (live?.get(original.name) ?? original);
              const selected = n ? n.active && !auto : auto;
              const delay = n && delayLabel(n, !!batch, offline);
              const switching = n && switchingNode === n.name;
              return (
                <div
                  className={'easy-choice' + (selected ? ' is-current' : '')}
                  data-idx={i}
                  key={n ? 'route:' + n.name : 'auto'}
                >
                  <button
                    className="easy-choose"
                    data-choice={i}
                    aria-pressed={!!selected}
                    aria-disabled={locked || (!n && (!!batch || single))}
                    onClick={() => void choose(n)}
                  >
                    {n ? (
                      <NodeNameWithFlag name={n.name} showFallback />
                    ) : (
                      <>
                        <svg
                          width="16"
                          height="16"
                          viewBox="0 0 24 24"
                          stroke="currentColor"
                          strokeWidth="2"
                          strokeLinecap="round"
                          strokeLinejoin="round"
                          fill="none"
                          aria-hidden="true"
                        >
                          <path d="M4 7h2c5 0 7 10 12 10h2m-3-3 3 3-3 3M4 17h2c2 0 3-1.5 4-3M14 9c1-1 2-2 4-2h2m-3-3 3 3-3 3" />
                        </svg>
                        自动节点
                      </>
                    )}
                    {n?.favorite && (
                      <svg
                        className="easy-star"
                        aria-label="已收藏"
                        width="13"
                        height="13"
                        viewBox="0 0 24 24"
                        fill="currentColor"
                      >
                        <path d="m12 2.5 3 6.1 6.8 1-4.9 4.7 1.2 6.7-6.1-3.2L5.9 21l1.2-6.7-4.9-4.7 6.8-1Z" />
                      </svg>
                    )}
                    {switching ? (
                      <small>切换中</small>
                    ) : (
                      selected && (
                        <small>
                          <svg
                            width="14"
                            height="14"
                            viewBox="0 0 24 24"
                            stroke="currentColor"
                            strokeWidth="2.4"
                            fill="none"
                            aria-hidden="true"
                          >
                            <path d="m4 12 5 5L20 6" />
                          </svg>
                          {offline || snapshot.mode === 'direct' ? '预选' : '当前'}
                        </small>
                      )
                    )}
                  </button>
                  {n && delay && (
                    <button
                      className={'easy-delay node-metric-btn ' + delay.tone}
                      disabled={offline || !!batch || (!delay.testing && locked)}
                      aria-label={delay.ariaLabel}
                      title={delay.title}
                      aria-busy={delay.testing || undefined}
                      onClick={() => actions.testNode(n.name)}
                    >
                      {!offline && !delay.testing && (
                        <svg
                          aria-hidden="true"
                          width="13"
                          height="13"
                          viewBox="0 0 24 24"
                          fill="none"
                          stroke="currentColor"
                          strokeLinecap="round"
                          strokeLinejoin="round"
                          strokeWidth="2"
                        >
                          <path d="M3 8h17l-4-4m5 12H4l4 4" />
                        </svg>
                      )}
                      {delay.reading || (offline ? '未测' : '延迟')}
                    </button>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
