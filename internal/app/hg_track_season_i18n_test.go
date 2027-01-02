package app

import "testing"

// 更新至第N季 has English of its own, and leaves 更新至N集 to its own (#443).
func TestHGNewestSeasonEnglish(t *testing.T) {
	setUILang(langEnglish)
	t.Cleanup(func() { setUILang("") })
	for zh, want := range map[string]string{"更新至第10季": "Season 10 is out", "更新至12集": "Updated to ep 12"} {
		if got := tl(zh); got != want {
			t.Errorf("tl(%q) = %q, want %q", zh, got, want)
		}
	}
}
