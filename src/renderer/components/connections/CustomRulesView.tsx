import { useId, useRef, useState } from 'react';
import type { UserRule, UserRuleAction, UserRuleInput, UserRuleType } from '../../../shared/ipc';
import { getActionErrorMessage } from '../../appActions';
import { ConnectionActionIcon } from './ConnectionActionIcon';
import {
  formatUserRuleAction,
  formatUserRuleType,
  quickRuleActions,
  ruleTypeOptions,
  validateUserRuleInput
} from './connectionRules';

type CustomRulesViewProps = {
  userRules: UserRule[];
  visibleRules: UserRule[];
  onSaveRule: (input: UserRuleInput) => Promise<boolean>;
  onRemoveRule: (rule: UserRule) => Promise<void>;
  removingRuleIds: Set<string>;
  onFlashStatus: (text: string, tone: 'info' | 'error') => void;
  onClearRuleSearch: () => void;
  onShowActiveTab: () => void;
};

export function CustomRulesView({
  userRules,
  visibleRules,
  onSaveRule,
  onRemoveRule,
  removingRuleIds,
  onFlashStatus,
  onClearRuleSearch,
  onShowActiveTab
}: CustomRulesViewProps) {
  const ruleErrorId = useId();
  const [ruleType, setRuleType] = useState<UserRuleType>('DOMAIN-SUFFIX');
  const [ruleValue, setRuleValue] = useState('');
  const [ruleAction, setRuleAction] = useState<UserRuleAction>('DIRECT');
  const [ruleSubmitting, setRuleSubmitting] = useState(false);
  const [ruleFormError, setRuleFormError] = useState('');
  const ruleInputRef = useRef<HTMLInputElement>(null);

  const currentRulePlaceholder =
    ruleTypeOptions.find((option) => option.value === ruleType)?.placeholder ?? '例如 example.com';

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
      if (await onSaveRule(validated.input)) {
        setRuleValue('');
        onFlashStatus(`已设${formatUserRuleAction(validated.input.action)} ${validated.input.value}`, 'info');
      } else {
        setRuleFormError('保存规则失败，请稍后重试');
      }
    } catch (error) {
      setRuleFormError(getActionErrorMessage(error));
    } finally {
      setRuleSubmitting(false);
    }
  }

  return (
    <div className="connections-rules-view">
      <form className="connections-rule-composer" onSubmit={(event) => void handleAddRuleSubmit(event)} noValidate>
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
          <button type="button" className="secondary-button connections-clear-filter" onClick={onShowActiveTab}>
            查看活动连接
          </button>
        </div>
      ) : visibleRules.length === 0 ? (
        <div className="empty connections-empty">
          <p>没有匹配的规则</p>
          <button type="button" className="secondary-button connections-clear-filter" onClick={onClearRuleSearch}>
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
                      onClick={() => void onRemoveRule(rule)}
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
  );
}
