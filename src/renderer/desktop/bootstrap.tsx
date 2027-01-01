import type { ComponentType, ReactNode } from 'react';
import { reportRendererError } from '../components/RendererErrorBoundary';
import { flushSync, preload } from 'react-dom';
import iconUrl from '../assets/youyu-icon.png';
import { createRoot } from 'react-dom/client';
import { installNativeBridge } from './bridge';

export function mountDesktopRenderer(render: (Window: ComponentType) => ReactNode) {
  const bridge = installNativeBridge();
  const root = createRoot(document.getElementById('root') as HTMLElement);
  const show = (content: ReactNode) => flushSync(() => root.render(content));
  const params = new URLSearchParams(location.search);
  const main = params.get('native') === '1' && !params.has('view');
  if (main) {
    // Fetch the first visible icon while the native role and initial snapshot
    // are in flight. The visible image must still decode and paint.
    preload(iconUrl, { as: 'image', fetchPriority: 'high' });
    show(
      <main className="renderer-snapshot-state" role="status">
        <h1>正在打开 YouYu</h1>
      </main>
    );
  }

  void bridge
    .then((Window) => show(render(Window)))
    .catch((error: unknown) => {
      reportRendererError(error);
      if (!main) return;
      show(
        <main className="renderer-snapshot-state" role="alert">
          <h1>YouYu 打开失败</h1>
          <button type="button" className="wide-button" onClick={() => location.reload()}>
            重新载入
          </button>
        </main>
      );
    });
}
