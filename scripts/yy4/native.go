var yyTogglePreview func()
func yyNative(w *mygo.Window,h *home,file func(string,[]byte)){
	onUI:=func(do func()){
		done:=make(chan bool,1)
		h.post(func(){do();done<-true})
		select{case <-done:case <-time.After(5*time.Second):panic("missing UI")}
	}
	shot:=func(page string){
		time.Sleep(1550*time.Millisecond)
		onUI(func(){file(page+"-state.txt",[]byte(fmt.Sprint(h.page.Peek(),h.pro.Peek(),h.aim,len(h.data.Peek().Nodes),h.filter.Peek())))})
		for i:=0;i<2;i++{
			pic,e:=w.CapturePage()
			if e!=nil{panic(e)}
			file(fmt.Sprintf("%s-%d.png",page,i),pic)
			time.Sleep(145*time.Millisecond)
		}
	}
	shot("easy")
 onUI(func(){h.openPage(1)})
 shot("picker")
 onUI(func(){h.openPage(0)})
 time.Sleep(500*time.Millisecond)
	onUI(h.toggle)
	shot("home")
 if yyTogglePreview!=nil{
   onUI(yyTogglePreview)
   shot("preview")
   onUI(yyTogglePreview)
   time.Sleep(350*time.Millisecond)
 }
	for idx,key:=range []string{"nodes","test","traffic","connections","pet","settings"}{
		onUI(func(){h.openPage(idx+1)})
		shot(key)
		if idx==0{
			onUI(func(){h.filter.Set("0087")})
			shot("search")
			onUI(func(){h.nodes.grid.Set(true)})
			shot("gridsearch")
			onUI(func(){h.filter.Set("")})
			shot("grid")
			onUI(func(){h.nodes.grid.Set(false)})
		}
	}
	for i,key:=range []string{"subscriptions","network","advanced"}{
		onUI(func(){h.settingsTab([]string{"subscription","network","advanced"}[i])})
		shot(key)
	}
	onUI(h.toggle)
	time.Sleep(1500*time.Millisecond)
	onUI(func(){h.openPage(6)})
	shot("quick")
	file("done.txt",[]byte("complete"))
}
