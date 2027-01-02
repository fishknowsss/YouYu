from pathlib import Path
import os
assert os.environ['RUNNER_ENVIRONMENT']=='github-hosted'
p=Path('native/mygo/main.go')
s=p.read_text()
old='configureMainChrome(w)\n\treturn w'
assert s.count(old)==1
p.write_text(s.replace(old,'configureMainChrome(w)\n\tgo yyLayout(w)\n\treturn w'))
p.with_name('zz_yy_layout.go').write_bytes(Path(__file__).with_name('layout.go').read_bytes())
if p.with_name("native_view.go").exists():
 probe=p.with_name('zz_yy_layout.go')
 probe.write_text(probe.read_text().replace('eval := func(s string)', 'if h:=windowHome(w);h!=nil && w.Page()==nil && os.Getenv("YOUYU_NATIVE_UI")=="" && productVersion=="2.6.0" {yyNative(w,h,file);return};panic("unexpected renderer or build")\n\teval := func(s string)')+'\n'+Path(__file__).with_name("native.go").read_text())

prev=p.with_name("native_dashboard_preview.go")
if prev.exists():
 s=prev.read_text()
 assert s.count("frame := h.observePreview(open)")==1
 prev.write_text(s.replace("frame := h.observePreview(open)","yyTogglePreview=func(){open.Set(!open.Peek())};frame := h.observePreview(open)"))
