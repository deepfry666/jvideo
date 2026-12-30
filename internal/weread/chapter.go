package weread

import (
	"cmp"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// InlineMark stands in a paragraph's text for an inline picture (U+FFFC): a
// rare character the book has no glyph for.
const InlineMark = "\uFFFC"

// lineCut marks, in a block's gathered text, an inner block's edge or a line
// break. It only tells a picture on a line of its own from one in a sentence.
const lineCut = "\x00"

// Image is a picture in a chapter. Paragraphs[Index] is the empty paragraph
// it takes or, when Inline, the text holding its InlineMark; a paragraph's
// inline pictures come in the order of their marks.
type Image struct {
	Index  int
	URL    string
	Ratio  float64 // height over width, 0 when unknown
	Inline bool
}

// node is an element of a chapter's markup, or text when tag is "".
type node struct {
	tag, text string
	attrs     map[string]string
	kids      []*node
	boxRatio  float64 // the svg's it is in
}

var (
	blockTags  = tagSet("p div h1 h2 h3 h4 h5 h6 li blockquote section article pre td th caption dt dd figure figcaption")
	glyphClass = regexp.MustCompile(`(?i)s-pic|inline|emot|emoji|icon`)
	pxRe       = regexp.MustCompile(`(?i)^\d+(?:\.\d+)?(?:px)?$`)
	voidTags   = tagSet("br img hr link meta input area base col embed source track wbr param")
	attrRe     = regexp.MustCompile(`([A-Za-z_:][-A-Za-z0-9_:.]*)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	remoteRe   = regexp.MustCompile(`(?i)^https?://`)
)

func tagSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, t := range strings.Fields(s) {
		m[t] = true
	}
	return m
}

func trim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' })
}

// parseMarkup builds a chapter's element tree. Chapters are XHTML, where
// <title/> and <p/> close themselves, which an HTML parser would misread.
func parseMarkup(s string) *node {
	root := &node{tag: "#doc"}
	stack := []*node{root}
	add := func(n *node) {
		top := stack[len(stack)-1]
		top.kids = append(top.kids, n)
	}
	for s != "" {
		lt := strings.IndexByte(s, '<')
		if lt < 0 {
			add(&node{text: html.UnescapeString(s)})
			break
		}
		if lt > 0 {
			add(&node{text: html.UnescapeString(s[:lt])})
		}
		s = s[lt:]
		if strings.HasPrefix(s, "<!--") {
			_, s, _ = strings.Cut(s, "-->")
			continue
		}
		if strings.HasPrefix(s, "<!") || strings.HasPrefix(s, "<?") {
			_, s, _ = strings.Cut(s, ">")
			continue
		}
		end := tagEnd(s)
		if end < 0 {
			break
		}
		inner := s[1:end]
		s = s[end+1:]
		if name, ok := strings.CutPrefix(inner, "/"); ok {
			name = strings.ToLower(strings.TrimSpace(name))
			for k := len(stack) - 1; k >= 1; k-- {
				if stack[k].tag == name {
					stack = stack[:k]
					break
				}
			}
			continue
		}
		name := inner
		if i := strings.IndexAny(inner, " \t\r\n/"); i >= 0 {
			name = inner[:i]
		}
		if name == "" {
			continue
		}
		n := &node{tag: strings.ToLower(name), attrs: map[string]string{}}
		for _, m := range attrRe.FindAllStringSubmatch(inner[len(name):], -1) {
			n.attrs[strings.ToLower(m[1])] = html.UnescapeString(m[2] + m[3])
		}
		add(n)
		if !voidTags[n.tag] && !strings.HasSuffix(strings.TrimSpace(inner), "/") {
			stack = append(stack, n)
		}
	}
	return root
}

// tagEnd is the index of the '>' that ends the tag s starts with, past any
// in its attribute values.
func tagEnd(s string) int {
	quote := byte(0)
	for i := 1; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return i
		}
	}
	return -1
}

// gather appends all of n's text to b, an InlineMark for each picture, which
// goes to imgs, and a lineCut where a line ends.
func (n *node) gather(b *strings.Builder, imgs *[]*node) {
	for _, k := range n.kids {
		switch k.tag {
		case "":
			b.WriteString(strings.NewReplacer(InlineMark, "", lineCut, "").Replace(k.text))
		case "img", "image":
			b.WriteString(InlineMark)
			*imgs = append(*imgs, k)
		case "br":
			b.WriteString(lineCut)
		default:
			if blockTags[k.tag] {
				b.WriteString(lineCut)
				k.gather(b, imgs)
				b.WriteString(lineCut)
			} else {
				k.gather(b, imgs)
			}
		}
	}
}

// px is a length in pixels, 0 for a percentage or none.
func (n *node) px(names ...string) float64 {
	for _, name := range names {
		raw := strings.TrimSpace(n.attrs[name])
		if !pxRe.MatchString(raw) {
			continue
		}
		if v, _ := strconv.ParseFloat(strings.TrimSuffix(strings.ToLower(raw), "px"), 64); v > 0 {
			return v
		}
	}
	return 0
}

func (n *node) footnote() bool { return strings.Contains(strings.ToLower(n.attrs["class"]), "note") }

// picture is an img's address, "" for one that is no part of the text: a
// footnote's marker or a local path. A page that loads its pictures late
// keeps the address aside; an svg's image has it in a link.
func (n *node) picture() string {
	if n.footnote() {
		return ""
	}
	for _, name := range []string{"src", "data-src", "data-original", "xlink:href", "href"} {
		src := strings.TrimSpace(n.attrs[name])
		if strings.HasPrefix(src, "//") {
			src = "https:" + src
		}
		if remoteRe.MatchString(src) {
			return src
		}
	}
	return ""
}

// glyph reports whether a picture among text stands for a character or a
// button, and so stays in its sentence, where a figure does not.
func (n *node) glyph() bool {
	if glyphClass.MatchString(n.attrs["class"]) {
		return true
	}
	w, h := n.px("data-w", "width"), n.px("data-h", "height")
	return w > 0 && w < 60 || h > 0 && h < 48
}

// ratio is a picture's height over its width, 0 when unknown.
func (n *node) ratio() float64 {
	if v, _ := strconv.ParseFloat(strings.TrimSpace(n.attrs["data-ratio"]), 64); v > 0 {
		return v
	}
	if w, h := n.px("data-w", "data-w-new", "width"), n.px("data-h", "height"); w > 0 && h > 0 {
		return h / w
	}
	return n.boxRatio
}

// viewRatio is an svg's height over its width.
func (n *node) viewRatio() float64 {
	if box := strings.FieldsFunc(n.attrs["viewbox"], func(r rune) bool { return r == ',' || unicode.IsSpace(r) }); len(box) == 4 {
		w, _ := strconv.ParseFloat(box[2], 64)
		h, _ := strconv.ParseFloat(box[3], 64)
		if w > 0 && h > 0 {
			return h / w
		}
	}
	if w, h := n.px("width"), n.px("height"); w > 0 && h > 0 {
		return h / w
	}
	return 0
}

// parseChapter flattens a chapter's XHTML into paragraphs, one for each block
// element with text, and its pictures.
func parseChapter(xhtml string) (paras []string, images []Image) {
	addPicture := func(im *node) {
		src, w := im.picture(), im.px("data-w", "data-w-new", "width")
		if src == "" || w > 0 && w < 60 { // icons
			return
		}
		images = append(images, Image{Index: len(paras), URL: src, Ratio: im.ratio()})
		paras = append(paras, "")
	}
	addText := func(text string, glyphs []*node) {
		text = trim(text)
		if trim(strings.ReplaceAll(text, InlineMark, "")) == "" {
			return
		}
		for _, im := range glyphs {
			images = append(images, Image{Index: len(paras), URL: im.picture(), Ratio: im.ratio(), Inline: true})
		}
		paras = append(paras, text)
	}
	// add adds a block's text, a figure in the midst of it on its own between
	// what comes before and after, as a tutorial's screenshots are (#203). A
	// basemap page's pictures are textures made for the web page's own
	// background, blank on paper: its text shows without them.
	add := func(text string, imgs []*node, decor bool) {
		pieces := strings.Split(text, InlineMark)
		alone := trim(strings.Join(pieces, "")) == ""
		run := pieces[0]
		var glyphs []*node
		for i, im := range imgs {
			switch {
			case im.picture() == "":
			case !alone && im.glyph():
				run += InlineMark
				glyphs = append(glyphs, im)
			default:
				addText(run, glyphs)
				run, glyphs = "", nil
				if !decor {
					addPicture(im)
				}
			}
			run += pieces[i+1]
		}
		addText(run, glyphs)
	}
	var walk func(n *node, decor bool)
	walk = func(n *node, decor bool) {
		for _, k := range n.kids {
			decor := decor || strings.Contains(strings.ToLower(k.attrs["class"]), "basemap")
			switch {
			case blockTags[k.tag]:
				var b strings.Builder
				var imgs []*node
				k.gather(&b, &imgs)
				// The block's text is one paragraph, its inner lines joined; a
				// line of pictures alone, its caption on another, is a picture
				// of its own, as the web reader shows it (upstream #1218).
				text, from, at := "", 0, 0 // imgs[from:at] are text's
				flush := func() {
					add(text, imgs[from:at], decor)
					text, from = "", at
				}
				for line := range strings.SplitSeq(b.String(), lineCut) {
					n := strings.Count(line, InlineMark)
					if n > 0 && trim(strings.ReplaceAll(line, InlineMark, "")) == "" {
						flush()
						text, at = line, at+n
						flush()
						continue
					}
					text += line
					at += n
				}
				flush()
			case k.tag == "img" || k.tag == "image":
				if !decor {
					addPicture(k)
				}
			default:
				walk(k, decor)
			}
		}
	}
	doc := parseMarkup(strings.ReplaceAll(strings.ReplaceAll(xhtml, "\r\n", "\n"), "\r", "\n"))
	doc.fitImages(0)
	walk(doc, false)
	return paras, images
}

// fitImages gives each svg's images the ratio of the page it draws, for those
// without one of their own.
func (n *node) fitImages(ratio float64) {
	if n.tag == "svg" {
		ratio = cmp.Or(n.viewRatio(), ratio)
	}
	n.boxRatio = ratio
	for _, k := range n.kids {
		k.fitImages(ratio)
	}
}

func splitLines(s string) []string {
	var out []string
	for line := range strings.SplitSeq(s, "\n") {
		if t := trim(line); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if n++; r > 0xFFFF {
			n++
		}
	}
	return n
}

// utf16Prefix is s up to n UTF-16 units, as a script's slice(0, n) counts.
func utf16Prefix(s string, n int) string {
	for i, r := range s {
		if n -= utf16Len(string(r)); n < 0 {
			return s[:i]
		}
	}
	return s
}

// paragraphSpans finds where each paragraph starts in source and, past its
// last character, ends, counted in UTF-16 units: the unit of WeRead's reading
// positions and highlights. It goes by the characters shown, so tags and
// entities inside a paragraph make no difference; a picture goes by its
// address. What is not found is where the paragraph before it is, its end 0.
// plain is a source without markup.
func paragraphSpans(source string, paras []string, images []Image, plain bool) (offsets, ends []int) {
	// shown is the text without spaces; its byte i comes from
	// source[from[i]:upto[i]].
	var shown strings.Builder
	var from, upto []int
	put := func(text string, at, end int) {
		text = withoutSpace(text)
		shown.WriteString(text)
		for range len(text) {
			from, upto = append(from, at), append(upto, end)
		}
	}
	at := 0
	if !plain {
		at = max(0, strings.Index(source, "<body"))
	}
	for at < len(source) {
		rest := source[at:]
		if !plain && rest[0] == '<' {
			end := tagEnd(rest)
			if strings.HasPrefix(rest, "<!--") {
				end = strings.Index(rest, "-->")
				if end >= 0 {
					end += 2
				}
			}
			if end < 0 {
				break
			}
			at += end + 1
			continue
		}
		if !plain && rest[0] == '&' {
			if semi := strings.IndexByte(rest[:min(len(rest), 40)], ';'); semi > 0 {
				if text := html.UnescapeString(rest[:semi+1]); text != rest[:semi+1] {
					put(text, at, at+semi+1)
					at += semi + 1
					continue
				}
			}
		}
		_, n := utf8.DecodeRuneInString(rest)
		put(rest[:n], at, at+n)
		at += n
	}

	units := make([]int, len(source)+1) // before each byte of source
	n := 0
	for i := 0; i < len(source); {
		r, size := utf8.DecodeRuneInString(source[i:])
		for k := range size {
			units[i+k] = n
		}
		n += utf16Len(string(r))
		i += size
	}
	units[len(source)] = n

	pictures := map[int]string{}
	for _, im := range images {
		if !im.Inline {
			pictures[im.Index] = im.URL
		}
	}
	text, seen, last := shown.String(), 0, 0
	offsets, ends = make([]int, len(paras)), make([]int, len(paras))
	for i, p := range paras {
		if want := withoutSpace(p); want != "" {
			if d := strings.Index(text[seen:], want); d >= 0 {
				last = from[seen+d]
				seen += d + len(want)
				ends[i] = units[upto[seen-1]]
			}
		} else if url := pictures[i]; url != "" {
			for _, u := range []string{url, html.EscapeString(url), strings.TrimPrefix(url, "https:")} {
				if d := strings.Index(source[last:], u); d >= 0 {
					last += d
					break
				}
			}
		}
		offsets[i] = units[last]
	}
	return offsets, ends
}

// withoutSpace is s without its spaces and the marks of inline pictures.
func withoutSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '\uFEFF' || r == '\uFFFC' || r == 0 {
			return -1
		}
		return r
	}, s)
}

// paragraphAt is the paragraph that position offset falls in.
func paragraphAt(offsets []int, offset int) int {
	at := 0
	for i, o := range offsets {
		if o > offset {
			break
		}
		at = i
	}
	return at
}
