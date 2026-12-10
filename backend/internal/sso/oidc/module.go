package oidc

import (
	"context"
	"io/fs"
	"time"

	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/kernel"
)

// Module kernel.Module: OIDC sağlayıcısı + imzalama anahtarları + istemci kaydı.
type Module struct {
	P       *Provider
	Keys    *Keys
	Clients []ClientSeed
}

// ClientSeed başlangıçta kaydedilecek/güncellenecek istemci.
type ClientSeed struct {
	Client Client
	Secret string
}

func (m *Module) Name() string { return "oidc" }

func (m *Module) Migrations() fs.FS { return m.P.Migrations() }

// Start: imzalama anahtarlarını yükler (yoksa üretir) ve istemcileri kaydeder.
func (m *Module) Start(ctx context.Context) error {
	if err := m.Keys.Load(ctx); err != nil {
		return err
	}
	for _, c := range m.Clients {
		if err := m.P.UpsertClient(ctx, c.Client, c.Secret); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) Routes(r *httpx.Router) { m.P.Routes(r) }

func (m *Module) Workers() []kernel.Worker { return []kernel.Worker{&cleanup{p: m.P}} }

type cleanup struct{ p *Provider }

func (c *cleanup) Name() string { return "oidc-cleanup" }
func (c *cleanup) Run(ctx context.Context) error {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			c.p.Cleanup(ctx)
		}
	}
}
