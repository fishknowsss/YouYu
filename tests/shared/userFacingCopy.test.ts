import { describe, expect, it } from 'vitest';
import {
  cloudConnectionHelp,
  createErrorMessage,
  createNoticeMessage,
  createSuccessMessage,
  formatUpdateUserMessage,
  getActionErrorMessage,
  isActionNoticeMessage,
  toActionMessageFromError,
  toDiagnosticActionMessage,
  toUserFacingDiagnostic
} from '../../src/shared/userFacingCopy';

describe('user-facing copy', () => {
  it('classifies structured action messages without regex error guessing', () => {
    const fallback = '日本节点均不可用，已自动切换至美国节点';
    const verifyFallback = '日本节点出口验证暂不可用，已使用当前可用节点';

    expect(isActionNoticeMessage(fallback)).toBe(true);
    expect(isActionNoticeMessage(verifyFallback)).toBe(true);
    expect(createNoticeMessage(fallback)).toEqual({ text: fallback, tone: 'neutral', notice: true });
    expect(createSuccessMessage('已保存')).toEqual({ text: '已保存', tone: 'success', transient: true });
    expect(createErrorMessage('证书链校验异常')).toEqual({
      text: '证书链校验异常',
      tone: 'error',
      repairable: true
    });
    expect(createErrorMessage(cloudConnectionHelp)).toEqual({
      text: cloudConnectionHelp,
      tone: 'error',
      repairable: false
    });
  });

  it('maps expected cancellations to non-error neutral messages and real errors to error messages', () => {
    expect(toActionMessageFromError(new Error('proxy start canceled'))).toEqual({
      text: '已取消',
      tone: 'neutral',
      transient: true
    });
    expect(toActionMessageFromError(new Error('operation replaced'))).toEqual({
      text: '已取消',
      tone: 'neutral',
      transient: true
    });
    expect(toActionMessageFromError(new Error('missing subscription url'))).toEqual({
      text: '先填写订阅地址',
      tone: 'error',
      repairable: true
    });
    expect(toActionMessageFromError(new Error(cloudConnectionHelp))).toEqual({
      text: cloudConnectionHelp,
      tone: 'error',
      repairable: false
    });
    expect(toDiagnosticActionMessage('日本节点均不可用，已自动切换至美国节点')).toEqual({
      text: '日本节点均不可用，已自动切换至美国节点',
      tone: 'neutral',
      notice: true
    });
    expect(toDiagnosticActionMessage('启动失败: some totally unknown boom')).toEqual({
      text: '启动失败',
      tone: 'error',
      repairable: true
    });
  });

  it('maps leftover English errors instead of always saying 操作失败', () => {
    expect(getActionErrorMessage(new Error('update not downloaded'))).toBe('更新还没准备好');
    expect(getActionErrorMessage(new Error('proxy start canceled'))).toBe('已取消');
    expect(getActionErrorMessage(new Error('network repair already in progress'))).toBe('正在修复');
    expect(getActionErrorMessage(new Error('mihomo node selection not applied: expected 日本, got 香港'))).toBe(
      '切换节点失败'
    );
    expect(getActionErrorMessage(new Error('ECONNRESET'))).toBe('连接中断');
    expect(getActionErrorMessage(new Error('some totally unknown boom'))).toBe('操作失败');
  });

  it('keeps already-Chinese messages and strips English tails from lastError', () => {
    expect(toUserFacingDiagnostic('请先同步云端配置')).toBe('请先同步云端配置');
    expect(toUserFacingDiagnostic('启动失败: mihomo controller not ready on 127.0.0.1:9090')).toBe('启动失败');
    expect(
      toUserFacingDiagnostic(
        '2026-08-01 22:27:38 启动失败: Command failed: reg.exe query HKCU\\Software\\Microsoft\\Windows\\CurrentVersion\\Internet Settings /v ProxyServer'
      )
    ).toBe('启动失败: 系统代理设置读取失败');
    expect(toUserFacingDiagnostic('启动失败: some totally unknown boom')).toBe('启动失败');
  });

  it.each([
    '更新地址无效',
    '无法连接更新服务',
    '更新文件暂不可用',
    '当前版本无效',
    '更新信息签名无效',
    '没有可用的更新',
    '更新文件不完整或已损坏',
    '无法创建更新目录',
    '无法写入更新目录',
    '本机服务已关闭',
    '请先安装 YouYu，再使用自动更新',
    '无法准备更新，当前版本已保留',
    '无法准备更新：安装包结构异常',
    '无法恢复原网络设置，请稍后重试',
    '未能完成更新，当前版本已保留'
  ])('passes through real Go native updater Chinese error: %s', (nativeMessage) => {
    expect(
      formatUpdateUserMessage({
        status: 'failed',
        message: nativeMessage
      })
    ).toBe(nativeMessage);
  });

  it('maps Go context cancellation/deadline and legacy update failures cleanly', () => {
    expect(formatUpdateUserMessage({ status: 'failed', message: 'context deadline exceeded' })).toBe(
      '更新超时，请稍后重试'
    );
    expect(formatUpdateUserMessage({ status: 'failed', message: 'context canceled' })).toBe('更新已取消');
    expect(
      formatUpdateUserMessage({
        status: 'downloaded',
        failureKind: 'installer-launch-failed',
        message: '启动安装器失败: The operation was canceled by the user. (1223)'
      })
    ).toBe('未允许安装');
    expect(
      formatUpdateUserMessage({
        status: 'downloaded',
        failureKind: 'installer-launch-failed',
        message: '启动安装器失败: elevated update installer exited before the app handoff completed'
      })
    ).toBe('安装器未能启动，请重试');
    expect(
      formatUpdateUserMessage({
        status: 'failed',
        message: 'net::ERR_CONNECTION_TIMED_OUT'
      })
    ).toBe('下载失败，请检查网络后重试');
    expect(
      formatUpdateUserMessage({
        status: 'downloaded',
        failureKind: 'refresh-check-failed',
        message: '检查新版失败: net::ERR_CONNECTION_TIMED_OUT'
      })
    ).toBe('未能确认最新版，请重试');
  });
});
