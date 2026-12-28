import { execFileSync } from 'node:child_process';
import {
  constants,
  readFileSync,
  copyFileSync,
  unlinkSync,
  mkdirSync,
  mkdtempSync,
  writeFileSync,
  rmSync
} from 'node:fs';
import { availableParallelism } from 'node:os';
import { zstdCompressSync, zstdDecompressSync, constants as zlib } from 'node:zlib';
import { join, resolve, relative } from 'node:path';
import { verifyProduct } from './runtime.mjs';

const native = resolve(import.meta.dirname, '..');

function workDir() {
  const parent = join(native, '.cache');
  mkdirSync(parent, { recursive: true });
  return mkdtempSync(join(parent, 'win-build-'));
}

function resource(folder, version, setup) {
  if (!/^[1-9]\d*\.\d+\.\d+$/.test(version)) throw new Error('无效版本号');
  const numeric = version.replaceAll('.', ',') + ',0';
  const input = join(folder, 'version.rc');
  const output = join(folder, 'version_windows_amd64.syso');
  const name = setup ? 'YouYu Setup' : 'YouYu';
  writeFileSync(
    input,
    `1 ICON "assets/icon-windows.ico"
1 24 "product/windows.manifest"
1 VERSIONINFO
FILEVERSION ${numeric}
PRODUCTVERSION ${numeric}
FILEFLAGSMASK 0x3fL
FILEFLAGS 0
FILEOS 0x40004L
FILETYPE 1
BEGIN
 BLOCK "StringFileInfo"
 BEGIN
  BLOCK "040904b0"
  BEGIN
   VALUE "CompanyName", "Fishknowsss"
   VALUE "LegalCopyright", "Copyright (c) 2026 Fishknowsss"
   VALUE "FileDescription", "${name}"
   VALUE "InternalName", "${name}"
   VALUE "FileVersion", "${version}"
   VALUE "ProductVersion", "${version}"
   VALUE "ProductName", "YouYu"
   VALUE "OriginalFilename", "${name}.exe"
  END
 END
 BLOCK "VarFileInfo"
 BEGIN
  VALUE "Translation", 0x409, 1200
 END
END
`
  );
  execFileSync(
    'windres',
    ['--target', 'pe-x86-64', '-i', relative(native, input), '-O', 'coff', '-o', relative(native, output)],
    { cwd: native, windowsHide: true, stdio: 'pipe' }
  );
  return output;
}

export function withResource(version, build) {
  const folder = workDir();
  try {
    const file = resource(folder, version, false);
    // Go's native object archiver requires an on-disk .syso. Never
    // overwrite another build's resources or keep a stale local version.
    const target = join(native, 'version_windows_amd64.syso');
    copyFileSync(file, target, constants.COPYFILE_EXCL);
    try {
      build();
    } finally {
      unlinkSync(target);
    }
  } finally {
    rmSync(folder, { recursive: true, force: true });
  }
}

export function buildSetup(directory, version, output) {
  const folder = workDir();
  try {
    resource(folder, version, true);
    const archive = join(folder, 'payload.tar');
    verifyProduct(directory, version, archive);
    const raw = readFileSync(archive);
    const started = performance.now();
    const frame = zstdCompressSync(raw, {
      params: {
        [zlib.ZSTD_c_compressionLevel]: 19,
        [zlib.ZSTD_c_windowLog]: 23,
        // Keep a single checksummed frame and the installer's 8 MiB window.
        [zlib.ZSTD_c_nbWorkers]: Math.min(4, availableParallelism()),
        [zlib.ZSTD_c_jobSize]: 8 << 20,
        [zlib.ZSTD_c_checksumFlag]: 1
      }
    });
    if (!zstdDecompressSync(frame, { maxOutputLength: raw.length }).equals(raw))
      throw new Error('安装载荷压缩回读不一致');
    console.log('Zstd round trip', raw.length, frame.length, Math.round(performance.now() - started), 'ms');
    const sizes = Buffer.alloc(8);
    sizes.writeUInt32LE(frame.length);
    sizes.writeUInt32LE(raw.length, 4);
    writeFileSync(join(folder, 'payload.zst'), Buffer.concat([Buffer.from('YouYuWinZstd1\n'), sizes, frame]));
    writeFileSync(
      join(folder, 'main.go'),
      `package main
import (
  _ "embed"
  "os"
  "github.com/fishknowsss/YouYu/native/mygo/internal/install"
)
//go:embed payload.zst
var data string
func main() { os.Exit(install.WindowsSetup(data, "${version}")) }
`
    );
    execFileSync('go', ['build', '-trimpath', '-ldflags', '-s -w -buildid= -H=windowsgui', '-o', output, '.'], {
      cwd: folder,
      env: { ...process.env, CGO_ENABLED: '0' },
      stdio: 'inherit',
      windowsHide: true
    });
  } finally {
    rmSync(folder, { recursive: true, force: true });
  }
}
