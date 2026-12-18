package app

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"douyin/internal/weread"
)

// TestWeReadShot renders the mode to PNGs for a look by eye, its home as
// weread.qq.com has it now. It runs only with DY_WR_SHOT=dir.
func TestWeReadShot(t *testing.T) {
	dir := os.Getenv("DY_WR_SHOT")
	if dir == "" {
		t.Skip("no DY_WR_SHOT")
	}
	a, tt, _ := newWRTestApp(t)
	fake := a.wr.client
	a.wr.img.fetch = func(u string) ([]byte, error) {
		x := &wrApp{imgHC: http.DefaultClient}
		return x.fetchImage(u)
	}
	wait := func(d time.Duration) {
		for end := time.After(d); ; {
			tt.Frame()
			select {
			case fn := <-a.posted:
				fn()
			case <-end:
				tt.Frame()
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
	shot := func(name string) {
		tt.Advance(time.Second) // past the covers fading in
		tt.Frame()
		shoot(t, tt, filepath.Join(dir, name+".png"))
	}

	live := weread.New(weread.Config{})
	a.wr.client = live
	a.wrLoadHome(a.wr)
	tt.SetSize(1280, 860)
	wait(8 * time.Second)
	shot("home-signed-out")
	a.wrSearch("三体")
	wait(6 * time.Second)
	shot("search")
	a.wrSelectRoot(wrRootCategories)
	wait(4 * time.Second)
	shot("categories")
	a.wrSelectRoot(wrRootHome)
	a.wrOpenLogin(nil)
	wait(4 * time.Second)
	shot("login")
	a.wrCloseLogin()

	// Signed in, with a shelf made of a ranking's books.
	shelf := append([]weread.Book(nil), a.wr.home.Ranks[2].Books...)
	for i := range shelf {
		shelf[i].Note = ""
		if i < 6 {
			shelf[i].Progress, shelf[i].Note, shelf[i].ReadAt = 10+i*12, "已读 34%", time.Now().Add(-time.Duration(i)*time.Hour)
		}
	}
	a.wr.home.Shelf, a.wr.authInfo.SignedIn, a.wr.userChecked, a.wr.user = shelf, true, true, &weread.User{Name: "读书人"}
	wait(3 * time.Second)
	shot("home")
	a.theme = "dark"
	wait(time.Second)
	shot("home-dark")
	tt.SetSize(820, 700)
	wait(time.Second)
	shot("home-narrow")
	a.theme = "light"
	a.wrSelectRoot(wrRootShelf)
	tt.SetSize(1280, 860)
	wait(3 * time.Second)
	shot("shelf")

	a.wr.client, a.wr.source.client = fake, fake
	_, _ = fake.PollLogin(t.Context(), "u", "", time.Second)
	a.wrOpenBook(weread.Book{ID: "42", Title: "测试之书", Author: "某作者"})
	wait(2 * time.Second)
	shot("reader")
	a.fqReaderToggleComments()
	wait(time.Second)
	shot("reader-reviews")
	a.fqReaderToggleComments()
	a.fqOpenChapter(wrSourceID, "42", "3", 3)
	wait(time.Second)
	shot("reader-locked")
}
