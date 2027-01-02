import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import packageJson from '../../package.json' with { type: 'json' };
import { publishedReleases, renderReleaseText, renderSitePages } from '../../scripts/site-pages.mjs';
import { parse } from 'yaml';
import { JSDOM } from 'jsdom';
import { publishedDownloads, readmeDownloads, published } from '../../scripts/publication.mjs';

describe('release publication', () => {
  it('serves a multi-size browser icon at the root of the published site', () => {
    const icon = readFileSync('docs/favicon.ico');
    expect(icon.readUInt32LE(0)).toBe(0x00010000);
    const count = icon.readUInt16LE(4);
    const sizes = new Set();
    for (let i = 0; i < count; i++) {
      const entry = 6 + 16 * i;
      const length = icon.readUInt32LE(entry + 8);
      const start = icon.readUInt32LE(entry + 12);
      expect(start).toBeGreaterThanOrEqual(6 + 16 * count);
      expect(length).toBeGreaterThan(0);
      expect(start + length).toBeLessThanOrEqual(icon.length);
      sizes.add(icon[entry] || 256);
    }
    expect(sizes.size).toBeGreaterThan(1);
  });

  it('resolves unified 2.x release URLs and rejects invalid version shapes', () => {
    const legacy = publishedDownloads({ windows: '1.8.7', macos: '1.8.21' });
    expect(legacy.winFile).toMatch(/\/v1\.8\.7\/YouYu-1\.8\.7-x64\.exe$/);
    expect(legacy.macFile).toMatch(/\/mac-v1\.8\.21\/YouYu-1\.8\.21-arm64\.dmg$/);

    const next = publishedDownloads({ version: '2.1.0' });
    expect(next.winPage).toBe(next.macPage);
    expect(next.winDownload).toBe('https://github.com/fishknowsss/YouYu/releases/download/v2.1.0/YouYu-2.1.0-x64.exe');
    expect(next.winMirror).toBe('https://dl.fishknowsss.com/v2.1.0/YouYu-2.1.0-x64.exe');
    expect(next.macFile).toMatch(/\/v2\.1\.0\/YouYu-2\.1\.0-arm64\.dmg$/);
    expect(readmeDownloads(next)).not.toMatch(/mac-v|-no\.exe|-in\.exe/);

    for (const invalid of [
      { version: '1.0.0' },
      { version: '2.0.0', macos: '2.1.0' },
      { windows: '2.0.0', macos: '2.0.0' },
      { version: '2.0.0/other' }
    ]) {
      expect(() => publishedDownloads(invalid)).toThrow();
    }
  });

  it('renders site templates without leftover placeholders and matches published downloads', () => {
    const release = publishedDownloads({ version: published.windows });
    for (const file of ['site/pages/index.html', 'site/pages/guide.html']) {
      expect(renderReleaseText(readFileSync(file, 'utf8'), release)).not.toContain('{{');
    }

    const indexHtml = readFileSync('docs/index.html', 'utf8');
    const index = JSDOM.fragment(indexHtml);
    const fallback = JSDOM.fragment(readFileSync('docs/download.html', 'utf8'));
    const readme = readmeDownloads(release);
    for (const [platform, extension, primary, secondary] of [
      ['win', '.exe', published.winFile, published.winMirror],
      ['mac', '.dmg', published.macDownload, published.macFile]
    ]) {
      const links = (root) =>
        [...root.querySelectorAll(`a[href$="${extension}"]`)].map((link) => link.getAttribute('href'));
      const cta = index.querySelector(`[data-platform-cta="${platform}"]`);
      expect(cta.getAttribute('href')).toBe(primary);
      const version = platform === 'mac' ? published.macos : published.windows;
      expect(cta.textContent).toContain(version);
      expect(index.querySelector(`#download [href="${primary}"]`).textContent).toContain(version);
      expect(links(index.querySelector('#download'))).toEqual([primary, secondary]);
      expect(links(fallback)).toEqual(platform === 'win' ? [primary, secondary] : [primary]);
      expect(readme.indexOf(primary)).toBeGreaterThan(-1);
      expect(readme.indexOf(secondary)).toBeGreaterThan(readme.indexOf(primary));
    }
    const revMatch = indexHtml.match(/data-screenshots-v="([a-f0-9]{10})"/);
    expect(revMatch).not.toBeNull();
    const screenshotUrls = [...indexHtml.matchAll(/screenshots\/mac\/[A-Za-z0-9._-]+\.webp(?:\?v=[a-f0-9]+)?/g)].map(
      (m) => m[0]
    );
    expect(screenshotUrls.length).toBeGreaterThanOrEqual(3);
    expect(screenshotUrls.every((url) => url.endsWith(`?v=${revMatch[1]}`))).toBe(true);
  });

  it('isolates the Ed25519 update key to assemble and keeps native builds unsigned', () => {
    for (const file of ['validate', 'build-desktop']) {
      const workflow = parse(readFileSync(`.github/workflows/${file}.yml`, 'utf8'));
      if (file === 'build-desktop') {
        expect(JSON.stringify(workflow.jobs.assemble)).toContain('secrets.YOUYU_UPDATE_PRIVATE_KEY');
        delete workflow.jobs.assemble;
      }
      expect(JSON.stringify(workflow)).not.toMatch(
        /PFX|P12|signtool|notarytool|YOUYU_MAC_SIGN_ID|YOUYU_UPDATE_PRIVATE_KEY/
      );
    }
  });

  it('keeps the sole candidate off the public site until promotion and rejects inconsistent histories', () => {
    const notes = (...tags) =>
      tags.map((tag) => `## [${tag}] - 2026-12-28\n\n### Changes\n- Release ${tag}\n`).join('\n');
    const entries = notes('2.5.0', '2.4.13', '2.4.12');
    expect(publishedReleases(entries, '2.5.0', '2.4.13').map((x) => x[1])).toEqual(['2.4.13', '2.4.12']);
    expect(publishedReleases(entries, '2.5.0', '2.5.0').map((x) => x[1])).toEqual(['2.5.0', '2.4.13', '2.4.12']);
    for (const [text, build, stable] of [
      [entries, '2.4.13', '2.4.13'],
      [entries, '2.5.0', '2.4.12'],
      [entries, '2.5.0', '2.4.14'],
      [notes('2.4.13', '2.5.0'), '2.4.13', '2.5.0'],
      [notes('2.5.0', '2.4.13', '2.5.0'), '2.5.0', '2.4.13']
    ])
      expect(() => publishedReleases(text, build, stable)).toThrow();
  });

  it('groups 2.x changelog sections by minor series without verification blocks and derives sitemap lastmod from CHANGELOG.md', async () => {
    const pages = await renderSitePages(readFileSync('site/pages/index.html', 'utf8'));
    const html = pages.get('index.html') ?? '';
    const sitemap = pages.get('sitemap.xml') ?? '';
    const changelog = readFileSync('CHANGELOG.md', 'utf8');
    const releaseMatches = [...changelog.matchAll(/^## \[([\d.]+)\] - (\d{4}-\d{2}-\d{2})/gm)];
    const major = published.windows.split('.')[0];
    const first = releaseMatches.findIndex(([, tag]) => tag === published.windows);
    expect(first).toBe(packageJson.version === published.windows ? 0 : 1);
    if (first) {
      // A pinned third-party package can have the same version as the next YouYu release.
      const foreignVersions = JSDOM.fragment(html).querySelectorAll('.note-row:not(.note-youyu) .note-client small');
      const collisions = [...foreignVersions].filter((el) => el.textContent === packageJson.version).length;
      for (const [path, content] of pages) {
        expect(content.split(packageJson.version).length - 1, path).toBe(path === 'index.html' ? collisions : 0);
      }
    }
    expect(html).toContain(`/blob/v${published.windows}/CHANGELOG.md`);
    const expectedTags = releaseMatches
      .slice(first)
      .map(([, tag]) => tag)
      .filter((tag) => tag.split('.')[0] === major);
    const expectedSeries = [...new Set(expectedTags.map((tag) => `${tag.split('.').slice(0, 2).join('.')}.0`))];
    const latestSeries = expectedSeries[0];
    const latestDate = releaseMatches[first]?.[2];

    expect(expectedTags.length).toBeGreaterThan(0);
    const detailsMatches = [...html.matchAll(/<details id="v([\d.]+)" class="changelog-group"( open)?>/g)];
    expect(detailsMatches.map((m) => m[1])).toEqual(expectedSeries);
    expect(detailsMatches[0]?.[1]).toBe(latestSeries);
    expect(detailsMatches[0]?.[2]).toBe(' open');
    expect(detailsMatches.slice(1).every((m) => !m[2])).toBe(true);
    for (const tag of expectedTags) {
      expect(html.match(new RegExp(`id="v${tag.replaceAll('.', '\\.')}"`, 'g'))).toHaveLength(1);
      expect(html).toContain(`/releases/tag/v${tag}"`);
    }
    expect(html).not.toMatch(/<h[34]>验证<\/h[34]>/);
    expect(sitemap).toContain(`<lastmod>${latestDate}</lastmod>`);
  });
});
