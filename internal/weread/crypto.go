// Package weread is a client for the WeRead (微信读书) web reader: the shelf,
// search, rankings, chapter text, reading progress and WeChat QR sign-in that
// weread.qq.com itself offers.
//
// The protocol is ported from margbug01/MyDouyin (Apache-2.0), its native
// internal/weread and the weread plugin that replaced it.
package weread

import (
	"cmp"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

func md5hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func sha256hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// encodeE frames an identifier the way the web reader does: digits in groups
// of nine as hex, anything else as the hex of its UTF-16 units, between
// pieces of its MD5. encodeE(bookID) is also the hash in a reader page's URL.
func encodeE(input string) string {
	sum := md5hex(input)
	kind := "4"
	var parts []string
	if input != "" && strings.Trim(input, "0123456789") == "" {
		kind = "3"
		for i := 0; i < len(input); i += 9 {
			n, _ := strconv.ParseInt(input[i:min(len(input), i+9)], 10, 64)
			parts = append(parts, strconv.FormatInt(n, 16))
		}
	} else {
		var b strings.Builder
		for _, u := range utf16.Encode([]rune(input)) {
			b.WriteString(strconv.FormatInt(int64(u), 16))
		}
		parts = []string{b.String()}
	}
	out := sum[:3] + kind + "2" + sum[len(sum)-2:]
	for i, p := range parts {
		if i > 0 {
			out += "g"
		}
		n := strconv.FormatInt(int64(len(p)), 16)
		if len(n) == 1 {
			n = "0" + n
		}
		out += n + p
	}
	if len(out) < 20 {
		out += sum[:20-len(out)]
	}
	return out + md5hex(out)[:3]
}

// escapeComponent is JavaScript's encodeURIComponent, which the signature is
// computed over: url.QueryEscape differs on the space and !'()*.
func escapeComponent(s string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexDigits[c>>4])
		b.WriteByte(hexDigits[c&15])
	}
	return b.String()
}

// sortedQS joins params by key order as a query string.
func sortedQS(params map[string]string) string {
	parts := make([]string, 0, len(params))
	for _, k := range slices.Sorted(maps.Keys(params)) {
		parts = append(parts, k+"="+escapeComponent(params[k]))
	}
	return strings.Join(parts, "&")
}

// sign is the request signature: a rolling hash over the sorted query string.
func sign(qs string) string {
	h1, h2 := 0x15051505, 0x15051505
	n := len(qs)
	for i := n - 1; i > 0; i -= 2 {
		h1 = 0x7fffffff & (h1 ^ int(qs[i])<<((n-i)%30))
		h2 = 0x7fffffff & (h2 ^ int(qs[i-1])<<(i%30))
	}
	return strconv.FormatInt(int64(h1+h2), 16)
}

// checkedBody checks a chapter fragment's leading MD5 and returns what
// follows it, "" when they disagree.
func checkedBody(d string) string {
	if len(d) <= 32 {
		return d
	}
	if strings.EqualFold(d[:32], md5hex(d[32:])) {
		return d[32:]
	}
	return ""
}

// swapPositions derives, from a payload's last characters, the positions
// whose characters were swapped.
func swapPositions(s string) []int {
	n := len(s)
	if n < 4 {
		return nil
	}
	if n < 11 {
		return []int{0, 2}
	}
	tail := min(4, (n+9)/10)
	var digits strings.Builder
	for i := n - 1; i > n-1-tail; i-- {
		// The character's binary digits, read again as base 4.
		v, _ := strconv.ParseInt(strconv.FormatInt(int64(s[i]), 2), 4, 64)
		digits.WriteString(strconv.FormatInt(v, 10))
	}
	limit := n - tail - 2
	if limit <= 0 {
		return nil
	}
	ds, w := digits.String(), len(strconv.Itoa(limit))
	at := func(off int) int {
		v, _ := strconv.Atoi(ds[off:min(len(ds), off+w)])
		return v % limit
	}
	var out []int
	for off := 0; len(out) < 10 && off+w < len(ds); off += w {
		out = append(out, at(off), at(off+1))
	}
	return out
}

// unscramble drops the payload's first character, swaps the moved characters
// back and decodes the base64, as leniently as a browser's atob.
func unscramble(input string) string {
	if input == "" {
		return ""
	}
	s := []byte(input[1:])
	pos := swapPositions(input[1:])
	for i := len(pos) - 1; i >= 1; i -= 2 {
		for j := 1; j >= 0; j-- {
			if x, y := pos[i]+j, pos[i-1]+j; x < len(s) && y < len(s) {
				s[x], s[y] = s[y], s[x]
			}
		}
	}
	clean := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '+' || r == '/' {
			return r
		}
		return -1
	}, strings.TrimRight(string(s), "="))
	if len(clean)%4 == 1 {
		clean = clean[:len(clean)-1]
	}
	raw, _ := base64.RawStdEncoding.DecodeString(clean)
	return strings.ToValidUTF8(string(raw), "\uFFFD")
}

// fragmentParams is the signed body of a chapter fragment's request.
func fragmentParams(bookID string, chapterUID int, now int64) map[string]string {
	r := rand.IntN(10000)
	ts := strconv.FormatInt(now, 10)
	p := map[string]string{
		"b": encodeE(bookID), "c": encodeE(strconv.Itoa(chapterUID)),
		"r": strconv.Itoa(r * r), "st": "0", "ct": ts,
		"ps": encodeE(ts), "pc": encodeE(ts), "sc": "0",
	}
	p["s"] = sign(sortedQS(p))
	return p
}

// appID is the web reader's identifier for a browser's User-Agent.
func appID(ua string) string {
	parts := strings.Split(ua, " ")
	digits := ""
	for _, p := range parts[:min(len(parts), 12)] {
		digits += strconv.Itoa(len(p) % 10)
	}
	h := 0
	for i := 0; i < len(ua); i++ {
		h = (131*h + int(ua[i])) & 0x7fffffff
	}
	return "wb" + digits + "h" + strconv.Itoa(h)
}

func firstNonEmpty(vals ...string) string { return cmp.Or(vals...) }
