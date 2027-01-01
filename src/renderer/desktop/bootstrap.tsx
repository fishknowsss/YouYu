import type { ComponentType, ReactNode } from 'react';
import { reportRendererError } from '../components/RendererErrorBoundary';
import { flushSync } from 'react-dom';
import { createRoot } from 'react-dom/client';
import { installNativeBridge } from './bridge';

export function mountDesktopRenderer(render: (Window: ComponentType) => ReactNode) {
  const bridge = installNativeBridge();
  const root = createRoot(document.getElementById('root') as HTMLElement);
  const show = (content: ReactNode) => flushSync(() => root.render(content));
  const params = new URLSearchParams(location.search);
  const main = params.get('native') === '1' && !params.has('view');
  // The window stays transparent until the first paint. Avoid a throwaway
  // React commit on fast launches, retaining a status for slow bridge setup.
  const pending = main
    ? window.setTimeout(() => {
        show(
          <main className="renderer-snapshot-state" role="status">
            <h1>正在打开 YouYu</h1>
          </main>
        );
      }, 150)
    : undefined;

  void bridge
    .then((Window) => {
      clearTimeout(pending);
      show(render(Window));
    })
    .catch((error: unknown) => {
      clearTimeout(pending);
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
