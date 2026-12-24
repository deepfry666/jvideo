package app

import (
	"github.com/egoist/mygo/ui"

	"douyin/internal/fq"
)

func init() {
	enText["从阅读历史移除，进度和书架不变"] = "Remove from reading history; progress and bookshelf stay"
	enText["已从阅读历史移除，再次阅读后会重新出现"] = "Removed from reading history; it comes back when you read it again"
	enText["移除失败：%s"] = "Couldn't remove: %s"
}

// fqRemoveRecentButton takes one book out of 阅读历史: its place in the
// book and on the shelf stay, and reading it again brings it back.
func (a *app) fqRemoveRecentButton(c *ui.Context, it fq.ShelfItem) {
	const label = "从阅读历史移除，进度和书架不变"
	b := ui.ButtonBase(c.Key("rec-rm")).Size(26, 26).Radius(7).Center().FocusRing(false).
		Label(tl(label)).Tooltip(tl(label))
	if b.Hovered() {
		b.Background(pal.press)
	}
	b.Children(func() {
		ui.Icon(c, iconTrash).Size(12.5, 12.5).TextColor(onOff(b.Hovered(), pal.accent, pal.faint))
	})
	if !b.Clicked() {
		return
	}
	f := a.ensureFQ()
	if f.svc == nil {
		return
	}
	if err := f.svc.RemoveRecent(fqNormSource(it.SourceID), it.BookID); err != nil {
		a.toast = "移除失败：" + err.Error()
		return
	}
	f.reloadLocal()
	a.toast = "已从阅读历史移除，再次阅读后会重新出现"
}
