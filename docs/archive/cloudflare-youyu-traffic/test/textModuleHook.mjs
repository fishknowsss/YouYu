import { readFileSync } from 'node:fs';
import { registerHooks } from 'node:module';
import { fileURLToPath } from 'node:url';

registerHooks({
  load(url, context, nextLoad) {
    if (url.startsWith('file://') && (url.endsWith('.css') || url.endsWith('.client.js'))) {
      const source = readFileSync(fileURLToPath(url), 'utf8');
      return {
        format: 'module',
        source: `export default ${JSON.stringify(source)};`,
        shortCircuit: true
      };
    }
    return nextLoad(url, context);
  }
});
