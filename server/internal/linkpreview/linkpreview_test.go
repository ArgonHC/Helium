package linkpreview

import "testing"

func TestParse(t *testing.T) {
	doc := `<!doctype html><html><head><title>Fallback title</title>
<meta property="og:title" content="  Open   Graph Title ">
<meta name="description" content="plain description">
<meta property="og:site_name" content="Example">
<meta property="og:image" content="/img.png">
</head><body><meta property="og:description" content="ignored in body"></body></html>`
	m := parse([]byte(doc), "text/html; charset=utf-8")
	if m.title != "Open Graph Title" || m.description != "plain description" || m.siteName != "Example" || m.image != "/img.png" {
		t.Fatalf("unexpected metadata: %+v", m)
	}
	m = parse([]byte(`<html><head><title>Only title</title></head></html>`), "text/html")
	if m.title != "Only title" || m.description != "" {
		t.Fatalf("fallback: %+v", m)
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"https://Example.COM/a#frag":  "https://example.com/a",
		"ftp://example.com/":          "",
		"https://user:pw@example.com": "",
		"javascript:alert(1)":         "",
	} {
		got, ok := normalize(in)
		if (want == "") == ok || (ok && got != want) {
			t.Errorf("normalize(%q) = %q, %v", in, got, ok)
		}
	}
}
