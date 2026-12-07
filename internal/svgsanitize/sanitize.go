// Package svgsanitize проверяет и очищает загружаемые SVG-планы.
//
// Подход — белый список: документ разбирается XML-парсером и заново
// сериализуется только из разрешённых элементов и атрибутов. Всё, что может
// исполнять код или загружать внешние ресурсы (script, foreignObject,
// обработчики on*, внешние href/url(), @import, DOCTYPE с ENTITY), приводит
// к отказу. Неизвестные элементы и чужие пространства имён (Inkscape,
// Sodipodi, RDF, metadata) молча отбрасываются вместе с содержимым.
package svgsanitize

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
)

const (
	svgNS     = "http://www.w3.org/2000/svg"
	maxDepth  = 64
	maxElems  = 200000
	maxAttrLn = 1 << 20
)

// Error — ошибка проверки содержимого, пригодная для показа администратору.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func reject(format string, a ...any) error { return &Error{Msg: fmt.Sprintf(format, a...)} }

// Result — очищенный SVG и размеры системы координат (0, если определить не удалось).
type Result struct {
	Data   []byte
	Width  float64
	Height float64
}

var allowedElements = toSet(
	"svg", "g", "defs", "symbol", "use", "path", "rect", "circle", "ellipse", "line",
	"polyline", "polygon", "text", "tspan", "textPath", "title", "desc", "style", "image",
	"linearGradient", "radialGradient", "stop", "clipPath", "mask", "pattern", "marker",
	"filter", "feGaussianBlur", "feOffset", "feColorMatrix", "feBlend", "feComposite",
	"feFlood", "feMerge", "feMergeNode", "feDropShadow",
)

// Элементы, наличие которых — повод отклонить файл целиком.
var forbiddenElements = toSet(
	"script", "foreignObject", "iframe", "embed", "object", "audio", "video", "canvas",
	"animate", "animateMotion", "animateTransform", "set", "discard", "handler", "listener",
	"a", "feImage", "link", "meta", "html", "body",
)

func toSet(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, i := range items {
		m[i] = true
	}
	return m
}

var (
	attrNameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]*$`)
	dataImgRe  = regexp.MustCompile(`^data:image/(png|jpeg|gif|webp);base64,[A-Za-z0-9+/=\s]+$`)
	lengthRe   = regexp.MustCompile(`^\s*([0-9]*\.?[0-9]+(?:[eE][-+]?[0-9]+)?)\s*(px|pt|pc|mm|cm|in)?\s*$`)
)

type frame struct {
	name     string
	styleBuf *bytes.Buffer
}

// Sanitize читает SVG и возвращает очищенную копию либо *Error.
func Sanitize(r io.Reader) (*Result, error) {
	dec := xml.NewDecoder(r)
	dec.Strict = true

	var (
		out      bytes.Buffer
		stack    []frame
		skip     int
		rootSeen bool
		rootDone bool
		elems    int
		res      Result
	)

	for {
		tok, err := dec.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, reject("Файл не является корректным XML/SVG: %v", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			if skip > 0 {
				skip++
				continue
			}
			if rootDone {
				return nil, reject("Файл содержит несколько корневых элементов")
			}
			isRoot := !rootSeen
			if isRoot && (t.Name.Space != "" || t.Name.Local != "svg") {
				return nil, reject("Корневым элементом должен быть <svg> в пространстве имён SVG")
			}
			rootSeen = true
			if elems++; elems > maxElems {
				return nil, reject("Слишком много элементов в SVG")
			}
			if len(stack) >= maxDepth {
				return nil, reject("Слишком глубокая вложенность элементов SVG")
			}
			if t.Name.Space != "" && t.Name.Space != "svg" {
				skip = 1 // элемент чужого пространства имён
				continue
			}
			name := t.Name.Local
			if forbiddenElements[name] {
				return nil, reject("Элемент <%s> запрещён в загружаемых планах", name)
			}
			if !allowedElements[name] {
				skip = 1
				continue
			}
			attrs, err := cleanAttrs(name, t.Attr, isRoot)
			if err != nil {
				return nil, err
			}
			if isRoot {
				res.Width, res.Height = dimensions(t.Attr)
				out.WriteString(`<svg xmlns="` + svgNS + `"`)
			} else {
				out.WriteString("<" + name)
			}
			for _, a := range attrs {
				out.WriteString(" " + a.name + `="`)
				_ = xml.EscapeText(&out, []byte(a.value))
				out.WriteString(`"`)
			}
			out.WriteString(">")
			f := frame{name: name}
			if name == "style" {
				f.styleBuf = &bytes.Buffer{}
			}
			stack = append(stack, f)

		case xml.EndElement:
			if skip > 0 {
				skip--
				continue
			}
			if len(stack) == 0 || t.Name.Space != "" && t.Name.Space != "svg" || stack[len(stack)-1].name != t.Name.Local {
				return nil, reject("Нарушена структура XML: неожиданный закрывающий тег </%s>", t.Name.Local)
			}
			top := stack[len(stack)-1]
			if top.styleBuf != nil {
				css := top.styleBuf.String()
				if err := checkCSS(css); err != nil {
					return nil, err
				}
				_ = xml.EscapeText(&out, []byte(css))
			}
			stack = stack[:len(stack)-1]
			out.WriteString("</" + top.name + ">")
			if len(stack) == 0 {
				rootDone = true
			}

		case xml.CharData:
			if skip > 0 {
				continue
			}
			if len(stack) == 0 {
				if len(bytes.TrimSpace(t)) > 0 {
					return nil, reject("Текст вне корневого элемента")
				}
				continue
			}
			top := stack[len(stack)-1]
			if top.styleBuf != nil {
				top.styleBuf.Write(t)
				continue
			}
			_ = xml.EscapeText(&out, t)

		case xml.ProcInst:
			if t.Target != "xml" {
				return nil, reject("Инструкции обработки <?%s ...?> не допускаются", t.Target)
			}

		case xml.Directive:
			if strings.Contains(strings.ToUpper(string(t)), "ENTITY") {
				return nil, reject("Объявления ENTITY в SVG не допускаются")
			}
			// Простой DOCTYPE без внутреннего подмножества безопасен и отбрасывается.

		case xml.Comment:
			// комментарии отбрасываются
		}
	}

	if !rootSeen {
		return nil, reject("В файле нет элемента <svg>")
	}
	if !rootDone || len(stack) != 0 || skip != 0 {
		return nil, reject("SVG повреждён: не закрыты элементы")
	}
	res.Data = out.Bytes()
	return &res, nil
}

type attr struct{ name, value string }

func cleanAttrs(element string, in []xml.Attr, isRoot bool) ([]attr, error) {
	var out []attr
	for _, a := range in {
		space, local, val := a.Name.Space, a.Name.Local, a.Value
		if len(val) > maxAttrLn {
			return nil, reject("Слишком длинное значение атрибута %s", local)
		}
		switch {
		case space == "" && local == "xmlns":
			if isRoot && val != svgNS {
				return nil, reject("Корневой <svg> должен использовать пространство имён %s", svgNS)
			}
		case space == "xmlns":
			// объявления префиксов не переносим
		case local == "href" && (space == "" || space == "xlink"):
			if err := checkHref(element, val); err != nil {
				return nil, err
			}
			out = append(out, attr{"href", val})
		case space == "xml" && (local == "space" || local == "lang"):
			out = append(out, attr{"xml:" + local, val})
		case space == "":
			if !attrNameRe.MatchString(local) {
				continue
			}
			if strings.HasPrefix(strings.ToLower(local), "on") {
				return nil, reject("Обработчики событий (атрибут %s) запрещены", local)
			}
			if err := checkValue(val); err != nil {
				return nil, err
			}
			if local == "style" {
				if err := checkCSS(val); err != nil {
					return nil, err
				}
			}
			out = append(out, attr{local, val})
		default:
			// атрибуты чужих пространств имён (inkscape:*, sodipodi:*) отбрасываются
		}
	}
	return out, nil
}

func checkHref(element, val string) error {
	v := strings.TrimSpace(val)
	if strings.HasPrefix(v, "#") {
		return nil
	}
	if element == "image" && dataImgRe.MatchString(v) {
		return nil
	}
	return reject("Внешние и небезопасные ссылки запрещены (элемент <%s>, href=%.40q)", element, v)
}

func normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r > 32 && r != 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func checkValue(val string) error {
	n := normalize(val)
	for _, bad := range []string{"javascript:", "vbscript:", "data:text", "data:application", "data:image/svg"} {
		if strings.Contains(n, bad) {
			return reject("Недопустимое значение атрибута (%s)", bad)
		}
	}
	return checkURLs(val)
}

// checkURLs допускает url(...) только на внутренние #id и data:image растровых форматов.
func checkURLs(s string) error {
	low := strings.ToLower(s)
	for i := 0; ; {
		j := strings.Index(low[i:], "url(")
		if j < 0 {
			return nil
		}
		start := i + j + 4
		end := strings.Index(low[start:], ")")
		if end < 0 {
			return reject("Некорректное выражение url(...)")
		}
		target := strings.Trim(strings.TrimSpace(low[start:start+end]), `"'`)
		if !strings.HasPrefix(target, "#") && !dataImgRe.MatchString(target) {
			return reject("Внешние ресурсы в url(...) запрещены")
		}
		i = start + end
	}
}

func checkCSS(css string) error {
	low := strings.ToLower(css)
	if strings.Contains(low, "\\") {
		return reject("Экранирование символов в CSS не допускается")
	}
	for _, bad := range []string{"@import", "@font-face", "expression(", "javascript:", "vbscript:", "behavior", "-moz-binding"} {
		if strings.Contains(low, bad) {
			return reject("Недопустимая конструкция CSS: %s", bad)
		}
	}
	return checkURLs(css)
}

// dimensions определяет размеры системы координат по viewBox либо width/height.
func dimensions(attrs []xml.Attr) (float64, float64) {
	var viewBox, width, height string
	for _, a := range attrs {
		if a.Name.Space != "" {
			continue
		}
		switch a.Name.Local {
		case "viewBox":
			viewBox = a.Value
		case "width":
			width = a.Value
		case "height":
			height = a.Value
		}
	}
	if viewBox != "" {
		f := strings.FieldsFunc(viewBox, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' })
		if len(f) == 4 {
			w, e1 := strconv.ParseFloat(f[2], 64)
			h, e2 := strconv.ParseFloat(f[3], 64)
			if e1 == nil && e2 == nil && w > 0 && h > 0 && !math.IsInf(w, 0) && !math.IsInf(h, 0) {
				return w, h
			}
		}
	}
	return parseLength(width), parseLength(height)
}

func parseLength(s string) float64 {
	m := lengthRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil || v <= 0 {
		return 0
	}
	switch m[2] {
	case "pt":
		v *= 96.0 / 72.0
	case "pc":
		v *= 16
	case "mm":
		v *= 96.0 / 25.4
	case "cm":
		v *= 96.0 / 2.54
	case "in":
		v *= 96
	}
	return math.Round(v*1000) / 1000
}

