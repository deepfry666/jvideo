package weread

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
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
}

var (
	blockTags = tagSet("p div h1 h2 h3 h4 h5 h6 li blockquote section article pre td th caption dt dd")
	voidTags  = tagSet("br img hr link meta input area base col embed source track wbr param")
	attrRe    = regexp.MustCompile(`([A-Za-z_:][-A-Za-z0-9_:.]*)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	remoteRe  = regexp.MustCompile(`^https?://`)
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
		case "img":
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

func (n *node) num(name string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(n.attrs[name]), "px"), 64)
	return max(0, v)
}

// picture is an img's address, "" for one that is no part of the text: a
// footnote's marker or a local path.
func (n *node) picture() string {
	src := strings.TrimSpace(n.attrs["src"])
	if !remoteRe.MatchString(src) || strings.Contains(strings.ToLower(n.attrs["class"]), "note") {
		return ""
	}
	return src
}

// parseChapter flattens a chapter's XHTML into paragraphs, one for each block
// element with text, and its pictures.
func parseChapter(xhtml string) (paras []string, images []Image) {
	addPictures := func(imgs []*node) {
		for _, im := range imgs {
			src, w := im.picture(), im.num("data-w")
			if src == "" || w > 0 && w < 60 { // icons
				continue
			}
			ratio := im.num("data-ratio")
			if ratio == 0 {
				h := im.num("data-h")
				if h == 0 {
					h = im.num("height")
				}
				if w == 0 {
					w = im.num("width")
				}
				if w > 0 {
					ratio = h / w
				}
			}
			images = append(images, Image{Index: len(paras), URL: src, Ratio: ratio})
			paras = append(paras, "")
		}
	}
	addText := func(text string, imgs []*node) {
		pieces := strings.Split(text, InlineMark)
		out := pieces[0]
		for i, piece := range pieces[1:] {
			if src := imgs[i].picture(); src != "" {
				images = append(images, Image{Index: len(paras), URL: src, Ratio: imgs[i].num("data-ratio"), Inline: true})
				out += InlineMark
			}
			out += piece
		}
		paras = append(paras, out)
	}
	// A basemap page's pictures are textures made for the web page's own
	// background, blank on paper: its text shows without them.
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
					if t := trim(text); strings.ReplaceAll(t, InlineMark, "") != "" {
						addText(t, imgs[from:at])
					}
					text, from = "", at
				}
				for line := range strings.SplitSeq(b.String(), lineCut) {
					n := strings.Count(line, InlineMark)
					if n > 0 && trim(strings.ReplaceAll(line, InlineMark, "")) == "" {
						flush()
						at += n
						if !decor {
							addPictures(imgs[from:at])
						}
						from = at
						continue
					}
					text += line
					at += n
				}
				flush()
			case k.tag == "img":
				if !decor {
					addPictures([]*node{k})
				}
			default:
				walk(k, decor)
			}
		}
	}
	walk(parseMarkup(strings.ReplaceAll(strings.ReplaceAll(xhtml, "\r\n", "\n"), "\r", "\n")), false)
	return paras, images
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

// paragraphOffsets finds where each paragraph starts in source, counted in
// UTF-16 units: the unit of WeRead's reading positions.
func paragraphOffsets(source string, paras []string, images []Image) []int {
	probes := make([]string, len(paras))
	for i, p := range paras {
		p, _, _ = strings.Cut(p, InlineMark)
		probes[i] = utf16Prefix(trim(p), 6)
	}
	for _, im := range images {
		if !im.Inline {
			probes[im.Index] = im.URL
		}
	}
	out := make([]int, len(paras))
	at, units := 0, 0 // how far source is searched, and that in UTF-16 units
	skip := func(n int) {
		units += utf16Len(source[at : at+n])
		at += n
	}
	for i, probe := range probes {
		out[i] = units
		if probe == "" {
			continue
		}
		d := strings.Index(source[at:], probe)
		if d < 0 {
			probe = html.EscapeString(probe)
			d = strings.Index(source[at:], probe)
		}
		if d >= 0 {
			skip(d)
			out[i] = units
			skip(len(probe)) // the next paragraph may begin alike
		}
	}
	return out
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
