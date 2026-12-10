package httpx

import (
	"log/slog"
	"net/http"
	"strings"
)

// HandlerFunc hata döndürebilen handler'dır; hata merkezi olarak JSON'a çevrilir.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Middleware standart http.Handler sarmalayıcısıdır.
type Middleware func(http.Handler) http.Handler

// Router Go 1.22 ServeMux üzerinde gruplama + middleware sağlar.
type Router struct {
	mux    *http.ServeMux
	log    *slog.Logger
	prefix string
	mws    []Middleware
	global *[]Middleware
}

func NewRouter(log *slog.Logger) *Router {
	g := []Middleware{}
	return &Router{mux: http.NewServeMux(), log: log, global: &g}
}

// Use tüm rotalar için (ServeHTTP'de en dışta) çalışacak middleware ekler.
func (r *Router) Use(mw ...Middleware) { *r.global = append(*r.global, mw...) }

// Group ortak önek + middleware ile alt yönlendirici üretir.
func (r *Router) Group(prefix string, mw ...Middleware) *Router {
	return &Router{mux: r.mux, log: r.log, prefix: r.prefix + prefix, mws: append(append([]Middleware{}, r.mws...), mw...), global: r.global}
}

// Handle "METHOD /yol" deseniyle handler kaydeder.
func (r *Router) Handle(method, path string, h HandlerFunc, mw ...Middleware) {
	pattern := method + " " + r.prefix + path
	var handler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if err := h(w, req); err != nil {
			WriteError(w, req, r.log, err)
		}
	})
	all := append(append([]Middleware{}, r.mws...), mw...)
	for i := len(all) - 1; i >= 0; i-- {
		handler = all[i](handler)
	}
	r.mux.Handle(pattern, handler)
}

func (r *Router) GET(path string, h HandlerFunc, mw ...Middleware) {
	r.Handle(http.MethodGet, path, h, mw...)
}
func (r *Router) POST(path string, h HandlerFunc, mw ...Middleware) {
	r.Handle(http.MethodPost, path, h, mw...)
}
func (r *Router) PUT(path string, h HandlerFunc, mw ...Middleware) {
	r.Handle(http.MethodPut, path, h, mw...)
}
func (r *Router) PATCH(path string, h HandlerFunc, mw ...Middleware) {
	r.Handle(http.MethodPatch, path, h, mw...)
}
func (r *Router) DELETE(path string, h HandlerFunc, mw ...Middleware) {
	r.Handle(http.MethodDelete, path, h, mw...)
}

// Handler tüm global middleware'lerle sarılmış nihai http.Handler'ı verir.
func (r *Router) Handler() http.Handler {
	var h http.Handler = r.mux
	mws := *r.global
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) { r.Handler().ServeHTTP(w, req) }

// WriteError hatayı standart JSON zarfıyla yazar ve 5xx'leri loglar.
func WriteError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	he := AsError(err)
	rid := RequestIDFrom(r.Context())
	if he.Status >= 500 {
		log.Error("istek hatası", "request_id", rid, "path", r.URL.Path, "err", he.Error())
	}
	body := map[string]any{"error": map[string]any{"code": he.Code, "message": he.Message, "request_id": rid}}
	if he.Details != nil {
		body["error"].(map[string]any)["details"] = he.Details
	}
	JSON(w, he.Status, body)
}

// Validation alan doğrulama hatalarını toplar.
type Validation struct{ fields map[string]string }

func NewValidation() *Validation { return &Validation{fields: map[string]string{}} }

func (v *Validation) Add(field, msg string) {
	if _, ok := v.fields[field]; !ok {
		v.fields[field] = msg
	}
}
func (v *Validation) Required(field, val string) {
	if strings.TrimSpace(val) == "" {
		v.Add(field, "zorunlu alan")
	}
}
func (v *Validation) Check(ok bool, field, msg string) {
	if !ok {
		v.Add(field, msg)
	}
}

// Err hata varsa 422 döndürür, yoksa nil.
func (v *Validation) Err() error {
	if len(v.fields) == 0 {
		return nil
	}
	return Unprocessable(v.fields)
}
