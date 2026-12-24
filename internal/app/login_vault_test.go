package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func loginVaultApp(t *testing.T, files map[string]string) (*app, string) {
	t.Helper()
	dir := t.TempDir()
	for rel, data := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}, posted: make(chan func(), 16)})
	a.settingsFile = filepath.Join(dir, "settings.json")
	return a, dir
}

func vaultIDs(items []loginVaultPlatform) string {
	var ids []string
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	return strings.Join(ids, ",")
}

func TestLoginVaultRoundTrip(t *testing.T) {
	const pass = "correct horse 9"
	src, _ := loginVaultApp(t, map[string]string{
		"settings.json":           `{}`,
		"webdav.json":             `{"password":"dav-secret"}`,
		"cookies.json":            `[{"name":"sessionid","value":"dy-secret","domain":".douyin.com","path":"/"}]`,
		"hongguo-session.json":    `{"token":"hg-secret"}`,
		"hongguo-device.json":     `{"id":"hg-device"}`,
		"bilibili-session.json":   `{"SESSDATA":"bili-secret"}`,
		"netease-session.json":    `{"cookies":{"MUSIC_A":"guest"}}`,
		"weread/session.json":     `{"wr_skey":"wr-secret"}`,
		"bilibili-something.json": `{"x":"other"}`,
	})
	items := src.savedLogins()
	if got := vaultIDs(items); got != "douyin,hongguo,bilibili,weread" {
		t.Fatalf("platforms %s (a guest's NetEase cookies are no login)", got)
	}
	if _, err := sealLoginVault(items, "short", time.Now()); err == nil {
		t.Fatal("a short password was taken")
	}
	sealed, err := sealLoginVault(items, pass, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"dy-secret", "hg-secret", "bili-secret", "wr-secret", "sessionid", pass} {
		if bytes.Contains(sealed, []byte(secret)) {
			t.Fatalf("%q is readable in the file", secret)
		}
	}
	if _, err := openLoginVault(sealed, pass+"x"); err == nil {
		t.Fatal("a wrong password opened the file")
	}
	if _, err := openLoginVault(bytes.Replace(sealed, []byte(`"iterations": 600000`), []byte(`"iterations": 600001`), 1), pass); err == nil {
		t.Fatal("a changed file opened")
	}
	got, err := openLoginVault(sealed, pass)
	if err != nil || vaultIDs(got.Items) != vaultIDs(items) {
		t.Fatalf("opened %+v, %v", got.Items, err)
	}

	// Chosen on another computer, the logins wait for its next launch.
	dst, dir := loginVaultApp(t, map[string]string{"hongguo-session.json": `{"token":"old"}`, "bilibili-session.json": `{"SESSDATA":"old"}`})
	dst.loginVault = loginVaultState{open: true, isImport: true, items: got.Items, selected: map[string]bool{"hongguo": true, "weread": true}}
	dst.importLoginVault()
	if dst.loginVault.open || !strings.Contains(dst.toast, "重新打开") {
		t.Fatalf("after import: %q, %q", dst.loginVault.errText, dst.toast)
	}
	read := func(rel string) string {
		b, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		return string(b)
	}
	if read("hongguo-session.json") != `{"token":"old"}` {
		t.Fatal("a login in use was changed while the app runs")
	}
	applyStagedLogins(dir)
	if read("hongguo-session.json") != `{"token":"hg-secret"}` || read("hongguo-device.json") == "" || read("weread/session.json") != `{"wr_skey":"wr-secret"}` {
		t.Fatal("logins not in place after the launch")
	}
	if read("bilibili-session.json") != `{"SESSDATA":"old"}` {
		t.Fatal("a platform not chosen was replaced")
	}
	if _, err := os.Stat(filepath.Join(dir, loginImportDir)); !os.IsNotExist(err) {
		t.Fatalf("import folder left behind: %v", err)
	}
}

// Only the files Jvideo keeps logins in are taken, whatever a file names.
func TestLoginVaultIgnoresUnknownPaths(t *testing.T) {
	got := knownLogins([]loginVaultPlatform{
		{ID: "hongguo", Files: []loginVaultFile{{Path: "../evil.json", Data: []byte(`{"a":1}`)}, {Path: "settings.json", Data: []byte(`{"a":1}`)}}},
		{ID: "weread", Files: []loginVaultFile{{Path: "weread/session.json", Data: []byte(`{"a":"1"}`)}, {Path: "/etc/x", Data: []byte(`{}`)}}},
		{ID: "bilibili", Files: []loginVaultFile{{Path: "bilibili-device.json", Data: []byte(`{"a":1}`)}}},
		{ID: "other", Files: []loginVaultFile{{Path: "other.json", Data: []byte(`{"a":1}`)}}},
	})
	if vaultIDs(got) != "weread" || len(got[0].Files) != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestLoginVaultDialog(t *testing.T) {
	a, _ := loginVaultApp(t, map[string]string{"hongguo-session.json": `{"token":"x"}`})
	tt := newTester(a)
	a.openSettings(settingsGeneral)
	tt.Frame()
	clickScrolled(t, tt, "加密导出登录信息")
	tt.Frame()
	if !tt.HasText("选择要导出的平台") || !tt.HasText("红果短剧") || tt.HasText("微信读书") && len(a.loginVault.items) != 1 {
		t.Fatalf("export dialog: %q", tt.Texts())
	}
	a.loginVault.password, a.loginVault.confirm = "12345678", "12345679"
	tt.Frame()
	if err := tt.Click("导出加密文件"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("两次输入的密码不一致") {
		t.Fatalf("mismatched passwords: %q", a.loginVault.errText)
	}
}
