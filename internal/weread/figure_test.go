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
		`<p>来自山乡圪<img class="s-pic" src="` + pic + `3" data-w="175px" data-ratio="1.143"/>，第二段。</p>` +
		`<div>上文<br/><img src="` + pic + `4" data-w="800px"/><br/>下文<img class="s-pic" src="` + pic + `5"/>完</div>` +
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

// A tutorial's screenshots stand between the words of a step, load late or sit
// in an svg: each is a picture of its own. Buttons and rare characters stay in
// their sentence, and footnote marks go (#203).
func TestTutorialFigures(t *testing.T) {
	const pic = "https://res.weread.qq.com/wrepub/"
	paras, images := parseChapter(`<html><body>` +
		`<p>（1）执行【新建】命令。<img src="` + pic + `step1.jpg" data-w="580px" data-ratio="0.65"/>弹出对话框后单击确定。</p>` +
		`<div class="pic"><img data-w="640" data-h="480" src="../Images/placeholder.gif" data-src="//res.weread.qq.com/wrepub/layer.jpg?a=1&amp;b=2"/><span>图3-5 图层面板</span></div>` +
		`<figure><img data-original="` + pic + `brush.jpg" width="100%"/><figcaption>图3-6 画笔设置</figcaption></figure>` +
		`<div><svg viewBox="0 0 800 600"><image width="100%" height="100%" xlink:href="` + pic + `svg.jpg"/></svg></div>` +
		`<p>山乡圪<img class="s-pic" src="` + pic + `leng.png" data-w="175px" data-ratio="1.143"/>点击<img src="` + pic + `btn.png" data-w="24px" data-h="24px"/>按钮。<img class="qqreader-footnote" src="` + pic + `note.png"/></p>` +
		`</body></html>`)
	want := []string{"（1）执行【新建】命令。", "", "弹出对话框后单击确定。", "", "图3-5 图层面板", "", "图3-6 画笔设置", "", "山乡圪" + InlineMark + "点击" + InlineMark + "按钮。"}
	if !slices.Equal(paras, want) {
		t.Fatalf("paragraphs %q, want %q", paras, want)
	}
	wantImages := []Image{
		{Index: 1, URL: pic + "step1.jpg", Ratio: 0.65},
		{Index: 3, URL: pic + "layer.jpg?a=1&b=2", Ratio: 0.75},
		{Index: 5, URL: pic + "brush.jpg"},
		{Index: 7, URL: pic + "svg.jpg", Ratio: 0.75},
		{Index: 8, URL: pic + "leng.png", Ratio: 1.143, Inline: true},
		{Index: 8, URL: pic + "btn.png", Ratio: 1, Inline: true},
	}
	if !slices.Equal(images, wantImages) {
		t.Fatalf("images %+v, want %+v", images, wantImages)
	}
}
