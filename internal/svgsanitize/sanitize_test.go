package svgsanitize

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func run(t *testing.T, src string) (*Result, error) {
	t.Helper()
	return Sanitize(strings.NewReader(src))
}

const okPlan = `<?xml version="1.0"?>
<svg xmlns="http://www.w3.org/2000/svg" xmlns:inkscape="http://www.inkscape.org/namespaces/inkscape" viewBox="0 0 1200 800">
  <metadata>junk</metadata>
  <inkscape:namedview id="x"/>
  <style>.wall{stroke:#333;fill:url(#g)}</style>
  <defs><linearGradient id="g"><stop offset="0" stop-color="#fff"/></linearGradient></defs>
  <g inkscape:label="walls" id="walls"><rect class="wall" x="10" y="10" width="100" height="50"/></g>
  <text x="5" y="5">Лифт &amp; лестница</text>
  <image href="data:image/png;base64,iVBORw0KGgo=" width="10" height="10"/>
  <use xlink:href="#walls" xmlns:xlink="http://www.w3.org/1999/xlink"/>
</svg>`

func TestSanitizeValid(t *testing.T) {
	r, err := run(t, okPlan)
	if err != nil {
		t.Fatalf("корректный план отклонён: %v", err)
	}
	if r.Width != 1200 || r.Height != 800 {
		t.Errorf("размеры: %vx%v, ожидалось 1200x800", r.Width, r.Height)
	}
	out := string(r.Data)
	for _, bad := range []string{"inkscape", "metadata", "junk"} {
		if strings.Contains(out, bad) {
			t.Errorf("в результате остался %q", bad)
		}
	}
	for _, want := range []string{`class="wall"`, "Лифт &amp; лестница", `href="#walls"`, "data:image/png"} {
		if !strings.Contains(out, want) {
			t.Errorf("в результате нет %q:\n%s", want, out)
		}
	}
	// результат должен быть корректным XML
	dec := xml.NewDecoder(strings.NewReader(out))
	for {
		if _, err := dec.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("результат — не корректный XML: %v", err)
		}
	}
}

func TestSanitizeRejects(t *testing.T) {
	wrap := func(body string) string {
		return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10">` + body + `</svg>`
	}
	cases := map[string]string{
		"script":            wrap(`<script>alert(1)</script>`),
		"onload":            `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`,
		"onclick":           wrap(`<rect onclick="x()" width="1" height="1"/>`),
		"foreignObject":     wrap(`<foreignObject><div xmlns="http://www.w3.org/1999/xhtml">x</div></foreignObject>`),
		"external href":     wrap(`<image href="https://evil.example/a.png" width="1" height="1"/>`),
		"javascript href":   wrap(`<use href="javascript:alert(1)"/>`),
		"svg data image":    wrap(`<image href="data:image/svg+xml;base64,PHN2Zz4=" width="1" height="1"/>`),
		"anchor":            wrap(`<a href="#x"><rect width="1" height="1"/></a>`),
		"animate":           wrap(`<rect width="1" height="1"><set attributeName="onclick" to="x"/></rect>`),
		"css import":        wrap(`<style>@import url(https://evil.example/x.css);</style>`),
		"css external url":  wrap(`<style>.a{fill:url(https://evil.example/x)}</style>`),
		"css escape":        wrap(`<style>.a{background:\75rl(http://e)}</style>`),
		"style attr url":    wrap(`<rect style="fill:url(http://e/x)" width="1" height="1"/>`),
		"fill url external": wrap(`<rect fill="url(http://e/x)" width="1" height="1"/>`),
		"entity":            `<!DOCTYPE svg [<!ENTITY x "y">]><svg xmlns="http://www.w3.org/2000/svg"/>`,
		"proc inst":         `<?xml-stylesheet href="x.css"?><svg xmlns="http://www.w3.org/2000/svg"/>`,
		"not svg":           `<html><body>hi</body></html>`,
		"wrong namespace":   `<svg xmlns="http://example.com/other"/>`,
		"broken xml":        `<svg xmlns="http://www.w3.org/2000/svg"><g></svg>`,
		"empty":             ``,
		"two roots":         `<svg xmlns="http://www.w3.org/2000/svg"/><svg xmlns="http://www.w3.org/2000/svg"/>`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := run(t, src); err == nil {
				t.Fatal("ожидалась ошибка, файл принят")
			}
		})
	}
}

func TestDimensions(t *testing.T) {
	cases := []struct {
		src  string
		w, h float64
	}{
		{`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640.5 480"/>`, 640.5, 480},
		{`<svg xmlns="http://www.w3.org/2000/svg" viewBox="10,20,300,200"/>`, 300, 200},
		{`<svg xmlns="http://www.w3.org/2000/svg" width="800px" height="600"/>`, 800, 600},
		{`<svg xmlns="http://www.w3.org/2000/svg" width="1in" height="2in"/>`, 96, 192},
		{`<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%"/>`, 0, 0},
		{`<svg xmlns="http://www.w3.org/2000/svg"/>`, 0, 0},
	}
	for _, c := range cases {
		r, err := run(t, c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		if r.Width != c.w || r.Height != c.h {
			t.Errorf("%s: получено %vx%v, ожидалось %vx%v", c.src, r.Width, r.Height, c.w, c.h)
		}
	}
}

func TestErrorType(t *testing.T) {
	_, err := run(t, `<svg xmlns="http://www.w3.org/2000/svg"><script/></svg>`)
	if _, ok := err.(*Error); !ok {
		t.Fatalf("ожидался *Error, получено %T", err)
	}
}
