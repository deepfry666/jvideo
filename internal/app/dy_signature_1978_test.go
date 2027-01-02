package app

import (
	"slices"
	"strings"
	"testing"

	"douyin/internal/dy"
)

func signaturePage1978() *page {
	sig := "女孩子嘛 她想要你就给她吧\n\n 恩师@小臭鱼香rose（恩师SHUE） 恋人@不可思议达尔文"
	span := func(s, id string) dy.Mention {
		i := strings.Index(sig, s)
		return dy.Mention{Start: i, End: i + len(s), SecUID: id}
	}
	p := stub("@林", 6)
	p.grid, p.authorID, p.covers = true, "s0", portraitCovers
	p.user = &dy.User{ID: "s0", Name: "林", Handle: "52451718156", Place: "河南", Following: 1287, Followers: 55000, Liked: 301000,
		Signature: sig, SignatureMentions: []dy.Mention{span("@小臭鱼香rose（恩师SHUE）", "s1"), span("@不可思议达尔文", "s2")}}
	return p
}

// #1978: an @某人 in an author's signature opens that author by the sec_uid
// Douyin gives, its whole nickname the link, where it searched the name.
func TestSignatureMentionOpensAuthor1978(t *testing.T) {
	a := withRoots(&app{pages: []*page{stub("推荐", 1)}})
	a.pages = append(a.pages, signaturePage1978())
	var opened []string
	a.openAuthorFn = func(_ *page, name, id string) { opened = append(opened, name+" "+id) }
	tt := newTester(a)
	tt.Frame()
	for _, label := range []string{"@小臭鱼香rose（恩师SHUE）", "@不可思议达尔文"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v in %q", label, err, tt.Texts())
		}
		tt.Frame()
	}
	if want := []string{"小臭鱼香rose（恩师SHUE） s1", "不可思议达尔文 s2"}; !slices.Equal(opened, want) {
		t.Fatalf("opened %q, want %q", opened, want)
	}
}
