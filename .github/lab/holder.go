package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

func main() {
	root := os.Getenv("LOCALAPPDATA")
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("YOUYU_CI_STANDARD_USER") != "1" || windows.GetCurrentProcessToken().IsElevated() || !strings.EqualFold(filepath.Dir(root), os.Getenv("RUNNER_TEMP")) || !strings.HasPrefix(filepath.Base(root), "wb-") {
		panic("only disposable synthetic profile")
	}
	mygo.App.SetName("YouYu")
	mygo.App.WhenReady(func() {
		w := mygo.NewWindow(mygo.WindowOptions{Title: "Isolated test controller", Width: 240, Height: 160})
		var once sync.Once
		w.Page().OnDidFinishLoad(func() {
			once.Do(func() {
				go func() {
					fmt.Println("controller mounted")
					var answer [6]byte
					io.ReadFull(os.Stdin, answer[:])
					mygo.App.Quit()
				}()
			})
		})
		w.Page().LoadHTML("<p>Isolated test</p>", "")
	})
	time.AfterFunc(35*time.Second, func() { mygo.App.Quit() })
	if e := mygo.App.Run(); e != nil {
		panic(e)
	}
}
