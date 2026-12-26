import type { AppUpdateFailureKind, AppUpdateStatus } from './ipc';
import { isExpectedOperationCancellation } from './operationCancellation';

export type OperationKind =
  | 'start'
  | 'stop'
  | 'repair'
  | 'switch-mode'
  | 'switch-strategy'
  | 'update-subscription'
  | 'save-subscription'
  | 'switch-subscription'
  | 'delete-subscription'
  | 'cancel-operation'
  | 'apply-preference'
  | 'save-settings'
  | 'reset-settings'
  | 'export-diagnostics'
  | 'update-check'
  | 'update-install';

export type ActionMessageTone = 'neutral' | 'success' | 'error';

export type ActionMessage = {
  text: string;
  detail?: string;
  tone: ActionMessageTone;
  repairable?: boolean;
  notice?: boolean;
  transient?: boolean;
};

export type ParsedActionError = {
  title: string;
  detail?: string;
};

export const emptyActionMessage: ActionMessage = { text: '', tone: 'neutral' };

const fallbackNoticePattern = /节点均不可用，已自动切换|节点不可用，已切换到其他地区|节点出口验证暂不可用/;
const chineseTextPattern = /[\u4e00-\u9fff]/;
const technicalEnglishPattern =
  /(?:error|failed|exception|errno|econn|enotfound|etimedout|eai_|spawn|controller|mihomo|handshake|timeout|undefined|null)/i;

export function isActionNoticeMessage(message: string): boolean {
  return fallbackNoticePattern.test(message);
}

export function createActionMessage(
  text: string,
  tone: ActionMessageTone = 'neutral',
  options?: { detail?: string; repairable?: boolean; notice?: boolean; transient?: boolean }
): ActionMessage {
  if (!text) return emptyActionMessage;
  return {
    text,
    ...(options?.detail ? { detail: options.detail } : {}),
    tone,
    ...(options?.repairable !== undefined ? { repairable: options.repairable } : {}),
    ...(options?.notice ? { notice: true } : {}),
    ...(options?.transient ? { transient: true } : {})
  };
}

export function createSuccessMessage(text: string, transient = true): ActionMessage {
  return createActionMessage(text, 'success', { transient });
}

export function createNoticeMessage(text: string): ActionMessage {
  return createActionMessage(text, 'neutral', { notice: true });
}

export function createErrorMessage(text: string, repairable = true, detail?: string): ActionMessage {
  return createActionMessage(text, 'error', { repairable, detail });
}

export function toActionMessageFromError(error: unknown): ActionMessage {
  if (isExpectedOperationCancellation(error)) {
    return createActionMessage('已取消', 'neutral', { transient: true });
  }
  const parsed = parseActionError(error);
  return createErrorMessage(parsed.title, true, parsed.detail);
}

export function toDiagnosticActionMessage(raw: string): ActionMessage | undefined {
  const visible = toUserFacingDiagnostic(raw);
  if (!visible) return undefined;
  if (isActionNoticeMessage(visible)) return createNoticeMessage(visible);
  const cleaned = toVisibleDiagnosticText(raw).replace(/^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}:\d{2}\s*/, '');
  const detail = formatActionErrorDetail(cleaned);
  return createErrorMessage(visible, true, detail);
}

export function parseActionError(error: unknown): ParsedActionError {
  if (error && typeof error === 'object' && 'operation' in error) {
    const name = (error as { name?: string }).name;
    const operation = (error as { operation?: unknown }).operation;
    if (name === 'ActionTimeoutError' && typeof operation === 'string' && operation.trim()) {
      return {
        title: `${operation}超时`,
        detail: '请求等待时间过长，请检查网络连接或重试'
      };
    }
  }

  const message = error instanceof Error ? error.message : String(error);
  const title = formatActionErrorMessage(message);
  const detail = formatActionErrorDetail(message);
  return detail ? { title, detail } : { title };
}

export function formatActionErrorDetail(message: string): string | undefined {
  const trimmed = message.trim();
  if (!trimmed || isExpectedOperationCancellation(trimmed)) return undefined;

  const httpStatus = trimmed.match(/HTTP\s+(\d{3})/i)?.[1];
  if (httpStatus === '401' || httpStatus === '403') {
    return `订阅返回 HTTP ${httpStatus}，链接可能已过期或被停用，请前往「设置 → 订阅」核对或更换`;
  }
  if (httpStatus === '404') {
    return '订阅地址返回 HTTP 404，请确认链接是否复制完整';
  }
  if (httpStatus && Number(httpStatus) >= 500) {
    return `订阅服务返回 HTTP ${httpStatus}，服务端暂时异常，请稍后重试`;
  }
  if (trimmed.includes('已被占用') || /EADDRINUSE/i.test(trimmed)) {
    return '本地监听端口与其他程序冲突，可在「设置 → 网络与高级」改用自动端口或更换端口号';
  }
  if (/(?:x509|certificate|tls handshake|tls:)/i.test(trimmed)) {
    return 'HTTPS 证书校验失败，请检查系统时间是否准确，或确认网络未被中间人拦截';
  }
  if (/(?:ENOTFOUND|EAI_AGAIN|ERR_NAME_NOT_RESOLVED|no such host|无法解析订阅域名)/i.test(trimmed)) {
    return '域名解析失败，请检查网络连通性；企业内网或海外环境可在「高级网络」开启系统 DNS 回退';
  }
  if (trimmed.includes('订阅域名仅返回虚拟地址')) {
    return '请暂停其他代理的 TUN 或增强 DNS 后重试，公网订阅无需开放内网访问';
  }
  if (trimmed.includes('订阅域名指向非公网地址')) {
    return '请检查网络和 DNS 设置，确认订阅域名能解析到公网地址';
  }
  if (trimmed.includes('不允许访问本机或内网地址')) {
    return '默认仅允许公网 HTTPS 订阅；若为本机或局域网自托管订阅，请在「设置 → 订阅」勾选允许本地地址后保存';
  }
  if (trimmed.includes('读取订阅失败')) return '订阅下载中断，请检查网络后重试。已保存的订阅不会被覆盖';
  if (trimmed.includes('订阅配置校验失败')) return '内核无法加载生成的配置，请点击「修复」重新校验订阅和规则';
  if (trimmed.includes('订阅内容无效')) {
    return '订阅内容无法被代理内核解析，请确认链接返回有效 Clash YAML 或节点列表';
  }
  const mihomoApiCode = trimmed.match(/mihomo api failed:\s*(\d{3})/i)?.[1];
  if (mihomoApiCode) {
    return `内核控制接口返回 ${mihomoApiCode}，可点击「修复」或在「日志与规则」查看内核日志`;
  }
  if (trimmed.includes('mihomo controller')) {
    return '本地内核控制器未就绪，请检查安全软件拦截或点击「修复」重新拉起内核';
  }
  if (/(?:i\/o timeout|context deadline exceeded)/i.test(trimmed)) {
    return '网络连接超时，请检查当前网络状态或切换可用节点后重试';
  }
  if (/(?:ECONNRESET|ECONNREFUSED|ETIMEDOUT|EPIPE|connection refused|connection reset)/i.test(trimmed)) {
    return '与目标服务连接中断，请检查网络状态后重试';
  }
  return undefined;
}

export function getActionErrorMessage(error: unknown): string {
  if (error && typeof error === 'object' && 'operation' in error) {
    const name = (error as { name?: string }).name;
    const operation = (error as { operation?: unknown }).operation;
    if (name === 'ActionTimeoutError' && typeof operation === 'string' && operation.trim()) {
      return `${operation}超时`;
    }
  }

  const message = error instanceof Error ? error.message : String(error);
  return formatActionErrorMessage(message);
}

export function formatActionErrorMessage(message: string): string {
  if (message.includes('operation timed out')) return '操作超时';
  if (isExpectedOperationCancellation(message)) return '已取消';
  if (message.includes('missing subscription url')) return '先填写订阅地址';
  if (message.includes('无法确认节点出口地区')) return '无法确认节点出口地区';
  if (message.includes('no usable proxy node') || message.includes('no proxy nodes')) return '没有可用节点';
  if (/没有可用的.+节点/.test(message) || message.includes('没有可用节点'))
    return message.includes('没有可用的') ? message : '没有可用节点';
  if (message.includes('核心接口未加载')) return '核心接口未加载';
  if (message.includes('fetch failed') || message.includes('Failed to fetch')) return '网络连接失败';
  if (message.includes('update not downloaded')) return '更新还没准备好';
  if (message.includes('downloaded update version is unavailable')) return '更新版本无效';
  if (
    message.includes('update install preparation canceled') ||
    message.includes('update installer launch was canceled')
  ) {
    return '安装已取消';
  }
  if (message.includes('network repair already in progress')) return '正在修复';
  if (
    message.includes('mihomo node selection not applied') ||
    message.includes('mihomo strategy selection not applied')
  ) {
    return '切换节点失败';
  }
  if (message.includes('mihomo selector missing') || message.includes('mihomo node missing')) return '没有可用节点';
  if (message.includes('lifecycle is shutting down') || message.includes('lifecycle starts are suspended'))
    return '正在退出';
  if (
    message.includes('application cleanup already in progress') ||
    message.includes('app runtime coordinator disposed')
  ) {
    return '正在退出';
  }
  if (message.includes('node health coordinator') || message.includes('node availability')) return '节点检查未完成';
  if (message.includes('connectivity probe') || message.includes('unknown connectivity service')) return '检测失败';
  if (message.includes('operation request id already active')) return '请求太频繁';
  if (message.includes('update relaunch window did not become ready')) return '新版本窗口未就绪';
  if (message.includes('update installer launch pending')) return '正在安装更新';
  if (message.includes('当前用户用量尚未同步')) return '当前用户用量尚未同步，请稍后重试';
  if (message.includes('代理已停止，请重新启动后再选点')) return '代理已停止，请重新启动后再选点';
  if (/(?:ECONNRESET|ECONNREFUSED|ETIMEDOUT|EPIPE)/i.test(message)) return '连接中断';
  if (/(?:ENOTFOUND|EAI_AGAIN|ERR_NAME_NOT_RESOLVED)/i.test(message)) return '无法连接网络';
  if (message.includes('mihomo api failed')) return '更新失败';
  if (message.includes('mihomo controller')) return '启动失败';
  if (isMostlyChineseUserCopy(message)) return toSingleLine(message);
  const prefix = message.match(/^([\u4e00-\u9fff][^:：]{0,24})[:：]/);
  if (prefix) return prefix[1];
  return '操作失败';
}

export function toVisibleDiagnosticText(value: string): string {
  const registryCommandIndex = value.search(/Command failed:\s*(?:"[^"]*[\\/])?reg\.exe\b/i);
  if (registryCommandIndex >= 0) {
    return `${value.slice(0, registryCommandIndex)}系统代理设置读取失败`.trim();
  }

  const undecodableIndex = value.search(/�{2,}/);
  if (undecodableIndex < 0) return value;
  const context = value
    .slice(0, undecodableIndex)
    .replace(/[\s↩:：;；-]+$/u, '')
    .trim();
  return context ? `${context}: 系统返回的错误信息无法识别` : '系统返回的错误信息无法识别';
}

export function toUserFacingDiagnostic(raw: string): string {
  const visible = toVisibleDiagnosticText(raw).replace(/^\d{4}-\d{2}-\d{2}[ T]\d{2}:\d{2}:\d{2}\s*/, '');
  if (isActionNoticeMessage(visible)) return visible;
  const mapped = formatActionErrorMessage(visible);
  if (mapped !== '操作失败') return mapped;
  if (isMostlyChineseUserCopy(visible)) return toSingleLine(visible);
  const prefix = visible.match(/^([\u4e00-\u9fff][^:：]{0,24})[:：]/);
  if (prefix) return prefix[1];
  return mapped;
}

export function formatUpdateUserMessage(update: {
  status: AppUpdateStatus | string;
  failureKind?: AppUpdateFailureKind | string;
  message?: string;
}): string {
  const message = toSingleLine(update.message ?? '');
  if (update.failureKind === 'refresh-check-failed') return '未能确认最新版，请重试';
  if (isUpdatePermissionFailure(message, update.failureKind)) return '未允许安装';
  if (update.failureKind === 'installer-launch-failed' || isInstallerLaunchFailure(message)) {
    return '安装器未能启动，请重试';
  }
  if (message.includes('更新安装未完成') || message.includes('已重新打开当前版本')) return '安装未完成，请重新检查';
  if (update.status === 'failed') {
    if (/context deadline exceeded/i.test(message)) return '更新超时，请稍后重试';
    if (/context canceled/i.test(message)) return '更新已取消';
    if (isUpdateNetworkFailure(message)) return '下载失败，请检查网络后重试';
    if (isNativeChineseUpdateCopy(message)) return message;
    return formatLegacyUpdateFailure(message);
  }
  if (update.status === 'downloaded' && message) return '安装未开始，请重试';
  return '';
}

export function formatLegacyUpdateFailure(message: string | undefined): string {
  if (!message) return '失败：原因未知';
  const channelFile = message.match(/(latest(?:-in|-no)?\.yml)/)?.[1];
  if (message.includes('Cannot find') && channelFile) return `失败：GitHub Release 缺少 ${channelFile}`;
  if (message.includes('404')) return '失败：GitHub Release 未发布或资源不存在';
  if (isUpdateNetworkFailure(message)) return '失败：无法连接 GitHub';
  if (message.includes('net::ERR_INTERNET_DISCONNECTED')) return '失败：网络未连接';
  return '失败：请稍后重试';
}

function isUpdatePermissionFailure(message: string, failureKind?: string): boolean {
  if (failureKind === 'permission-denied') return true;
  return /canceled by the user|cancelled by the user|user canceled|user cancelled|1223|elevation (?:was )?denied|用户取消|未允许安装/i.test(
    message
  );
}

function isInstallerLaunchFailure(message: string): boolean {
  return /elevated update installer|installer launch|handoff|spawn failed|did not start/i.test(message);
}

function isUpdateNetworkFailure(message: string): boolean {
  return /ENOTFOUND|EAI_AGAIN|ERR_NAME_NOT_RESOLVED|ERR_CONNECTION|ETIMEDOUT|fetch failed|Failed to fetch|net::ERR_/i.test(
    message
  );
}

function isNativeChineseUpdateCopy(message: string): boolean {
  if (!chineseTextPattern.test(message) || technicalEnglishPattern.test(message)) return false;
  return !/\b(?:404|cannot find)\b/i.test(message);
}

function isMostlyChineseUserCopy(message: string): boolean {
  if (!chineseTextPattern.test(message) || technicalEnglishPattern.test(message)) return false;
  const tail = message.split(/[:：]/).slice(1).join(':');
  return !/[A-Za-z]{4,}/.test(tail);
}

function toSingleLine(message: string): string {
  return message.replace(/\s+/g, ' ').trim();
}
