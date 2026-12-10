package billing

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"strconv"
	"time"

	"paymentgateway/internal/api/audit"
	"paymentgateway/internal/api/authn"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/kernel"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module kernel.Module: abonelik paketleri, sözleşme onayı ve günlük işlem sınırı.
type Module struct {
	Svc   *Service
	audit *audit.Service
	auth  *authn.Authenticator
	// Collect: abonelik yenileme tahsilatı işçisi çalışsın mı (yalnızca cloud sürümünde).
	Collect bool
}

func NewModule(db *dbx.DB, party PartyLookup, company Company, auditSvc *audit.Service) *Module {
	return &Module{Svc: NewService(db, party, company), audit: auditSvc}
}

func (m *Module) SetAuthenticator(a *authn.Authenticator) { m.auth = a }
func (m *Module) Name() string                            { return "billing" }
func (m *Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}

// Workers abonelik yenileme işçisi (otomatik tahsilat etkinse iş yapar).
func (m *Module) Workers() []kernel.Worker {
	if !m.Collect {
		return nil // self-hosted: abonelik tahsilatı yapılmaz
	}
	return []kernel.Worker{&collector{svc: m.Svc}}
}

type collector struct{ svc *Service }

func (c *collector) Name() string { return "billing-collector" }
func (c *collector) Run(ctx context.Context) error {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			if n, err := c.svc.RunCollection(ctx); err != nil && c.svc.gw != nil {
				c.svc.gw.Log.Error("abonelik yenileme hatası", "err", err)
			} else if n > 0 {
				c.svc.gw.Log.Info("abonelik yenilemeleri işlendi", "count", n)
			}
		}
	}
}

func actorOf(req *http.Request, p *authn.Principal) Actor {
	by := p.Email
	if by == "" {
		by = p.UserID
	}
	return Actor{By: by, IP: httpx.ClientIPFrom(req.Context()), UserAgent: req.Header.Get("User-Agent")}
}

// Routes:
//
//	GET    /v1/catalog/plans                          herkese açık: aktif paketler
//	GET    /v1/catalog/agreements/subscription        herkese açık: genel abonelik sözleşmesi
//	GET    /v1/me/subscription                        abonelik + paket + bugünkü kullanım + geçmiş
//	GET    /v1/me/subscription/agreement?plan=code    pakete ve firmaya göre doldurulmuş sözleşme
//	GET    /v1/me/subscription/changes/{id}           geçmiş kaydı (onaylanan sözleşme metniyle)
//	POST   /v1/me/subscription                        paket değiştir (sözleşme onayı zorunlu)
//	GET    /v1/admin/plans                            yönetici: paketler + abone sayıları
//	POST   /v1/admin/plans                            yönetici: paket oluştur
//	PUT    /v1/admin/plans/{code}                     yönetici: paket güncelle
//	DELETE /v1/admin/plans/{code}                     yönetici: paket sil (abonesi yoksa)
//	POST   /v1/admin/merchants/{mid}/subscription     yönetici: paket ata
//
// Abonelik okuma uçları personel için /v1/admin/merchants/{mid}/subscription altında da bağlıdır.
func (m *Module) Routes(r *httpx.Router) {
	auth := m.auth.Middleware()

	r.GET("/v1/catalog/plans", func(w http.ResponseWriter, req *http.Request) error {
		list, err := m.Svc.PublicPlans(req.Context())
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "public, max-age=60")
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list, "currency": "TRY", "vatIncluded": false, "agreementVersion": AgreementVersion})
		return nil
	})
	r.GET("/v1/catalog/agreements/subscription", func(w http.ResponseWriter, req *http.Request) error {
		out, err := m.Svc.PublicAgreement(req.Context())
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "public, max-age=300")
		httpx.JSON(w, http.StatusOK, out)
		return nil
	})

	// Yasal sayfalarda (KVKK, gizlilik, iletişim) gösterilen hizmet sağlayıcı bilgileri.
	r.GET("/v1/catalog/company", func(w http.ResponseWriter, req *http.Request) error {
		c := m.Svc.CompanyInfo()
		w.Header().Set("Cache-Control", "public, max-age=300")
		httpx.JSON(w, http.StatusOK, map[string]any{
			"title": c.Title, "address": c.Address, "taxOffice": c.TaxOffice, "taxNumber": c.TaxNumber,
			"mersis": c.Mersis, "email": c.Email, "jurisdiction": c.Jurisdiction,
		})
		return nil
	})

	authn.Scoped(r, auth, "/subscription", func(g *httpx.Router) {
		g.GET("", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			sub, plan, err := m.Svc.Current(req.Context(), mid)
			if err != nil {
				return err
			}
			usage, err := m.Svc.Usage(req.Context(), mid, plan)
			if err != nil {
				return err
			}
			billing, err := m.Svc.Billing(req.Context(), mid, sub)
			if err != nil {
				return err
			}
			if billing.AutoCharge {
				// Ödeme dönüşünde işlenen tahsilat aboneliği değiştirmiş olabilir.
				if sub, plan, err = m.Svc.Current(req.Context(), mid); err != nil {
					return err
				}
				if usage, err = m.Svc.Usage(req.Context(), mid, plan); err != nil {
					return err
				}
			}
			changes, err := m.Svc.Changes(req.Context(), mid)
			if err != nil {
				return err
			}
			httpx.JSON(w, http.StatusOK, map[string]any{"subscription": sub, "plan": plan, "usage": usage, "changes": changes, "agreementVersion": AgreementVersion, "billing": billing})
			return nil
		}, authn.Require(authn.PermMerchantRead))

		g.GET("/agreement", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			out, err := m.Svc.Agreement(req.Context(), mid, req.URL.Query().Get("plan"))
			if err != nil {
				return err
			}
			httpx.JSON(w, http.StatusOK, out)
			return nil
		}, authn.Require(authn.PermMerchantRead))

		g.GET("/changes/{id}", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			id, _ := strconv.ParseInt(req.PathValue("id"), 10, 64)
			c, err := m.Svc.Change(req.Context(), mid, id)
			if err != nil {
				return err
			}
			httpx.JSON(w, http.StatusOK, c)
			return nil
		}, authn.Require(authn.PermMerchantRead))
	})

	r.POST("/v1/me/subscription/invoices/{id}/pay", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		url, err := m.Svc.PayInvoice(req.Context(), mid, req.PathValue("id"))
		if err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "subscription.invoice_pay", "invoice", req.PathValue("id"), nil))
		httpx.JSON(w, http.StatusOK, map[string]any{"checkoutUrl": url})
		return nil
	}, auth, authn.Require(authn.PermMerchantWrite))

	r.POST("/v1/me/subscription/card", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		url, err := m.Svc.UpdateCard(req.Context(), mid)
		if err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "subscription.card_update", "subscription", mid, nil))
		httpx.JSON(w, http.StatusOK, map[string]any{"checkoutUrl": url})
		return nil
	}, auth, authn.Require(authn.PermMerchantWrite))

	r.GET("/v1/admin/billing/invoices", func(w http.ResponseWriter, req *http.Request) error {
		q := req.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		offset, _ := strconv.Atoi(q.Get("offset"))
		list, total, err := m.Svc.AdminInvoices(req.Context(), q.Get("status"), limit, offset)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list, "total": total, "autoCharge": m.Svc.AutoCharge()})
		return nil
	}, auth, authn.Require(authn.PermAdminBilling))

	r.POST("/v1/me/subscription", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		var in SubscribeInput
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		res, err := m.Svc.Subscribe(req.Context(), mid, in, actorOf(req, p))
		if err != nil {
			return err
		}
		meta := map[string]any{"plan": in.PlanCode, "status": res.Status, "agreementVersion": in.AgreementVersion}
		if res.Invoice != nil {
			meta["invoice"], meta["total"] = res.Invoice.ID, res.Invoice.Total
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "subscription.change", "subscription", mid, meta))
		httpx.JSON(w, http.StatusOK, res)
		return nil
	}, auth, authn.Require(authn.PermMerchantWrite))

	adm := r.Group("/v1/admin/plans", auth)
	adm.GET("", func(w http.ResponseWriter, req *http.Request) error {
		list, err := m.Svc.AdminPlans(req.Context())
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list, "agreementVersion": AgreementVersion})
		return nil
	}, authn.Require(authn.PermAdminMerchants))

	adm.POST("", func(w http.ResponseWriter, req *http.Request) error {
		p, _ := authn.Must(req)
		var in PlanInput
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		plan, err := m.Svc.CreatePlan(req.Context(), in)
		if err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, "", "plan.create", "plan", plan.Code, planMeta(plan)))
		httpx.JSON(w, http.StatusCreated, plan)
		return nil
	}, authn.Require(authn.PermAdminBilling))

	adm.PUT("/{code}", func(w http.ResponseWriter, req *http.Request) error {
		p, _ := authn.Must(req)
		var in PlanInput
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		plan, err := m.Svc.UpdatePlan(req.Context(), req.PathValue("code"), in)
		if err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, "", "plan.update", "plan", plan.Code, planMeta(plan)))
		httpx.JSON(w, http.StatusOK, plan)
		return nil
	}, authn.Require(authn.PermAdminBilling))

	adm.DELETE("/{code}", func(w http.ResponseWriter, req *http.Request) error {
		p, _ := authn.Must(req)
		code := req.PathValue("code")
		if err := m.Svc.DeletePlan(req.Context(), code); err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, "", "plan.delete", "plan", code, nil))
		w.WriteHeader(http.StatusNoContent)
		return nil
	}, authn.Require(authn.PermAdminBilling))

	r.POST("/v1/admin/merchants/{mid}/subscription", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		var in AssignInput
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		sub, err := m.Svc.Assign(req.Context(), mid, in, actorOf(req, p))
		if err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "subscription.assign", "subscription", mid, map[string]any{"plan": sub.PlanCode, "note": in.Note}))
		httpx.JSON(w, http.StatusOK, sub)
		return nil
	}, auth, authn.Require(authn.PermAdminBilling))
}

func planMeta(p *Plan) map[string]any {
	return map[string]any{"name": p.Name, "priceMonthly": p.PriceMonthly, "dailyLimit": p.DailyLimit, "active": p.Active, "isDefault": p.IsDefault}
}
