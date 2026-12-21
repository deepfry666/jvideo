package weread

import (
	"slices"
	"testing"
)

// A figure sharing its block with its caption is a picture of its own, as the
// web reader shows it; a picture inside a sentence stays inline.
func TestFigureBesideCaption(t *testing.T) {
	const pic = "https://res.weread.qq.com/wrepub/epub_1_"
	paras, images := parseChapter(`<html><body>` +
		`<div class="bodyPic"><div><img src="` + pic + `1" data-w="800px" data-ratio="0.6"/></div><p>图1-1</p></div>` +
		`<p><img src="` + pic + `2" data-w="800px" data-ratio="0.75"/><br/>图1-2</p>` +
		`<p>来自山乡圪<img src="` + pic + `3" data-w="175px" data-ratio="1.143"/>，第二段。</p>` +
		`<div>上文<br/><img src="` + pic + `4" data-w="800px"/><br/>下文<img src="` + pic + `5"/>完</div>` +
		`<p>第一行<br/>第二行</p>` +
		`</body></html>`)
	want := []string{"", "图1-1", "", "图1-2", "来自山乡圪" + InlineMark + "，第二段。",
		"上文", "", "下文" + InlineMark + "完", "第一行第二行"}
	if !slices.Equal(paras, want) {
		t.Fatalf("paragraphs %q, want %q", paras, want)
	}
	wantImages := []Image{
		{Index: 0, URL: pic + "1", Ratio: 0.6},
		{Index: 2, URL: pic + "2", Ratio: 0.75},
		{Index: 4, URL: pic + "3", Ratio: 1.143, Inline: true},
		{Index: 6, URL: pic + "4"},
		{Index: 7, URL: pic + "5", Inline: true},
	}
	if !slices.Equal(images, wantImages) {
		t.Fatalf("images %+v, want %+v", images, wantImages)
	}
}
