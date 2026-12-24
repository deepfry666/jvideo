package app

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/atomicfile"
	"douyin/internal/dy"
	"douyin/internal/fq"
)

// 登录信息 (#227) moves the platforms' logins to another computer in a file
// only its password opens: AES-256-GCM, the key by PBKDF2. It is apart from
// 设置备份, which never holds a login.

const (
	loginVaultFormat  = "jvideo-encrypted-logins"
	loginVaultVersion = 1
	loginVaultKDF     = "pbkdf2-sha256"
	loginVaultIter    = 600_000
	loginVaultMaxIter = 10_000_000
	loginVaultMinPass = 8
	loginVaultMaxSize = 32 << 20

	// loginImportDir holds imported logins, in the settings' folder, until the
	// next launch puts them in place: a client running now would write its own
	// login over them.
	loginImportDir = "login-import"

	loginVaultFanqie = "fanqie-web-session" // from the system keychain, not a file
)

var loginVaultFilters = []mygo.FileFilter{{Name: "Jvideo 登录信息", Extensions: []string{"jvideo-logins"}}}

// loginVaultSources are the platforms and what holds their login, by path in
// the settings' folder. Only these are ever read or written.
var loginVaultSources = []struct {
	id, name string
	login    []string // any of these is a login
	extra    []string // goes along: the device a login belongs to
}{
	{"douyin", "抖音", []string{"cookies.json"}, nil},
	{"hongguo", "红果短剧", []string{"hongguo-session.json"}, []string{"hongguo-device.json"}},
	{"bilibili", "哔哩哔哩", []string{"bilibili-session.json", "bilibili-accounts.json"}, []string{"bilibili-device.json"}},
	{"netease", "网易云音乐", []string{"netease-session.json"}, nil},
	{"fanqie", "番茄小说", []string{loginVaultFanqie}, nil},
	{"weread", "微信读书", []string{"weread/session.json"}, nil},
}

type loginVaultFile struct {
	Path string `json:"path"`
	Data []byte `json:"data"`
}

type loginVaultPlatform struct {
	ID    string           `json:"id"`
	Name  string           `json:"name"`
	Files []loginVaultFile `json:"files"`
}

type loginVaultPayload struct {
	ExportedAt time.Time            `json:"exportedAt"`
	Platform   string               `json:"platform"`
	Items      []loginVaultPlatform `json:"items"`
}

type loginVaultEnvelope struct {
	Format     string `json:"format"`
	Version    int    `json:"version"`
	KDF        string `json:"kdf"`
	Iterations int    `json:"iterations"`
	Salt       []byte `json:"salt"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

func (e loginVaultEnvelope) aad() []byte {
	return fmt.Appendf(nil, "%s/%d/%s/%d", e.Format, e.Version, e.KDF, e.Iterations)
}

type loginVaultState struct {
	open, isImport, busy bool
	errText, fileName    string
	password, confirm    string
	passBox, confirmBox  ui.Handle
	rawFile              []byte
	decrypted            *loginVaultPayload
	items                []loginVaultPlatform
	selected             map[string]bool
}

func (st *loginVaultState) wipe() { *st = loginVaultState{} }

func (st *loginVaultState) selectAll(on bool) {
	st.selected = make(map[string]bool, len(st.items))
	for _, it := range st.items {
		st.selected[it.ID] = on
	}
}

func (st *loginVaultState) picked() (out []loginVaultPlatform) {
	for _, it := range st.items {
		if st.selected[it.ID] {
			out = append(out, it)
		}
	}
	return out
}

// knownLogins keeps of items only the platforms and files Jvideo has, named
// as here: what a file says is not trusted, a path in it least of all.
func knownLogins(items []loginVaultPlatform) (out []loginVaultPlatform) {
	for _, src := range loginVaultSources {
		for _, it := range items {
			if it.ID != src.id {
				continue
			}
			keep, login := loginVaultPlatform{ID: src.id, Name: src.name}, false
			for i, rel := range append(append([]string(nil), src.login...), src.extra...) {
				for _, f := range it.Files {
					if f.Path == rel && !blankLogin(f.Data) {
						keep.Files = append(keep.Files, f)
						login = login || i < len(src.login)
						break
					}
				}
			}
			if login {
				out = append(out, keep)
			}
			break
		}
	}
	return out
}

func blankLogin(b []byte) bool {
	switch string(bytes.TrimSpace(b)) {
	case "", "{}", "[]", "null":
		return true
	}
	return !json.Valid(b)
}

func loginVaultAEAD(password string, salt []byte, iterations int) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func sealLoginVault(items []loginVaultPlatform, password string, now time.Time) ([]byte, error) {
	if len([]rune(password)) < loginVaultMinPass {
		return nil, fmt.Errorf("密码至少需要 %d 位", loginVaultMinPass)
	}
	clean := knownLogins(items)
	if len(clean) == 0 {
		return nil, errors.New("请至少选择一个平台")
	}
	plain, err := json.Marshal(loginVaultPayload{ExportedAt: now.UTC(), Platform: runtime.GOOS, Items: clean})
	if err != nil {
		return nil, err
	}
	env := loginVaultEnvelope{Format: loginVaultFormat, Version: loginVaultVersion, KDF: loginVaultKDF, Iterations: loginVaultIter, Salt: make([]byte, 32)}
	rand.Read(env.Salt)
	aead, err := loginVaultAEAD(password, env.Salt, env.Iterations)
	if err != nil {
		return nil, err
	}
	env.Nonce = make([]byte, aead.NonceSize())
	rand.Read(env.Nonce)
	env.Ciphertext = aead.Seal(nil, env.Nonce, plain, env.aad())
	return json.MarshalIndent(env, "", "  ")
}

func openLoginVault(raw []byte, password string) (loginVaultPayload, error) {
	var env loginVaultEnvelope
	if len(raw) > loginVaultMaxSize || json.Unmarshal(raw, &env) != nil || env.Format != loginVaultFormat || env.Version < 1 {
		return loginVaultPayload{}, errors.New("这不是 Jvideo 导出的登录信息文件")
	}
	if env.Version > loginVaultVersion || env.KDF != loginVaultKDF {
		return loginVaultPayload{}, errors.New("这个文件来自更新版本的 Jvideo，请先更新再导入")
	}
	broken := errors.New("登录信息文件已损坏")
	if env.Iterations < 1 || env.Iterations > loginVaultMaxIter || len(env.Salt) < 16 || len(env.Ciphertext) == 0 {
		return loginVaultPayload{}, broken
	}
	aead, err := loginVaultAEAD(password, env.Salt, env.Iterations)
	if err != nil || len(env.Nonce) != aead.NonceSize() {
		return loginVaultPayload{}, broken
	}
	plain, err := aead.Open(nil, env.Nonce, env.Ciphertext, env.aad())
	if err != nil {
		return loginVaultPayload{}, errors.New("密码不对，或文件已损坏")
	}
	var p loginVaultPayload
	if json.Unmarshal(plain, &p) != nil {
		return loginVaultPayload{}, broken
	}
	if p.Items = knownLogins(p.Items); len(p.Items) == 0 {
		return loginVaultPayload{}, errors.New("文件里没有可用的登录信息")
	}
	return p, nil
}

// profileDir is the folder the settings and logins are in.
func (a *app) profileDir() string {
	if a.settingsFile == "" {
		return ""
	}
	return filepath.Dir(a.settingsFile)
}

// fqSecrets is where 番茄's login is: the system keychain.
func (a *app) fqSecrets() fq.SecretStore {
	if a.fq != nil && a.fq.cfg.Secrets != nil {
		return a.fq.cfg.Secrets
	}
	return a.fqNewSecretStore()
}

// savedLogins reads the logins kept on this computer.
func (a *app) savedLogins() []loginVaultPlatform {
	dir := a.profileDir()
	if dir == "" {
		return nil
	}
	var all []loginVaultPlatform
	for _, src := range loginVaultSources {
		it := loginVaultPlatform{ID: src.id, Name: src.name}
		for _, rel := range append(append([]string(nil), src.login...), src.extra...) {
			var data []byte
			if rel == loginVaultFanqie {
				if raw, err := a.fqSecrets().Get(fq.AuthSecretKey); err == nil {
					data = []byte(raw)
				}
			} else {
				data, _ = os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
			}
			if !blankLogin(data) {
				it.Files = append(it.Files, loginVaultFile{Path: rel, Data: data})
			}
		}
		var cs []dy.Cookie
		if src.id == "douyin" && (len(it.Files) == 0 || json.Unmarshal(it.Files[0].Data, &cs) != nil || !dy.LoggedIn(cs)) {
			continue // an anonymous visitor's cookies are no login
		}
		if src.id == "netease" && !peekNeteaseSavedAccount(dir).signedIn {
			continue
		}
		all = append(all, it)
	}
	return knownLogins(all)
}

// stageLogins keeps files for the next launch (applyStagedLogins).
func stageLogins(dir string, files []loginVaultFile) error {
	root := filepath.Join(dir, loginImportDir)
	for _, f := range files {
		p := filepath.Join(root, filepath.FromSlash(f.Path))
		err := os.MkdirAll(filepath.Dir(p), 0o700)
		if err == nil {
			err = atomicfile.Write(p, f.Data, 0o600)
		}
		if err != nil {
			os.RemoveAll(root) // all or none
			return err
		}
	}
	return nil
}

// applyStagedLogins puts the logins imported in the last run in place, before
// any client reads its own.
func applyStagedLogins(dir string) {
	root := filepath.Join(dir, loginImportDir)
	if _, err := os.Stat(root); dir == "" || err != nil {
		return
	}
	failed := false
	for _, src := range loginVaultSources {
		for _, rel := range append(append([]string(nil), src.login...), src.extra...) {
			from, to := filepath.Join(root, filepath.FromSlash(rel)), filepath.Join(dir, filepath.FromSlash(rel))
			if _, err := os.Stat(from); errors.Is(err, fs.ErrNotExist) {
				continue
			}
			err := os.MkdirAll(filepath.Dir(to), 0o755)
			if err == nil {
				err = os.Rename(from, to)
			}
			if err != nil {
				failed = true
				log.Printf("logins: %s not put in place: %v", src.id, err)
			}
		}
	}
	if !failed { // else tried again at the next launch
		os.RemoveAll(root)
	}
}

func (a *app) showLoginExport() {
	a.settingsOpen = false
	st := &a.loginVault
	st.wipe()
	st.open, st.items = true, a.savedLogins()
	st.selectAll(true)
}

func (a *app) pickLoginVault() {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: tl("选择登录信息文件"), Filters: loginVaultFilters})
		if err == nil && len(paths) == 0 {
			return
		}
		var raw []byte
		if err == nil {
			var info os.FileInfo
			if info, err = os.Stat(paths[0]); err == nil && info.Size() > loginVaultMaxSize {
				err = errors.New("这不是 Jvideo 导出的登录信息文件")
			}
			if err == nil {
				raw, err = os.ReadFile(paths[0])
			}
		}
		a.post(func() {
			if err != nil {
				a.toast = "导入失败：" + err.Error()
				return
			}
			a.settingsOpen = false
			a.loginVault = loginVaultState{open: true, isImport: true, fileName: filepath.Base(paths[0]), rawFile: raw}
		})
	}()
}

func (a *app) exportLoginVault() {
	st := &a.loginVault
	picked := st.picked()
	switch {
	case len(picked) == 0:
		st.errText = "请至少选择一个平台"
		return
	case len([]rune(st.password)) < loginVaultMinPass:
		st.errText = fmt.Sprintf("密码至少需要 %d 位", loginVaultMinPass)
		return
	case st.password != st.confirm:
		st.errText = "两次输入的密码不一致"
		return
	}
	st.busy, st.errText = true, ""
	pass, win, now := st.password, a.win, time.Now()
	go func() {
		sealed, err := sealLoginVault(picked, pass, now)
		var dest string
		if err == nil {
			dest, err = mygo.Dialog.Save(mygo.SaveDialogOptions{
				Parent: win, Title: tl("导出登录信息"), Filters: loginVaultFilters,
				DefaultPath: "Jvideo-登录信息-" + now.Format("20060102-1504") + ".jvideo-logins",
			})
		}
		if err == nil && dest != "" {
			err = atomicfile.Write(dest, sealed, 0o600)
		}
		a.post(func() {
			if !st.open { // closed meanwhile
				if err == nil && dest != "" {
					a.toast = fmt.Sprintf("已加密导出 %d 个平台的登录信息", len(picked))
				}
				return
			}
			st.busy = false
			switch {
			case err != nil:
				st.errText = "导出失败：" + err.Error()
			case dest != "":
				st.wipe()
				a.toast = fmt.Sprintf("已加密导出 %d 个平台的登录信息", len(picked))
			}
		})
	}()
}

// importLoginVault takes over the logins chosen. 抖音's is checked with Douyin
// first and takes effect at once, 番茄's goes to the keychain, and the rest
// wait for the next launch.
func (a *app) importLoginVault() {
	st := &a.loginVault
	picked := st.picked()
	if len(picked) == 0 {
		st.errText = "请至少选择一个平台"
		return
	}
	var staged []loginVaultFile
	var douyin, fanqie []byte
	for _, it := range picked {
		switch it.ID {
		case "douyin":
			douyin = it.Files[0].Data
		case "fanqie":
			fanqie = it.Files[0].Data
		default:
			staged = append(staged, it.Files...)
		}
	}
	err := error(nil)
	if len(staged) > 0 {
		dir := a.profileDir()
		if dir == "" {
			err = errors.New("找不到设置文件夹")
		} else {
			err = stageLogins(dir, staged)
		}
	}
	if err == nil && fanqie != nil {
		err = a.importFanqieLogin(fanqie)
	}
	if err != nil {
		st.errText = "导入失败：" + err.Error()
		return
	}
	st.wipe()
	if len(staged) > 0 {
		a.toast = "登录信息已导入，重新打开 Jvideo 后生效"
	} else {
		a.toast = "登录信息已导入"
	}
	if douyin == nil {
		return
	}
	if err := a.ensureDouyin(); err != nil {
		a.toast = "抖音登录没有导入：" + err.Error()
		return
	}
	// The Cookie 登录 dialog shows how the check goes, and why it fails.
	a.dyPaste = dyPasteSessionState{open: true, newAccount: a.signedIn || a.me.ID != "" || len(a.accounts.List) > 0}
	a.submitDyPasteSession(string(douyin))
}

func (a *app) importFanqieLogin(raw []byte) error {
	var s struct {
		Cookies map[string]string `json:"cookies"`
	}
	if json.Unmarshal(raw, &s) != nil || len(s.Cookies) == 0 {
		return errors.New("登录信息文件已损坏")
	}
	if a.fq != nil && a.fq.svc != nil {
		if _, err := a.fq.svc.SetAuthCookies(s.Cookies); err != nil {
			return err
		}
		a.fq.authStatus = a.fq.svc.AuthStatus()
		return nil
	}
	return a.fqSecrets().Set(fq.AuthSecretKey, string(raw))
}

func (a *app) loginVaultRow(c *ui.Context, row func(string, string, func())) {
	row("登录信息", "换电脑时把各平台的登录带过去。必须设置密码，文件会加密；普通设置备份和 WebDAV 同步都不含登录信息", func() {
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c.Key("login-vault-export"), tl("加密导出")).Label(tl("加密导出登录信息")).Clicked() {
				a.showLoginExport()
			}
			if ui.Button(c.Key("login-vault-import"), tl("导入")).Label(tl("导入登录信息")).Clicked() {
				a.pickLoginVault()
			}
		})
	})
}

func (a *app) loginVaultDialog(c *ui.Context) {
	st := &a.loginVault
	if !st.open {
		return
	}
	width, _ := c.Size()
	title := onOff(st.isImport, "导入登录信息", "导出登录信息")
	ui.DialogBase(c.Key("login-vault-dialog"), &st.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.5))
		panel.Width(min(440, width-32)).Padding(18, 20, 20, 20).Gap(10).Radius(14).Background(pal.popover).
			Border(1, pal.popoverBd).Shadow(0, 10, 30, -6, pal.cardShadow).Label(tl(title))
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tl(title)).FontSize(16).FontWeight(700).TextColor(pal.strong).Grow(1)
			if iconButton(c.Key("close-login-vault"), iconClose, 16, pal.muted, "关闭登录信息窗口").Clicked() {
				st.wipe()
			}
		})
		notice := func(msg string) {
			ui.Box(c).Padding(10, 12).Radius(10).Background(pal.hover).Border(1, pal.hairline).Children(func() { ui.Text(c, tl(msg)).FontSize(12).TextColor(pal.accent) })
		}
		passInput := func(key string, box *ui.Handle, val *string, placeholder, label string) {
			ui.Text(c, tl(label)).FontSize(12).FontWeight(600).TextColor(pal.text)
			ui.Row(c.Key(key+"-wrap")).Height(34).PaddingX(10).Radius(8).AlignItems(ui.Center).Background(pal.searchTint).
				Border(1, onOff(c.Focused(*box), pal.focusBorder, pal.searchBorder)).Children(func() {
				ui.TextInputBase(c.Key(key), val).Bind(box).Grow(1).Password().Placeholder(tl(placeholder)).FontSize(12.5).Label(tl(label))
			})
		}
		checklist := func(header string) {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, tl(header)).FontSize(12.5).FontWeight(600).TextColor(pal.text).Grow(1)
				if len(st.items) > 1 {
					if ui.Button(c.Key("sv-all"), tl("全选")).Clicked() {
						st.selectAll(true)
					}
					if ui.Button(c.Key("sv-none"), tl("取消全选")).Clicked() {
						st.selectAll(false)
					}
				}
			})
			if len(st.items) == 0 {
				ui.Text(c, tl("还没有登录任何平台")).FontSize(12.5).TextColor(pal.muted)
			} else {
				ui.Scroll(c.Key("sv-platforms")).MaxHeight(170).Gap(6).Children(func() {
					for _, it := range st.items {
						checked := st.selected[it.ID]
						ui.Checkbox(c.Key("sv-item-"+it.ID), &checked, tl(it.Name))
						st.selected[it.ID] = checked
					}
				})
			}
		}
		footer := func(key, label string, disabled bool, onClick func()) {
			if st.errText != "" {
				ui.Text(c, tl(st.errText)).FontSize(12).TextColor(pal.accent).MaxLines(3)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c.Key("sv-cancel"), tl("取消")).Clicked() {
					st.wipe()
				}
				if btn := ui.Button(c.Key(key), tl(label)); disabled {
					btn.Disabled(true)
				} else if btn.Clicked() {
					onClick()
				}
			})
		}
		if !st.isImport {
			notice("导出的文件能直接登录你的账号，请用不易猜到的密码，不要发给别人。密码忘了无法找回。抖音只导出当前使用的账号。")
			checklist("选择要导出的平台")
			passInput("sv-pass", &st.passBox, &st.password, "至少 8 位字符，忘记后无法找回", "加密密码")
			passInput("sv-confirm", &st.confirmBox, &st.confirm, "再次输入密码确认", "确认密码")
			footer("sv-do-export", onOff(st.busy, "加密中…", "导出加密文件"), st.busy || len(st.items) == 0, a.exportLoginVault)
			return
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, rawStr(st.fileName)).FontSize(12.5).TextColor(pal.muted).SingleLine().Grow(1).Shrink(1).MinWidth(0)
			if !st.busy && ui.Button(c.Key("sv-repick"), tl("重新选择")).Clicked() {
				a.pickLoginVault()
			}
		})
		notice("只导入你自己导出的文件。所选平台在这台电脑上的登录会被替换。")
		if st.decrypted == nil {
			passInput("sv-dec-pass", &st.passBox, &st.password, "输入导出时设置的密码", "解密密码")
			footer("sv-do-decrypt", onOff(st.busy, "解密中…", "解密查看"), st.busy, func() {
				if st.password == "" {
					st.errText = "请输入解密密码"
					return
				}
				st.busy, st.errText = true, ""
				raw, pass := st.rawFile, st.password
				go func() {
					payload, err := openLoginVault(raw, pass)
					a.post(func() {
						cur := &a.loginVault
						if !cur.open || !cur.busy {
							return // closed meanwhile
						}
						cur.busy = false
						if err != nil {
							cur.errText = err.Error()
						} else {
							cur.password, cur.decrypted, cur.items = "", &payload, payload.Items
							cur.selectAll(true)
						}
					})
				}()
			})
			return
		}
		ui.Text(c, tl(fmt.Sprintf("导出于 %s（%s）", st.decrypted.ExportedAt.Local().Format("2006-01-02 15:04"), st.decrypted.Platform))).FontSize(12).TextColor(pal.muted)
		checklist("选择要导入的平台")
		footer("sv-do-import", "导入所选平台", false, func() {
			a.importLoginVault()
		})
	})
	if !st.open {
		st.wipe()
	}
}
