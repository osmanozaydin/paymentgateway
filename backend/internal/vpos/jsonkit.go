package vpos

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// ParseJSON JSON gövdesini serbest biçimli map'e çevirir.
func ParseJSON(s string) (map[string]any, error) {
	s = strings.TrimSpace(strings.TrimPrefix(s, "\xef\xbb\xbf"))
	if !strings.HasPrefix(s, "{") {
		n := len(s)
		if n > 120 {
			n = 120
		}
		return nil, fmt.Errorf("yanıt JSON değil: %q", s[:n])
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return nil, err
	}
	return m, nil
}

// JStr iç içe JSON yolundan metin okur (sayı/bool metne çevrilir; yoksa "").
func JStr(m map[string]any, path ...string) string {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = mm[p]
	}
	switch v := cur.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	case json.Number:
		return v.String()
	}
	return ""
}

// JMap iç içe JSON nesnesi döner (yoksa boş map).
func JMap(m map[string]any, path ...string) map[string]any {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return map[string]any{}
		}
		cur = mm[p]
	}
	if mm, ok := cur.(map[string]any); ok {
		return mm
	}
	return map[string]any{}
}

// JList JSON dizisini nesne listesine çevirir.
func JList(m map[string]any, key string) []map[string]any {
	arr, _ := m[key].([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, e := range arr {
		if mm, ok := e.(map[string]any); ok {
			out = append(out, mm)
		}
	}
	return out
}
