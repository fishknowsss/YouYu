import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import type { AppSnapshot, KernelLogEntry, KernelLogLevel, RuleMatchResult } from '../../../shared/ipc';
import { getActionErrorMessage } from '../../appActions';
import { copyTextToClipboard, formatCopyAnnouncement, useModalDialog } from '../../utils/dialogLightDismiss';

export type KernelToolsTab = 'rules' | 'logs';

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

const sourceLabels: Record<RuleMatchResult['source'], string> = {
  user: '自定义规则',
  ruleset: '智能规则集',
  builtin: '内置规则',
  subscription: '订阅规则',
  mode: '代理模式'
};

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

  // Live kernel logs state
  const [logLevel, setLogLevel] = useState<KernelLogLevel>('warning');
  const [levelChangedInSession, setLevelChangedInSession] = useState(false);
  const [logEntries, setLogEntries] = useState<KernelLogEntry[]>([]);
  const [logFilter, setLogFilter] = useState('');
  const [logPaused, setLogPaused] = useState(false);
  const [copyStatus, setCopyStatus] = useState('');
  const lastSeqRef = useRef(0);
  const logBoxRef = useRef<HTMLDivElement>(null);
  const copyTimerRef = useRef<number | undefined>(undefined);

  useEffect(() => {
    if (open) setTab(initialTab);
  }, [open, initialTab]);

  useEffect(() => () => window.clearTimeout(copyTimerRef.current), []);

  const handleClose = useCallback(() => {
    if (levelChangedInSession && logLevel !== 'warning') {
      void window.youyu?.setKernelLogLevel?.('warning').catch(() => undefined);
      setLogLevel('warning');
      setLevelChangedInSession(false);
    }
    onClose();
  }, [levelChangedInSession, logLevel, onClose]);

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
        const res = await readLogs(lastSeqRef.current);
        if (cancelled) return;
        setLogLevel(res.level);
        if (res.entries.length > 0) {
          lastSeqRef.current = res.entries[res.entries.length - 1].seq;
          setLogEntries((prev) => [...prev, ...res.entries].slice(-400));
        }
      } catch {
        // Ignore transient poll errors while dialog is open.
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
    const q = logFilter.trim().toLowerCase();
    if (!q) return logEntries;
    return logEntries.filter((entry) => `${entry.at} ${entry.level} ${entry.message}`.toLowerCase().includes(q));
  }, [logEntries, logFilter]);

  useEffect(() => {
    if (!open || tab !== 'logs' || logPaused) return;
    const el = logBoxRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [filteredLogs, open, tab, logPaused]);

  async function handleLevelChange(next: KernelLogLevel) {
    try {
      const applied = (await window.youyu?.setKernelLogLevel?.(next)) ?? next;
      setLogLevel(applied);
      setLevelChangedInSession(applied !== 'warning');
    } catch {
      // Keep previous level if core is not ready.
    }
  }

  async function handleRuleTestSubmit(event: React.FormEvent) {
    event.preventDefault();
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
      setRuleResult(res);
    } catch (error) {
      setRuleError(getActionErrorMessage(error));
    } finally {
      setTestingRule(false);
    }
  }

  async function handleCopyLogs() {
    const text = filteredLogs.map((item) => `[${item.at}] [${item.level.toUpperCase()}] ${item.message}`).join('\n');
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
                规则测试与内核日志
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
                  实时内核日志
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
                  onChange={(event) => {
                    setRuleError('');
                    setTarget(event.target.value);
                  }}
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
                  {ruleResult.note && <p className="rule-matcher-note">{ruleResult.note}</p>}
                </div>
              ) : (
                <div className="rule-matcher-placeholder">
                  <p>离线即时验证自定义规则、广告拦截与全自动「AI 避坑」的命中结果，不产生外部请求。</p>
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
                <div className="kernel-logs-levels" role="group" aria-label="日志级别">
                  {logLevels.map((item) => (
                    <button
                      key={item.value}
                      type="button"
                      className={logLevel === item.value ? 'active' : undefined}
                      aria-pressed={logLevel === item.value}
                      disabled={snapshot.status !== 'running' && item.value !== 'warning'}
                      onClick={() => void handleLevelChange(item.value)}
                    >
                      {item.label}
                    </button>
                  ))}
                </div>
                <input
                  type="search"
                  className="kernel-logs-filter"
                  aria-label="筛选内核日志"
                  placeholder="过滤域名 / 规则 / 关键词"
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
                <button type="button" className="secondary-button is-tiny" onClick={() => setLogEntries([])}>
                  清空
                </button>
                <button type="button" className="secondary-button is-tiny" onClick={() => void handleCopyLogs()}>
                  复制
                </button>
              </div>
              <div className="kernel-logs-status-line" role="status" aria-live="polite">
                {copyStatus ||
                  (snapshot.status !== 'running'
                    ? '代理未启动，仅展示缓存日志'
                    : `级别 ${logLevel.toUpperCase()} · 显示 ${filteredLogs.length} 条（关闭弹窗自动恢复 Warning）`)}
              </div>
              <div className="kernel-logs-viewer" ref={logBoxRef} tabIndex={0} role="region" aria-label="内核实时日志">
                {filteredLogs.length === 0 ? (
                  <p className="kernel-logs-empty">
                    {logEntries.length === 0 ? '暂无新日志，切换到 Info 或 Debug 可观察实时路由匹配' : '没有匹配的日志'}
                  </p>
                ) : (
                  filteredLogs.map((entry) => (
                    <div key={entry.seq} className={`kernel-log-line is-${entry.level}`}>
                      <span className="kernel-log-time">{entry.at}</span>
                      <span className="kernel-log-lvl">{entry.level.toUpperCase()}</span>
                      <span className="kernel-log-msg">{entry.message}</span>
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
