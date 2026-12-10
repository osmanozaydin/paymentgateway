// sso servisi: kullanıcı sistemi + OpenID Connect sağlayıcısı (sso.paymentgateway.com.tr).
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	_ "time/tzdata"

	"paymentgateway/internal/sso/adminapi"
	"paymentgateway/internal/sso/identity"
	"paymentgateway/internal/sso/oidc"
	"paymentgateway/internal/sso/web"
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
		os.Exit(kernel.Healthcheck(config.String("PGW_ADDR", ":8081")))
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
	db, err := dbx.Open(ctx, config.Must("DATABASE_URL"), int32(config.Int("PGW_DB_MAX_CONNS", 15)))
	if err != nil {
		return err
	}

	issuer := strings.TrimRight(config.String("PGW_PUBLIC_URL", "http://localhost:8081"), "/")
	panelURL := strings.TrimRight(config.String("PGW_PANEL_URL", "http://localhost:3000"), "/")
	adminURL := strings.TrimRight(config.String("PGW_ADMIN_URL", "http://localhost:3000"), "/")
	requireStaffMFA := config.Bool("PGW_REQUIRE_STAFF_MFA", prod)
	// Bot kayıtlarına karşı: e-posta doğrulaması, IP başına saatlik kayıt sınırı ve Cloudflare Turnstile.
	requireEmailVerification := config.Bool("PGW_REQUIRE_EMAIL_VERIFICATION", true)
	registerPerHour := config.Int("PGW_REGISTER_LIMIT_PER_HOUR", 5)
	turnstileSite, turnstileSecret := config.String("PGW_TURNSTILE_SITE_KEY", ""), config.String("PGW_TURNSTILE_SECRET_KEY", "")

	mail := mailx.New(mailx.Config{
		Host: config.String("PGW_SMTP_HOST", ""), Port: config.String("PGW_SMTP_PORT", ""), User: config.String("PGW_SMTP_USER", ""),
		Pass: config.String("PGW_SMTP_PASS", ""), From: config.String("PGW_SMTP_FROM", ""), Mode: config.String("PGW_SMTP_MODE", ""),
	})
	ids := identity.NewService(db, secret, mail, log, issuer)
	ids.LogMailBodies = !prod // geliştirmede SMTP yokken doğrulama/sıfırlama bağlantıları loga yazılır
	keys := oidc.NewKeys(db, secret)
	prov := oidc.NewProvider(oidc.Config{Issuer: issuer, Audience: []string{"pgw-api", "pgw-sso"}, RequireStaffMFA: requireStaffMFA, SecureCookie: prod, AdminURL: adminURL,
		RequireEmailVerification: requireEmailVerification}, db, ids, keys, log)

	idMod := &identity.Module{Svc: ids, Log: log, BootstrapEmail: config.String("PGW_BOOTSTRAP_ADMIN_EMAIL", ""), BootstrapPassword: config.String("PGW_BOOTSTRAP_ADMIN_PASSWORD", "")}
	oidcMod := &oidc.Module{P: prov, Keys: keys, Clients: []oidc.ClientSeed{
		{Secret: config.String("PGW_CONSOLE_PANEL_SECRET", ""), Client: oidc.Client{
			ClientID: "console-panel", Name: "Müşteri Paneli", Requires: "tenant",
			RedirectURIs: []string{panelURL + "/auth/callback"}, PostLogoutURIs: []string{panelURL + "/"}}},
		{Secret: config.String("PGW_CONSOLE_ADMIN_SECRET", ""), Client: oidc.Client{
			ClientID: "console-admin", Name: "Yönetim Paneli", Requires: "staff",
			RedirectURIs: []string{adminURL + "/auth/callback"}, PostLogoutURIs: []string{adminURL + "/"}}},
	}}
	webMod := web.NewModule(ids, prov, web.Config{SecureCookie: prod, RequireStaffMFA: requireStaffMFA, PanelURL: panelURL, AdminURL: adminURL,
		TurnstileSiteKey: turnstileSite, TurnstileSecretKey: turnstileSecret, RegisterPerHour: registerPerHour, RequireEmailVerification: requireEmailVerification}, log)
	apiMod := adminapi.NewModule(ids, prov, keys)

	router := httpx.NewRouter(log)
	router.Use(
		httpx.RequestID(config.Int("PGW_TRUSTED_PROXIES", 1)),
		httpx.Recover(log),
		httpx.AccessLog(log, "/healthz"),
		httpx.SecureHeaders(),
		httpx.RateLimit(httpx.NewLimiter(float64(config.Int("PGW_RATE_LIMIT_RPS", 50)), config.Int("PGW_RATE_LIMIT_BURST", 100)), log),
	)

	app := &kernel.App{Name: "sso", Addr: config.String("PGW_ADDR", ":8081"), Log: log, DB: db, Router: router}
	app.Register(idMod, oidcMod, webMod, apiMod)
	log.Info("sso başlatılıyor", "env", env, "issuer", issuer, "staffMFA", requireStaffMFA, "smtp", mail.Configured(),
		"emailVerification", requireEmailVerification, "registerPerHour", registerPerHour, "turnstile", turnstileSite != "" && turnstileSecret != "")
	if requireEmailVerification && !mail.Configured() {
		log.Warn("e-posta doğrulaması açık ama SMTP yapılandırılmamış: yeni kullanıcılar hesaplarını etkinleştiremez")
	}
	if prod && (turnstileSite == "" || turnstileSecret == "") {
		log.Warn("Turnstile yapılandırılmamış (PGW_TURNSTILE_SITE_KEY / PGW_TURNSTILE_SECRET_KEY): kayıt formunda bot doğrulaması kapalı")
	}
	return app.Run(ctx)
}
