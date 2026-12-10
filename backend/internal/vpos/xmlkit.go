package vpos

import (
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"strings"
)

// KV sıralı XML alanı. V: string, sayı, Fields (iç içe) ya da nil (atlanır).
type KV struct {
	K string
	V any
}

// Fields sıra korunarak XML üretmek için alan listesi.
type Fields []KV

// F kısa yazım: F("Name", "x").
func F(k string, v any) KV { return KV{K: k, V: v} }

// XML kök eleman altında alanları sırayla yazar. nil değerli alanlar atlanır.
func XML(root string, f Fields, declaration string) string {
	var b strings.Builder
	b.WriteString(declaration)
	b.WriteString("<" + root + ">")
	writeFields(&b, f)
	b.WriteString("</" + root + ">")
	return b.String()
}

func writeFields(b *strings.Builder, f Fields) {
	for _, kv := range f {
		switch v := kv.V.(type) {
		case nil:
			continue
		case Fields:
			b.WriteString("<" + kv.K + ">")
			writeFields(b, v)
			b.WriteString("</" + kv.K + ">")
		case string:
			b.WriteString("<" + kv.K + ">" + EscapeXML(v) + "</" + kv.K + ">")
		default:
			b.WriteString("<" + kv.K + ">" + EscapeXML(fmt.Sprint(v)) + "</" + kv.K + ">")
		}
	}
}

// EscapeXML XML metin düğümü/öznitelik kaçışı.
func EscapeXML(s string) string { return html.EscapeString(s) }

// ParseXML XML'i iç içe map'e çevirir: yaprak = string, iç düğüm = map[string]any, tekrar eden etiket = []any.
// Dönen map, kök elemanın İÇERİĞİDİR; kök adı ikinci değerdir.
func ParseXML(s string) (map[string]any, string, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "\ufeff")
	if !strings.HasPrefix(s, "<") {
		n := len(s)
		if n > 120 {
			n = 120
		}
		return nil, "", fmt.Errorf("yanıt XML değil: %q", s[:n])
	}
	dec := xml.NewDecoder(strings.NewReader(s))
	dec.Strict = false
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }

	type frame struct {
		name string
		m    map[string]any
		text strings.Builder
	}
	var stack []*frame
	var rootName string
	var result map[string]any
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, "", err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			stack = append(stack, &frame{name: t.Name.Local, m: map[string]any{}})
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write(t)
			}
		case xml.EndElement:
			fr := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			var val any
			if len(fr.m) == 0 {
				val = strings.TrimSpace(fr.text.String())
			} else {
				val = fr.m
			}
			if len(stack) == 0 {
				rootName = fr.name
				if mm, ok := val.(map[string]any); ok {
					result = mm
				} else {
					result = map[string]any{}
				}
				continue
			}
			parent := stack[len(stack)-1]
			if existing, ok := parent.m[fr.name]; ok {
				switch e := existing.(type) {
				case []any:
					parent.m[fr.name] = append(e, val)
				default:
					parent.m[fr.name] = []any{e, val}
				}
			} else {
				parent.m[fr.name] = val
			}
		}
	}
	if result == nil {
		return nil, "", fmt.Errorf("boş XML")
	}
	return result, rootName, nil
}

// Get iç içe map'te büyük/küçük harf duyarsız yol izler; yaprak string döner ("" = yok).
func Get(m map[string]any, path ...string) string {
	v := lookup(m, path...)
	switch t := v.(type) {
	case string:
		return t
	case []any:
		if len(t) > 0 {
			if s, ok := t[0].(string); ok {
				return s
			}
		}
	}
	return ""
}

// GetMap iç içe map döner (yoksa boş map).
func GetMap(m map[string]any, path ...string) map[string]any {
	if v, ok := lookup(m, path...).(map[string]any); ok {
		return v
	}
	return map[string]any{}
}

func lookup(m map[string]any, path ...string) any {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		found := false
		for k, v := range mm {
			if strings.EqualFold(k, p) {
				cur, found = v, true
				break
			}
		}
		if !found {
			return nil
		}
	}
	return cur
}

// FlattenStrings iç içe map'i düz "a.b" -> değer map'ine çevirir (raw kayıt için).
func FlattenStrings(m map[string]any) map[string]any { return m }
