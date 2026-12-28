package patch

import "testing"

const goSource = "package a\n\nfunc F(x bool) {\n\tif x {\n\t\ty()\n\t}\n}\n\nfunc G() {\n\tz()\n}\n"

func TestWhitespaceKeepsRestOfFile(t *testing.T) {
	out, strategy, err := ApplySearchReplace(goSource, []Replacement{{
		Search:  "if x {\n\ty()\n}",
		Replace: "if x {\n\tw()\n}",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if strategy != "whitespace" {
		t.Errorf("strategy = %q, want whitespace", strategy)
	}
	want := "package a\n\nfunc F(x bool) {\n\tif x {\n\t\tw()\n\t}\n}\n\nfunc G() {\n\tz()\n}\n"
	if string(out) != want {
		t.Errorf("patched file:\n%s\nwant:\n%s", out, want)
	}
}
