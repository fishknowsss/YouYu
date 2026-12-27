from pathlib import Path
import shutil
install = Path("native/mygo/internal/install")
lab = Path(".github/lab")
def sub(s, needle, value):
    assert s.count(needle)==1, needle
    return s.replace(needle,value)
for i in ('probe','real','tray'):
    shutil.copyfile(lab/(i+'.go'),install/(i+'_lab_windows_test.go'))
p=Path("scripts/desktop-ci_windows.go")
p.write_text(sub(p.read_text(),'cmd := exec.Command("node", "../../scripts/desktop.mjs", os.Args[1])','cmd := exec.Command("go", "test", "-count="+os.Getenv("COUNT"), "-timeout=18m", "-v", "-run", os.Getenv("ONLY"), "./internal/install")'))
