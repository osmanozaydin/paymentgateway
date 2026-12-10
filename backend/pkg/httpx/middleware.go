package httpx

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"paymentgateway/pkg/cryptox"
)

type ctxKey int

const (
	ridKey ctxKey = iota
	ipKey
)

// RequestIDFrom bağlamdaki istek kimliğini verir.
func RequestIDFrom(ctx context.Context) string {
	s, _ := ctx.Value(ridKey).(string)
	return s
}

// ClientIPFrom bağlamdaki istemci IP'sini verir.
func ClientIPFrom(ctx context.Context) string {
	s, _ := ctx.Value(ipKey).(string)
	return s
}

// RequestID her isteğe kimlik atar (gelen X-Request-Id kabul edilir) ve istemci IP'sini bağlama koyar.
// trustedHops: uygulamanın önündeki güvenilir proxy sayısı (Traefik = 1).
func RequestID(trustedHops int) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rid := r.Header.Get("X-Request-Id")
			if rid == "" || len(rid) > 64 {
				rid = "req_" + cryptox.RandomHex(8)
			}
			w.Header().Set("X-Request-Id", rid)
			ctx := context.WithValue(r.Context(), ridKey, rid)
			ctx = context.WithValue(ctx, ipKey, ClientIP(r, trustedHops))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// ClientIP istemci IP'sini çıkarır. X-Forwarded-For'un SAĞDAN trustedHops'uncu girdisi kullanılır
// (soldaki girdiler istemci tarafından sahte olabilir).
func ClientIP(r *http.Request, trustedHops int) string {
	if trustedHops > 0 {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			idx := len(parts) - trustedHops
			if idx < 0 {
				idx = 0
			}
			if ip := strings.TrimSpace(parts[idx]); net.ParseIP(ip) != nil {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// Recover panic'leri yakalar ve 500 döndürür.
func Recover(log *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					log.Error("panic", "request_id", RequestIDFrom(r.Context()), "panic", rec, "stack", string(debug.Stack()))
					WriteError(w, r, log, Internal(nil))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (s *statusWriter) WriteHeader(c int) { s.status = c; s.ResponseWriter.WriteHeader(c) }
func (s *statusWriter) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = 200
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	return n, err
}

// AccessLog istek başına tek satır yapılandırılmış log yazar. Sorgu dizesi loglanmaz (token/kart sızıntısına karşı).
func AccessLog(log *slog.Logger, skip ...string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, p := range skip {
				if r.URL.Path == p {
					next.ServeHTTP(w, r)
					return
				}
			}
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w}
			next.ServeHTTP(sw, r)
			log.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.status, "bytes", sw.bytes,
				"ms", time.Since(start).Milliseconds(), "ip", ClientIPFrom(r.Context()), "request_id", RequestIDFrom(r.Context()))
		})
	}
}

// SecureHeaders güvenlik başlıklarını ekler.
func SecureHeaders() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			h.Set("Cache-Control", "no-store")
			next.ServeHTTP(w, r)
		})
	}
}

// CORS izinli origin listesine göre başlık yazar; "*" ile herkese açılabilir (credential'sız).
func CORS(origins []string, allowCredentials bool) Middleware {
	allowed := map[string]bool{}
	star := false
	for _, o := range origins {
		if o == "*" {
			star = true
		}
		allowed[strings.TrimRight(o, "/")] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" && (star || allowed[origin]) {
				h := w.Header()
				if star && !allowCredentials {
					h.Set("Access-Control-Allow-Origin", "*")
				} else {
					h.Set("Access-Control-Allow-Origin", origin)
					h.Add("Vary", "Origin")
				}
				if allowCredentials {
					h.Set("Access-Control-Allow-Credentials", "true")
				}
				h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key, X-Request-Id")
				h.Set("Access-Control-Max-Age", "600")
				if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// BodyLimit istek gövdesini sınırlar.
func BodyLimit(n int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, n)
			next.ServeHTTP(w, r)
		})
	}
}

// ---------- Hız sınırlayıcı (bellek içi token bucket) ----------

type bucket struct {
	tokens float64
	last   time.Time
}

// Limiter anahtar başına (IP, API anahtarı ...) saniyede rate, burst kapasiteli token bucket.
type Limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	rate    float64
	burst   float64
	lastGC  time.Time
}

func NewLimiter(ratePerSec float64, burst int) *Limiter {
	return &Limiter{buckets: map[string]*bucket{}, rate: ratePerSec, burst: float64(burst), lastGC: time.Now()}
}

// Allow anahtar için bir token harcamayı dener.
func (l *Limiter) Allow(key string) bool { return l.take(key, true) }

// Peek anahtar için token olup olmadığını harcamadan söyler. Yalnızca başarılı işlemleri saymak için
// önce Peek, işlem başarılı olunca Allow çağrılır.
func (l *Limiter) Peek(key string) bool { return l.take(key, false) }

func (l *Limiter) take(key string, consume bool) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastGC) > 5*time.Minute {
		// Kova yalnızca zaten tamamen dolmuş olacağı kadar boşta kaldıysa silinir; aksi halde yavaş
		// dolan (ör. saatlik) sınırlar silinip yeniden oluşturularak erken sıfırlanırdı.
		idle := 10 * time.Minute
		if l.rate > 0 {
			if full := time.Duration(l.burst / l.rate * float64(time.Second)); full > idle {
				idle = full
			}
		}
		for k, b := range l.buckets {
			if now.Sub(b.last) > idle {
				delete(l.buckets, k)
			}
		}
		l.lastGC = now
	}
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	b.tokens += now.Sub(b.last).Seconds() * l.rate
	if b.tokens > l.burst {
		b.tokens = l.burst
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	if consume {
		b.tokens--
	}
	return true
}

// RateLimit IP başına sınırlar.
func RateLimit(l *Limiter, log *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !l.Allow(ClientIPFrom(r.Context())) {
				w.Header().Set("Retry-After", "1")
				WriteError(w, r, log, TooManyRequests("Çok fazla istek; lütfen yavaşlayın"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
