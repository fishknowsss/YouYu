import { useId, useRef, useState } from 'react';
import type { UserRule, UserRuleAction, UserRuleInput, UserRuleType } from '../../../shared/ipc';
import { getActionErrorMessage } from '../../appActions';
import { SegmentedControl } from '../../desktop/SettingsControls';
import { ConnectionActionIcon } from './ConnectionActionIcon';
import {
  formatUserRuleAction,
  formatUserRuleType,
  quickRuleActions,
  ruleTypeOptions,
  validateUserRuleInput
} from './connectionRules';

const ruleHints: Record<UserRuleType, string> = {
  'DOMAIN-SUFFIX': '匹配这个域名及其所有子域名',
  DOMAIN: '只匹配这个域名，不包含子域名',
  'DOMAIN-KEYWORD': '匹配域名中包含此关键词的连接',
  'IP-CIDR': '匹配单个 IP 地址或整个网段',
  'PROCESS-NAME': '匹配所有同名进程，无需填写路径',
  'PROCESS-PATH': '只匹配这个完整路径下的程序'
};

const ruleActions = quickRuleActions.map(({ action, label }) => ({ value: action, label }));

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
  const ruleHintId = useId();
  const [ruleType, setRuleType] = useState<UserRuleType>('DOMAIN-SUFFIX');
  const [ruleValue, setRuleValue] = useState('');
  const [ruleAction, setRuleAction] = useState<UserRuleAction>('DIRECT');
  const [ruleSubmitting, setRuleSubmitting] = useState(false);
  const [ruleFormError, setRuleFormError] = useState('');
  const ruleInputRef = useRef<HTMLInputElement>(null);

  const currentRulePlaceholder =
    ruleTypeOptions.find((option) => option.value === ruleType)?.placeholder ?? '例如 example.com';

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
            aria-describedby={ruleHintId}
            placeholder={currentRulePlaceholder}
            value={ruleValue}
            disabled={ruleSubmitting}
            onChange={(event) => {
              setRuleValue(event.target.value);
              if (ruleFormError) setRuleFormError('');
            }}
          />
          <SegmentedControl
            className={`connections-rule-action-picker is-${ruleAction.toLowerCase()}`}
            label="规则动作"
            options={ruleActions}
            value={ruleAction}
            disabled={ruleSubmitting}
            onChange={setRuleAction}
          />
          <button type="submit" className="wide-button connections-rule-submit" disabled={ruleSubmitting}>
            {ruleSubmitting ? '添加中' : '添加'}
          </button>
        </div>
        <p
          id={ruleHintId}
          className={ruleFormError ? 'connections-rule-error' : 'connections-rule-hint'}
          role={ruleFormError ? 'alert' : undefined}
        >
          {ruleFormError || ruleHints[ruleType]}
        </p>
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
                    <RuleDelete rule={rule} removing={removingRuleIds.has(rule.id)} onRemove={onRemoveRule} />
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

function RuleDelete({
  rule,
  removing,
  onRemove
}: {
  rule: UserRule;
  removing: boolean;
  onRemove: CustomRulesViewProps['onRemoveRule'];
}) {
  const [confirming, setConfirming] = useState(false);

  return (
    <div
      className="rule-delete-actions"
      onBlur={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) setConfirming(false);
      }}
    >
      <button
        type="button"
        className={`conn-rule-delete-btn${confirming ? ' is-cancel' : ''}`}
        aria-label={`${confirming ? '取消删除' : '删除'}规则 ${rule.value}`}
        disabled={removing}
        onClick={(event) => {
          event.currentTarget.focus({ preventScroll: true });
          setConfirming(!confirming);
        }}
      >
        {confirming ? (
          '取消'
        ) : (
          <>
            <ConnectionActionIcon kind="CLOSE" />
            <span>删除</span>
          </>
        )}
      </button>
      {confirming && (
        <button
          type="button"
          aria-label={`确认删除规则 ${rule.value}`}
          className="conn-rule-delete-btn is-confirming"
          disabled={removing}
          onMouseDown={(event) => event.preventDefault()}
          onClick={() => {
            setConfirming(false);
            void onRemove(rule);
          }}
        >
          确认删除
        </button>
      )}
    </div>
  );
}
