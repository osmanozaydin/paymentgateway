// Package kernel, servislerin (api, sso) ortak yaşam döngüsünü yönetir:
// migrasyon → modül başlatma → rota bağlama → worker'lar → HTTP sunucusu → graceful shutdown.
//
// Bir modül yalnızca ihtiyaç duyduğu isteğe bağlı arayüzleri uygular (MigrationsProvider, RouteProvider, WorkerProvider).
package kernel

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
)

// Module bir alanın (merchants, payments ...) kendini tanıttığı taban arayüzdür.
type Module interface {
	Name() string
}

// MigrationsProvider modülün kendi SQL migrasyonlarını (kök dizinde NNNN_ad.sql) sağlar.
type MigrationsProvider interface {
	Migrations() fs.FS
}

// RouteProvider modülün HTTP rotalarını bağlar.
type RouteProvider interface {
	Routes(r *httpx.Router)
}

// Worker arka plan işidir (kuyruk tüketici, temizlik ...). ctx iptal edilince dönmelidir.
type Worker interface {
	Name() string
	Run(ctx context.Context) error
}

// WorkerProvider modülün arka plan işlerini sağlar.
type WorkerProvider interface {
	Workers() []Worker
}

// Starter modül başlatma kancasıdır (ör. önbellek ısıtma). Rotalar bağlanmadan önce çağrılır.
type Starter interface {
	Start(ctx context.Context) error
}

// Healthcheck konteyner sağlık kontrolü: yerel /healthz adresine GET atar (0 = sağlıklı). Distroless imajlarda kabuk/curl olmadığından
// uygulamanın kendi ikilisi `app healthcheck` ile çağrılır.
func Healthcheck(addr string) int {
	host, port := "127.0.0.1", strings.TrimPrefix(addr, ":")
	if h, p, ok := strings.Cut(addr, ":"); ok && h != "" {
		host, port = h, p
	}
	client := &http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://" + host + ":" + port + "/healthz")
	if err != nil {
		return 1
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

// App tek bir servisin (api ya da sso) bileşimidir.
type App struct {
	Name    string
	Addr    string
	Log     *slog.Logger
	DB      *dbx.DB
	Router  *httpx.Router
	Modules []Module

	// ShutdownTimeout graceful kapanış süresi (varsayılan 25 sn).
	ShutdownTimeout time.Duration
}

// Register modülleri ekler; kayıt sırası migrasyon sırasıdır (bağımlılıklar önce kaydedilmelidir).
func (a *App) Register(mods ...Module) { a.Modules = append(a.Modules, mods...) }

// Run servisi çalıştırır; sinyal veya kritik hata gelene dek bloklar.
func (a *App) Run(ctx context.Context) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 1) Migrasyonlar
	if a.DB != nil {
		for _, m := range a.Modules {
			if mp, ok := m.(MigrationsProvider); ok {
				if err := dbx.Migrate(ctx, a.DB, a.Log, a.Name+"/"+m.Name(), mp.Migrations()); err != nil {
					return fmt.Errorf("%s migrasyonu: %w", m.Name(), err)
				}
			}
		}
	}
	// 2) Başlatma kancaları
	for _, m := range a.Modules {
		if s, ok := m.(Starter); ok {
			if err := s.Start(ctx); err != nil {
				return fmt.Errorf("%s başlatılamadı: %w", m.Name(), err)
			}
		}
	}
	// 3) Rotalar
	for _, m := range a.Modules {
		if rp, ok := m.(RouteProvider); ok {
			rp.Routes(a.Router)
		}
	}
	// 4) Worker'lar
	var wg sync.WaitGroup
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()
	for _, m := range a.Modules {
		if wp, ok := m.(WorkerProvider); ok {
			for _, w := range wp.Workers() {
				wg.Add(1)
				go func(w Worker) {
					defer wg.Done()
					a.Log.Info("worker başladı", "worker", w.Name())
					if err := w.Run(workerCtx); err != nil && !errors.Is(err, context.Canceled) {
						a.Log.Error("worker hatası", "worker", w.Name(), "err", err)
					}
				}(w)
			}
		}
	}
	// 5) HTTP
	srv := &http.Server{
		Addr:              a.Addr,
		Handler:           a.Router.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 16,
	}
	errCh := make(chan error, 1)
	go func() {
		a.Log.Info("sunucu dinliyor", "service", a.Name, "addr", a.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		a.Log.Info("kapatma sinyali alındı", "service", a.Name)
	case err := <-errCh:
		cancelWorkers()
		return err
	}

	timeout := a.ShutdownTimeout
	if timeout == 0 {
		timeout = 25 * time.Second
	}
	shCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	err := srv.Shutdown(shCtx)
	cancelWorkers()
	wg.Wait()
	if a.DB != nil {
		a.DB.Close()
	}
	return err
}
