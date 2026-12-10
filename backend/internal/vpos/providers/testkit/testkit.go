// Package testkit, sağlayıcı testleri için kayıt tutan sahte HTTP istemcisi sağlar.
package testkit

import (
	"io"
	"net/http"
	"strings"
)

// Fake gelen isteklerin yolunu ve gövdesini kaydeder; yanıtı URL yolunun sonuna göre seçer.
type Fake struct {
	Paths  []string
	Bodies []string
	Heads  []http.Header
	// Resp: yol soneki → JSON gövde. Eşleşme yoksa Default döner.
	Resp    map[string]string
	Default string
	Status  int
}

func (f *Fake) Do(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	f.Paths, f.Bodies, f.Heads = append(f.Paths, r.URL.Path), append(f.Bodies, string(b)), append(f.Heads, r.Header.Clone())
	body := f.Default
	for k, v := range f.Resp {
		if strings.HasSuffix(r.URL.Path, k) || strings.Contains(string(b), k) {
			body = v
			break
		}
	}
	st := f.Status
	if st == 0 {
		st = 200
	}
	return &http.Response{StatusCode: st, Header: http.Header{"Content-Type": {"application/json; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// Last son isteğin gövdesi.
func (f *Fake) Last() string {
	if len(f.Bodies) == 0 {
		return ""
	}
	return f.Bodies[len(f.Bodies)-1]
}
