import { useEffect, useRef, useState } from 'react';
import type {
  AppSettingsInput,
  AppSnapshot,
  RuleProfile,
  SubscriptionProfile,
  SubscriptionProfileInput
} from '../../../shared/ipc';
import { SettingsSegmented } from '../../desktop/SettingsControls';
import { formatSubscriptionCompactText, formatSubscriptionInfo } from '../../utils/subscriptionInfo';

export const ruleProfileOptions = [
  { value: 'ruleset', label: '智能规则' },
  { value: 'subscription', label: '机场规则' }
] as const;

const refreshIntervalOptions = [
  { value: 0, label: '关闭' },
  { value: 6, label: '6h' },
  { value: 12, label: '12h' },
  { value: 24, label: '24h' }
] as const;

type SubscriptionEditorState = {
  id?: string;
  kind: 'url' | 'manual';
  name: string;
  url: string;
  nodeLinks: string;
};

type SubscriptionTabProps = {
  snapshot: AppSnapshot;
  busy: boolean;
  busyLabel: string;
  focusNonce?: number;
  onSave: (settings: AppSettingsInput) => void;
  onCancelSave?: () => void;
  onSaveProfile?: (input: SubscriptionProfileInput) => Promise<boolean>;
  onSelectProfile?: (id: string) => void;
  onDeleteProfile?: (id: string) => void;
  onOpenCloudTab?: () => void;
};

export function SubscriptionTab({
  snapshot,
  busy,
  busyLabel,
  focusNonce = 0,
  onSave,
  onCancelSave,
  onSaveProfile,
  onSelectProfile,
  onDeleteProfile,
  onOpenCloudTab
}: SubscriptionTabProps) {
  const managedConfigLocked = Boolean(snapshot.remoteSubscriptionUrl);
  const ruleLocked = Boolean(snapshot.cloudRuleProfile);
  const [editor, setEditor] = useState<SubscriptionEditorState | null>(null);
  const [validationError, setValidationError] = useState('');
  const primaryFieldRef = useRef<HTMLInputElement>(null);
  const handledFocusNonce = useRef(0);

  const profiles: SubscriptionProfile[] =
    snapshot.subscriptions && snapshot.subscriptions.length > 0
      ? snapshot.subscriptions
      : snapshot.subscriptionUrl.trim()
        ? [
            {
              id: snapshot.activeSubscriptionId || 'legacy-local',
              name: '本机订阅',
              kind: 'url',
              url: snapshot.subscriptionUrl.trim(),
              userinfo: snapshot.subscriptionUserinfo
            }
          ]
        : [];
  const activeProfileId = snapshot.activeSubscriptionId || profiles[0]?.id;

  useEffect(() => {
    if (!focusNonce || focusNonce === handledFocusNonce.current || managedConfigLocked) return;
    handledFocusNonce.current = focusNonce;
    setValidationError('');
    setEditor((current) => current ?? { kind: 'url', name: '', url: '', nodeLinks: '' });
  }, [focusNonce, managedConfigLocked]);

  useEffect(() => {
    if (editor) {
      primaryFieldRef.current?.focus();
    }
  }, [editor]);

  function openNewEditor(kind: 'url' | 'manual' = 'url') {
    setValidationError('');
    setEditor({ kind, name: '', url: '', nodeLinks: '' });
  }

  function openEditEditor(profile: SubscriptionProfile) {
    setValidationError('');
    setEditor({
      id: profile.id === 'legacy-local' ? undefined : profile.id,
      kind: profile.kind,
      name: profile.name,
      url: profile.url ?? '',
      nodeLinks: profile.nodeLinks ?? ''
    });
  }

  function closeEditor() {
    setValidationError('');
    setEditor(null);
  }

  async function submitEditor(event: React.FormEvent) {
    event.preventDefault();
    if (!editor || busy) return;
    const name = editor.name.trim();
    if (!name) {
      setValidationError('请填写订阅名称');
      return;
    }
    if (editor.kind === 'url') {
      const url = editor.url.trim();
      if (!/^https?:\/\/\S+$/i.test(url)) {
        setValidationError('请填写有效的订阅地址');
        return;
      }
      setValidationError('');
      if (onSaveProfile) {
        const ok = await onSaveProfile({
          id: editor.id,
          name,
          kind: 'url',
          url,
          activate: !editor.id || editor.id === activeProfileId
        });
        if (ok) setEditor(null);
      } else {
        onSave({ subscriptionUrl: url });
        setEditor(null);
      }
      return;
    }

    const nodeLinks = editor.nodeLinks.trim();
    if (!nodeLinks) {
      setValidationError('请粘贴至少一条节点链接');
      return;
    }
    setValidationError('');
    if (onSaveProfile) {
      const ok = await onSaveProfile({
        id: editor.id,
        name,
        kind: 'manual',
        nodeLinks,
        activate: !editor.id || editor.id === activeProfileId
      });
      if (ok) setEditor(null);
    }
  }

  const ruleLabel = ruleLocked
    ? snapshot.canEditManagedConfig && snapshot.remoteConfigReady
      ? '规则来源（云端管理）'
      : '规则来源（只读）'
    : '规则来源';

  return (
    <div className="settings-tab-stack settings-subscription-tab">
      {managedConfigLocked ? (
        <div className="settings-managed-banner">
          <div className="settings-managed-copy">
            <strong>当前订阅由云端托管</strong>
            <span>{formatManagedSourceDetail(snapshot)}</span>
          </div>
          {onOpenCloudTab && (
            <button type="button" className="secondary-button" disabled={busy} onClick={onOpenCloudTab}>
              前往云服务
            </button>
          )}
        </div>
      ) : editor ? (
        <form className="subscription-editor" onSubmit={(event) => void submitEditor(event)}>
          <div className="subscription-editor-head">
            <strong>{editor.id ? '编辑订阅' : '新增订阅'}</strong>
            <div className="subscription-kind-switch" role="group" aria-label="订阅来源类型">
              <button
                type="button"
                className={editor.kind === 'url' ? 'active' : undefined}
                aria-pressed={editor.kind === 'url'}
                disabled={busy}
                onClick={() => {
                  setValidationError('');
                  setEditor({ ...editor, kind: 'url' });
                }}
              >
                URL 订阅
              </button>
              <button
                type="button"
                className={editor.kind === 'manual' ? 'active' : undefined}
                aria-pressed={editor.kind === 'manual'}
                disabled={busy}
                onClick={() => {
                  setValidationError('');
                  setEditor({ ...editor, kind: 'manual' });
                }}
              >
                粘贴节点
              </button>
            </div>
          </div>

          <div className="subscription-editor-fields">
            <label className="field">
              <span>名称</span>
              <input
                ref={primaryFieldRef}
                name="subscription-name"
                type="text"
                autoComplete="off"
                maxLength={60}
                placeholder={editor.kind === 'url' ? '例如：主力订阅' : '例如：自建节点'}
                value={editor.name}
                disabled={busy}
                onChange={(event) => {
                  setValidationError('');
                  setEditor({ ...editor, name: event.target.value });
                }}
              />
            </label>

            {editor.kind === 'url' ? (
              <label className="field settings-subscription-field">
                <span>订阅地址</span>
                <input
                  name="subscription-url"
                  type="text"
                  autoComplete="off"
                  spellCheck={false}
                  placeholder="https://..."
                  value={editor.url}
                  disabled={busy}
                  onChange={(event) => {
                    setValidationError('');
                    setEditor({ ...editor, url: event.target.value });
                  }}
                />
              </label>
            ) : (
              <label className="field settings-subscription-field">
                <span>节点链接</span>
                <textarea
                  name="subscription-links"
                  rows={4}
                  spellCheck={false}
                  placeholder="每行一条，支持 ss://、vmess://、vless://、trojan://、hysteria2://"
                  value={editor.nodeLinks}
                  disabled={busy}
                  onChange={(event) => {
                    setValidationError('');
                    setEditor({ ...editor, nodeLinks: event.target.value });
                  }}
                />
              </label>
            )}
          </div>

          <div className="subscription-editor-footer">
            <span className="subscription-editor-error" role="alert">
              {validationError}
            </span>
            <div className="subscription-editor-actions">
              <button
                type="button"
                className="secondary-button"
                disabled={busy && !onCancelSave}
                onClick={onCancelSave ?? closeEditor}
              >
                {onCancelSave ? '取消保存' : '取消'}
              </button>
              <button type="submit" className="wide-button" disabled={busy}>
                {busy && (busyLabel === '保存中' || busyLabel === '保存订阅中') ? '保存中' : '保存'}
              </button>
            </div>
          </div>
        </form>
      ) : (
        <div className="subscription-list-section">
          <div className="subscription-list-head">
            <span>订阅配置（{profiles.length}）</span>
            <div className="subscription-list-head-actions">
              <button
                type="button"
                className="secondary-button is-compact"
                disabled={busy}
                onClick={() => openNewEditor('manual')}
              >
                粘贴节点
              </button>
              <button
                type="button"
                className="wide-button is-compact"
                disabled={busy}
                onClick={() => openNewEditor('url')}
              >
                新增订阅
              </button>
            </div>
          </div>

          {profiles.length === 0 ? (
            <div className="subscription-empty">
              <p>尚未配置订阅或节点链接</p>
              <span>添加 URL 订阅或直接粘贴单节点链接后即可连接</span>
            </div>
          ) : (
            <div className="subscription-list" role="list" aria-label="订阅列表">
              {profiles.map((profile) => {
                const isActive = profile.id === activeProfileId;
                const info = formatSubscriptionInfo(
                  profile.userinfo ?? (isActive ? snapshot.subscriptionUserinfo : undefined)
                );
                const infoText = info ? formatSubscriptionCompactText(info) : '';
                return (
                  <div key={profile.id} className={`subscription-item${isActive ? ' is-active' : ''}`} role="listitem">
                    <div className="subscription-item-main">
                      <div className="subscription-item-title">
                        <strong title={profile.name}>{profile.name}</strong>
                        <span className="subscription-kind-tag">{profile.kind === 'manual' ? '节点' : '订阅'}</span>
                        {isActive && <span className="subscription-active-tag">当前</span>}
                      </div>
                      <div className="subscription-item-meta">
                        {typeof profile.nodeCount === 'number' && profile.nodeCount > 0 && (
                          <span>{profile.nodeCount} 节点</span>
                        )}
                        {infoText ? (
                          <span
                            className={
                              info?.expired
                                ? 'is-danger'
                                : info?.expiringSoon || info?.nearLimit
                                  ? 'is-warning'
                                  : undefined
                            }
                          >
                            {infoText}
                          </span>
                        ) : (
                          profile.url && (
                            <span className="subscription-item-url" title={profile.url}>
                              {formatUrlHost(profile.url)}
                            </span>
                          )
                        )}
                      </div>
                      {info?.percent !== undefined && (
                        <div className="subscription-quota-bar" aria-hidden="true">
                          <span
                            className={info.expired ? 'is-danger' : info.nearLimit ? 'is-warning' : undefined}
                            style={{ width: `${Math.max(2, info.percent)}%` }}
                          />
                        </div>
                      )}
                    </div>
                    <div className="subscription-item-actions">
                      {!isActive && onSelectProfile && profile.id !== 'legacy-local' && (
                        <button
                          type="button"
                          className="secondary-button is-tiny"
                          disabled={busy}
                          aria-label={`启用 ${profile.name}`}
                          onClick={() => onSelectProfile(profile.id)}
                        >
                          启用
                        </button>
                      )}
                      <button
                        type="button"
                        className="secondary-button is-tiny"
                        disabled={busy}
                        aria-label={`编辑 ${profile.name}`}
                        onClick={() => openEditEditor(profile)}
                      >
                        编辑
                      </button>
                      {onDeleteProfile && profile.id !== 'legacy-local' && (
                        <button
                          type="button"
                          className="secondary-button is-tiny is-danger-subtle"
                          disabled={busy}
                          aria-label={`删除 ${profile.name}`}
                          onClick={() => onDeleteProfile(profile.id)}
                        >
                          删除
                        </button>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}

      <div className="subscription-footer-controls">
        <SettingsSegmented
          label="后台刷新"
          value={snapshot.features.subscriptionRefreshIntervalHours}
          options={refreshIntervalOptions}
          disabled={busy}
          onChange={(next) => onSave({ subscriptionRefreshIntervalHours: next })}
        />
        <SettingsSegmented<RuleProfile>
          label={ruleLabel}
          value={snapshot.ruleProfile}
          options={ruleProfileOptions}
          disabled={busy || ruleLocked}
          onChange={(next) => onSave({ ruleProfile: next })}
        />
      </div>
    </div>
  );
}

function formatConfigSource(source: AppSnapshot['configSource']): string {
  if (source === 'user') return '单独配置';
  if (source === 'global') return '跟随全局';
  return '仅本机';
}

function formatManagedSourceDetail(snapshot: AppSnapshot): string {
  const source = formatConfigSource(snapshot.configSource);
  return source + (snapshot.canEditManagedConfig && snapshot.remoteConfigReady ? '，请在云服务中编辑' : '，只读');
}

function formatUrlHost(raw: string): string {
  try {
    return new URL(raw).host;
  } catch {
    return raw;
  }
}
