package app

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"douyin/internal/weread"
)

func init() {
	for zh, en := range map[string]string{
		"本章的划线与想法":       "Highlights and thoughts in this chapter",
		"划线这一段":          "Highlight paragraph",
		"写想法（仅自己可见）":     "Add thought (only me)",
		"先在上面的备注里写下想法":   "Write your thought in the note box above first",
		"已划线":            "Highlighted",
		"想法已保存":          "Thought saved",
		"正在同步…":          "Syncing…",
		"这一章还没有划线或想法":    "No highlights or thoughts in this chapter yet",
		"已删除":            "Deleted",
		"删除划线":           "Delete highlight",
		"删除想法":           "Delete thought",
		"登录微信读书后查看和添加划线": "Sign in to WeRead to see and add highlights",
		"试读内容不能划线":       "Previews can't be highlighted",
		"这一段对不上微信读书的原文位置，不能划线": "This paragraph can't be matched to WeRead's own text, so it can't be highlighted",
		"微信读书没有收下这条划线":         "WeRead didn't accept the highlight",
		"微信读书没有收下这条想法":         "WeRead didn't accept the thought",
		"微信读书没有删除这一条":          "WeRead didn't delete it",
	} {
		if _, ok := enText[zh]; !ok {
			enText[zh] = en
		}
	}
}

// readerNotes are the account's highlights and thoughts on the chapter open
// in 番茄's reader, listed in its 书签 drawer for 微信读书's books.
type readerNotes struct {
	account, bookID, itemID string // whose they are, and the chapter's
	list                    []weread.Note
	busy                    bool
	err                     string
}

// readerNoter is who keeps the notes on the open book, nil for a source
// without any.
func (a *app) readerNoter(rd *fqReaderState) *pluginApp { return a.pluginOfSource(rd.sourceID) }

// readerNotesDo makes change, if any, to the notes on the open chapter and
// lists them again; done runs once change went through.
func (a *app) readerNotesDo(x *pluginApp, change func(ctx context.Context, bookID string, uid int) error, done func()) {
	rd := &a.fq.reader
	at := readerNotes{account: x.client.Account(), bookID: rd.bookID, itemID: rd.itemID}
	same := func() bool {
		n := &rd.notes
		return n.account == at.account && n.bookID == at.bookID && n.itemID == at.itemID
	}
	uid, err := strconv.Atoi(at.itemID)
	if !same() {
		rd.notes = at
	}
	if err != nil || at.account == "" {
		return
	}
	rd.notes.busy, rd.notes.err = true, ""
	changed := false
	wrRun(a, x, func(ctx context.Context) ([]weread.Note, error) {
		if change != nil {
			if err := change(ctx, at.bookID, uid); err != nil {
				return nil, err
			}
			changed = true
		}
		return x.client.Notes(ctx, at.bookID, uid)
	}, func(list []weread.Note, err error) {
		if x.client.Account() != at.account {
			return // signed in as another meanwhile
		}
		if changed {
			done()
		}
		if !same() {
			return // on another chapter by now
		}
		rd.notes.busy = false
		if err != nil {
			rd.notes.err = wrErrText(err)
			if errors.Is(err, weread.ErrNoPlace) {
				a.toast, rd.notes.err = rd.notes.err, "" // the list stands
			}
			return
		}
		rd.notes.list = list
	})
}

// readerNotesSection is the 书签 drawer's part for the account's notes: para
// is the paragraph being read, which 划线 and 写想法 are for.
func (a *app) readerNotesSection(c *ui.Context, rd *fqReaderState, rp fqReaderPalette, x *pluginApp, para int) {
	n := &rd.notes
	account := x.client.Account()
	if account != "" && (n.account != account || n.bookID != rd.bookID || n.itemID != rd.itemID) {
		a.readerNotesDo(x, nil, nil)
	}
	hint := func(text string) {
		ui.Text(c, tl(text)).FontSize(11.5).LineHeight(1.4).TextColor(rp.muted)
	}
	ui.Column(c.Key("reader-notes")).Gap(8).Children(func() {
		ui.Text(c, tl("本章的划线与想法")).FontSize(12.5).FontWeight(600).TextColor(rp.strong)
		if account == "" {
			hint("登录微信读书后查看和添加划线")
			if fqReaderSmallBtn(c.Key("login"), rp, "扫码登录", true).Clicked() {
				a.wrOpenLogin(func() {})
			}
			return
		}
		if rd.chapter != nil && rd.chapter.Locked {
			hint("试读内容不能划线")
		} else if rd.chapter != nil {
			ui.Row(c).Gap(8).Children(func() {
				add := func(thought, toast string) {
					a.readerNotesDo(x, func(ctx context.Context, bookID string, uid int) error {
						return x.client.AddNote(ctx, bookID, uid, para, thought)
					}, func() {
						a.toast = toast
						if thought != "" && strings.TrimSpace(rd.bmNote) == thought {
							rd.bmNote = ""
						}
					})
				}
				if fqReaderSmallBtn(c.Key("mark"), rp, "划线这一段", false).Clicked() && !n.busy {
					add("", "已划线")
				}
				if fqReaderSmallBtn(c.Key("think"), rp, "写想法（仅自己可见）", false).Clicked() && !n.busy {
					if thought := strings.TrimSpace(rd.bmNote); thought != "" {
						add(thought, "想法已保存")
					} else {
						a.toast = "先在上面的备注里写下想法"
					}
				}
			})
		}
		switch {
		case n.err != "":
			hint(n.err)
			if fqReaderSmallBtn(c.Key("retry"), rp, "重试", false).Clicked() {
				a.readerNotesDo(x, nil, nil)
			}
		case n.busy:
			hint("正在同步…")
		case len(n.list) == 0:
			hint("这一章还没有划线或想法")
		}
		for _, note := range n.list {
			ui.Row(c.Key("note:"+note.ID)).Padding(10, 10, 10, 12).Gap(8).Radius(10).AlignItems(ui.Start).
				Background(rp.chrome).Border(1, rp.hairline).Children(func() {
				jump := ui.ButtonBase(c.Key("j")).Column().AlignItems(ui.Stretch).Gap(4).Grow(1).Shrink(1).MinWidth(0).
					FocusRing(false).Label(rawStr(fqFirstNonEmpty(note.Text, note.Note)))
				jump.Children(func() {
					if note.Text != "" {
						rawText(c, rd.text(note.Text)).FontSize(12).LineHeight(1.42).TextColor(rp.text).MaxLines(3)
					}
					if note.Note != "" {
						rawText(c, note.Note).FontSize(11.5).LineHeight(1.38).TextColor(rp.accent).MaxLines(4)
					}
				})
				if jump.Clicked() {
					rd.bookmarksOpen = false
					rd.bmNoteBox.CancelFocus()
					rd.jumpToParagraph(note.Paragraph, false, a.fqIsPagedMode())
				}
				if fqReaderIconBtn(c.Key("d"), rp, iconTrash, 12.5, false, onOff(note.Thought, "删除想法", "删除划线")).Clicked() && !n.busy {
					a.readerNotesDo(x, func(ctx context.Context, _ string, _ int) error {
						return x.client.RemoveNote(ctx, note)
					}, func() { a.toast = "已删除" })
				}
			})
		}
		ui.Box(c).Height(1).Margin(4, 0).Background(rp.hairline)
	})
}
