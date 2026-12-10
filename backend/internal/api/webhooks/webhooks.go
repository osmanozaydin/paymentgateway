// Package webhooks, üye işyerlerine imzalı olay bildirimi (payment.captured vb.) gönderir.
// Teslimat kuyruğu Postgres'tedir (FOR UPDATE SKIP LOCKED); başarısızlıkta üstel geri çekilmeyle yeniden dener.
package webhooks

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"paymentgateway/internal/api/audit"
	"paymentgateway/internal/api/authn"
	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/idgen"
	"paymentgateway/pkg/kernel"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// EventTypes desteklenen olay türleri.
var EventTypes = []string{
	"payment.requires_action", "payment.authorized", "payment.captured", "payment.failed", "payment.cancelled", "payment.refunded",
	"recurring.payment_succeeded", "recurring.payment_failed", "recurring.past_due", "recurring.completed", "webhook.test",
}

// backoff deneme sayısına göre bekleme süreleri; son denemeden sonra teslimat "failed" olur.
var backoff = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour}

type Endpoint struct {
	ID          string    `db:"id" json:"id"`
	MerchantID  string    `db:"merchant_id" json:"merchantId"`
	URL         string    `db:"url" json:"url"`
	Description string    `db:"description" json:"description"`
	Events      []string  `db:"events" json:"events"`
	Mode        string    `db:"mode" json:"mode"`
	SecretEnc   string    `db:"secret_enc" json:"-"`
	Active      bool      `db:"active" json:"active"`
	CreatedAt   time.Time `db:"created_at" json:"createdAt"`
}

type Delivery struct {
	ID            int64      `db:"id" json:"id"`
	EventID       string     `db:"event_id" json:"eventId"`
	EndpointID    string     `db:"endpoint_id" json:"endpointId"`
	MerchantID    string     `db:"merchant_id" json:"merchantId"`
	Status        string     `db:"status" json:"status"`
	Attempts      int        `db:"attempts" json:"attempts"`
	NextAttemptAt time.Time  `db:"next_attempt_at" json:"nextAttemptAt"`
	LastStatus    *int       `db:"last_status" json:"lastStatus"`
	LastError     string     `db:"last_error" json:"lastError"`
	DeliveredAt   *time.Time `db:"delivered_at" json:"deliveredAt"`
	CreatedAt     time.Time  `db:"created_at" json:"createdAt"`
	EventType     string     `db:"event_type" json:"eventType"`
}

// Service uç nokta yönetimi + olay yayımı + teslimat.
type Service struct {
	db     *dbx.DB
	secret *cryptox.SecretBox
	log    *slog.Logger
	client *http.Client
}

// NewService: allowPrivate=true yalnızca geliştirmede özel ağlara teslimata izin verir.
func NewService(db *dbx.DB, secret *cryptox.SecretBox, log *slog.Logger, allowPrivate bool) *Service {
	return &Service{db: db, secret: secret, log: log, client: safeClient(allowPrivate)}
}

// safeClient SSRF'e karşı özel/yerel/link-local adreslere bağlanmayı engeller (DNS çözümleme sonrası, bağlantı anında denetlenir).
func safeClient(allowPrivate bool) *http.Client {
	d := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		if allowPrivate {
			return nil
		}
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip := net.ParseIP(host)
		if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
			return fmt.Errorf("özel/yerel ağ adreslerine webhook gönderilemez")
		}
		return nil
	}}
	return &http.Client{
		Timeout:       10 * time.Second,
		Transport:     &http.Transport{DialContext: d.DialContext, MaxIdleConns: 100, IdleConnTimeout: 60 * time.Second, TLSHandshakeTimeout: 5 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Publish olayı kaydeder ve eşleşen aktif uç noktalar için teslimat kuyruğuna ekler. Payments.Publisher arayüzünü uygular.
func (s *Service) Publish(ctx context.Context, merchantID, mode, eventType string, data any) {
	if err := s.publish(ctx, merchantID, mode, eventType, data, ""); err != nil {
		s.log.Error("webhook olayı yayımlanamadı", "type", eventType, "err", err)
	}
}

func (s *Service) publish(ctx context.Context, merchantID, mode, eventType string, data any, onlyEndpoint string) error {
	eps, err := dbx.Many[Endpoint](ctx, s.db, `select id, merchant_id, url, description, events, mode, secret_enc, active, created_at from webhook_endpoints
		where merchant_id = $1 and active and ($2 = '' or id = $2)`, merchantID, onlyEndpoint)
	if err != nil {
		return err
	}
	var targets []string
	for _, e := range eps {
		if (e.Mode == "all" || e.Mode == mode) && (len(e.Events) == 0 || slices.Contains(e.Events, eventType)) {
			targets = append(targets, e.ID)
		}
	}
	if len(targets) == 0 {
		return nil
	}
	payload, _ := json.Marshal(map[string]any{"type": eventType, "mode": mode, "data": data})
	evID := idgen.New("evt")
	return s.db.InTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `insert into webhook_events (id, merchant_id, mode, type, payload) values ($1,$2,$3,$4,$5::jsonb)`, evID, merchantID, mode, eventType, string(payload)); err != nil {
			return err
		}
		for _, ep := range targets {
			if _, err := tx.Exec(ctx, `insert into webhook_deliveries (event_id, endpoint_id, merchant_id) values ($1,$2,$3)`, evID, ep, merchantID); err != nil {
				return err
			}
		}
		return nil
	})
}

// Sign "t=<unix>,v1=<hex>" biçiminde HMAC-SHA256 imzası üretir: imzalanan metin "<t>.<gövde>".
func Sign(secret string, t int64, body []byte) string {
	return fmt.Sprintf("t=%d,v1=%s", t, cryptox.HMACSHA256Hex(secret, strconv.FormatInt(t, 10)+"."+string(body)))
}

type due struct {
	ID         int64  `db:"id"`
	EventID    string `db:"event_id"`
	EndpointID string `db:"endpoint_id"`
	Attempts   int    `db:"attempts"`
	Payload    []byte `db:"payload"`
	EventType  string `db:"event_type"`
	URL        string `db:"url"`
	SecretEnc  string `db:"secret_enc"`
	Active     bool   `db:"active"`
}

// claim vadesi gelen teslimatları kiralar (60 sn); başka işçi aynı kaydı almaz.
func (s *Service) claim(ctx context.Context, n int) ([]due, error) {
	var out []due
	err := s.db.InTx(ctx, func(tx pgx.Tx) error {
		rows, err := dbx.Many[due](ctx, tx, `select d.id, d.event_id, d.endpoint_id, d.attempts, e.payload, e.type as event_type, ep.url, ep.secret_enc, ep.active
			from webhook_deliveries d join webhook_events e on e.id = d.event_id join webhook_endpoints ep on ep.id = d.endpoint_id
			where d.status = 'pending' and d.next_attempt_at <= now() order by d.next_attempt_at limit $1 for update of d skip locked`, n)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if _, err := tx.Exec(ctx, `update webhook_deliveries set next_attempt_at = now() + interval '60 seconds' where id = $1`, r.ID); err != nil {
				return err
			}
		}
		out = rows
		return nil
	})
	return out, err
}

// deliver tek teslimatı gönderir ve sonucu işler.
func (s *Service) deliver(ctx context.Context, d due) {
	plain, err := s.secret.Open(d.SecretEnc, d.EndpointID)
	if err != nil {
		s.finish(ctx, d, 0, "sır çözülemedi", false)
		return
	}
	// Gövde biçimi: {id, type, mode, createdAt, data}
	var inner map[string]any
	_ = json.Unmarshal(d.Payload, &inner)
	if inner == nil {
		inner = map[string]any{}
	}
	inner["id"], inner["createdAt"] = d.EventID, time.Now().UTC().Format(time.RFC3339)
	body, _ := json.Marshal(inner)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.URL, bytes.NewReader(body))
	if err != nil {
		s.finish(ctx, d, 0, err.Error(), false)
		return
	}
	now := time.Now().Unix()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "PaymentGateway-Webhook/1.0")
	req.Header.Set("X-Pgw-Event", d.EventType)
	req.Header.Set("X-Pgw-Delivery", strconv.FormatInt(d.ID, 10))
	req.Header.Set("X-Pgw-Signature", Sign(string(plain), now, body))
	resp, err := s.client.Do(req)
	if err != nil {
		s.finish(ctx, d, 0, truncate(err.Error(), 300), false)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	msg := ""
	if !ok {
		msg = "HTTP " + strconv.Itoa(resp.StatusCode)
	}
	s.finish(ctx, d, resp.StatusCode, msg, ok)
}

func (s *Service) finish(ctx context.Context, d due, status int, errMsg string, ok bool) {
	attempts := d.Attempts + 1
	var st *int
	if status != 0 {
		st = &status
	}
	switch {
	case ok:
		_, _ = s.db.Exec(ctx, `update webhook_deliveries set status='delivered', attempts=$2, last_status=$3, last_error='', delivered_at=now() where id=$1`, d.ID, attempts, st)
	case attempts >= len(backoff):
		_, _ = s.db.Exec(ctx, `update webhook_deliveries set status='failed', attempts=$2, last_status=$3, last_error=$4 where id=$1`, d.ID, attempts, st, errMsg)
	default:
		next := time.Now().Add(backoff[attempts-1])
		_, _ = s.db.Exec(ctx, `update webhook_deliveries set attempts=$2, last_status=$3, last_error=$4, next_attempt_at=$5 where id=$1`, d.ID, attempts, st, errMsg, next)
	}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// worker teslimat kuyruğunu tüketir.
type worker struct{ svc *Service }

func (w *worker) Name() string { return "webhook-delivery" }
func (w *worker) Run(ctx context.Context) error {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			for {
				batch, err := w.svc.claim(ctx, 20)
				if err != nil {
					w.svc.log.Error("webhook kuyruğu okunamadı", "err", err)
					break
				}
				if len(batch) == 0 {
					break
				}
				for _, d := range batch {
					w.svc.deliver(ctx, d)
				}
			}
		}
	}
}

// ---------- Uç nokta yönetimi ----------

type EndpointInput struct {
	URL         string   `json:"url"`
	Description *string  `json:"description"`
	Events      []string `json:"events"`
	Mode        *string  `json:"mode"`
	Active      *bool    `json:"active"`
}

type CreatedEndpoint struct {
	Endpoint
	Secret string `json:"secret"`
}

func validURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http")
}

func (s *Service) validateInput(in *EndpointInput, create bool) error {
	v := httpx.NewValidation()
	if create || in.URL != "" {
		v.Check(validURL(in.URL), "url", "geçerli bir http(s) adresi olmalı")
	}
	for _, e := range in.Events {
		v.Check(slices.Contains(EventTypes, e) && e != "webhook.test", "events", "geçersiz olay türü: "+e)
	}
	if in.Mode != nil {
		v.Check(*in.Mode == "test" || *in.Mode == "live" || *in.Mode == "all", "mode", "test, live veya all olmalı")
	}
	return v.Err()
}

func (s *Service) Create(ctx context.Context, merchantID string, in EndpointInput) (*CreatedEndpoint, error) {
	if err := s.validateInput(&in, true); err != nil {
		return nil, err
	}
	id := idgen.New("whe")
	secret := "whsec_" + cryptox.RandomToken(24)
	enc, err := s.secret.Seal([]byte(secret), id)
	if err != nil {
		return nil, err
	}
	mode, desc := "all", ""
	if in.Mode != nil {
		mode = *in.Mode
	}
	if in.Description != nil {
		desc = *in.Description
	}
	events := in.Events
	if events == nil {
		events = []string{}
	}
	ep, err := dbx.One[Endpoint](ctx, s.db, `insert into webhook_endpoints (id, merchant_id, url, description, events, mode, secret_enc)
		values ($1,$2,$3,$4,$5,$6,$7) returning id, merchant_id, url, description, events, mode, secret_enc, active, created_at`, id, merchantID, in.URL, desc, events, mode, enc)
	if err != nil {
		return nil, err
	}
	return &CreatedEndpoint{Endpoint: *ep, Secret: secret}, nil
}

func (s *Service) List(ctx context.Context, merchantID string) ([]Endpoint, error) {
	return dbx.Many[Endpoint](ctx, s.db, `select id, merchant_id, url, description, events, mode, secret_enc, active, created_at from webhook_endpoints where merchant_id=$1 order by created_at desc`, merchantID)
}

func (s *Service) Update(ctx context.Context, merchantID, id string, in EndpointInput) (*Endpoint, error) {
	if err := s.validateInput(&in, false); err != nil {
		return nil, err
	}
	cur, err := dbx.One[Endpoint](ctx, s.db, `select id, merchant_id, url, description, events, mode, secret_enc, active, created_at from webhook_endpoints where id=$1 and merchant_id=$2`, id, merchantID)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("Webhook bulunamadı")
	}
	if err != nil {
		return nil, err
	}
	if in.URL != "" {
		cur.URL = in.URL
	}
	if in.Description != nil {
		cur.Description = *in.Description
	}
	if in.Events != nil {
		cur.Events = in.Events
	}
	if in.Mode != nil {
		cur.Mode = *in.Mode
	}
	if in.Active != nil {
		cur.Active = *in.Active
	}
	_, err = s.db.Exec(ctx, `update webhook_endpoints set url=$3, description=$4, events=$5, mode=$6, active=$7 where id=$1 and merchant_id=$2`,
		id, merchantID, cur.URL, cur.Description, cur.Events, cur.Mode, cur.Active)
	return cur, err
}

func (s *Service) Delete(ctx context.Context, merchantID, id string) error {
	tag, err := s.db.Exec(ctx, `delete from webhook_endpoints where id=$1 and merchant_id=$2`, id, merchantID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.NotFound("Webhook bulunamadı")
	}
	return nil
}

// RotateSecret imzalama sırrını yeniler (yeni sır yalnızca bir kez döner).
func (s *Service) RotateSecret(ctx context.Context, merchantID, id string) (string, error) {
	secret := "whsec_" + cryptox.RandomToken(24)
	enc, err := s.secret.Seal([]byte(secret), id)
	if err != nil {
		return "", err
	}
	tag, err := s.db.Exec(ctx, `update webhook_endpoints set secret_enc=$3 where id=$1 and merchant_id=$2`, id, merchantID, enc)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", httpx.NotFound("Webhook bulunamadı")
	}
	return secret, nil
}

// SendTest uç noktaya örnek bir olay gönderir (kuyruğa ekler).
func (s *Service) SendTest(ctx context.Context, merchantID, id string) error {
	if _, err := dbx.One[Endpoint](ctx, s.db, `select id, merchant_id, url, description, events, mode, secret_enc, active, created_at from webhook_endpoints where id=$1 and merchant_id=$2`, id, merchantID); err != nil {
		if dbx.IsNoRows(err) {
			return httpx.NotFound("Webhook bulunamadı")
		}
		return err
	}
	// webhook.test her uç noktada (olay/mod filtresinden bağımsız) yalnızca hedef uç noktaya gider.
	payload, _ := json.Marshal(map[string]any{"type": "webhook.test", "mode": "test", "data": map[string]any{"message": "Bu bir test olayıdır"}})
	evID := idgen.New("evt")
	return s.db.InTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `insert into webhook_events (id, merchant_id, mode, type, payload) values ($1,$2,'test','webhook.test',$3::jsonb)`, evID, merchantID, string(payload)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into webhook_deliveries (event_id, endpoint_id, merchant_id) values ($1,$2,$3)`, evID, id, merchantID)
		return err
	})
}

func (s *Service) Deliveries(ctx context.Context, merchantID string, limit, offset int) ([]Delivery, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return dbx.Many[Delivery](ctx, s.db, `select d.id, d.event_id, d.endpoint_id, d.merchant_id, d.status, d.attempts, d.next_attempt_at, d.last_status, d.last_error, d.delivered_at, d.created_at, e.type as event_type
		from webhook_deliveries d join webhook_events e on e.id = d.event_id where d.merchant_id=$1 order by d.id desc limit $2 offset $3`, merchantID, limit, offset)
}

// Retry başarısız/bekleyen teslimatı hemen yeniden dener.
func (s *Service) Retry(ctx context.Context, merchantID string, id int64) error {
	tag, err := s.db.Exec(ctx, `update webhook_deliveries set status='pending', next_attempt_at=now(), attempts=0 where id=$1 and merchant_id=$2`, id, merchantID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.NotFound("Teslimat bulunamadı")
	}
	return nil
}

// Module kernel.Module.
type Module struct {
	Svc   *Service
	audit *audit.Service
	auth  *authn.Authenticator
}

func NewModule(svc *Service, auditSvc *audit.Service) *Module { return &Module{Svc: svc, audit: auditSvc} }

func (m *Module) SetAuthenticator(a *authn.Authenticator) { m.auth = a }
func (m *Module) Name() string                            { return "webhooks" }
func (m *Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}
func (m *Module) Workers() []kernel.Worker { return []kernel.Worker{&worker{svc: m.Svc}} }

func (m *Module) Routes(r *httpx.Router) {
	auth := m.auth.Middleware()
	authn.Scoped(r, auth, "/webhooks", func(g *httpx.Router) {
		g.GET("", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			list, err := m.Svc.List(req.Context(), mid)
			if err != nil {
				return err
			}
			httpx.JSON(w, http.StatusOK, map[string]any{"data": list, "eventTypes": EventTypes})
			return nil
		}, authn.Require(authn.PermWebhooksManage))

		g.POST("", func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			var in EndpointInput
			if err := httpx.Decode(req, &in); err != nil {
				return err
			}
			ep, err := m.Svc.Create(req.Context(), mid, in)
			if err != nil {
				return err
			}
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "webhook.create", "webhook", ep.ID, map[string]any{"url": ep.URL}))
			httpx.JSON(w, http.StatusCreated, ep)
			return nil
		}, authn.Require(authn.PermWebhooksManage))

		g.PATCH("/{id}", func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			var in EndpointInput
			if err := httpx.Decode(req, &in); err != nil {
				return err
			}
			ep, err := m.Svc.Update(req.Context(), mid, req.PathValue("id"), in)
			if err != nil {
				return err
			}
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "webhook.update", "webhook", ep.ID, nil))
			httpx.JSON(w, http.StatusOK, ep)
			return nil
		}, authn.Require(authn.PermWebhooksManage))

		g.DELETE("/{id}", func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			id := req.PathValue("id")
			if err := m.Svc.Delete(req.Context(), mid, id); err != nil {
				return err
			}
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "webhook.delete", "webhook", id, nil))
			w.WriteHeader(http.StatusNoContent)
			return nil
		}, authn.Require(authn.PermWebhooksManage))

		g.POST("/{id}/rotate-secret", func(w http.ResponseWriter, req *http.Request) error {
			p, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			id := req.PathValue("id")
			secret, err := m.Svc.RotateSecret(req.Context(), mid, id)
			if err != nil {
				return err
			}
			m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "webhook.rotate_secret", "webhook", id, nil))
			httpx.JSON(w, http.StatusOK, map[string]any{"secret": secret})
			return nil
		}, authn.Require(authn.PermWebhooksManage))

		g.POST("/{id}/test", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			if err := m.Svc.SendTest(req.Context(), mid, req.PathValue("id")); err != nil {
				return err
			}
			httpx.JSON(w, http.StatusAccepted, map[string]any{"queued": true})
			return nil
		}, authn.Require(authn.PermWebhooksManage))

		g.GET("/deliveries", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			q := req.URL.Query()
			limit, _ := strconv.Atoi(q.Get("limit"))
			offset, _ := strconv.Atoi(q.Get("offset"))
			list, err := m.Svc.Deliveries(req.Context(), mid, limit, offset)
			if err != nil {
				return err
			}
			httpx.JSON(w, http.StatusOK, map[string]any{"data": list})
			return nil
		}, authn.Require(authn.PermWebhooksManage))

		g.POST("/deliveries/{did}/retry", func(w http.ResponseWriter, req *http.Request) error {
			_, mid, err := authn.Scope(req)
			if err != nil {
				return err
			}
			did, err := strconv.ParseInt(strings.TrimSpace(req.PathValue("did")), 10, 64)
			if err != nil {
				return httpx.BadRequest("invalid_id", "Geçersiz teslimat kimliği")
			}
			if err := m.Svc.Retry(req.Context(), mid, did); err != nil {
				return err
			}
			httpx.JSON(w, http.StatusAccepted, map[string]any{"queued": true})
			return nil
		}, authn.Require(authn.PermWebhooksManage))
	})
}
