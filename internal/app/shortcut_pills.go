package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// maxActionKeys is how many keys an action can have.
const maxActionKeys = 4

// keyPills are action id's keys in 快捷键, one pill each: a press records a
// key in that one's place, × takes it away and + records one more. A key
// taken system wide is one alone.
func (a *app) keyPills(c *ui.Context, id keyActionID, pill func(ui.Element, string, ui.Color)) {
	act, combos := keyActions[id], a.bound(id).combos
	record := func(slot int) {
		a.cancelBossKeyRec()
		a.keyRec = &keyRecording{id: id, slot: slot, focus: true, other: actNone}
	}
	ui.Row(c.Key("keys-" + act.id)).Gap(4).AlignItems(ui.Center).Children(func() {
		if len(combos) == 0 {
			b := ui.ButtonBase(c.Key("key-" + act.id)).FocusRing(false).Label(tl("修改" + act.what + "的快捷键"))
			pill(b, "未设置", onOff(b.Hovered(), pal.accent, pal.hairline))
			if b.Clicked() {
				record(0)
			}
			return
		}
		for i, k := range combos {
			label := "修改" + act.what + "的快捷键"
			if i > 0 {
				label += " " + k.label()
			}
			b := ui.ButtonBase(c.Key(fmt.Sprintf("key-%s-%d", act.id, i))).FocusRing(false).Label(tl(label))
			pill(b, k.label(), onOff(b.Hovered(), pal.accent, pal.hairline))
			if b.Clicked() {
				record(i + 1)
			}
			x := iconButton(c.Key(fmt.Sprintf("key-off-%s-%d", act.id, i)), iconClose, 9, pal.faint, "删除快捷键").
				Label(tl("删除" + act.what + "的快捷键 " + k.label()))
			if x.Clicked() {
				a.unbindKey(id, i+1)
			}
		}
		if act.scope != scopeGlobal && len(combos) < maxActionKeys {
			if iconButton(c.Key("key-add-"+act.id), iconPlus, 11, pal.muted, "添加备用快捷键").
				Label(tl("添加" + act.what + "的备用快捷键")).Tooltip(tl("添加备用快捷键")).Clicked() {
				record(-1)
			}
		}
	})
}
