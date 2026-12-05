package mimebuild

import "testing"

func TestHTMLToText(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"paragraphs", `<p>Hello   <b>world</b>!</p><p>Second&nbsp;para</p>`, "Hello world!\n\nSecond para"},
		{"br", `Line one<br>Line two<br><br>Line four`, "Line one\nLine two\n\nLine four"},
		{"link", `See <a href="https://example.com/x">the docs</a> now.`, "See the docs <https://example.com/x> now."},
		{"link same as text", `<a href="https://example.com">https://example.com</a>`, "https://example.com"},
		{"mailto", `Write <a href="mailto:bob@example.com">Bob</a> or <a href="mailto:al@example.com">al@example.com</a>`, "Write Bob <bob@example.com> or al@example.com"},
		{"ul", `<p>Items:</p><ul><li>One</li><li>Two<ul><li>Nested</li></ul></li></ul><p>After</p>`, "Items:\n\n- One\n- Two\n  - Nested\n\nAfter"},
		{"ol", `<ol start="3"><li>Three</li><li>Four</li></ol>`, "3. Three\n4. Four"},
		{"quote", `<div>Thanks!</div><div>On Mon, Bob wrote:</div><blockquote type="cite"><p>Hi</p><p>How are you?</p><blockquote>deep</blockquote></blockquote>`,
			"Thanks!\nOn Mon, Bob wrote:\n\n> Hi\n>\n> How are you?\n>\n> > deep"},
		{"skip", `<head><style>p{color:red}</style><title>T</title></head><body><script>x()</script><p>Body</p></body>`, "Body"},
		{"img", `<p>Logo: <img src="cid:x" alt="ACME logo"></p>`, "Logo: [ACME logo]"},
		{"pre", "<pre>a  b\n  c</pre>", "a  b\n  c"},
		{"table", `<table><tr><td>Name</td><td>Value</td></tr><tr><td>A</td><td>1</td></tr></table>`, "Name Value\nA 1"},
		{"signature", `<p>Body</p><div class="mc-signature" data-mc-signature="1">Jane<br>ACME</div>`, "Body\n\n-- \nJane\nACME"},
		{"emptied signature: no separator", `<p>Body</p><div data-mc-signature="idn_x"><br></div>`, "Body"},
		{"signature (older web marker)", `<p>Body</p><div data-signature="1">Jane<br>ACME</div>`, "Body\n\n-- \nJane\nACME"},
		{"hr", `a<hr>b`, "a\n\n----------\n\nb"},
		{"entities", `Tom &amp; Jerry &lt;3`, "Tom & Jerry <3"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := HTMLToText(c.in); got != c.want {
				t.Errorf("HTMLToText(%q)\n got: %q\nwant: %q", c.in, got, c.want)
			}
		})
	}
}
