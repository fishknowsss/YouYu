import { DesktopMaterial } from '../desktop/Material';
import { NavIcon } from '../desktop/NavIcon';
import { useRef, type ReactNode } from 'react';
import { BrandMark } from './BrandMark';

declare const __YOUYU_APP_VERSION__: string;

export type PageKey = 'home' | 'nodes' | 'connections' | 'test' | 'petPreview' | 'settings';
export type UsageMode = 'easy' | 'advanced';

type AppShellProps = {
  page: PageKey;
  usageMode: UsageMode;
  inert?: boolean;
  children: ReactNode;
  onPageChange: (page: PageKey) => void;
  onAdvancedUnlock?: () => void;
  onCloudRequest?: () => void;
};

export function AppShell({
  page,
  usageMode,
  inert = false,
  children,
  onPageChange,
  onAdvancedUnlock,
  onCloudRequest
}: AppShellProps) {
  const navItems: Array<{ key: PageKey; label: string }> = [
    { key: 'home', label: '首页' },
    { key: 'nodes', label: '节点' },
    { key: 'connections', label: '连接' },
    { key: 'test', label: '测试' },
    { key: 'petPreview', label: '桌宠' },
    { key: 'settings', label: '设置' }
  ];
  const versionLabel = 'v' + __YOUYU_APP_VERSION__;
  const cloudUnlockClicks = useRef(0);
  const lastClick = useRef(0);

  function handleCloudUnlockClick() {
    const now = performance.now();
    if (now - lastClick.current > 1200) cloudUnlockClicks.current = 0;
    lastClick.current = now;
    cloudUnlockClicks.current += 1;
    if (cloudUnlockClicks.current < 7) return;

    cloudUnlockClicks.current = 0;
    onCloudRequest?.();
  }

  return (
    <div
      className={`app-shell ${usageMode === 'easy' ? 'easy-shell' : 'advanced-shell'}`}
      inert={inert}
      aria-hidden={inert || undefined}
    >
      {usageMode === 'advanced' && (
        <aside className="sidebar">
          <div className="brand-lockup">
            <BrandMark size="sm" />
            <div className="brand-text">
              <span>YouYu</span>
              <strong>有鱼</strong>
            </div>
          </div>
          <nav className="nav-list" aria-label="页面">
            <DesktopMaterial kind="selection" />
            {navItems.map((item) => (
              <button
                key={item.key}
                className={page === item.key ? 'active' : ''}
                aria-current={page === item.key ? 'page' : undefined}
                onClick={() => onPageChange(item.key)}
              >
                <NavIcon page={item.key} />
                {item.label}
              </button>
            ))}
          </nav>
          <button
            type="button"
            tabIndex={-1}
            className="version-chip"
            aria-label={`当前版本 ${versionLabel}`}
            onBlur={() => {
              cloudUnlockClicks.current = 0;
            }}
            onClick={handleCloudUnlockClick}
          >
            <span>{versionLabel}</span>
          </button>
        </aside>
      )}
      <main className="main-surface">{children}</main>
      {usageMode === 'easy' && onAdvancedUnlock && (
        <button
          type="button"
          className="advanced-unlock-hotspot"
          aria-label="进入专业视图"
          tabIndex={-1}
          onClick={onAdvancedUnlock}
        />
      )}
    </div>
  );
}
