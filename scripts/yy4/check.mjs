import { withBrowserEvents } from '../../native/mygo/product/webview.mjs';
import { execFileSync } from 'node:child_process';
import { join } from 'node:path';
const out = join(process.env.RUNNER_TEMP,'frames');
withBrowserEvents(mod=>execFileSync('go',['-C','native/mygo','test',mod,'-count=1','-v','-run','^TestNative','.'],{stdio:'inherit',env:{...process.env,SNAPDIR:out,YOUYU_MIHOMO_DIR:join(process.cwd(),"native/mygo/.cache",process.platform==="win32"?"windows-check/resources":"mac-check/YouYu.app/Contents/Resources")}}));
import {writeFileSync} from 'node:fs'
import {dirname} from 'node:path'
withBrowserEvents(mod=>{
 const gpu=join(dirname(mod.slice('-modfile='.length)),'mygo/internal/raster')
 const overlay=join(process.env.RUNNER_TEMP,'raster-test.json')
 const Replace={[join(gpu,'yy_composite_test.go')]:join(import.meta.dirname,'composite_test.go')}
 writeFileSync(overlay,JSON.stringify({Replace}))
 execFileSync('go',['-C','native/mygo','test',mod,'-overlay',overlay,'-count=1','-v','-run','^TestBlendExactly$','github.com/egoist/mygo/internal/raster'],{stdio:'inherit'})
})
