package vpos

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"
)

// HTTPDoer, http.Client'ın soyutlamasıdır (test ve devre kesici için).
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// NewHTTPClient sağlayıcı çağrıları için paylaşılan, bağlantı havuzlu istemci üretir.
func NewHTTPClient(timeout time.Duration) *http.Client {
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          512,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout + 5*time.Second,
		// 3D/ödeme uçlarında yönlendirme takip edilmez; yanıt olduğu gibi işlenir.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// NetError ağ/zaman aşımı hatalarını sarar.
// Sent=false: istek karşıya hiç yazılamadı (bağlantı kurulamadı) → işlem kesinlikle yapılmadı, failover güvenli.
// Sent=true : istek gönderildi ama yanıt alınamadı → işlemin bankada gerçekleşmiş olması mümkün (belirsiz sonuç).
type NetError struct {
	Host string
	Err  error
	Sent bool
}

func (e *NetError) Error() string { return fmt.Sprintf("bağlantı hatası (%s): %v", e.Host, e.Err) }
func (e *NetError) Unwrap() error { return e.Err }

// HTTPResponse çözülmüş (charset → UTF-8) yanıt gövdesidir.
type HTTPResponse struct {
	Status  int
	Header  http.Header
	Body    string
	RawBody []byte
}

// HTTPRequest sağlayıcı çağrısı tanımı.
type HTTPRequest struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    []byte
}

// Do isteği gönderir, yanıtı charset'ine göre UTF-8'e çevirir.
func (e *Env) Do(ctx context.Context, r HTTPRequest) (*HTTPResponse, error) {
	method := r.Method
	if method == "" {
		method = http.MethodPost
	}
	var body io.Reader
	if r.Body != nil {
		body = bytes.NewReader(r.Body)
	}
	// İsteğin karşıya yazılıp yazılmadığını izle: yazıldıysa hata sonrası sonuç "belirsiz" sayılır.
	wrote := false
	trace := &httptrace.ClientTrace{WroteRequest: func(info httptrace.WroteRequestInfo) { wrote = info.Err == nil }}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), method, r.URL, body)
	if err != nil {
		return nil, err
	}
	for k, v := range r.Headers {
		req.Header.Set(k, v)
	}
	doer := e.HTTP
	if doer == nil {
		doer = defaultClient
	}
	resp, err := doer.Do(req)
	if err != nil {
		host := r.URL
		if u, perr := url.Parse(r.URL); perr == nil {
			host = u.Host
		}
		return nil, &NetError{Host: host, Err: err, Sent: wrote}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, &NetError{Host: req.URL.Host, Err: err, Sent: true}
	}
	return &HTTPResponse{Status: resp.StatusCode, Header: resp.Header, RawBody: raw, Body: decodeBody(raw, resp.Header.Get("Content-Type"))}, nil
}

var defaultClient HTTPDoer = NewHTTPClient(30 * time.Second)

// SetDefaultHTTP varsayılan istemciyi değiştirir (uygulama başlangıcında).
func SetDefaultHTTP(d HTTPDoer) { defaultClient = d }

var (
	reCharset   = regexp.MustCompile(`(?i)charset=([\w-]+)`)
	reXMLProlog = regexp.MustCompile(`(?i)<\?xml[^>]*encoding=["']([\w-]+)["']`)
)

func decodeBody(raw []byte, contentType string) string {
	label := ""
	if m := reCharset.FindStringSubmatch(contentType); m != nil {
		label = m[1]
	} else {
		head := raw
		if len(head) > 200 {
			head = head[:200]
		}
		if m := reXMLProlog.FindSubmatch(head); m != nil {
			label = string(m[1])
		}
	}
	if label == "" || strings.EqualFold(label, "utf-8") || strings.EqualFold(label, "utf8") {
		return string(raw)
	}
	enc, err := htmlindex.Get(label)
	if err != nil {
		return string(raw)
	}
	out, err := enc.NewDecoder().Bytes(raw)
	if err != nil {
		return string(raw)
	}
	return string(out)
}

// Latin5 ISO-8859-9 kodlayıcı (eski bankalar için).
var Latin5 encoding.Encoding = charmap.ISO8859_9

// EncodeLatin5 metni ISO-8859-9 baytlarına çevirir (dönüştürülemeyenler '?' olur).
func EncodeLatin5(s string) []byte {
	out, err := Latin5.NewEncoder().Bytes([]byte(s))
	if err != nil {
		return []byte(s)
	}
	return out
}

// IsNetError, hatanın ağ/zaman aşımı kaynaklı olup olmadığını söyler.
func IsNetError(err error) bool {
	var ne *NetError
	return errors.As(err, &ne) || errors.Is(err, context.DeadlineExceeded)
}
