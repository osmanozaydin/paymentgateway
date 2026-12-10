package identity

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"time"

	"paymentgateway/pkg/kernel"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module kernel.Module: kimlik tabloları + ilk yönetici (bootstrap) + temizlik işçisi.
type Module struct {
	Svc *Service
	Log *slog.Logger
	// Bootstrap: kullanıcı tablosu boşsa bu bilgilerle ilk super_admin oluşturulur (ilk girişte parola değişimi zorunlu).
	BootstrapEmail, BootstrapPassword string
}

func (m *Module) Name() string { return "identity" }
func (m *Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}

func (m *Module) Start(ctx context.Context) error {
	n, err := m.Svc.Repo().UserCount(ctx)
	if err != nil || n > 0 || m.BootstrapEmail == "" || m.BootstrapPassword == "" {
		return err
	}
	u, _, err := m.Svc.AdminCreate(ctx, AdminCreateUser{Email: m.BootstrapEmail, Name: "Platform Yöneticisi", Password: m.BootstrapPassword, PlatformRoles: []string{"super_admin"}})
	if err != nil {
		return err
	}
	// Bootstrap parolası ortam değişkeninden geldiği için ilk girişte değiştirilmesi zorunlu kılınır.
	if err := m.Svc.Repo().SetPassword(ctx, u.ID, u.PasswordHash, true); err != nil {
		return err
	}
	m.Log.Info("ilk super_admin oluşturuldu", "email", u.Email)
	return nil
}

// Workers: süresi dolan oturum/sıfırlama kayıtlarını temizler.
func (m *Module) Workers() []kernel.Worker { return []kernel.Worker{&cleaner{svc: m.Svc}} }

type cleaner struct{ svc *Service }

func (c *cleaner) Name() string { return "identity-cleanup" }
func (c *cleaner) Run(ctx context.Context) error {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			_ = c.svc.repo.Cleanup(ctx)
		}
	}
}
