import type { PageKey } from '../components/AppShell';

const paths: Record<PageKey, string> = {
  home: 'M3 9.5 10 3l7 6.5V17H12v-5H8v5H3Z',
  nodes: 'M10 3a7 7 0 1 0 0 14 7 7 0 1 0 0-14M3 10h14M10 3a3.1 7 0 0 1 0 14 3.1 7 0 0 1 0-14',
  connections: 'M4 7h12m-3-3 3 3-3 3M16 13H4m3-3-3 3 3 3',
  traffic: 'M3 3v12q0 2 2 2h12M7 13V9m4 4V4m4 9V7',
  test: 'M2 10h4l2.3-5.4L12 15l2.1-5H18',
  petPreview:
    'M6 16c-2 0-2.4-2.4-.8-3.9L8 9.8c1.3-1.2 2.7-1.2 4 0l2.8 2.3c1.6 1.5 1.2 3.9-.8 3.9-1.4 0-2.2-.8-4-.8s-2.6.8-4 .8ZM4 8v.5M8 4.5v1M12 4.5v1M16 8v.5',
  settings: 'M3 5h5m4 0h5M3 10h9m4 0h1M3 15h2m4 0h8M8 3v4m4 1v4m-7 1v4'
};
export function NavIcon({ page }: { page: PageKey }) {
  return (
    <svg
      className="mac-nav-icon"
      aria-hidden="true"
      width="18"
      height="18"
      viewBox="0 0 20 20"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.55"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d={paths[page]} />
    </svg>
  );
}
