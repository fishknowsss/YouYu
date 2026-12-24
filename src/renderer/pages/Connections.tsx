import { useDeferredValue, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type {
  ActiveConnection,
  AppSnapshot,
  UserRule,
  UserRuleAction,
  UserRuleInput,
  UserRuleType
} from '../../shared/ipc';
import { getActionErrorMessage } from '../appActions';
import { NodeNameWithFlag } from '../components/FlagIcon';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { formatBytes } from '../desktop/updatePresentation';

export type ConnectionFilter = 'all' | 'proxy' | 'direct';
export type ConnectionsSubTab = 'active' | 'rules';

type ConnectionsProps = {
  snapshot: AppSnapshot;
  onAddUserRule?: (input: UserRuleInput) => Promise<boolean>;
  onRemoveUserRule?: (id: string) => Promise<boolean>;
};

const subTabOptions: ReadonlyArray<{ key: ConnectionsSubTab; label: string }> = [
  { key: 'active', label: '活动连接' },
  { key: 'rules', label: '自定义规则' }
];

const ruleTypeOptions: ReadonlyArray<{ value: UserRuleType; label: string; placeholder: string }> = [
  { value: 'DOMAIN-SUFFIX', label: '域名后缀', placeholder: '例如 example.com' },
  { value: 'DOMAIN', label: '精确域名', placeholder: '例如 api.example.com' },
  { value: 'PROCESS-NAME', label: '进程名', placeholder: '例如 Chrome 或 Steam.exe' }
];

const quickRuleActions: ReadonlyArray<{ action: UserRuleAction; label: string }> = [
  { action: 'DIRECT', label: '直连' },
  { action: 'PROXY', label: '代理' },
  { action: 'REJECT', label: '拦截' }
];

function ConnectionActionIcon({ kind }: { kind: UserRuleAction | 'CLOSE' }) {
  return (
    <svg
      className="conn-action-icon"
      viewBox="0 0 16 16"
      width="14"
      height="14"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.6"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      {kind === 'DIRECT' && (
        <>
          <path d="M2.5 8h10.5" />
          <path d="M9.2 4.3 13 8l-3.8 3.7" />
        </>
      )}
      {kind === 'PROXY' && (
        <>
          <path d="M8 1.8 13.5 4v3.8c0 3.3-2.3 5.7-5.5 6.5-3.2-.8-5.5-3.2-5.5-6.5V4L8 1.8Z" />
          <path d="M5.6 8h4.6" />
          <path d="M8.4 6.1 10.3 8 8.4 9.9" />
        </>
      )}
      {kind === 'REJECT' && (
        <>
          <circle cx="8" cy="8" r="5.5" />
          <path d="M4.2 4.2 11.8 11.8" />
        </>
      )}
      {kind === 'CLOSE' && <path d="M4.2 4.2 11.8 11.8M11.8 4.2 4.2 11.8" />}
    </svg>
  );
}

type ConnectionRate = {
  uploadPerSecond: number;
  downloadPerSecond: number;
};

type PollBaseline = {
  at: number;
  uploadTotal: number;
  downloadTotal: number;
  byId: Map<string, { upload: number; download: number }>;
};

const POLL_INTERVAL_MS = 1200;
export const CONNECTIONS_WINDOW_THRESHOLD = 60;
const CONNECTION_ROW_HEIGHT = 44;
const CONNECTIONS_OVERSCAN = 8;
const DEFAULT_CONNECTIONS_VIEWPORT_HEIGHT = 440;

const filterOptions: ReadonlyArray<{ key: ConnectionFilter; label: string }> = [
  { key: 'all', label: '全部' },
  { key: 'proxy', label: '代理' },
  { key: 'direct', label: '直连' }
];

const groupLikeNames = new Set([
  '自动节点',
  '自动选择',
  '节点选择',
  '故障转移',
  '负载均衡',
  'AI',
  '开发平台',
  'Telegram',
  'Discord',
  '国际媒体',
  'PROXY',
  'GLOBAL',
  'FINAL'
]);

function isIpLiteral(value: string): boolean {
  if (/^\d{1,3}(?:\.\d{1,3}){3}$/.test(value)) return true;
  return value.includes(':');
}

function isValidRuleDomain(host: string): boolean {
  if (!host || host.length > 253 || host.startsWith('.') || host.endsWith('.') || isIpLiteral(host)) {
    return false;
  }
  const labels = host.split('.');
  for (const label of labels) {
    if (!label || label.length > 63 || label.startsWith('-') || label.endsWith('-')) return false;
    if (!/^[a-z0-9_-]+$/.test(label)) return false;
  }
  return true;
}

export function formatUserRuleType(type: UserRuleType): string {
  if (type === 'DOMAIN') return '精确域名';
  if (type === 'PROCESS-NAME') return '进程名';
  return '域名后缀';
}

function hasControlChar(value: string): boolean {
  for (let i = 0; i < value.length; i += 1) {
    const code = value.charCodeAt(i);
    if (code <= 0x1f || code === 0x7f) return true;
  }
  return false;
}

export function validateUserRuleInput(
  input: UserRuleInput
): { ok: true; input: UserRuleInput } | { ok: false; error: string } {
  const trimmed = input.value.trim();
  if (!trimmed) {
    return { ok: false, error: input.type === 'PROCESS-NAME' ? '请输入进程名' : '请输入域名' };
  }
  if (trimmed.length > 256 || hasControlChar(trimmed)) {
    return { ok: false, error: '规则匹配内容无效' };
  }
  if (/[,;]/.test(trimmed)) {
    return { ok: false, error: '规则匹配内容不能包含逗号或分号' };
  }
  if (input.type === 'PROCESS-NAME') {
    if (/[/\\:]/.test(trimmed)) {
      return { ok: false, error: '进程名不能包含路径分隔符' };
    }
    return { ok: true, input: { type: input.type, value: trimmed, action: input.action } };
  }
  if (/\s/.test(trimmed)) {
    return { ok: false, error: '域名不能包含空格' };
  }
  let normalized = trimmed.toLowerCase();
  if (input.type === 'DOMAIN-SUFFIX') {
    normalized = normalized.replace(/^\*\./, '').replace(/^\.+/, '');
  }
  normalized = normalized.replace(/\.+$/, '');
  if (!isValidRuleDomain(normalized)) {
    return { ok: false, error: isIpLiteral(normalized) ? '请输入有效的域名（不支持 IP 地址）' : '请输入有效的域名' };
  }
  return { ok: true, input: { type: input.type, value: normalized, action: input.action } };
}

export function deriveRuleInputForConnection(
  conn: Pick<ActiveConnection, 'host' | 'destinationIP' | 'process'>,
  action: UserRuleAction
): UserRuleInput | null {
  const rawHost = conn.host?.trim().replace(/\.+$/, '');
  if (rawHost && !isIpLiteral(rawHost)) {
    const lower = rawHost.toLowerCase();
    const parts = lower.split('.');
    const value = parts.length >= 3 && parts[0] === 'www' ? parts.slice(1).join('.') : lower;
    return { type: 'DOMAIN-SUFFIX', value, action };
  }
  const processName = conn.process?.trim();
  if (processName && !/^mihomo(?:\.exe)?$/i.test(processName)) {
    return { type: 'PROCESS-NAME', value: processName, action };
  }
  return null;
}

export function formatUserRuleAction(action: UserRuleAction): string {
  if (action === 'DIRECT') return '直连';
  if (action === 'REJECT') return '拦截';
  return '代理';
}

function findMatchingUserRule(
  rules: UserRule[],
  target: Pick<UserRuleInput, 'type' | 'value'> | null
): UserRule | undefined {
  if (!target) return undefined;
  const normalized = target.type === 'PROCESS-NAME' ? target.value : target.value.toLowerCase();
  return rules.find(
    (rule) =>
      rule.type === target.type &&
      (rule.type === 'PROCESS-NAME' ? rule.value === normalized : rule.value.toLowerCase() === normalized)
  );
}

export function isDirectConnection(conn: Pick<ActiveConnection, 'chains' | 'rule'>): boolean {
  if (!conn.chains || conn.chains.length === 0) {
    return conn.rule.trim().toUpperCase() === 'DIRECT';
  }
  return conn.chains.some((item) => /^(DIRECT|直连)$/i.test(item.trim()));
}

export function resolveConnectionExit(chains: string[]): { exit: string; fullChain: string } {
  const clean = (chains ?? []).map((item) => item.trim()).filter(Boolean);
  if (clean.length === 0) return { exit: 'DIRECT', fullChain: 'DIRECT' };
  if (clean.length === 1) return { exit: clean[0], fullChain: clean[0] };
  const firstIsGroup = groupLikeNames.has(clean[0]);
  const lastIsGroup = groupLikeNames.has(clean[clean.length - 1]);
  if (firstIsGroup && !lastIsGroup) {
    return { exit: clean[clean.length - 1], fullChain: clean.join(' → ') };
  }
  return { exit: clean[0], fullChain: clean.slice().reverse().join(' → ') };
}

export function formatConnectionTarget(
  conn: Pick<ActiveConnection, 'host' | 'destinationIP' | 'destinationPort'>
): string {
  const host = conn.host.trim() || conn.destinationIP?.trim() || '未知目标';
  return conn.destinationPort ? `${host}:${conn.destinationPort}` : host;
}

export function formatConnectionRule(conn: Pick<ActiveConnection, 'rule' | 'rulePayload'>): string {
  const rule = conn.rule.trim();
  const payload = conn.rulePayload?.trim();
  if (!rule) return '—';
  return payload ? `${rule} · ${payload}` : rule;
}

export function formatConnectionDuration(start: string, nowMs: number): string {
  const startedAt = Date.parse(start);
  if (!Number.isFinite(startedAt)) return '—';
  const elapsedSec = Math.max(0, Math.floor((nowMs - startedAt) / 1000));
  if (elapsedSec < 60) return `${elapsedSec}s`;
  const minutes = Math.floor(elapsedSec / 60);
  const seconds = elapsedSec % 60;
  if (minutes < 60) return `${minutes}m ${String(seconds).padStart(2, '0')}s`;
  const hours = Math.floor(minutes / 60);
  const remMinutes = minutes % 60;
  return `${hours}h ${String(remMinutes).padStart(2, '0')}m`;
}

export function filterConnections(
  connections: ActiveConnection[],
  filter: ConnectionFilter,
  query: string
): ActiveConnection[] {
  const q = query.trim().toLocaleLowerCase();
  return connections.filter((conn) => {
    const direct = isDirectConnection(conn);
    if (filter === 'direct' && !direct) return false;
    if (filter === 'proxy' && direct) return false;
    if (!q) return true;
    const haystack = [
      conn.host,
      conn.destinationIP ?? '',
      conn.destinationPort,
      conn.process ?? '',
      conn.rule,
      conn.rulePayload ?? '',
      ...(conn.chains ?? [])
    ]
      .join(' ')
      .toLocaleLowerCase();
    return haystack.includes(q);
  });
}

function formatCompactRate(bytesPerSecond: number): string {
  if (!Number.isFinite(bytesPerSecond) || bytesPerSecond < 1) return '0B/s';
  return `${formatBytes(Math.round(bytesPerSecond))}/s`;
}

export function Connections({ snapshot, onAddUserRule, onRemoveUserRule }: ConnectionsProps) {
  const running = snapshot.status === 'running';
  const tabIdPrefix = useId();
  const ruleErrorId = useId();
  const [activeSubTab, setActiveSubTab] = useState<ConnectionsSubTab>('active');
  const [connections, setConnections] = useState<ActiveConnection[]>([]);
  const [totalRate, setTotalRate] = useState<ConnectionRate>({ uploadPerSecond: 0, downloadPerSecond: 0 });
  const [rowRates, setRowRates] = useState<Record<string, ConnectionRate>>({});
  const [nowMs, setNowMs] = useState(() => Date.now());
  const [search, setSearch] = useState('');
  const [ruleSearch, setRuleSearch] = useState('');
  const [filter, setFilter] = useState<ConnectionFilter>('all');
  const [closingAll, setClosingAll] = useState(false);
  const [closingIds, setClosingIds] = useState<Set<string>>(() => new Set());
  const [ruleBusyKeys, setRuleBusyKeys] = useState<Set<string>>(() => new Set());
  const [removingRuleIds, setRemovingRuleIds] = useState<Set<string>>(() => new Set());
  const [localRules, setLocalRules] = useState<UserRule[] | null>(null);
  const [ruleType, setRuleType] = useState<UserRuleType>('DOMAIN-SUFFIX');
  const [ruleValue, setRuleValue] = useState('');
  const [ruleAction, setRuleAction] = useState<UserRuleAction>('DIRECT');
  const [ruleSubmitting, setRuleSubmitting] = useState(false);
  const [ruleFormError, setRuleFormError] = useState('');
  const [statusMessage, setStatusMessage] = useState('');
  const [statusTone, setStatusTone] = useState<'info' | 'error'>('error');
  const [focusedId, setFocusedId] = useState<string>();
  const [windowRange, setWindowRange] = useState(() => ({
    start: 0,
    end: Math.ceil(DEFAULT_CONNECTIONS_VIEWPORT_HEIGHT / CONNECTION_ROW_HEIGHT) + 2 * CONNECTIONS_OVERSCAN
  }));
  const deferredQuery = useDeferredValue(search);
  const deferredRuleQuery = useDeferredValue(ruleSearch);
  const baselineRef = useRef<PollBaseline | undefined>(undefined);
  const mutationEpochRef = useRef(0);
  const closingIdsRef = useRef<Set<string>>(new Set());
  const closingAllRef = useRef(false);
  const statusToneRef = useRef<'info' | 'error'>('error');
  const statusTimerRef = useRef<number | undefined>(undefined);
  const tableWrapRef = useRef<HTMLDivElement>(null);
  const ruleInputRef = useRef<HTMLInputElement>(null);

  const userRules = useMemo(() => localRules ?? snapshot.userRules ?? [], [localRules, snapshot.userRules]);
  const activeTabIndex = activeSubTab === 'rules' ? 1 : 0;

  useEffect(() => {
    setLocalRules(null);
  }, [snapshot.userRules]);

  useEffect(() => () => window.clearTimeout(statusTimerRef.current), []);

  function flashStatus(text: string, tone: 'info' | 'error') {
    window.clearTimeout(statusTimerRef.current);
    statusToneRef.current = tone;
    setStatusTone(tone);
    setStatusMessage(text);
    if (tone === 'info' && text) {
      statusTimerRef.current = window.setTimeout(() => setStatusMessage(''), 2600);
    }
  }

  useEffect(() => {
    if (!running) {
      mutationEpochRef.current += 1;
      closingIdsRef.current.clear();
      closingAllRef.current = false;
      baselineRef.current = undefined;
      setConnections([]);
      setRowRates({});
      setTotalRate({ uploadPerSecond: 0, downloadPerSecond: 0 });
      setStatusMessage('');
      return;
    }
    if (activeSubTab !== 'active') {
      return;
    }

    let active = true;
    let timer: number | undefined;
    let inFlight = false;

    const clearTimer = () => {
      if (timer !== undefined) {
        window.clearTimeout(timer);
        timer = undefined;
      }
    };

    const scheduleNext = () => {
      clearTimer();
      if (!active || document.hidden) return;
      timer = window.setTimeout(() => {
        timer = undefined;
        void pollOnce();
      }, POLL_INTERVAL_MS);
    };

    const pollOnce = async () => {
      if (!active || document.hidden || inFlight) return;
      if (closingAllRef.current) {
        scheduleNext();
        return;
      }
      const api = window.youyu;
      if (!api?.getConnections) return;
      const pollEpoch = mutationEpochRef.current;
      inFlight = true;
      try {
        const result = await api.getConnections();
        if (!active || document.hidden || pollEpoch !== mutationEpochRef.current || closingAllRef.current) return;
        const sampledAt = Date.now();
        const rawList = Array.isArray(result?.connections) ? result.connections : [];
        const list = closingIdsRef.current.size
          ? rawList.filter((item) => !closingIdsRef.current.has(item.id))
          : rawList;
        const prev = baselineRef.current;
        const nextRowRates: Record<string, ConnectionRate> = {};
        let nextUpRate = 0;
        let nextDownRate = 0;

        if (prev) {
          const dtSec = (sampledAt - prev.at) / 1000;
          if (dtSec >= 0.2 && dtSec <= 15) {
            let sumUp = 0;
            let sumDown = 0;
            for (const conn of list) {
              const prior = prev.byId.get(conn.id);
              if (prior) {
                const up = Math.max(0, (conn.upload - prior.upload) / dtSec);
                const down = Math.max(0, (conn.download - prior.download) / dtSec);
                nextRowRates[conn.id] = { uploadPerSecond: up, downloadPerSecond: down };
                sumUp += up;
                sumDown += down;
              }
            }
            const totalUpDelta = result.uploadTotal - prev.uploadTotal;
            const totalDownDelta = result.downloadTotal - prev.downloadTotal;
            nextUpRate = totalUpDelta >= 0 ? Math.max(sumUp, totalUpDelta / dtSec) : sumUp;
            nextDownRate = totalDownDelta >= 0 ? Math.max(sumDown, totalDownDelta / dtSec) : sumDown;
          }
        }

        const nextById = new Map<string, { upload: number; download: number }>();
        for (const conn of list) {
          nextById.set(conn.id, { upload: conn.upload, download: conn.download });
        }
        baselineRef.current = {
          at: sampledAt,
          uploadTotal: result.uploadTotal ?? 0,
          downloadTotal: result.downloadTotal ?? 0,
          byId: nextById
        };
        setNowMs(sampledAt);
        setConnections(list);
        setRowRates(nextRowRates);
        setTotalRate({ uploadPerSecond: nextUpRate, downloadPerSecond: nextDownRate });
        if (statusToneRef.current === 'error') setStatusMessage('');
      } catch (error) {
        if (!active || pollEpoch !== mutationEpochRef.current) return;
        flashStatus(getActionErrorMessage(error), 'error');
      } finally {
        inFlight = false;
        if (active && !document.hidden) scheduleNext();
      }
    };

    const handleVisibility = () => {
      if (document.hidden) {
        clearTimer();
      } else {
        void pollOnce();
      }
    };

    document.addEventListener('visibilitychange', handleVisibility);
    if (!document.hidden) void pollOnce();

    return () => {
      active = false;
      mutationEpochRef.current += 1;
      clearTimer();
      document.removeEventListener('visibilitychange', handleVisibility);
    };
  }, [running, activeSubTab]);

  const visibleConnections = useMemo(
    () => filterConnections(connections, filter, deferredQuery),
    [connections, filter, deferredQuery]
  );

  const visibleRules = useMemo(() => {
    const q = deferredRuleQuery.trim().toLocaleLowerCase();
    if (!q) return userRules;
    return userRules.filter((rule) =>
      [rule.value, rule.type, formatUserRuleType(rule.type), formatUserRuleAction(rule.action)]
        .join(' ')
        .toLocaleLowerCase()
        .includes(q)
    );
  }, [userRules, deferredRuleQuery]);

  const windowed = visibleConnections.length > CONNECTIONS_WINDOW_THRESHOLD;
  const focusedIndex = useMemo(
    () => (focusedId ? visibleConnections.findIndex((item) => item.id === focusedId) : -1),
    [visibleConnections, focusedId]
  );

  useLayoutEffect(() => {
    if (activeSubTab !== 'active' || !windowed) return;
    const wrap = tableWrapRef.current;
    if (!wrap) return;
    const total = visibleConnections.length;
    const update = () => {
      const viewportHeight = wrap.clientHeight > 0 ? wrap.clientHeight : DEFAULT_CONNECTIONS_VIEWPORT_HEIGHT;
      const start = Math.max(0, Math.floor(wrap.scrollTop / CONNECTION_ROW_HEIGHT) - CONNECTIONS_OVERSCAN);
      const end = Math.min(
        total,
        Math.ceil((wrap.scrollTop + viewportHeight) / CONNECTION_ROW_HEIGHT) + CONNECTIONS_OVERSCAN
      );
      setWindowRange((last) => (last.start === start && last.end === end ? last : { start, end }));
    };
    const observer = typeof ResizeObserver === 'function' ? new ResizeObserver(update) : undefined;
    observer?.observe(wrap);
    wrap.addEventListener('scroll', update, { passive: true });
    update();
    return () => {
      observer?.disconnect();
      wrap.removeEventListener('scroll', update);
    };
  }, [activeSubTab, windowed, visibleConnections.length]);

  function handleSubTabKeyDown(event: React.KeyboardEvent<HTMLDivElement>) {
    const tabButtons = event.currentTarget.querySelectorAll<HTMLButtonElement>('button[role="tab"]');
    if (!tabButtons.length) return;
    const last = tabButtons.length - 1;
    const keyMap: Record<string, number> = {
      ArrowLeft: activeTabIndex === 0 ? last : activeTabIndex - 1,
      ArrowRight: activeTabIndex === last ? 0 : activeTabIndex + 1,
      Home: 0,
      End: last
    };
    const nextIndex = keyMap[event.key];
    if (typeof nextIndex !== 'number') return;
    event.preventDefault();
    tabButtons[nextIndex].focus();
    const target = subTabOptions[nextIndex];
    if (target && target.key !== activeSubTab) setActiveSubTab(target.key);
  }

  function handleRuleActionKeyDown(event: React.KeyboardEvent<HTMLDivElement>) {
    const radios = event.currentTarget.querySelectorAll<HTMLButtonElement>('button[role="radio"]');
    if (!radios.length) return;
    const currentIndex = Math.max(
      0,
      quickRuleActions.findIndex((item) => item.action === ruleAction)
    );
    const last = radios.length - 1;
    const keyMap: Record<string, number> = {
      ArrowLeft: currentIndex === 0 ? last : currentIndex - 1,
      ArrowUp: currentIndex === 0 ? last : currentIndex - 1,
      ArrowRight: currentIndex === last ? 0 : currentIndex + 1,
      ArrowDown: currentIndex === last ? 0 : currentIndex + 1,
      Home: 0,
      End: last
    };
    const nextIndex = keyMap[event.key];
    if (typeof nextIndex !== 'number') return;
    event.preventDefault();
    radios[nextIndex].focus();
    const nextAction = quickRuleActions[nextIndex]?.action;
    if (nextAction) setRuleAction(nextAction);
  }

  async function handleCloseOne(id: string) {
    const api = window.youyu;
    if (!api?.closeConnection || closingIdsRef.current.has(id)) return;
    mutationEpochRef.current += 1;
    closingIdsRef.current.add(id);
    setClosingIds((prev) => new Set(prev).add(id));
    setConnections((prev) => prev.filter((item) => item.id !== id));
    baselineRef.current?.byId.delete(id);
    try {
      await api.closeConnection(id);
      mutationEpochRef.current += 1;
    } catch (error) {
      flashStatus(getActionErrorMessage(error), 'error');
    } finally {
      closingIdsRef.current.delete(id);
      setClosingIds((prev) => {
        const next = new Set(prev);
        next.delete(id);
        return next;
      });
    }
  }

  async function handleCloseAll() {
    const api = window.youyu;
    if (!api?.closeConnections || closingAllRef.current || !running) return;
    mutationEpochRef.current += 1;
    closingAllRef.current = true;
    setClosingAll(true);
    setStatusMessage('');
    try {
      await api.closeConnections();
      mutationEpochRef.current += 1;
      closingIdsRef.current.clear();
      setConnections([]);
      setRowRates({});
      setTotalRate({ uploadPerSecond: 0, downloadPerSecond: 0 });
      baselineRef.current = undefined;
    } catch (error) {
      flashStatus(getActionErrorMessage(error), 'error');
    } finally {
      closingAllRef.current = false;
      setClosingAll(false);
    }
  }

  async function handleQuickRule(conn: ActiveConnection, action: UserRuleAction) {
    const input = deriveRuleInputForConnection(conn, action);
    if (!input) return;
    const key = `${conn.id}:${action}`;
    if (ruleBusyKeys.has(key)) return;
    setRuleBusyKeys((prev) => new Set(prev).add(key));
    try {
      if (onAddUserRule) {
        await onAddUserRule(input);
      } else {
        const next = await window.youyu?.addUserRule(input);
        if (next?.userRules) setLocalRules(next.userRules);
      }
      flashStatus(`已设${formatUserRuleAction(action)}：${input.value}`, 'info');
    } catch (error) {
      flashStatus(getActionErrorMessage(error), 'error');
    } finally {
      setRuleBusyKeys((prev) => {
        const next = new Set(prev);
        next.delete(key);
        return next;
      });
    }
  }

  async function handleAddRuleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (ruleSubmitting) return;
    const validated = validateUserRuleInput({ type: ruleType, value: ruleValue, action: ruleAction });
    if (!validated.ok) {
      setRuleFormError(validated.error);
      ruleInputRef.current?.focus();
      return;
    }
    setRuleFormError('');
    setRuleSubmitting(true);
    try {
      const ok = onAddUserRule
        ? await onAddUserRule(validated.input)
        : Boolean(
            await window.youyu?.addUserRule(validated.input).then((next) => {
              if (next?.userRules) setLocalRules(next.userRules);
              return next;
            })
          );
      if (ok) {
        setRuleValue('');
        flashStatus(`已设${formatUserRuleAction(validated.input.action)}：${validated.input.value}`, 'info');
      } else {
        setRuleFormError('保存规则失败，请稍后重试');
      }
    } catch (error) {
      setRuleFormError(getActionErrorMessage(error));
    } finally {
      setRuleSubmitting(false);
    }
  }

  async function handleRemoveRule(rule: UserRule) {
    if (removingRuleIds.has(rule.id)) return;
    setRemovingRuleIds((prev) => new Set(prev).add(rule.id));
    try {
      if (onRemoveUserRule) {
        await onRemoveUserRule(rule.id);
      } else {
        const next = await window.youyu?.removeUserRule(rule.id);
        if (next?.userRules) setLocalRules(next.userRules);
      }
      flashStatus(`已删除规则：${rule.value}`, 'info');
    } catch (error) {
      flashStatus(getActionErrorMessage(error), 'error');
    } finally {
      setRemovingRuleIds((prev) => {
        const next = new Set(prev);
        next.delete(rule.id);
        return next;
      });
    }
  }

  function renderConnectionRow(conn: ActiveConnection, index: number): ReactNode {
    const target = formatConnectionTarget(conn);
    const ruleText = formatConnectionRule(conn);
    const { exit, fullChain } = resolveConnectionExit(conn.chains);
    const direct = isDirectConnection(conn);
    const rate = rowRates[conn.id];
    const hasRate = Boolean(rate && (rate.downloadPerSecond >= 1 || rate.uploadPerSecond >= 1));
    const protocol = (conn.network || conn.type || 'tcp').toUpperCase();
    const rateText = hasRate
      ? `↓${formatCompactRate(rate.downloadPerSecond)} ↑${formatCompactRate(rate.uploadPerSecond)}`
      : '空闲';
    const durationText = formatConnectionDuration(conn.start, nowMs);
    const rulePreview = deriveRuleInputForConnection(conn, 'DIRECT');
    const matchedRule = findMatchingUserRule(userRules, rulePreview);
    return (
      <tr key={conn.id} className="connection-row" data-connection-id={conn.id} aria-rowindex={index + 2}>
        <td className="col-target">
          <div className="conn-target-cell">
            <strong title={target}>{target}</strong>
            {conn.process && (
              <span className="conn-process" title={conn.process}>
                {conn.process}
              </span>
            )}
          </div>
        </td>
        <td className="col-rule">
          <div className="conn-rule-cell" title={ruleText}>
            {conn.rulePayload?.trim() ? (
              <>
                <span className="conn-rule-payload">{conn.rulePayload.trim()}</span>
                <span className="conn-rule-kind">{conn.rule.trim()}</span>
              </>
            ) : (
              <span className="conn-rule-payload">{conn.rule.trim() || '—'}</span>
            )}
          </div>
        </td>
        <td className="col-exit">
          <span className={`conn-exit-pill${direct ? ' is-direct' : ''}`} title={fullChain}>
            <NodeNameWithFlag name={exit} size="sm" />
          </span>
        </td>
        <td className="col-rate">
          <div className="conn-rate-cell" title={`${protocol} · ${rateText}`}>
            <span className="conn-proto">{protocol}</span>
            <span className={`conn-rate-value${hasRate ? ' is-live' : ''}`}>{rateText}</span>
          </div>
        </td>
        <td className="col-traffic">
          <div
            className="conn-traffic-cell"
            title={`下载 ${formatBytes(conn.download)} / 上传 ${formatBytes(conn.upload)}`}
          >
            <span className="conn-traffic-down">↓ {formatBytes(conn.download)}</span>
            <span className="conn-traffic-up">↑ {formatBytes(conn.upload)}</span>
          </div>
        </td>
        <td className="col-duration">
          <span className="conn-duration-text" title={durationText}>
            {durationText}
          </span>
        </td>
        <td className="col-action">
          <div className="conn-row-actions">
            {rulePreview && (
              <div className="conn-rule-actions" role="group" aria-label={`为 ${rulePreview.value} 添加规则`}>
                {quickRuleActions.map(({ action, label }) => {
                  const isActive = matchedRule?.action === action;
                  return (
                    <button
                      key={action}
                      type="button"
                      className={`conn-rule-btn is-${action.toLowerCase()}${isActive ? ' is-active' : ''}`}
                      aria-label={`将 ${rulePreview.value} 设为${label}`}
                      aria-pressed={isActive}
                      title={isActive ? `当前规则：${label}` : `设为${label}`}
                      disabled={ruleBusyKeys.has(`${conn.id}:${action}`)}
                      onClick={() => void handleQuickRule(conn, action)}
                    >
                      <ConnectionActionIcon kind={action} />
                    </button>
                  );
                })}
              </div>
            )}
            <button
              type="button"
              className="conn-close-btn"
              aria-label={`断开 ${target}`}
              title="断开连接"
              disabled={closingIds.has(conn.id)}
              onClick={() => void handleCloseOne(conn.id)}
            >
              <ConnectionActionIcon kind="CLOSE" />
            </button>
          </div>
        </td>
      </tr>
    );
  }

  function renderTableBody(): ReactNode {
    if (!windowed) {
      return visibleConnections.map((conn, index) => renderConnectionRow(conn, index));
    }
    const total = visibleConnections.length;
    const start = Math.min(windowRange.start, Math.max(0, total - 1));
    const end = Math.min(total, Math.max(windowRange.end, start + 1));
    const mounted = new Set<number>();
    for (let i = start; i < end; i += 1) mounted.add(i);
    if (focusedIndex >= 0 && focusedIndex < total) mounted.add(focusedIndex);
    const sorted = [...mounted].sort((a, b) => a - b);

    const nodes: ReactNode[] = [];
    let cursor = 0;
    for (const index of sorted) {
      if (index > cursor) {
        nodes.push(
          <tr key={`spacer-${cursor}`} className="connections-spacer" aria-hidden="true">
            <td colSpan={7} style={{ height: `${(index - cursor) * CONNECTION_ROW_HEIGHT}px` }} />
          </tr>
        );
      }
      nodes.push(renderConnectionRow(visibleConnections[index], index));
      cursor = index + 1;
    }
    if (cursor < total) {
      nodes.push(
        <tr key={`spacer-tail-${cursor}`} className="connections-spacer" aria-hidden="true">
          <td colSpan={7} style={{ height: `${(total - cursor) * CONNECTION_ROW_HEIGHT}px` }} />
        </tr>
      );
    }
    return nodes;
  }

  const hasFilters = Boolean(search.trim()) || filter !== 'all';
  const activeCountCopy = !running
    ? '代理未启动'
    : hasFilters
      ? `显示 ${visibleConnections.length} / ${connections.length} 条 · ↓${formatCompactRate(totalRate.downloadPerSecond)} ↑${formatCompactRate(totalRate.uploadPerSecond)}`
      : `活动 ${connections.length} 条 · ↓${formatCompactRate(totalRate.downloadPerSecond)} ↑${formatCompactRate(totalRate.uploadPerSecond)}`;
  const rulesCountCopy =
    userRules.length > 0
      ? ruleSearch.trim()
        ? `显示 ${visibleRules.length} / ${userRules.length} 条自定义规则`
        : `共 ${userRules.length} 条自定义规则，优先生效`
      : '按域名或进程定向分流，优先级高于默认规则';
  const currentRulePlaceholder =
    ruleTypeOptions.find((option) => option.value === ruleType)?.placeholder ?? '例如 example.com';

  return (
    <section className="workspace connections-workspace" aria-label="连接">
      <WorkspaceHeader
        title="连接"
        description={activeSubTab === 'active' ? activeCountCopy : rulesCountCopy}
        actions={
          activeSubTab === 'active' ? (
            <>
              <input
                type="search"
                className="connections-search"
                aria-label="筛选连接"
                placeholder="域名 / 规则 / 节点 / 进程"
                value={search}
                onChange={(event) => setSearch(event.target.value)}
              />
              <div className="connections-filter-tabs" role="group" aria-label="连接去向筛选">
                {filterOptions.map((item) => (
                  <button
                    key={item.key}
                    type="button"
                    className={filter === item.key ? 'active' : undefined}
                    aria-pressed={filter === item.key}
                    onClick={() => setFilter(item.key)}
                  >
                    {item.label}
                  </button>
                ))}
              </div>
              <button
                type="button"
                className="secondary-button connections-close-all"
                disabled={!running || closingAll || connections.length === 0}
                onClick={() => void handleCloseAll()}
              >
                {closingAll ? '断开中' : '全部断开'}
              </button>
            </>
          ) : userRules.length > 0 ? (
            <input
              type="search"
              className="connections-search"
              aria-label="筛选规则"
              placeholder="搜索域名或进程"
              value={ruleSearch}
              onChange={(event) => setRuleSearch(event.target.value)}
            />
          ) : undefined
        }
      />

      <section className="panel list-panel connections-panel">
        <div className="connections-top-bar">
          <div
            className="connections-subtabs"
            role="tablist"
            aria-label="连接视图"
            style={
              {
                '--tab-count': subTabOptions.length,
                '--tab-index': activeTabIndex
              } as React.CSSProperties
            }
            onKeyDown={handleSubTabKeyDown}
          >
            <span className="connections-subtabs-thumb" aria-hidden="true" />
            {subTabOptions.map((tab) => {
              const selected = activeSubTab === tab.key;
              const badgeCount = tab.key === 'active' ? (running ? connections.length : 0) : userRules.length;
              return (
                <button
                  key={tab.key}
                  id={`${tabIdPrefix}-tab-${tab.key}`}
                  type="button"
                  role="tab"
                  aria-selected={selected}
                  aria-controls={`${tabIdPrefix}-panel-${tab.key}`}
                  tabIndex={selected ? 0 : -1}
                  className="connections-subtab-btn"
                  onClick={() => setActiveSubTab(tab.key)}
                >
                  <span>{tab.label}</span>
                  <span className="connections-subtab-count">{badgeCount}</span>
                </button>
              );
            })}
          </div>
          {statusMessage && (
            <span
              className={`connections-top-status${statusTone === 'error' ? ' is-error' : ''}`}
              role="status"
              aria-live="polite"
              aria-atomic="true"
            >
              {statusMessage}
            </span>
          )}
        </div>

        <div
          id={`${tabIdPrefix}-panel-${activeSubTab}`}
          className="connections-tabpanel"
          role="tabpanel"
          aria-labelledby={`${tabIdPrefix}-tab-${activeSubTab}`}
        >
          {activeSubTab === 'active' ? (
            !running ? (
              <div className="empty connections-empty">
                <p>代理未启动</p>
                <span>前往首页启动代理后，可实时查看与管理活动连接</span>
              </div>
            ) : connections.length === 0 ? (
              <div className="empty connections-empty">
                <p>暂无活动连接</p>
                <span>有网络请求经过代理时会在此实时显示</span>
              </div>
            ) : visibleConnections.length === 0 ? (
              <div className="empty connections-empty">
                <p>没有匹配的连接</p>
                <button
                  type="button"
                  className="secondary-button connections-clear-filter"
                  onClick={() => {
                    setSearch('');
                    setFilter('all');
                  }}
                >
                  清除筛选
                </button>
              </div>
            ) : (
              <div
                ref={tableWrapRef}
                className={`connections-table-wrap${windowed ? ' is-windowed' : ''}`}
                tabIndex={0}
                role="region"
                aria-label="活动连接列表"
                onFocusCapture={(event) => {
                  const id = event.target.closest<HTMLElement>('[data-connection-id]')?.dataset.connectionId;
                  setFocusedId(id);
                }}
                onBlurCapture={(event) => {
                  if (!event.currentTarget.contains(event.relatedTarget)) setFocusedId(undefined);
                }}
              >
                <table className="connections-table" aria-rowcount={visibleConnections.length + 1}>
                  <caption className="visually-hidden">活动连接列表</caption>
                  <thead>
                    <tr aria-rowindex={1}>
                      <th scope="col" className="col-target">
                        目标
                      </th>
                      <th scope="col" className="col-rule">
                        规则
                      </th>
                      <th scope="col" className="col-exit">
                        出口
                      </th>
                      <th scope="col" className="col-rate">
                        协议 / 速率
                      </th>
                      <th scope="col" className="col-traffic">
                        流量
                      </th>
                      <th scope="col" className="col-duration">
                        时长
                      </th>
                      <th scope="col" className="col-action">
                        <span className="visually-hidden">操作</span>
                      </th>
                    </tr>
                  </thead>
                  <tbody>{renderTableBody()}</tbody>
                </table>
              </div>
            )
          ) : (
            <div className="connections-rules-view">
              <form
                className="connections-rule-composer"
                onSubmit={(event) => void handleAddRuleSubmit(event)}
                noValidate
              >
                <div className="connections-rule-form-row">
                  <select
                    className="connections-rule-select"
                    aria-label="规则类型"
                    value={ruleType}
                    disabled={ruleSubmitting}
                    onChange={(event) => {
                      setRuleType(event.target.value as UserRuleType);
                      if (ruleFormError) setRuleFormError('');
                    }}
                  >
                    {ruleTypeOptions.map((option) => (
                      <option key={option.value} value={option.value}>
                        {option.label}
                      </option>
                    ))}
                  </select>
                  <input
                    ref={ruleInputRef}
                    type="text"
                    className="connections-rule-input"
                    aria-label="规则匹配值"
                    aria-invalid={ruleFormError ? true : undefined}
                    aria-describedby={ruleFormError ? ruleErrorId : undefined}
                    placeholder={currentRulePlaceholder}
                    value={ruleValue}
                    disabled={ruleSubmitting}
                    onChange={(event) => {
                      setRuleValue(event.target.value);
                      if (ruleFormError) setRuleFormError('');
                    }}
                  />
                  <div
                    className="connections-rule-action-picker"
                    role="radiogroup"
                    aria-label="规则动作"
                    onKeyDown={handleRuleActionKeyDown}
                  >
                    {quickRuleActions.map(({ action, label }) => {
                      const checked = ruleAction === action;
                      return (
                        <button
                          key={action}
                          type="button"
                          role="radio"
                          aria-checked={checked}
                          tabIndex={checked ? 0 : -1}
                          className={`connections-rule-action-opt is-${action.toLowerCase()}${checked ? ' is-selected' : ''}`}
                          disabled={ruleSubmitting}
                          onClick={() => setRuleAction(action)}
                        >
                          {label}
                        </button>
                      );
                    })}
                  </div>
                  <button type="submit" className="wide-button connections-rule-submit" disabled={ruleSubmitting}>
                    {ruleSubmitting ? '添加中' : '添加'}
                  </button>
                </div>
                {ruleFormError && (
                  <p id={ruleErrorId} className="connections-rule-error" role="alert">
                    {ruleFormError}
                  </p>
                )}
              </form>

              {userRules.length === 0 ? (
                <div className="empty connections-empty">
                  <p>暂无自定义规则</p>
                  <span>可在上方手动添加域名或进程规则，或切换到「活动连接」一键设置</span>
                  <button
                    type="button"
                    className="secondary-button connections-clear-filter"
                    onClick={() => setActiveSubTab('active')}
                  >
                    查看活动连接
                  </button>
                </div>
              ) : visibleRules.length === 0 ? (
                <div className="empty connections-empty">
                  <p>没有匹配的规则</p>
                  <button
                    type="button"
                    className="secondary-button connections-clear-filter"
                    onClick={() => setRuleSearch('')}
                  >
                    清除筛选
                  </button>
                </div>
              ) : (
                <div
                  className="connections-table-wrap connections-rules-table-wrap"
                  tabIndex={0}
                  role="region"
                  aria-label="自定义规则列表"
                >
                  <table className="connections-table connections-rules-table">
                    <caption className="visually-hidden">自定义规则列表</caption>
                    <thead>
                      <tr>
                        <th scope="col" className="col-rule-action">
                          动作
                        </th>
                        <th scope="col" className="col-rule-type">
                          规则类型
                        </th>
                        <th scope="col" className="col-rule-value">
                          匹配值
                        </th>
                        <th scope="col" className="col-rule-remove">
                          <span className="visually-hidden">操作</span>
                        </th>
                      </tr>
                    </thead>
                    <tbody>
                      {visibleRules.map((rule) => (
                        <tr key={rule.id} className="connection-row connections-rule-row">
                          <td className="col-rule-action">
                            <span className={`rule-action-badge is-${rule.action.toLowerCase()}`}>
                              {formatUserRuleAction(rule.action)}
                            </span>
                          </td>
                          <td className="col-rule-type">
                            <div className="conn-rule-cell" title={rule.type}>
                              <span className="conn-rule-payload">{formatUserRuleType(rule.type)}</span>
                              <span className="conn-rule-kind">{rule.type}</span>
                            </div>
                          </td>
                          <td className="col-rule-value">
                            <strong className="rule-value-text" title={rule.value}>
                              {rule.value}
                            </strong>
                          </td>
                          <td className="col-rule-remove">
                            <button
                              type="button"
                              className="conn-rule-delete-btn"
                              aria-label={`删除规则 ${rule.value}`}
                              title="删除规则"
                              disabled={removingRuleIds.has(rule.id)}
                              onClick={() => void handleRemoveRule(rule)}
                            >
                              <ConnectionActionIcon kind="CLOSE" />
                              <span>删除</span>
                            </button>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </div>
          )}
        </div>
      </section>
    </section>
  );
}
