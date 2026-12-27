package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo"

	"douyin/internal/dy"
)

// A login pasted, or imported from another computer, takes the place of the one
// the page holds. Left there, the old one came back over it (#1590).
func TestALoginFromElsewhereReplacesThePages(t *testing.T) {
	// The page's store as WebKit keeps it: a cookie without the HttpOnly mark
	// does not replace one with it (measured on macOS 27, 2026-12-26).
	jar := []mygo.Cookie{
		{Name: "sessionid", Value: "old", Domain: ".douyin.com", Path: "/", HTTPOnly: true},
		{Name: "ttwid", Value: "device", Domain: ".douyin.com", Path: "/", HTTPOnly: true},
	}
	oldRead, oldSet, oldDelete := readDouyinWebCookies, setWebCookie, deleteWebCookie
	t.Cleanup(func() {
		readDouyinWebCookies, setWebCookie, deleteWebCookie = oldRead, oldSet, oldDelete
	})
	at := func(ck mygo.Cookie) int {
		return slices.IndexFunc(jar, func(k mygo.Cookie) bool { return k.Name == ck.Name && k.Domain == ck.Domain })
	}
	readDouyinWebCookies = func(*mygo.Session) ([]mygo.Cookie, error) { return slices.Clone(jar), nil }
	setWebCookie = func(_ mygo.CookiesModule, ck mygo.Cookie) error {
		if i := at(ck); i < 0 {
			jar = append(jar, ck)
		} else if ck.HTTPOnly || !jar[i].HTTPOnly {
			jar[i] = ck
		}
		return nil
	}
	deleteWebCookie = func(_ mygo.CookiesModule, ck mygo.Cookie) error {
		jar = slices.Delete(jar, at(ck), at(ck)+1)
		return nil
	}
	cs := dyToMygoCookies([]dy.Cookie{{Name: "sessionid", Value: "imported", Domain: ".douyin.com", Path: "/"}})
	if err := replaceDouyinWebLogin(mygo.DefaultSession(), cs); err != nil {
		t.Fatal(err)
	}
	got := dyCookies(jar)
	if sessionID(got) != "imported" || !slices.ContainsFunc(got, func(k dy.Cookie) bool { return k.Name == "ttwid" && k.Value == "device" }) {
		t.Fatalf("the page holds %+v, want the imported login on the same device", got)
	}
}
