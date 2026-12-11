// api servisi: ödeme orkestrasyon API'si (api.paymentgateway.com.tr, pay.paymentgateway.com.tr).
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
	_ "time/tzdata" // Europe/Istanbul gibi saat dilimleri (distroless imajda sistem tzdata yok)

	"paymentgateway/internal/api/accounts"
	"paymentgateway/internal/api/audit"
	"paymentgateway/internal/api/authn"
	"paymentgateway/internal/api/billing"
	"paymentgateway/internal/api/bins"
	"paymentgateway/internal/api/checkout"
	"paymentgateway/internal/api/merchants"
	"paymentgateway/internal/api/monitoring"
	"paymentgateway/internal/api/notify"
	"paymentgateway/internal/api/payments"
	"paymentgateway/internal/api/recurring"
	"paymentgateway/internal/api/reports"
	"paymentgateway/internal/api/risk"
	"paymentgateway/internal/api/routing"
	"paymentgateway/internal/api/webhooks"
	"paymentgateway/internal/vpos"
	_ "paymentgateway/internal/vpos/providers/all"
	"paymentgateway/pkg/config"
	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/kernel"
	"paymentgateway/pkg/logx"
	"paymentgateway/pkg/mailx"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(kernel.Healthcheck(config.String("PGW_ADDR", ":8080")))
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "HATA:", err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()
	env := config.String("PGW_ENV", "development")
	prod := env == "production"
	log := logx.New(config.String("PGW_LOG_LEVEL", "info"), prod)

	secret, err := cryptox.NewSecretBox(config.Must("PGW_MASTER_KEYS"), config.Int("PGW_MASTER_KEY_CURRENT", 1))
	if err != nil {
		return fmt.Errorf("PGW_MASTER_KEYS: %w", err)
	}
	db, err := dbx.Open(ctx, config.Must("DATABASE_URL"), int32(config.Int("PGW_DB_MAX_CONNS", 30)))
	if err != nil {
		return err
	}

	publicURL := config.String("PGW_PUBLIC_URL", "http://localhost:8080")
	// cloud: paymentgateway.com.tr (abonelik paketleri, günlük sınır, abonelik tahsilatı).
	// selfhosted: açık kaynak kurulum; paket sınırı ve abonelik tahsilatı yoktur.
	edition := config.String("PGW_EDITION", "selfhosted")
	if edition != "cloud" {
		edition = "selfhosted"
	}
	ssoIssuer := config.String("PGW_SSO_ISSUER", "http://localhost:8081")
	verifier := authn.NewVerifier(ssoIssuer, config.String("PGW_SSO_AUDIENCE", "pgw-api"), config.String("PGW_SSO_JWKS_URL", strings.TrimRight(ssoIssuer, "/")+"/.well-known/jwks.json"))

	// Provider HTTP istemcisi: paylaşılan, bağlantı havuzlu.
	vpos.SetDefaultHTTP(vpos.NewHTTPClient(config.Duration("PGW_PROVIDER_TIMEOUT", 25*time.Second)))
	vpos.SetEgressIP(config.String("PGW_EGRESS_IP", ""))

	router := httpx.NewRouter(log)
	router.Use(
		httpx.RequestID(config.Int("PGW_TRUSTED_PROXIES", 1)),
		httpx.Recover(log),
		httpx.AccessLog(log, "/healthz"),
		httpx.CORS(config.List("PGW_CORS_ORIGINS"), true),
		httpx.SecureHeaders(),
		httpx.RateLimit(httpx.NewLimiter(float64(config.Int("PGW_RATE_LIMIT_RPS", 200)), config.Int("PGW_RATE_LIMIT_BURST", 400)), log),
	)
	router.GET("/healthz", func(w http.ResponseWriter, r *http.Request) error {
		httpx.JSON(w, 200, map[string]any{"status": "ok", "providers": len(vpos.Definitions())})
		return nil
	})

	// Modüller (kayıt sırası = migrasyon sırası)
	auditMod := audit.NewModule(db, log)
	merchantsMod := merchants.NewModule(db, auditMod.Svc)
	billingMod := billing.NewModule(db, func(ctx context.Context, id string) (*billing.Party, error) {
		m, err := merchantsMod.Svc.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		return &billing.Party{Name: m.Name, LegalName: m.LegalName, TaxOffice: m.TaxOffice, TaxNumber: m.TaxNumber, Email: m.Email, Phone: m.Phone, Website: m.Website}, nil
	}, billing.Company{
		Title: config.String("PGW_COMPANY_TITLE", ""), Address: config.String("PGW_COMPANY_ADDRESS", ""), TaxOffice: config.String("PGW_COMPANY_TAX_OFFICE", ""),
		TaxNumber: config.String("PGW_COMPANY_TAX_NUMBER", ""), Mersis: config.String("PGW_COMPANY_MERSIS", ""), Email: config.String("PGW_COMPANY_EMAIL", ""),
		Jurisdiction: config.String("PGW_COMPANY_JURISDICTION", ""),
	}, auditMod.Svc)
	accountsMod := accounts.NewModule(db, secret, auditMod.Svc)
	binsMod := bins.NewModule(db, log, auditMod.Svc)
	routingMod := routing.NewModule(db, accountsMod.Svc, binsMod.Index, auditMod.Svc)
	riskMod := risk.NewModule(db, auditMod.Svc)
	var quota payments.QuotaChecker
	if edition == "cloud" {
		quota = billingMod.Svc
	}
	billingMod.Collect = edition == "cloud"
	whSvc := webhooks.NewService(db, secret, log, !prod)
	webhooksMod := webhooks.NewModule(whSvc, auditMod.Svc)
	paySvc := payments.NewService(payments.Config{
		DB: db, Router: routingMod.Svc, Accounts: accountsMod.Svc, Bins: binsMod.Index, Events: whSvc, Quota: quota, Risk: riskMod.Svc, Log: log, Secret: secret, PublicURL: publicURL,
	})
	paymentsMod := payments.NewModule(paySvc, auditMod.Svc)
	routingMod.Svc.SetStats(payments.NewRepo(db))
	checkoutMod := checkout.NewModule(db, paySvc, paymentsMod, binsMod.Index, routingMod.Svc, merchantsMod.Svc, log, config.String("PGW_CHECKOUT_URL", publicURL))
	// Apple Pay alan adı doğrulama dosyası (Stripe ya da Adyen'in verdiği): ödeme sayfası alan adında Apple Pay için gerekir.
	if f := config.String("PGW_APPLE_PAY_DOMAIN_FILE", ""); f != "" {
		if err := checkoutMod.LoadApplePayDomainFile(f); err != nil {
			return fmt.Errorf("PGW_APPLE_PAY_DOMAIN_FILE: %w", err)
		}
	}
	reportsMod := reports.NewModule(db)
	recurringMod := recurring.NewModule(db, paySvc, whSvc, log, auditMod.Svc)

	panelURL := config.String("PGW_PANEL_URL", "")
	mail := mailx.New(mailx.Config{
		Host: config.String("PGW_SMTP_HOST", ""), Port: config.String("PGW_SMTP_PORT", ""), User: config.String("PGW_SMTP_USER", ""),
		Pass: config.String("PGW_SMTP_PASS", ""), From: config.String("PGW_SMTP_FROM", ""), Mode: config.String("PGW_SMTP_MODE", ""),
	})
	notifyMod := notify.NewModule(db, mail, log)
	monitoringMod := monitoring.NewModule(db)
	billingMod.Svc.SetNotifier(notifyMod.Svc)
	recurringMod.Svc.SetNotifier(notifyMod.Svc, panelURL)

	// Abonelik ücretleri platformun kendi üye işyeri hesabından (kendi sanal POS'u) tahsil edilir.
	if mid := config.String("PGW_BILLING_MERCHANT_ID", ""); mid != "" {
		billingMod.Svc.SetGateway(&billing.Gateway{Pay: paySvc, Checkout: checkoutMod, MerchantID: mid, Mode: config.String("PGW_BILLING_MODE", "live"),
			PanelURL: panelURL, VATRate: config.Int("PGW_BILLING_VAT_RATE", 20), Log: log})
		log.Info("abonelik otomatik tahsilatı etkin", "merchant", mid)
	}

	auth := &authn.Authenticator{Verifier: verifier, Keys: merchantsMod.Svc, Tenants: merchantsMod.Svc, Contacts: notifyMod.Svc, Log: log}
	for _, m := range []interface{ SetAuthenticator(*authn.Authenticator) }{merchantsMod, billingMod, accountsMod, binsMod, routingMod, riskMod, webhooksMod, paymentsMod, checkoutMod, reportsMod, recurringMod, notifyMod, monitoringMod} {
		m.SetAuthenticator(auth)
	}

	app := &kernel.App{Name: "api", Addr: config.String("PGW_ADDR", ":8080"), Log: log, DB: db, Router: router}
	app.Register(auditMod, merchantsMod, billingMod, accountsMod, binsMod, routingMod, riskMod, webhooksMod, paymentsMod, checkoutMod, reportsMod, recurringMod, notifyMod, monitoringMod)
	log.Info("api başlatılıyor", "env", env, "edition", edition, "providers", len(vpos.Definitions()))
	return app.Run(ctx)
}
