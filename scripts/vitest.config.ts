import { readFileSync } from 'node:fs';
import { configDefaults, defineConfig } from 'vitest/config';

const packageJson = JSON.parse(readFileSync(new URL('../package.json', import.meta.url), 'utf8')) as {
  version?: string;
};

export default defineConfig({
  define: {
    __YOUYU_APP_VERSION__: JSON.stringify(packageJson.version ?? '0.0.0')
  },
  test: {
    hookTimeout: 15_000,
    testTimeout: 15_000,
    exclude: [
      ...configDefaults.exclude,
      'cloudflare/**/test/**',
      'docs/archive/**',
      '**/.cache/**',
      '**/out/**',
      'output/**',
      'release/**',
      'release-archive/**',
      'coverage/**'
    ],
    coverage: {
      provider: 'v8',
      enabled: process.env.YOUYU_TEST_COVERAGE === '1',
      reportsDirectory: 'coverage/critical',
      reporter: ['text', 'json-summary', 'lcov'],
      include: [
        'src/shared/**/*.ts',
        'src/renderer/app*.ts',
        'src/renderer/desktop/business.ts',
        'src/renderer/desktop/updatePresentation.ts'
      ],
      thresholds: {
        lines: 80,
        statements: 80,
        functions: 80,
        branches: 70
      }
    }
  }
});
