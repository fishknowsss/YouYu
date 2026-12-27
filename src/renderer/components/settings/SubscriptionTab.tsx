import { classifySubscriptionURL, validLocalSubscriptionURL, validSubscriptionURL } from '../../../shared/subscription';
import { useContext, useEffect, useRef, useState } from 'react';
import type {
  AppSettingsInput,
  AppSnapshot,
  RuleProfile,
  SubscriptionProfile,
  SubscriptionProfileInput
} from '../../../shared/ipc';
import type { OperationKind } from '../../actionMessages';
import { SubscriptionChanges } from './SubscriptionChanges';
import { SettingsControlState, SettingsSegmented } from '../../desktop/SettingsControls';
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

type SubscriptionEditorKind = 'url' | 'manual' | 'yaml';

type SubscriptionEditorState = {
  id?: string;
  kind: SubscriptionEditorKind;
  name: string;
  url: string;
  allowLocal: boolean;
  nodeLinks: string;
  yamlContent: string;
  yamlFileName: string;
  hasExistingYaml?: boolean;
};

type SubscriptionTabProps = {
  snapshot: AppSnapshot;
  busy: boolean;
  operationKind?: OperationKind;
  focusNonce?: number;
  takeNodeDraft?: () => string;
  focusKind?: 'url' | 'manual';
  onSave: (settings: AppSettingsInput) => void;
  onCancelSave?: () => void;
  onSaveProfile?: (input: SubscriptionProfileInput) => Promise<boolean>;
  onRestoreProfile?: (id: string) => void;
  onSelectProfile?: (id: string) => void;
  onDeleteProfile?: (id: string) => void;
};

export function SubscriptionTab({
  snapshot,
  busy,
  operationKind,
  focusNonce = 0,
  takeNodeDraft,
  focusKind = 'url',
  onSave,
  onCancelSave,
  onSaveProfile,
  onRestoreProfile,
  onSelectProfile,
  onDeleteProfile
}: SubscriptionTabProps) {
  const { locked } = useContext(SettingsControlState);
  const [editor, setEditor] = useState<SubscriptionEditorState | null>(null);
  const [validationError, setValidationError] = useState('');
  const [pendingDeleteId, setPendingDeleteId] = useState<string | null>(null);
  const primaryFieldRef = useRef<HTMLInputElement>(null);
  const yamlFileInputRef = useRef<HTMLInputElement>(null);
  const cancelDeleteButtonRef = useRef<HTMLButtonElement>(null);
  const handledFocusNonce = useRef(0);

  const hasStoredProfiles = Boolean(snapshot.subscriptions && snapshot.subscriptions.length > 0);
  const profiles: SubscriptionProfile[] = hasStoredProfiles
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
  const activeProfileId = hasStoredProfiles ? snapshot.activeSubscriptionId?.trim() || '' : (profiles[0]?.id ?? '');
  const hasMatchedActiveProfile = Boolean(
    activeProfileId && profiles.some((profile) => profile.id === activeProfileId)
  );
  const confirmingDeleteId =
    pendingDeleteId && profiles.some((profile) => profile.id === pendingDeleteId) ? pendingDeleteId : null;
  const editorOpenKey = editor ? (editor.id ?? '__new__') : null;

  useEffect(() => {
    if (confirmingDeleteId) {
      cancelDeleteButtonRef.current?.focus();
    }
  }, [confirmingDeleteId]);

  useEffect(() => {
    if (!focusNonce || focusNonce === handledFocusNonce.current) return;
    handledFocusNonce.current = focusNonce;
    const links = takeNodeDraft?.() ?? '';
    setValidationError('');
    setPendingDeleteId(null);
    setEditor(
      (current) =>
        (links ? null : current) ?? {
          kind: focusKind,
          name: links ? '剪贴板节点' : '',
          url: '',
          allowLocal: false,
          nodeLinks: links,
          yamlContent: '',
          yamlFileName: ''
        }
    );
  }, [focusKind, focusNonce, takeNodeDraft]);

  useEffect(() => {
    if (editorOpenKey) {
      primaryFieldRef.current?.focus();
    }
  }, [editorOpenKey]);

  function openNewEditor(kind: SubscriptionEditorKind = 'url') {
    setValidationError('');
    setPendingDeleteId(null);
    setEditor({
      kind,
      name: '',
      url: '',
      allowLocal: false,
      nodeLinks: '',
      yamlContent: '',
      yamlFileName: ''
    });
  }

  function openEditEditor(profile: SubscriptionProfile) {
    setValidationError('');
    setPendingDeleteId(null);
    setEditor({
      id: profile.id === 'legacy-local' ? undefined : profile.id,
      kind: profile.kind,
      name: profile.name,
      url: profile.url ?? '',
      allowLocal: Boolean(profile.allowLocal),
      nodeLinks: profile.nodeLinks ?? '',
      yamlContent: '',
      yamlFileName: '',
      hasExistingYaml: profile.kind === 'yaml'
    });
  }

  function closeEditor() {
    setValidationError('');
    setEditor(null);
  }

  async function handleYamlFileSelected(event: React.ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    event.target.value = '';
    if (!file || !editor) return;
    if (file.size > 1_500_000) {
      setValidationError('YAML 配置文件大小不能超过 1.5 MB');
      return;
    }
    try {
      const content = await file.text();
      if (!content.trim()) {
        setValidationError('所选 YAML 文件为空');
        return;
      }
      const inferredName = file.name.replace(/\.(ya?ml|txt)$/i, '').slice(0, 60);
      setValidationError('');
      setEditor({
        ...editor,
        name: editor.name.trim() ? editor.name : inferredName || '本地配置',
        yamlContent: content,
        yamlFileName: file.name
      });
    } catch {
      setValidationError('无法读取所选 YAML 文件');
    }
  }

  async function submitEditor(event: React.FormEvent) {
    event.preventDefault();
    if (!editor || busy) return;
    const name = editor.name.trim();
    if (!name) {
      setValidationError('请填写订阅名称');
      return;
    }
    const shouldActivate = !editor.id || !hasMatchedActiveProfile || editor.id === activeProfileId;
    if (editor.kind === 'url') {
      const url = editor.url.trim();
      const urlKind = classifySubscriptionURL(url);
      if (urlKind === 'invalid') {
        setValidationError('请填写有效的订阅地址');
        return;
      }
      if (urlKind === 'local-or-http') {
        if (!editor.allowLocal || !validLocalSubscriptionURL(url)) {
          setValidationError('本地/内网或 HTTP 订阅需勾选下方确认框后方可保存');
          return;
        }
      } else if (!validSubscriptionURL(url)) {
        setValidationError('请填写有效的 HTTPS 订阅地址');
        return;
      }
      setValidationError('');
      if (onSaveProfile) {
        const ok = await onSaveProfile({
          id: editor.id,
          name,
          kind: 'url',
          url,
          allowLocal: urlKind === 'local-or-http' ? true : undefined,
          activate: shouldActivate
        });
        if (ok) setEditor(null);
      } else {
        onSave({ subscriptionUrl: url });
        setEditor(null);
      }
      return;
    }

    if (editor.kind === 'yaml') {
      const yamlContent = editor.yamlContent.trim();
      if (!yamlContent && !editor.hasExistingYaml) {
        setValidationError('请选择本地 Clash YAML 配置文件');
        return;
      }
      setValidationError('');
      if (onSaveProfile) {
        const ok = await onSaveProfile({
          id: editor.id,
          name,
          kind: 'yaml',
          ...(yamlContent ? { yamlContent } : {}),
          activate: shouldActivate
        });
        if (ok) setEditor(null);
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
        activate: shouldActivate
      });
      if (ok) setEditor(null);
    }
  }

  const editorUrlKind = editor?.kind === 'url' ? classifySubscriptionURL(editor.url) : 'invalid';
  const showLocalConfirm = editor?.kind === 'url' && (editorUrlKind === 'local-or-http' || editor.allowLocal);

  return (
    <div className="settings-tab-stack settings-subscription-tab">
      {editor ? (
        <form className="subscription-editor" onSubmit={(event) => void submitEditor(event)}>
          <div className="subscription-editor-head">
            <strong>{editor.id ? '编辑订阅' : '新增订阅'}</strong>
            <div className="subscription-kind-switch" role="group" aria-label="订阅来源类型">
              <button
                type="button"
                className={editor.kind === 'url' ? 'active' : undefined}
                aria-pressed={editor.kind === 'url'}
                disabled={locked}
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
                disabled={locked}
                onClick={() => {
                  setValidationError('');
                  setEditor({ ...editor, kind: 'manual' });
                }}
              >
                粘贴节点
              </button>
              <button
                type="button"
                className={editor.kind === 'yaml' ? 'active' : undefined}
                aria-pressed={editor.kind === 'yaml'}
                disabled={locked}
                onClick={() => {
                  setValidationError('');
                  setEditor({ ...editor, kind: 'yaml' });
                }}
              >
                本地 YAML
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
                placeholder={
                  editor.kind === 'url'
                    ? '例如：主力订阅'
                    : editor.kind === 'yaml'
                      ? '例如：本地 Clash 配置'
                      : '例如：自建节点'
                }
                value={editor.name}
                disabled={locked}
                onChange={(event) => {
                  setValidationError('');
                  setEditor({ ...editor, name: event.target.value });
                }}
              />
            </label>

            {editor.kind === 'url' ? (
              <>
                <label className="field settings-subscription-field">
                  <span>订阅地址</span>
                  <input
                    name="subscription-url"
                    type="text"
                    autoComplete="off"
                    spellCheck={false}
                    placeholder="https://... 或本机/局域网订阅地址"
                    value={editor.url}
                    disabled={locked}
                    onChange={(event) => {
                      const nextUrl = event.target.value;
                      setValidationError('');
                      setEditor({
                        ...editor,
                        url: nextUrl,
                        allowLocal: classifySubscriptionURL(nextUrl) === 'public-https' ? false : editor.allowLocal
                      });
                    }}
                  />
                </label>
                {showLocalConfirm && (
                  <label className="subscription-local-confirm">
                    <input
                      type="checkbox"
                      checked={editor.allowLocal}
                      disabled={locked}
                      onChange={(event) => {
                        setValidationError('');
                        setEditor({ ...editor, allowLocal: event.target.checked });
                      }}
                    />
                    <span>确认允许访问本机 / 局域网 / HTTP 订阅地址（仅用于受信任的本地或自托管服务）</span>
                  </label>
                )}
              </>
            ) : editor.kind === 'yaml' ? (
              <div className="field settings-subscription-field">
                <span>Clash / Mihomo 配置文件</span>
                <div className="subscription-yaml-picker">
                  <input
                    ref={yamlFileInputRef}
                    type="file"
                    accept=".yaml,.yml,text/yaml,text/plain"
                    className="visually-hidden"
                    aria-label="选择本地 YAML 配置文件"
                    disabled={locked}
                    onChange={(event) => void handleYamlFileSelected(event)}
                  />
                  <button
                    type="button"
                    className="secondary-button is-compact"
                    disabled={locked}
                    onClick={() => yamlFileInputRef.current?.click()}
                  >
                    {editor.yamlFileName || editor.hasExistingYaml ? '重新选择 YAML 文件' : '选择本地 YAML 文件'}
                  </button>
                  <span className="subscription-yaml-meta">
                    {editor.yamlFileName
                      ? `已载入：${editor.yamlFileName}（${Math.max(1, Math.round(editor.yamlContent.length / 1024))} KB）`
                      : editor.hasExistingYaml
                        ? '已保留现有本地 YAML 配置，不重新选择可直接修改名称'
                        : '支持标准 Clash / Mihomo .yaml / .yml 文件，离线导入零网络请求'}
                  </span>
                </div>
              </div>
            ) : (
              <label className="field settings-subscription-field">
                <span>节点链接</span>
                <textarea
                  name="subscription-links"
                  rows={4}
                  spellCheck={false}
                  placeholder="每行一条，支持 ss://、vmess://、vless://、trojan://、hysteria2://"
                  value={editor.nodeLinks}
                  disabled={locked}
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
                disabled={locked && !onCancelSave}
                onClick={onCancelSave ?? closeEditor}
              >
                {onCancelSave ? '取消保存' : '取消'}
              </button>
              <button type="submit" className="wide-button" disabled={busy}>
                {busy && (operationKind === 'save-settings' || operationKind === 'save-subscription')
                  ? '保存中'
                  : '保存'}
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
                disabled={locked}
                onClick={() => openNewEditor('yaml')}
              >
                导入 YAML
              </button>
              <button
                type="button"
                className="secondary-button is-compact"
                disabled={locked}
                onClick={() => openNewEditor('manual')}
              >
                粘贴节点
              </button>
              <button
                type="button"
                className="wide-button is-compact"
                disabled={locked}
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
                const isActive = Boolean(activeProfileId && profile.id === activeProfileId);
                const isConfirmingDelete = confirmingDeleteId === profile.id;
                const info = formatSubscriptionInfo(isActive ? snapshot.subscriptionUserinfo : profile.userinfo);
                const infoText = info ? formatSubscriptionCompactText(info) : '';
                const tone = info && info.budget.tone !== 'success' ? `is-${info.budget.tone}` : undefined;
                return (
                  <div
                    key={profile.id}
                    className={`subscription-item${isActive ? ' is-active' : ''}${isConfirmingDelete ? ' is-confirming-delete' : ''}`}
                    role="listitem"
                    onKeyDown={
                      isConfirmingDelete
                        ? (event) => {
                            if (event.key === 'Escape') {
                              event.preventDefault();
                              setPendingDeleteId(null);
                            }
                          }
                        : undefined
                    }
                  >
                    <div className="subscription-item-main">
                      <div className="subscription-item-title">
                        <strong title={profile.name}>{profile.name}</strong>
                        <span className="subscription-kind-tag">
                          {profile.kind === 'manual' ? '节点' : profile.kind === 'yaml' ? 'YAML' : '订阅'}
                        </span>
                        {profile.allowLocal && <span className="subscription-kind-tag">本地/HTTP</span>}
                        {isActive && <span className="subscription-active-tag">当前</span>}
                      </div>
                      <div className="subscription-item-meta">
                        {typeof profile.nodeCount === 'number' && profile.nodeCount > 0 && (
                          <span>{profile.nodeCount} 节点</span>
                        )}
                        {infoText ? (
                          <span className={tone}>{infoText}</span>
                        ) : (
                          profile.url && <span className="subscription-item-url">{formatUrlHost(profile.url)}</span>
                        )}
                      </div>
                      {info?.remainingPercent !== undefined && (
                        <div className="subscription-quota-bar" aria-hidden="true">
                          <span className={tone} style={{ width: `${info.remainingPercent}%` }} />
                        </div>
                      )}
                    </div>
                    <div className="subscription-item-actions">
                      {isConfirmingDelete && onDeleteProfile ? (
                        <>
                          <span className="subscription-delete-prompt" role="status">
                            确认删除？
                          </span>
                          <button
                            ref={cancelDeleteButtonRef}
                            type="button"
                            className="secondary-button is-tiny"
                            disabled={locked}
                            onClick={() => setPendingDeleteId(null)}
                          >
                            取消
                          </button>
                          <button
                            type="button"
                            className="secondary-button is-tiny is-danger-confirm"
                            disabled={busy}
                            aria-label={`确认删除 ${profile.name}`}
                            onClick={() => {
                              setPendingDeleteId(null);
                              onDeleteProfile(profile.id);
                            }}
                          >
                            确认删除
                          </button>
                        </>
                      ) : (
                        <>
                          {isActive && snapshot.subscriptionDiff && (
                            <SubscriptionChanges
                              key={`${snapshot.subscriptionDiff.updatedAt}-${!!snapshot.subscriptionDiff.pending}`}
                              diff={snapshot.subscriptionDiff}
                              busy={busy}
                              onRestore={onRestoreProfile ? () => onRestoreProfile(profile.id) : undefined}
                            />
                          )}
                          {!isActive && onSelectProfile && profile.id !== 'legacy-local' && (
                            <button
                              type="button"
                              className="secondary-button is-tiny"
                              disabled={busy}
                              aria-label={`启用 ${profile.name}`}
                              onClick={() => {
                                setPendingDeleteId(null);
                                onSelectProfile(profile.id);
                              }}
                            >
                              启用
                            </button>
                          )}
                          <button
                            type="button"
                            className="secondary-button is-tiny"
                            disabled={locked}
                            aria-label={`编辑 ${profile.name}`}
                            onClick={() => openEditEditor(profile)}
                          >
                            编辑
                          </button>
                          {onDeleteProfile && profile.id !== 'legacy-local' && (
                            <button
                              type="button"
                              className="secondary-button is-tiny is-danger-subtle"
                              disabled={locked}
                              aria-label={`删除 ${profile.name}`}
                              onClick={() => setPendingDeleteId(profile.id)}
                            >
                              删除
                            </button>
                          )}
                        </>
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
          field="subscriptionRefreshIntervalHours"
          onChange={(next) => onSave({ subscriptionRefreshIntervalHours: next })}
        />
        <SettingsSegmented<RuleProfile>
          label="规则来源"
          value={snapshot.ruleProfile}
          options={ruleProfileOptions}
          field="ruleProfile"
          onChange={(next) => onSave({ ruleProfile: next })}
        />
      </div>
    </div>
  );
}

function formatUrlHost(raw: string): string {
  try {
    return new URL(raw).host;
  } catch {
    return '订阅地址';
  }
}
