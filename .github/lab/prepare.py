from pathlib import Path
import os, subprocess, tarfile, zlib

if os.environ['APP_VERSION']=='2.4.10':
    subprocess.run(['node','--input-type=module','-e',"""
      import {readFileSync,writeFileSync} from 'node:fs';
      import {zstdDecompressSync} from 'node:zlib';
      const b=readFileSync('release/YouYu-2.4.10-x64.exe');
      const m=Buffer.from('YouYuWinZstd1'+String.fromCharCode(10));let found=false;
      for(let i=b.indexOf(m);i>=0;i=b.indexOf(m,i+1)){
        const pos=i+m.length;
        if(b.readUInt32LE(pos+8)!==0xfd2fb528)continue;
        const size=b.readUInt32LE(pos),raw=b.readUInt32LE(pos+4);
        const result=zstdDecompressSync(b.subarray(pos+8,pos+8+size),{maxOutputLength:raw});
        if(found||result.length!==raw)throw Error('invalid payload');
        writeFileSync('signed.tar',result);found=true;
      }
      if(!found)throw Error('missing payload');
    """],check=True)
elif os.environ['APP_VERSION']=='2.4.9':
    p=Path('release/YouYu-2.4.9-x64.exe').read_bytes()
    m=bytes.fromhex('1f8b08000000000002ff')
    assert p.count(m)==1
    z=zlib.decompressobj(31)
    d=z.decompress(p[p.index(m):],160*1024*1024)
    assert z.eof
    Path('signed.tar').write_bytes(d)
else:
    raise ValueError()
with tarfile.open('signed.tar',mode='r:') as t:
    assert all(m.isfile() for m in t)
    t.extractall('native/mygo/.cache/windows',filter='data')
