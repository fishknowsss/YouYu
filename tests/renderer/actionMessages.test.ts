import { describe, expect, it } from 'vitest';
import {
  createErrorMessage,
  createNoticeMessage,
  createSuccessMessage,
  toActionMessageFromError
} from '../../src/renderer/actionMessages';
import { cloudConnectionHelp } from '../../src/shared/userFacingCopy';

describe('renderer structured action messages', () => {
  it('marks explicit errors as tone=error regardless of Chinese phrasing', () => {
    for (const text of ['操作失败', '证书异常', '端口被占用', '请重新登记']) {
      expect(createErrorMessage(text)).toEqual({ text, tone: 'error', repairable: true });
    }
    expect(createErrorMessage(cloudConnectionHelp)).toEqual({
      text: cloudConnectionHelp,
      tone: 'error',
      repairable: false
    });
  });

  it('keeps success confirmations, cancellations, and fallback notices out of error tone', () => {
    for (const text of ['已同步', '已保存', '已修复', '已停止']) {
      expect(createSuccessMessage(text)).toEqual({ text, tone: 'success', transient: true });
    }
    expect(toActionMessageFromError(new Error('operation canceled'))).toEqual({
      text: '已取消',
      tone: 'neutral',
      transient: true
    });
    expect(createNoticeMessage('日本节点均不可用，已自动切换至美国节点')).toEqual({
      text: '日本节点均不可用，已自动切换至美国节点',
      tone: 'neutral',
      notice: true
    });
  });
});
