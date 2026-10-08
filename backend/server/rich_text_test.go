package server

import "testing"

func TestSanitizeRich(t *testing.T) {
	cases := map[string]string{
		`plain text <b>kept as is</b>`: `plain text <b>kept as is</b>`,
		`<p style="text-align: center">Hi <script>alert(1)</script><b>there</b></p>`:             `<p style="text-align: center">Hi <b>there</b></p>`,
		`<p onclick="x()" style="color:red">a</p>`:                                               `<p>a</p>`,
		`<a href="javascript:alert(1)">x</a>`:                                                    `<a rel="noopener noreferrer nofollow">x</a>`,
		`<a href="https://ex.vn" target="_self">x</a>`:                                           `<a href="https://ex.vn" target="_blank" rel="noopener noreferrer nofollow">x</a>`,
		`<img src="/api/v1/campaign-art/a.jpg" onerror="x"><img src="http://x/y.png">`:           `<img src="/api/v1/campaign-art/a.jpg">`,
		`<table><tbody><tr><td colspan="2" style="text-align:right">1</td></tr></tbody></table>`: `<table><tbody><tr><td colspan="2" style="text-align:right">1</td></tr></tbody></table>`,
		`<div><iframe src="https://x"></iframe><span>t</span></div>`:                             `t`,
	}
	for in, want := range cases {
		if got := sanitizeRich(in); got != want {
			t.Errorf("sanitizeRich(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}
