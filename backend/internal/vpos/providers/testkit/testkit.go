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
	urls   []string
	Bodies []string
	Heads  []http.Header
	// Resp: yol soneki → JSON gövde. Eşleşme yoksa Default döner.
	Resp    map[string]string
	Default string
	Status  int
	// Header yanıta eklenecek başlıklar; HeaderFn verilirse yanıt gövdesine göre üretilir.
	Header   http.Header
	HeaderFn func(body string) http.Header
}

func (f *Fake) Do(r *http.Request) (*http.Response, error) {
	var b []byte
	if r.Body != nil {
		b, _ = io.ReadAll(r.Body)
	}
	f.Paths, f.Bodies, f.Heads = append(f.Paths, r.URL.Path), append(f.Bodies, string(b)), append(f.Heads, r.Header.Clone())
	f.urls = append(f.urls, r.URL.String())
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
	h := http.Header{"Content-Type": {"application/json; charset=utf-8"}}
	for k, v := range f.Header {
		h[k] = v
	}
	if f.HeaderFn != nil {
		for k, v := range f.HeaderFn(body) {
			h[k] = v
		}
	}
	return &http.Response{StatusCode: st, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// Last son isteğin gövdesi.
func (f *Fake) Last() string {
	if len(f.Bodies) == 0 {
		return ""
	}
	return f.Bodies[len(f.Bodies)-1]
}

// URLs gönderilen isteklerin tam adresleri.
func (f *Fake) URLs() []string { return append([]string{}, f.urls...) }
