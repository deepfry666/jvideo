package app

import (
	"log"
	"runtime"

	"github.com/egoist/mygo"

	"douyin/internal/titledrag"
)

// newWindow opens a window whose videos go on while its title bar is pressed
// (#441).
func newWindow(opts mygo.WindowOptions) *mygo.Window {
	w := mygo.NewWindow(opts)
	if runtime.GOOS == "windows" && !titledrag.Install(w.NativeHandle()) {
		log.Print("jvideo: a click on the title bar will hold up the videos")
	}
	return w
}
