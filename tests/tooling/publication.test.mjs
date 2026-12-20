import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { renderReleaseText } from '../../scripts/site-pages.mjs';
import { parse } from 'yaml';
import { publishedDownloads, readmeDownloads, published } from '../../scripts/publication.mjs';

describe('two public downloads', () => {
  it('uses the historic Mac tag only for 1.x, and one tag after migration', () => {
    const legacy = publishedDownloads({ windows: '1.8.7', macos: '1.8.21' });
    expect(legacy.winFile).toMatch(/\/v1\.8\.7\/YouYu-1\.8\.7-x64\.exe$/);
    expect(legacy.macFile).toMatch(/\/mac-v1\.8\.21\/YouYu-1\.8\.21-arm64\.dmg$/);
    const next = publishedDownloads({ version: '2.1.0' });
    expect(next.winPage).toBe(next.macPage);
    expect(next.macFile).toMatch(/\/v2\.1\.0\/YouYu-2\.1\.0-arm64\.dmg$/);
    expect(readmeDownloads(next)).not.toMatch(/mac-v|-no\.exe|-in\.exe/);
    for (const invalid of [
      { version: '1.0.0' },
      { version: '2.0.0', macos: '2.1.0' },
      { windows: '2.0.0', macos: '2.0.0' },
      { version: '2.0.0/other' }
    ])
      expect(() => publishedDownloads(invalid)).toThrow();
  });

  it('switches instructions and release links with the actual public version', () => {
    const guide = readFileSync('site/pages/guide.html', 'utf8');
    const legacy = renderReleaseText(guide, publishedDownloads({ windows: '1.8.7', macos: '1.8.21' }));
    expect(legacy).toContain('完成使用登记');
    const release = publishedDownloads({ version: '2.0.2' });
    const next = renderReleaseText(guide, release);
    expect(next).toContain('准备订阅地址后即可开始连接');
    expect(next).toContain('窗口顶部');
    expect(next).toContain('2.0.0 和 2.0.1 可在应用内更新到 2.0.2');
    expect(next).toContain('macOS 1.8.21 支持直接迁移');
    expect(next).toContain('Windows 1.x 需要首次运行安装包');
    const home = readFileSync('docs/index.html', 'utf8');
    expect(home).not.toContain('SHA256');
    expect(home).not.toContain('未经 Apple 公证');
    expect(home).not.toContain('未知发布者');
    for (const name of ['download', 'guide', 'changelog']) {
      expect(home).toContain('id="' + name + '"');
      expect(home).toContain('href="#' + name + '"');
      expect(home).not.toContain('href="' + name + '.html');
      expect(readFileSync('docs/' + name + '.html', 'utf8')).toContain("location.hash || '#" + name + "'");
    }
    expect(legacy).not.toContain('未经 Apple 公证');
    expect(next).not.toMatch(/完成使用登记|20 秒|点击窗口左下角|WinHTTP|\{\{/);
    const index = renderReleaseText(readFileSync('site/pages/index.html', 'utf8'), release);
    expect(index.match(new RegExp(release.winPage.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'g'))).toHaveLength(2);
    expect(index).not.toContain('{{');
  });

  it('does not distribute the development build or an alternative desktop channel', () => {
    const pkg = JSON.parse(readFileSync('package.json', 'utf8'));
    expect(pkg.main).toBeUndefined();
    expect(pkg.dependencies).toBeUndefined();
    expect(Object.keys(pkg.devDependencies).filter((k) => k.includes('electron'))).toEqual([]);
    expect(Object.keys(pkg.scripts).filter((k) => /:(team|in|no|no-pet|local)$/.test(k))).toEqual([]);
    for (const file of ['docs/index.html', 'docs/download.html']) {
      const html = readFileSync(file, 'utf8');
      const files = [...html.matchAll(/href="([^"]+\/releases\/download\/[^"]+)"/g)].map((m) => m[1]);
      expect([...new Set(files)].sort()).toEqual([published.macFile, published.winFile].sort());
      expect(html).not.toContain('无桌宠版');
    }
  });
  it.each([
    ['validate', 'desktop'],
    ['build-desktop', 'build']
  ])('keys the %s Go cache on both desktop and pinned core inputs', (name, job) => {
    const workflow = parse(readFileSync(`.github/workflows/${name}.yml`, 'utf8'));
    const setup = workflow.jobs[job].steps.find((step) => step.uses?.startsWith('actions/setup-go@'));
    expect(setup.with['cache-dependency-path'].trim().split(/\s+/)).toEqual(
      expect.arrayContaining(['native/mygo/go.sum', 'resources/mihomo/manifest.json'])
    );
  });

  it('authenticates GitHub metadata reads before and after publication', () => {
    const workflow = parse(readFileSync('.github/workflows/publish-github-release.yml', 'utf8'));
    const steps = workflow.jobs.publish.steps;
    for (const command of ['npm run release:network:preflight', 'npm run release:verify:remote']) {
      const step = steps.find((item) => item.run === command);
      expect(step.env?.GH_TOKEN).toBe('${{ github.token }}');
    }
  });

  it('builds without platform certificates and isolates the update key from both native builds', () => {
    for (const [file, job] of [
      ['validate', 'desktop'],
      ['build-desktop', 'build']
    ]) {
      const workflow = parse(readFileSync(`.github/workflows/${file}.yml`, 'utf8'));
      const build = JSON.stringify(workflow.jobs[job]);
      expect(build).not.toMatch(/PFX|P12|signtool|notarytool|YOUYU_MAC_SIGN_ID|YOUYU_UPDATE_PRIVATE_KEY/);
      for (const step of ['npm run dist:desktop', 'YOUYU_TEST_SETUP=', 'TestMacDistribution'])
        expect(build).toContain(step);
      if (file === 'build-desktop')
        expect(JSON.stringify(workflow.jobs.assemble)).toContain('secrets.YOUYU_UPDATE_PRIVATE_KEY');
    }
  });

  it('validates the shared application natively on Windows and Mac', () => {
    const workflow = parse(readFileSync('.github/workflows/validate.yml', 'utf8'));
    const job = workflow.jobs.desktop;
    expect(job.strategy.matrix.os).toEqual(
      expect.arrayContaining([expect.stringMatching(/^windows-/), expect.stringMatching(/^macos-/)])
    );
    const commands = job.steps.map((s) => s.run).filter(Boolean);
    for (const cmd of [
      'npm ci',
      'npm run build:core',
      'npm run validate:mihomo',
      'npm test',
      'npm run vet',
      'npm run test:race',
      'npm run test:window',
      'npm run test:product',
      'npm run test:mac:suite'
    ])
      expect(commands).toContain(cmd);
    expect(job.steps.find((s) => s.run === 'npm test').env.YOUYU_TEST_COVERAGE).toBe('1');
    expect(commands).not.toContain('npm run test:coverage');
    expect(commands.indexOf('npm run test:race')).toBeLessThan(commands.indexOf('npm run test:window'));
    expect(job.steps.find((s) => s.run === 'npm run test:window').env).toMatchObject({
      YOUYU_VERIFY_HIBERNATE: '1',
      YOUYU_VERIFY_EXPANDED: '1',
      YOUYU_USE_BUILT: '1'
    });
    expect(commands.join('\n')).not.toMatch(/--no-file-parallelism|--retry|(?:^|\s)git push/);
    const cleanup = workflow.jobs['windows-cleanup'];
    expect(cleanup['runs-on']).toMatch(/^windows-/);
    const boundary = cleanup.steps.find((step) => step.run?.includes('TestRetiringMappedImage'));
    expect(boundary.shell).toBe('cmd');
    expect(boundary.run).toContain('TestPowerShell51CleanupEnvironment');
    expect(boundary.run).toContain('set "YOUYU_PS_BOUNDARY=1"');
    expect(commands.join('\n')).toContain('call npm run test:install');
  });

  it('checks the embedded Windows payload through the same standard-user entry as Validate', () => {
    const build = parse(readFileSync('.github/workflows/build-desktop.yml', 'utf8'));
    const commands = build.jobs.build.steps.map((s) => s.run);
    expect(commands.indexOf('npm run validate:mihomo')).toBeGreaterThan(commands.indexOf('npm run build:core'));
    expect(commands.indexOf('npm run validate:mihomo')).toBeLessThan(commands.indexOf('npm run dist:desktop'));
    const step = build.jobs.build.steps.find((s) => s.run?.includes('YOUYU_TEST_SETUP='));
    expect(step.if).toBe("runner.os == 'Windows'");
    expect(step.run).toContain('YouYu-%GITHUB_REF_NAME:~1%-x64.exe');
    expect(step.run).toContain('call npm run test:install');
    expect(step.run).toContain('set "YOUYU_USE_BUILT=1"');
    expect(step.run).toContain('call npm run test:product');
    expect(step.run).not.toContain('TestWindowsInstallLifecycle');
    const inherited = build.jobs.build.steps.find((s) => s.run?.includes('TestWindowsInstallLifecycle'));
    expect(inherited.if).toBe("runner.os == 'Windows'");
    expect(inherited.run).toContain('YOUYU_TEST_SETUP=');
    expect(inherited.run).toContain('windows-release');
  });

  it('gates the uploaded Mac files on the native distribution check for the tag', () => {
    const build = parse(readFileSync('.github/workflows/build-desktop.yml', 'utf8'));
    const steps = build.jobs.build.steps;
    const check = steps.findIndex((s) => s.run?.includes('TestMacDistribution'));
    expect(check).toBeGreaterThan(steps.findIndex((s) => s.run === 'npm run dist:desktop'));
    expect(check).toBeLessThan(steps.findIndex((s) => s.uses?.startsWith('actions/upload-artifact@')));
    expect(steps[check].if).toBe("runner.os == 'macOS'");
    expect(steps[check].run).toContain('YOUYU_TEST_MAC_DIST="$GITHUB_WORKSPACE/out/desktop/mac-arm64"');
    expect(steps[check].run).toContain('YOUYU_TEST_MAC_VERSION="${GITHUB_REF_NAME#v}"');
  });
});
