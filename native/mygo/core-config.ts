import { readFile } from 'node:fs/promises';
import { parse, stringify } from 'yaml';
import { buildMihomoConfig } from '../../src/main/mihomo/config';

let text = '';
for await (const chunk of process.stdin) {
  text += chunk;
  if (text.length > 64 * 1024) throw new Error('Core config request too large');
}
const input = JSON.parse(text);
const subscriptionConfigText = await readFile(input.subscriptionPath, 'utf8');
const parsed = parse(subscriptionConfigText);
// This first slice accepts self-contained local configs only. Provider fetching
// and remote-owned rule policies remain with the existing Electron runtime.
if (
  !parsed ||
  !Array.isArray(parsed.proxies) ||
  !parsed.proxies.length ||
  parsed['proxy-providers'] ||
  parsed['rule-providers']
) {
  throw new Error('Use a local YAML file with inline proxies and no remote providers');
}
const config = parse(
  buildMihomoConfig({
    subscriptionUrl: '',
    subscriptionConfigText,
    secret: input.secret,
    mixedPort: input.mixedPort,
    controllerPort: input.controllerPort,
    dnsPort: input.dnsPort,
    mode: input.mode,
    strategy: 'manual',
    ruleProfile: 'subscription',
    systemProxyEnabled: false,
    dnsEnhanced: false,
    snifferEnabled: false,
    tunEnabled: false,
    allowLan: false
  })
);
// A development listener must be loopback-only even if a supplied subscription
// contains additional inbound options. Omit process/TUN/OS proxy integration.
config['bind-address'] = '127.0.0.1';
process.stdout.write(stringify(config));
