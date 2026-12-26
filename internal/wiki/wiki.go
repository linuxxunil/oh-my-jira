// Package wiki 把 Jira wiki markup 轉成安全的 HTML。
// 輸出只由本套件產生標籤，使用者文字一律跳脫。
package wiki

import (
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Options struct {
	UserName func(login string) (string, bool)
	Image    func(filename string) (string, bool) // 回傳本站網址
}

const maxDepth = 8

var (
	heading  = regexp.MustCompile(`^h([1-6])\.\s*(.*)$`)
	listItem = regexp.MustCompile(`^([*#]+|-)\s+(.*)$`)
	blockTag = regexp.MustCompile(`\{(code|noformat|quote|panel)(:[^}]*)?\}`)
	color    = regexp.MustCompile(`^\{color:(#[0-9a-fA-F]{3,6}|[a-zA-Z]{3,20})\}`)
	issueKey = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}-L?[0-9]+`)
	bareURL  = regexp.MustCompile(`^https?://[^\s\[\]|<>"]+[^\s\[\]|<>".,;:!?)}]`)
)

// Render 回傳 text 的 HTML。
func Render(text string, opts Options) string {
	var b strings.Builder
	r := &renderer{opts: opts, out: &b}
	r.blocks(strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), 0)
	return b.String()
}

type renderer struct {
	opts Options
	out  *strings.Builder
}

func (r *renderer) w(s ...string) {
	for _, v := range s {
		r.out.WriteString(v)
	}
}

func (r *renderer) blocks(lines []string, depth int) {
	var para []string
	var lists []byte // 開啟中的清單層級：'u' 或 'o'
	flush := func() {
		if len(para) > 0 {
			r.w("<p>")
			for n, l := range para {
				if n > 0 {
					r.w("<br>")
				}
				r.inline(l, depth)
			}
			r.w("</p>")
			para = nil
		}
	}
	closeLists := func(to int) {
		for len(lists) > to {
			r.w("</li></", string(lists[len(lists)-1]), "l>")
			lists = lists[:len(lists)-1]
		}
	}
	end := func() { flush(); closeLists(0) }

	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if m := blockTag.FindStringSubmatchIndex(line); m != nil && depth < maxDepth && !escaped(line, m[0]) {
			name := line[m[2]:m[3]]
			param := ""
			if m[4] >= 0 {
				param = line[m[4]+1 : m[5]]
			}
			closing := "{" + name + "}"
			// 找出結束標籤
			rest := line[m[1]:]
			body := []string{}
			after := ""
			found := false
			j := i
			for {
				if at := strings.Index(rest, closing); at >= 0 {
					body = append(body, rest[:at])
					after = rest[at+len(closing):]
					found = true
					break
				}
				body = append(body, rest)
				j++
				if j >= len(lines) {
					break
				}
				rest = lines[j]
			}
			if found {
				if before := strings.TrimSpace(line[:m[0]]); before != "" {
					closeLists(0)
					para = append(para, before)
				}
				end()
				r.block(name, param, trimBlank(body), depth)
				i = j
				if strings.TrimSpace(after) != "" {
					lines[j] = after
					i = j - 1
				}
				continue
			}
		}
		switch {
		case line == "":
			end()
		case line == "----":
			end()
			r.w("<hr>")
		case heading.MatchString(line):
			end()
			m := heading.FindStringSubmatch(line)
			r.w("<h", m[1], ">")
			r.inline(m[2], depth)
			r.w("</h", m[1], ">")
		case strings.HasPrefix(line, "bq. "):
			end()
			r.w("<blockquote><p>")
			r.inline(line[4:], depth)
			r.w("</p></blockquote>")
		case listItem.MatchString(line):
			flush()
			m := listItem.FindStringSubmatch(line)
			marks := m[1]
			if len(marks) > maxDepth {
				marks = marks[:maxDepth]
			}
			want := make([]byte, len(marks))
			for n := range marks {
				want[n] = 'u'
				if marks[n] == '#' {
					want[n] = 'o'
				}
			}
			keep := 0
			for keep < len(lists) && keep < len(want) && lists[keep] == want[keep] {
				keep++
			}
			closeLists(keep)
			if keep == len(want) {
				r.w("</li><li>")
			}
			for len(lists) < len(want) {
				r.w("<", string(want[len(lists)]), "l><li>")
				lists = append(lists, want[len(lists)])
			}
			r.inline(m[2], depth)
		case strings.HasPrefix(line, "|"):
			end()
			r.w("<table>")
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|") {
				row := strings.TrimSpace(lines[i])
				for !strings.HasSuffix(row, "|") && i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" && !strings.HasPrefix(strings.TrimSpace(lines[i+1]), "|") {
					i++
					row += "\n" + strings.TrimSpace(lines[i])
				}
				r.row(row, depth)
				i++
			}
			i--
			r.w("</table>")
		default:
			if len(lists) > 0 {
				r.w("<br>")
				r.inline(line, depth)
				continue
			}
			para = append(para, line)
		}
	}
	end()
}

func trimBlank(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func (r *renderer) block(name, param string, body []string, depth int) {
	switch name {
	case "code", "noformat":
		r.w(`<pre class="`, name, `"><code>`, html.EscapeString(strings.Join(body, "\n")), "</code></pre>")
	case "quote":
		r.w("<blockquote>")
		r.blocks(body, depth+1)
		r.w("</blockquote>")
	case "panel":
		r.w(`<div class="panel">`)
		for _, p := range strings.Split(param, "|") {
			if title, ok := strings.CutPrefix(p, "title="); ok {
				r.w(`<div class="panel-title">`, html.EscapeString(title), "</div>")
			}
		}
		r.blocks(body, depth+1)
		r.w("</div>")
	}
}

// row 切分表格列；連結與等寬文字內的 | 不切。
func (r *renderer) row(row string, depth int) {
	r.w("<tr>")
	i := 0
	for i < len(row) && row[i] == '|' {
		tag := "td"
		i++
		if i < len(row) && row[i] == '|' {
			tag = "th"
			i++
		}
		if i >= len(row) {
			break
		}
		start, nest := i, 0
		for i < len(row) {
			switch {
			case row[i] == '\\' && i+1 < len(row):
				i++
			case row[i] == '[' || row[i] == '{':
				nest++
			case (row[i] == ']' || row[i] == '}') && nest > 0:
				nest--
			}
			if row[i] == '|' && nest == 0 {
				break
			}
			i++
		}
		r.w("<", tag, ">")
		for n, l := range strings.Split(strings.TrimSpace(row[start:min(i, len(row))]), "\n") {
			if n > 0 {
				r.w("<br>")
			}
			r.inline(l, depth)
		}
		r.w("</", tag, ">")
	}
	r.w("</tr>")
}

var formats = map[byte][2]string{
	'*': {"<strong>", "</strong>"}, '_': {"<em>", "</em>"}, '-': {"<del>", "</del>"},
	'+': {"<ins>", "</ins>"}, '^': {"<sup>", "</sup>"}, '~': {"<sub>", "</sub>"},
}

func word(r rune) bool {
	// 中文字之間沒有空格，視為可作為標記邊界
	return (unicode.IsLetter(r) || unicode.IsDigit(r)) && !unicode.Is(unicode.Han, r)
}

func wordBefore(s string, i int) bool {
	c, _ := utf8.DecodeLastRuneInString(s[:i])
	return i > 0 && word(c)
}

func wordAfter(s string, i int) bool {
	c, _ := utf8.DecodeRuneInString(s[i:])
	return i < len(s) && word(c)
}

func escaped(s string, i int) bool {
	n := 0
	for i-n-1 >= 0 && s[i-n-1] == '\\' {
		n++
	}
	return n%2 == 1
}

func safeURL(s string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil {
		return "", false
	}
	switch u.Scheme {
	case "http", "https":
		return u.String(), u.Host != ""
	case "mailto":
		return u.String(), u.Opaque != ""
	}
	return "", false
}

func (r *renderer) anchor(href, label string, external bool) {
	r.w(`<a href="`, html.EscapeString(href), `"`)
	if external {
		r.w(` rel="noopener noreferrer nofollow" target="_blank"`)
	}
	r.w(">", html.EscapeString(label), "</a>")
}

// link 處理 [...] 內容；無法辨識時回傳 false。
func (r *renderer) link(body string) bool {
	if login, ok := strings.CutPrefix(body, "~"); ok {
		name := login
		if r.opts.UserName != nil {
			if n, ok := r.opts.UserName(login); ok {
				name = n
			}
		}
		r.w(`<span class="mention">@`, html.EscapeString(name), "</span>")
		return true
	}
	label, target, has := strings.Cut(body, "|")
	if !has {
		target, label = label, ""
	}
	target = strings.TrimSpace(target)
	if issueKey.FindString(target) == target && target != "" {
		if label == "" {
			label = target
		}
		r.anchor("/browse/"+target, label, false)
		return true
	}
	href, ok := safeURL(target)
	if !ok {
		return false
	}
	if label == "" {
		label = strings.TrimPrefix(target, "mailto:")
	}
	r.anchor(href, label, true)
	return true
}

func (r *renderer) image(body string) bool {
	name, param, _ := strings.Cut(body, "|")
	if name == "" || strings.TrimSpace(name) != name {
		return false
	}
	var src string
	ok := false
	if r.opts.Image != nil {
		src, ok = r.opts.Image(name)
	}
	if !ok {
		// 外部圖片不內嵌（避免洩漏瀏覽行為），改成連結
		if href, safe := safeURL(name); safe {
			r.anchor(href, name, true)
			return true
		}
		return false
	}
	class := "wiki-image"
	if strings.Contains(param, "thumbnail") {
		class = "wiki-thumb"
	}
	r.w(`<img class="`, class, `" src="`, html.EscapeString(src), `" alt="`, html.EscapeString(name), `"`)
	for _, p := range strings.Split(param, ",") {
		if v, found := strings.CutPrefix(strings.TrimSpace(p), "width="); found {
			if n, err := strconv.Atoi(strings.TrimSuffix(v, "px")); err == nil && n > 0 && n < 5000 {
				r.w(` width="`, strconv.Itoa(n), `"`)
			}
		}
	}
	r.w(">")
	return true
}

func (r *renderer) inline(s string, depth int) {
	noCloser := map[byte]bool{}
	text := 0 // 尚未輸出的純文字起點
	flush := func(to int) {
		r.w(html.EscapeString(s[text:to]))
		text = to
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && s[i+1] == '\\':
			flush(i)
			r.w("<br>")
			i += 2
			text = i
			continue
		case c == '\\' && i+1 < len(s) && strings.IndexByte(`*_-+^~{}[]|!?#\`, s[i+1]) >= 0:
			flush(i)
			text = i + 1
			i += 2
			continue
		case strings.HasPrefix(s[i:], "{{"):
			if end := strings.Index(s[i+2:], "}}"); end >= 0 {
				flush(i)
				r.w("<code>", html.EscapeString(s[i+2:i+2+end]), "</code>")
				i += end + 4
				text = i
				continue
			}
		case c == '{':
			if m := color.FindStringSubmatch(s[i:]); m != nil && depth < maxDepth {
				if end := strings.Index(s[i+len(m[0]):], "{color}"); end >= 0 {
					flush(i)
					r.w(`<span style="color:`, m[1], `">`)
					r.inline(s[i+len(m[0]):i+len(m[0])+end], depth+1)
					r.w("</span>")
					i += len(m[0]) + end + len("{color}")
					text = i
					continue
				}
			}
		case c == '[' && !noCloser['[']:
			end := strings.IndexByte(s[i+1:], ']')
			if end < 0 {
				noCloser['['] = true
				break
			}
			mark := r.out.Len()
			before := s[text:i]
			r.w(html.EscapeString(before))
			if r.link(s[i+1 : i+1+end]) {
				i += end + 2
				text = i
				continue
			}
			// 不是連結：撤回剛寫入的前置文字
			kept := r.out.String()[:mark]
			r.out.Reset()
			r.out.WriteString(kept)
		case c == '!' && !noCloser['!'] && !wordBefore(s, i):
			end := strings.IndexByte(s[i+1:], '!')
			if end < 0 {
				noCloser['!'] = true
				break
			}
			body := s[i+1 : i+1+end]
			mark := r.out.Len()
			r.w(html.EscapeString(s[text:i]))
			if r.image(body) {
				i += end + 2
				text = i
				continue
			}
			kept := r.out.String()[:mark]
			r.out.Reset()
			r.out.WriteString(kept)
		case strings.HasPrefix(s[i:], "??") && !wordBefore(s, i):
			if end := strings.Index(s[i+2:], "??"); end > 0 && depth < maxDepth {
				flush(i)
				r.w("<cite>")
				r.inline(s[i+2:i+2+end], depth+1)
				r.w("</cite>")
				i += end + 4
				text = i
				continue
			}
		case formats[c][0] != "" && !noCloser[c] && depth < maxDepth && !wordBefore(s, i) &&
			i+1 < len(s) && s[i+1] != ' ' && s[i+1] != c:
			end := -1
			for j := i + 2; j < len(s); j++ {
				if s[j] == c && s[j-1] != ' ' && !escaped(s, j) && !wordAfter(s, j+1) {
					end = j
					break
				}
			}
			if end < 0 {
				noCloser[c] = true
				break
			}
			flush(i)
			r.w(formats[c][0])
			r.inline(s[i+1:end], depth+1)
			r.w(formats[c][1])
			i = end + 1
			text = i
			continue
		case c >= 'A' && c <= 'Z' && !wordBefore(s, i) && (i == 0 || (s[i-1] != '-' && s[i-1] != '/')):
			if key := issueKey.FindString(s[i:]); key != "" && !wordAfter(s, i+len(key)) {
				flush(i)
				r.anchor("/browse/"+key, key, false)
				i += len(key)
				text = i
				continue
			}
		case c == 'h' && !wordBefore(s, i):
			if u := bareURL.FindString(s[i:]); u != "" {
				if href, ok := safeURL(u); ok {
					flush(i)
					r.anchor(href, u, true)
					i += len(u)
					text = i
					continue
				}
			}
		}
		i++
	}
	flush(len(s))
}
