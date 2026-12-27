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
p=install/'lifecycle_windows_test.go'
s=p.read_text()
s=sub(s,'t.Fatal("uninstaller did not clean staging")','''snapshotStage(t,filepath.Dir(w.dir),"historic-limit")
            t.Fatal("uninstaller did not clean staging")''')
s=sub(s,'removeStarted := time.Now()', '''snapshotStage(t, filepath.Dir(w.dir),"pre-remove")
    removeStarted := time.Now()''')
s=sub(s,'return fmt.Errorf("installed shutdown status=', '''lateExit(t,host,h,pid,closed)
            return fmt.Errorf("installed shutdown status=''')
p.write_text(s)
# A separate copy uses the same handshake, process IDs and observation budget.
# Do not substitute a different signal in the original assertion.
helper=s[s.index('func exitInstalledWindow('):].replace('func exitInstalledWindow(', 'func measureWindow(tactic,entry string,')
begin=helper.index('post := windows.')
end=helper.index('*quitPosted = true')
helper=helper[:begin]+'''var destroyed time.Time
        if tactic!="app"{
            post:=windows.NewLazySystemDLL("user32.dll").NewProc("PostMessageW")
            if ok,_,e:=post.Call(uintptr(target.window),0x10,0,0);ok==0{return e}
            isWindow:=windows.NewLazySystemDLL("user32.dll").NewProc("IsWindow")
            for {
                alive,_,_:=isWindow.Call(uintptr(target.window)); if alive==0{break}
                if time.Since(closed)>2*time.Second{return errors.New("main window did not release")}
                time.Sleep(20*time.Millisecond)
            }
        }
        destroyed=time.Now()
        if tactic=="post" {
            quit:=windows.NewLazySystemDLL("user32.dll").NewProc("PostThreadMessageW")
            if ok,_,e:=quit.Call(uintptr(thread),0x12,0,0);ok==0{return e}
        }else{
            cmd:=exec.Command(entry,QuitArgument)
            cmd.Dir=filepath.Dir(filepath.Dir(entry))
            if err:=cmd.Run();err!=nil{return err}
        }
        '''+helper[end:]
with p.open("a") as f:
    f.write("\n"+helper)
