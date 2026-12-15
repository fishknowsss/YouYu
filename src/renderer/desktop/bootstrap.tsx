import type { ReactNode } from 'react';
import { flushSync } from 'react-dom';
import { createRoot } from 'react-dom/client';
import { installNativeBridge } from './bridge';

export function mountDesktopRenderer(render: () => ReactNode) {
  const root = createRoot(document.getElementById('root') as HTMLElement);
  const show = (content: ReactNode) => flushSync(() => root.render(content));
  const params = new URLSearchParams(location.search);
  const main = params.get('native') === '1' && !params.has('view');
  if (main)
    show(
      <main className="renderer-snapshot-state" role="status">
        <h1>正在打开 YouYu</h1>
      </main>
    );

  void installNativeBridge()
    .then(() => show(render()))
    .catch((error: unknown) => {
      console.error('YouYu renderer initialization failed', error);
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
