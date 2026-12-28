// Disposable runner only. Invoke the application controls by name, never global input.
using System;
using System.Windows.Automation;
using System.Runtime.InteropServices;
using System.Diagnostics;
using System.Collections.Generic;
using System.IO;
using System.Threading;
class Observe {
    delegate bool Callback(IntPtr h, IntPtr unused);
    [DllImport("user32.dll")] static extern bool EnumWindows(Callback cb, IntPtr arg);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr h);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr h,out uint pid);
    static int Main(string[] a) {
        if(Environment.GetEnvironmentVariable("RUNNER_ENVIRONMENT")!="github-hosted" ||
            Environment.GetEnvironmentVariable("YOUYU_CI_STANDARD_USER")!="1" ||
            Path.GetFileName(a[0])!="YouYu.exe") return 5;
        var info = new ProcessStartInfo(a[0]) {UseShellExecute=false};
        if(Environment.GetEnvironmentVariable("ENDPOINT")=="accessible")
            info.EnvironmentVariables["WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"]="--force-renderer-accessibility";
        var app=Process.Start(info);
        var watch=Stopwatch.StartNew();
        string last="";
        bool settings=false,checkedFeed=false,unlocked=false;
        while(watch.Elapsed.TotalSeconds<52 && !app.HasExited) {
            var windows=new List<IntPtr>();
            EnumWindows(delegate(IntPtr h,IntPtr ignored){
                uint pid;
                GetWindowThreadProcessId(h,out pid);
                if(pid==app.Id && IsWindowVisible(h))windows.Add(h);
                return true;
            },IntPtr.Zero);
            foreach (IntPtr h in windows) {
                try {
                    var root=AutomationElement.FromHandle(h);
                    var buttons=root.FindAll(TreeScope.Descendants,new PropertyCondition(AutomationElement.ControlTypeProperty,ControlType.Button));
                    var elements=new Dictionary<string,AutomationElement>();
                    foreach(AutomationElement b in buttons) {
                        var name=b.Current.Name.Trim();
                        if (b.Current.IsEnabled && !b.Current.IsOffscreen && name.Length>0)elements[name]=b;
                    }
                    string names=String.Join(",",elements.Keys);
                    string view=root.Current.ClassName+" "+names;
                    if(view!=last) {Console.WriteLine("ISOLATED UIA "+view);last=view;}
                    string action=null;
                    if(elements.ContainsKey("安装") && settings)action="安装";
                    else if(elements.ContainsKey("检查更新")&&!checkedFeed)action="检查更新";
                    else if(elements.ContainsKey("设置")&&!settings)action="设置";
                    else if(!unlocked&&elements.ContainsKey("进入专业视图"))action="进入专业视图";
                    if(action==null)continue;
                    var invoke=(InvokePattern)elements[action].GetCurrentPattern(InvokePattern.Pattern);
                    Console.WriteLine("UIA invoke "+action);
                    if(action=="进入专业视图"){
                        unlocked=true;
                        for(int i=0;i<7;i++){invoke.Invoke();Thread.Sleep(55);}
                    } else {
                        invoke.Invoke();
                        if(action=="设置")settings=true;
                        if(action=="检查更新"){settings=true;checkedFeed=true;}
                        if(action=="安装") {
                            if(!app.WaitForExit(120000))return 6;
                            return app.ExitCode;
                        }
                    }
                    Thread.Sleep(500);
                }catch(ElementNotAvailableException){}catch(InvalidOperationException){}
            }
            Thread.Sleep(200);
        }
        Console.WriteLine("UIA timeout, app exited="+app.HasExited);
        return 3;
    }
}
