package wiki

import (
	"strings"
	"testing"
	"time"
)

var opts = Options{
	UserName: func(l string) (string, bool) { return "王小美", l == "amy" },
	Image:    func(n string) (string, bool) { return "/api/attachments/7", n == "a.png" },
}

func TestRender(t *testing.T) {
	for in, want := range map[string]string{
		"h2. 標題": "<h2>標題</h2>",
		"*粗體* 與 _斜體_ -刪除- +底線+":              "<p><strong>粗體</strong> 與 <em>斜體</em> <del>刪除</del> <ins>底線</ins></p>",
		"中文*粗體*中文":                           "<p>中文<strong>粗體</strong>中文</p>",
		"snake_case_name a-b-c":              "<p>snake_case_name a-b-c</p>",
		"{{x < y}}":                          "<p><code>x &lt; y</code></p>",
		"* a\n** b\n* c":                     "<ul><li>a<ul><li>b</li></ul></li><li>c</li></ul>",
		"# a\n# b":                           "<ol><li>a</li><li>b</li></ol>",
		"||甲||乙||\n|1|[x|https://e.test/a]|": `<table><tr><th>甲</th><th>乙</th></tr><tr><td>1</td><td><a href="https://e.test/a" rel="noopener noreferrer nofollow" target="_blank">x</a></td></tr></table>`,
		"{code:java}\n*a* <b>\n{code}":       `<pre class="code"><code>*a* &lt;b&gt;</code></pre>`,
		"{quote}\n引用\n{quote}":               "<blockquote><p>引用</p></blockquote>",
		"前 {noformat}x{noformat} 後":          `<p>前</p><pre class="noformat"><code>x</code></pre><p>後</p>`,
		"{color:red}紅{color}":                `<p><span style="color:red">紅</span></p>`,
		"[~amy] 看 ABC-12":                    `<p><span class="mention">@王小美</span> 看 <a href="/browse/ABC-12">ABC-12</a></p>`,
		"!a.png|thumbnail!":                  `<p><img class="wiki-thumb" src="/api/attachments/7" alt="a.png"></p>`,
		"哇! 好!":                              "<p>哇! 好!</p>",
		"[不是連結] a":                           "<p>[不是連結] a</p>",
		`\*不是粗體\*`:                           "<p>*不是粗體*</p>",
	} {
		if got := Render(in, opts); got != want {
			t.Errorf("Render(%q)\n got %s\nwant %s", in, got, want)
		}
	}
}

func TestNoInjection(t *testing.T) {
	for _, in := range []string{
		`<script>alert(1)</script>`,
		`[x|javascript:alert(1)]`,
		`[javascript:alert(1)]`,
		`!javascript:alert(1)!`,
		`!x.png" onerror="alert(1)!`,
		`{color:red;background:url(//e)}x{color}`,
		`[a|https://e.test/"onmouseover="alert(1)]`,
		`{panel:title=<img src=x onerror=alert(1)>}y{panel}`,
		`[~<img onerror=1>]`,
	} {
		got := Render(in, opts)
		for _, bad := range []string{"<script", `href="javascript`, `" onerror=`, `"onmouseover`, "<img src=x", "<img onerror", "style=\"color:red;"} {
			if strings.Contains(got, bad) {
				t.Errorf("Render(%q) 含有 %q：%s", in, bad, got)
			}
		}
	}
}

func TestPathological(t *testing.T) {
	// 大量未閉合標記不可造成指數或明顯的平方時間
	Render(strings.Repeat("*a [ ! {color:red} _b ", 5000), opts)
}

func TestLargeInputStaysFast(t *testing.T) {
	for name, in := range map[string]string{
		"非連結的中括號": strings.Repeat("[a] ", 50000),
		"非圖片的驚嘆號": strings.Repeat("!a! ", 50000),
		"未閉合區塊":   strings.Repeat("{code:x}\n", 30000),
		"未閉合等寬":   strings.Repeat("{{ ", 70000),
		"未閉合顏色":   strings.Repeat("{color:red}", 20000),
		"未閉合引文":   strings.Repeat(" ??a", 50000),
	} {
		start := time.Now()
		Render(in, opts)
		if d := time.Since(start); d > time.Second {
			t.Errorf("%s（%d bytes）花了 %v", name, len(in), d)
		}
	}
}
