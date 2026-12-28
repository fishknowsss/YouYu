import { useScrollRef } from '../../desktop/scrollbar';
import { ChoiceMenu } from '../../desktop/ChoiceMenu';
import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { AppSnapshot, KernelLogEntry, KernelLogLevel, RuleMatchResult, RuntimeEvent } from '../../../shared/ipc';
import { getActionErrorMessage } from '../../appActions';
import { nodeScope, routeScope } from '../../nodeMeasurements';
import { copyTextToClipboard, formatCopyAnnouncement, useModalDialog } from '../../utils/dialogLightDismiss';

export type KernelToolsTab = 'rules' | 'logs' | 'runtime';

type KernelToolsDialogProps = {
  open: boolean;
  initialTab?: KernelToolsTab;
  snapshot: AppSnapshot;
  onClose: () => void;
};

const logLevels: ReadonlyArray<{ value: KernelLogLevel; label: string }> = [
  { value: 'warning', label: 'Warning' },
  { value: 'info', label: 'Info' },
  { value: 'debug', label: 'Debug' }
];

const levelRank: Record<string, number> = { fatal: 0, error: 0, warning: 1, info: 2, debug: 3 };

const eventTime = new Intl.DateTimeFormat('zh-CN', {
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hour12: false
});
const sourceLabels: Record<RuleMatchResult['source'], string> = {
  user: '自定义规则',
  ruleset: '智能规则集',
  builtin: '内置规则',
  subscription: '订阅规则',
  mode: '代理模式'
};

export function ruleTestScope(snapshot: AppSnapshot) {
  return nodeScope(snapshot) + routeScope(snapshot) + JSON.stringify(snapshot.network?.exits ?? []);
}

export function KernelToolsDialog({ open, initialTab = 'rules', snapshot, onClose }: KernelToolsDialogProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const [tab, setTab] = useState<KernelToolsTab>(initialTab);

  // Rule matcher state
  const [target, setTarget] = useState('');
  const [processInput, setProcessInput] = useState('');
  const [testingRule, setTestingRule] = useState(false);
  const [ruleResult, setRuleResult] = useState<RuleMatchResult | null>(null);
  const [ruleError, setRuleError] = useState('');

  const ruleRequest = useRef<symbol | undefined>(undefined);
  const ruleScope = open && tab === 'rules' ? ruleTestScope(snapshot) : undefined;
  useLayoutEffect(() => {
    setRuleResult(null);
    setRuleError('');
    setTestingRule(false);
    return () => {
      ruleRequest.current = undefined;
    };
  }, [ruleScope, target, processInput]);

  // Live kernel logs state
  const [logLevel, setLogLevel] = useState<KernelLogLevel>('warning');
  const [captureLevel, setCaptureLevel] = useState<KernelLogLevel>('warning');
  const [logError, setLogError] = useState('');
  const [runtime, setRuntime] = useState<RuntimeEvent[]>([]);
  const [category, setCategory] = useState('');
  const [severity, setSeverity] = useState('');
  const [scroll, setScroll] = useState(true);
  const [logEntries, setLogEntries] = useState<KernelLogEntry[]>([]);
  const [logFilter, setLogFilter] = useState('');
  const [logPaused, setLogPaused] = useState(false);
  const [copyStatus, setCopyStatus] = useState('');
  const lastSeqRef = useRef(0);
  const logBoxRef = useRef<HTMLDivElement>(null);
  const logScroll = useScrollRef(logBoxRef);
  const copyTimerRef = useRef<number | undefined>(undefined);

  const levelQueue = useRef(Promise.resolve());
  const levelGeneration = useRef(0);
  const touched = useRef(false);
  const pendingLevel = useRef(false);
  const resetLevel = useCallback(() => {
    levelGeneration.current++;
    pendingLevel.current = false;
    setLogLevel('warning');
    setLogError('');
    if (!touched.current) return;
    touched.current = false;
    levelQueue.current = levelQueue.current
      .then(async () => {
        await window.youyu?.setKernelLogLevel?.('warning');
      })
      .catch(() => {});
  }, []);
  useEffect(() => {
    if (open && tab === 'logs') return resetLevel;
  }, [open, tab, resetLevel]);
  useEffect(() => {
    if (!open || tab !== 'runtime' || logPaused) return;
    let stale = false;
    let timer: number | undefined;
    async function refresh() {
      try {
        const items = await window.youyu?.getRuntimeLogs?.();
        if (items && !stale) {
          setRuntime(items);
          setCopyStatus((previous) => (previous === '读取失败，正在重试' ? '' : previous));
        }
      } catch {
        if (!stale) setCopyStatus('读取失败，正在重试');
      }
      if (!stale) timer = window.setTimeout(refresh, 2000);
    }
    void refresh();
    return () => {
      stale = true;
      window.clearTimeout(timer);
    };
  }, [open, tab, logPaused]);
  useEffect(() => {
    if (open) setTab(initialTab);
  }, [open, initialTab]);

  useEffect(() => () => window.clearTimeout(copyTimerRef.current), []);

  const handleClose = useCallback(() => {
    resetLevel();
    onClose();
  }, [resetLevel, onClose]);

  useModalDialog(dialogRef, open, handleClose);

  // Incremental log polling only while the dialog is open on the logs tab and unpaused.
  useEffect(() => {
    if (!open || tab !== 'logs' || logPaused) return;
    const readLogs = window.youyu?.getKernelLogs;
    if (!readLogs) return;

    let cancelled = false;
    let timer: number | undefined;
    const poll = async () => {
      try {
        const generation = levelGeneration.current;
        const switching = pendingLevel.current;
        const res = await readLogs(lastSeqRef.current);
        if (cancelled) return;
        if (!switching && !pendingLevel.current && generation === levelGeneration.current) setCaptureLevel(res.level);
        setLogError((current) => (current === '读取失败，正在重试' ? '' : current));
        if (res.entries.length > 0) {
          lastSeqRef.current = res.entries[res.entries.length - 1].seq;
          setLogEntries((prev) => [...prev, ...res.entries].slice(-400));
        }
      } catch {
        if (!cancelled) setLogError('读取失败，正在重试');
      }
      if (!cancelled) timer = window.setTimeout(() => void poll(), 1000);
    };
    void poll();
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [open, tab, logPaused]);

  const filteredLogs = useMemo(() => {
    const q = logFilter.toLowerCase().trim();
    const items =
      tab === 'runtime'
        ? runtime.map((event) => ({
            seq: event.id + event.at,
            level: event.level,
            at: eventTime.format(new Date(event.at)),
            message: [event.category, event.stage, event.message, event.error].filter(Boolean).join(' '),
            detail: event
          }))
        : logEntries.map((line) => ({ ...line, detail: undefined }));
    return items.filter(
      (entry) =>
        (tab === 'runtime'
          ? !severity || entry.level === severity
          : (levelRank[entry.level] ?? 1) <= levelRank[logLevel]) &&
        (tab !== 'runtime' || !category || entry.detail?.category === category) &&
        (!q || JSON.stringify(entry).toLowerCase().includes(q))
    );
  }, [category, severity, logFilter, runtime, logEntries, tab, logLevel]);
  useEffect(() => {
    if (!open || tab === 'rules' || logPaused || !scroll) return;
    const el = logBoxRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [filteredLogs, open, tab, logPaused, scroll]);
  function handleLevelChange(next: KernelLogLevel) {
    const current = ++levelGeneration.current;
    setLogLevel(next);
    setLogError('');
    pendingLevel.current = false;
    if (snapshot.diagnostics.recordingUntil || snapshot.status !== 'running') return;
    pendingLevel.current = true;
    touched.current = true;
    levelQueue.current = levelQueue.current
      .then(async () => {
        if (current !== levelGeneration.current) return;
        const applied = await window.youyu?.setKernelLogLevel?.(next);
        if (current === levelGeneration.current) {
          pendingLevel.current = false;
          if (applied) setCaptureLevel(applied);
        }
      })
      .catch(() => {
        if (current === levelGeneration.current) {
          resetLevel();
          setLogError('切换失败，已请求恢复 Warning');
        }
      });
  }
  async function handleRuleTestSubmit(event: React.FormEvent) {
    event.preventDefault();
    const request = Symbol();
    ruleRequest.current = request;
    setRuleResult(null);
    const cleanedTarget = target.trim();
    const cleanedProcess = processInput.trim();
    if (!cleanedTarget && !cleanedProcess) {
      setRuleError('请输入域名、URL 或 IP 地址');
      return;
    }
    const tester = window.youyu?.testRuleMatch;
    if (!tester) {
      setRuleError('当前环境不支持规则命中测试');
      return;
    }
    setRuleError('');
    setTestingRule(true);
    try {
      const isPath = /[/\\]/.test(cleanedProcess);
      const res = await tester({
        target: cleanedTarget || cleanedProcess,
        ...(cleanedProcess && !isPath ? { process: cleanedProcess } : {}),
        ...(cleanedProcess && isPath ? { processPath: cleanedProcess } : {})
      });
      if (request === ruleRequest.current) setRuleResult(res);
    } catch (error) {
      if (request === ruleRequest.current) setRuleError(getActionErrorMessage(error));
    } finally {
      if (request === ruleRequest.current) setTestingRule(false);
    }
  }

  async function handleCopyLogs() {
    const text = filteredLogs
      .map(
        (item) =>
          `[${item.at}] [${item.level.toUpperCase()}] ${item.message} ${item.detail ? describeEvent(item.detail) : ''}`
      )
      .join('\n');
    const ok = await copyTextToClipboard(text);
    setCopyStatus(formatCopyAnnouncement(ok, '已复制日志', '暂无可复制日志'));
    window.clearTimeout(copyTimerRef.current);
    copyTimerRef.current = window.setTimeout(() => setCopyStatus(''), 2000);
  }

  return (
    <dialog
      ref={dialogRef}
      className="settings-modal-dialog kernel-tools-dialog"
      aria-labelledby={titleId}
      {...({ closedby: 'any' } as Record<string, string>)}
    >
      {open && (
        <>
          <div className="settings-modal-head">
            <div className="kernel-tools-head-left">
              <h1 id={titleId} className="settings-confirm-title">
                日志与规则
              </h1>
              <div className="kernel-tools-tabs" role="tablist" aria-label="排障工具">
                <button
                  type="button"
                  role="tab"
                  aria-selected={tab === 'rules'}
                  className={tab === 'rules' ? 'active' : undefined}
                  onClick={() => setTab('rules')}
                >
                  规则命中测试
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={tab === 'logs'}
                  className={tab === 'logs' ? 'active' : undefined}
                  onClick={() => setTab('logs')}
                >
                  内核日志
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={tab === 'runtime'}
                  className={tab === 'runtime' ? 'active' : undefined}
                  onClick={() => setTab('runtime')}
                >
                  运行日志
                </button>
              </div>
            </div>
            <button type="button" className="pro-popover-close" aria-label="关闭排障工具" onClick={handleClose}>
              <svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
                <path d="M3 3l6 6M9 3L3 9" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
              </svg>
            </button>
          </div>

          {tab === 'rules' ? (
            <div className="kernel-tools-body">
              <form className="rule-matcher-form" onSubmit={(event) => void handleRuleTestSubmit(event)} noValidate>
                <input
                  type="text"
                  aria-label="测试目标域名或 IP"
                  placeholder="输入域名、URL 或 IP（如 chatgpt.com、192.168.1.1）"
                  value={target}
                  onChange={(event) => setTarget(event.target.value)}
                />
                <input
                  type="text"
                  className="rule-matcher-process"
                  aria-label="可选进程名或进程路径"
                  placeholder="进程名/路径（可选）"
                  value={processInput}
                  onChange={(event) => setProcessInput(event.target.value)}
                />
                <button type="submit" className="wide-button is-compact" disabled={testingRule}>
                  {testingRule ? '测试中' : '测试命中'}
                </button>
              </form>

              {ruleError && (
                <p className="rule-matcher-error" role="alert">
                  {ruleError}
                </p>
              )}

              {ruleResult ? (
                <div className="rule-matcher-result" role="status" aria-live="polite">
                  <div className="rule-matcher-result-row">
                    <span>测试目标</span>
                    <code>{ruleResult.target}</code>
                  </div>
                  <div className="rule-matcher-result-row">
                    <span>命中规则</span>
                    <strong>
                      {ruleResult.rulePayload
                        ? `${ruleResult.ruleType}, ${ruleResult.rulePayload}`
                        : ruleResult.ruleType}
                      <em>{sourceLabels[ruleResult.source] ?? ruleResult.source}</em>
                    </strong>
                  </div>
                  <div className="rule-matcher-result-row">
                    <span>策略链</span>
                    <span className="rule-matcher-chain">{ruleResult.chain.join(' → ')}</span>
                  </div>
                  {ruleResult.inferred && <p className="rule-matcher-note">推断结果，实际连接可能不同</p>}
                  {ruleResult.note && <p className="rule-matcher-note">{ruleResult.note}</p>}
                </div>
              ) : (
                <div className="rule-matcher-placeholder">
                  <p>按当前策略离线匹配。需要联网解析或缺少规则集时，结果会标明推断范围。</p>
                  <div className="rule-matcher-presets">
                    {['chatgpt.com', 'claude.ai', 'github.com', 'www.baidu.com'].map((sample) => (
                      <button
                        key={sample}
                        type="button"
                        className="secondary-button is-tiny"
                        onClick={() => setTarget(sample)}
                      >
                        {sample}
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </div>
          ) : (
            <div className="kernel-tools-body">
              <div className="kernel-logs-toolbar">
                {tab === 'logs' ? (
                  <div className="kernel-logs-levels" role="group" aria-label="日志级别">
                    {logLevels.map((item) => (
                      <button
                        key={item.value}
                        type="button"
                        className={logLevel === item.value ? 'active' : undefined}
                        aria-pressed={logLevel === item.value}
                        onClick={() => void handleLevelChange(item.value)}
                      >
                        {item.label}
                      </button>
                    ))}
                  </div>
                ) : (
                  <ChoiceMenu
                    label="分类"
                    value={category}
                    options={[
                      { value: '', label: '全部分类' },
                      ...[...new Set(runtime.map((e) => e.category))].map((label) => ({ label, value: label }))
                    ]}
                    onChange={setCategory}
                  />
                )}
                {tab === 'runtime' && (
                  <ChoiceMenu
                    label="筛选级别"
                    value={severity}
                    options={[
                      { value: '', label: '所有级别' },
                      ...['error', 'warning', 'info', 'debug'].map((label) => ({ label, value: label }))
                    ]}
                    onChange={setSeverity}
                  />
                )}
                <input
                  type="search"
                  className="kernel-logs-filter"
                  aria-label="搜索日志"
                  placeholder="搜索日志"
                  value={logFilter}
                  onChange={(event) => setLogFilter(event.target.value)}
                />
                <button
                  type="button"
                  className="secondary-button is-tiny"
                  aria-pressed={logPaused}
                  onClick={() => setLogPaused((v) => !v)}
                >
                  {logPaused ? '继续' : '暂停'}
                </button>
                <button
                  type="button"
                  className="secondary-button is-tiny"
                  aria-pressed={scroll}
                  onClick={() => setScroll((v) => !v)}
                >
                  {scroll ? '跟随' : '定位'}
                </button>
                {tab === 'logs' && (
                  <button type="button" className="secondary-button is-tiny" onClick={() => setLogEntries([])}>
                    清空
                  </button>
                )}
                <button type="button" className="secondary-button is-tiny" onClick={() => void handleCopyLogs()}>
                  复制
                </button>
              </div>
              <div className="kernel-logs-status-line" role="status" aria-live="polite">
                {copyStatus ||
                  (tab === 'runtime'
                    ? '本机保留七天，最多 30 MB。显示最近 400 条。'
                    : logError ||
                      `${logLevel === 'warning' ? '警告和错误' : logLevel === 'info' ? '信息、警告和错误' : '全部级别'}，共 ${filteredLogs.length} 条。${snapshot.diagnostics.recordingUntil ? '深度记录中，筛选不影响记录' : snapshot.status !== 'running' ? '未连接，仅显示已有日志' : captureLevel !== logLevel ? '当前采集 ' + captureLevel.toUpperCase() + '，点级别可重新启用' : logLevel === 'warning' ? '' : '仅新增日志有更多细节，最长记录五分钟'}`)}
              </div>
              <div
                className="kernel-logs-viewer"
                ref={logScroll}
                tabIndex={0}
                role="region"
                aria-label={tab === 'runtime' ? '运行日志' : '内核实时日志'}
              >
                {filteredLogs.length === 0 ? (
                  <p className="kernel-logs-empty">
                    {tab === 'runtime'
                      ? '暂无匹配的运行日志'
                      : logEntries.length === 0
                        ? '暂无内核日志'
                        : '没有匹配的日志，试试切换级别或清空搜索'}
                  </p>
                ) : (
                  filteredLogs.map((entry) => (
                    <div key={entry.seq} className={`kernel-log-line is-${entry.level}`}>
                      <span className="kernel-log-time">{entry.at}</span>
                      <span className="kernel-log-lvl">{entry.level.toUpperCase()}</span>
                      <details className="kernel-log-msg">
                        <summary>{entry.message}</summary>
                        <pre>{entry.detail ? describeEvent(entry.detail) : entry.message}</pre>
                      </details>
                    </div>
                  ))
                )}
              </div>
            </div>
          )}
        </>
      )}
    </dialog>
  );
}

function stateLabel(state: string) {
  const labels: Record<string, string> = {
    stopped: '未连接',
    starting: '连接中',
    running: '已连接',
    stopping: '断开中',
    failed: '失败'
  };
  return labels[state] ?? state;
}
function describeEvent(e: RuntimeEvent) {
  return [
    new Date(e.at).toLocaleString(),
    e.id,
    e.before && `${stateLabel(e.before)} → ${stateLabel(e.after ?? '处理中')}`,
    e.reason,
    e.error,
    e.durationMs && `${e.durationMs} ms`,
    e.attempt && `第 ${e.attempt} 次`,
    e.outcome
  ]
    .filter(Boolean)
    .join('  ');
}
