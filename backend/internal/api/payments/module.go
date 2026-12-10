package payments

import (
	"context"
	"embed"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"paymentgateway/internal/api/audit"
	"paymentgateway/internal/api/authn"
	"paymentgateway/internal/vpos"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/kernel"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module kernel.Module: ödeme API'si, 3D callback ve mutabakat işçisi.
type Module struct {
	Svc   *Service
	audit *audit.Service
	auth  *authn.Authenticator

	// Finish 3D dönüşünde müşteriye verilecek yanıtı üretir (checkout modülü kendi sayfasını bağlar).
	Finish func(w http.ResponseWriter, r *http.Request, p *Payment)
}

func NewModule(svc *Service, auditSvc *audit.Service) *Module {
	m := &Module{Svc: svc, audit: auditSvc}
	m.Finish = DefaultFinish
	return m
}

func (m *Module) SetAuthenticator(a *authn.Authenticator) { m.auth = a }
func (m *Module) Name() string                            { return "payments" }
func (m *Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}

// Workers mutabakat işçisi: bekleyen ödemeleri sağlayıcıda sorgular, terk edilen 3D'leri kapatır.
func (m *Module) Workers() []kernel.Worker { return []kernel.Worker{&reconciler{svc: m.Svc}} }

type reconciler struct{ svc *Service }

func (r *reconciler) Name() string { return "payments-reconciler" }
func (r *reconciler) Run(ctx context.Context) error {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			n, err := r.svc.Reconcile(ctx)
			if err != nil {
				r.svc.log.Error("mutabakat hatası", "err", err)
			} else if n > 0 {
				r.svc.log.Info("bekleyen ödemeler kesinleştirildi", "count", n)
			}
		}
	}
}

func (m *Module) actor(req *http.Request, p *authn.Principal, mid string, mode string) Actor {
	by := p.Email
	if p.Kind == authn.KindAPIKey {
		by = "key:" + p.KeyID
	}
	if p.Kind == authn.KindAPIKey {
		mode = p.Mode
	}
	return Actor{MerchantID: mid, Mode: mode, IP: httpx.ClientIPFrom(req.Context()), By: by, IdempotencyKey: req.Header.Get("Idempotency-Key")}
}

func parseTime(s string) *time.Time {
	if s == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return &t
		}
	}
	return nil
}

func queryInt64(s string) *int64 {
	if s == "" {
		return nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return &n
	}
	return nil
}

func listFilter(req *http.Request, mid string) ListFilter {
	q := req.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	to := parseTime(q.Get("to"))
	if to != nil && len(q.Get("to")) == 10 { // yalnızca tarih verilmişse günün sonu dahil
		t := to.Add(24 * time.Hour)
		to = &t
	}
	return ListFilter{
		MerchantID: mid, Mode: q.Get("mode"), Status: q.Get("status"), Provider: q.Get("provider"), Query: q.Get("q"), Issuer: q.Get("issuer"),
		From: parseTime(q.Get("from")), To: to, MinAmount: queryInt64(q.Get("minAmount")), MaxAmount: queryInt64(q.Get("maxAmount")), Limit: limit, Offset: offset,
	}
}

func (m *Module) mount(g *httpx.Router) {
	g.POST("", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		var in CreateInput
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		mode := in.Mode
		if mode == "" {
			mode = "test"
		}
		res, err := m.Svc.Create(req.Context(), m.actor(req, p, mid, mode), in)
		if err != nil {
			return err
		}
		status := http.StatusCreated
		if res.Payment.Status == StatusDeclined || res.Payment.Status == StatusFailed {
			status = http.StatusPaymentRequired
		}
		httpx.JSON(w, status, m.Svc.View(res.Payment, res.NextAction))
		return nil
	}, authn.Require(authn.PermPaymentsWrite))

	g.GET("", func(w http.ResponseWriter, req *http.Request) error {
		_, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		list, total, err := m.Svc.repo.List(req.Context(), listFilter(req, mid))
		if err != nil {
			return err
		}
		views := make([]View, len(list))
		for i := range list {
			views[i] = ToView(&list[i])
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": views, "total": total})
		return nil
	}, authn.Require(authn.PermPaymentsRead))

	g.GET("/{id}", func(w http.ResponseWriter, req *http.Request) error {
		_, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		v, err := m.Svc.Detail(req.Context(), mid, req.PathValue("id"))
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, v)
		return nil
	}, authn.Require(authn.PermPaymentsRead))

	g.POST("/{id}/capture", func(w http.ResponseWriter, req *http.Request) error {
		return m.op(w, req, "capture", func(a Actor, id string, amt *int64) (*OpResult, error) { return m.Svc.Capture(req.Context(), a, id, amt) })
	}, authn.Require(authn.PermPaymentsWrite))
	g.POST("/{id}/cancel", func(w http.ResponseWriter, req *http.Request) error {
		return m.op(w, req, "cancel", func(a Actor, id string, _ *int64) (*OpResult, error) { return m.Svc.Cancel(req.Context(), a, id) })
	}, authn.Require(authn.PermPaymentsWrite))
	g.POST("/{id}/refund", func(w http.ResponseWriter, req *http.Request) error {
		return m.op(w, req, "refund", func(a Actor, id string, amt *int64) (*OpResult, error) { return m.Svc.Refund(req.Context(), a, id, amt) })
	}, authn.Require(authn.PermPaymentsWrite))

	g.POST("/{id}/query", func(w http.ResponseWriter, req *http.Request) error {
		_, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		res, err := m.Svc.Query(req.Context(), mid, req.PathValue("id"))
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"payment": ToView(res.Payment), "bank": bankView(res)})
		return nil
	}, authn.Require(authn.PermPaymentsRead))

	g.POST("/points/inquiry", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		var in PointsInquiryInput
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		mode := in.Mode
		if mode == "" {
			mode = "test"
		}
		out, err := m.Svc.PointsInquiry(req.Context(), m.actor(req, p, mid, mode), in)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, out)
		return nil
	}, authn.Require(authn.PermPaymentsWrite))
}

// mountCards kart kasası uçları: /v1/cards (API anahtarı), /v1/me/cards (panel), /v1/admin/merchants/{mid}/cards (personel).
func (m *Module) mountCards(g *httpx.Router) {
	g.POST("", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		var in SaveCardInput
		if err := httpx.Decode(req, &in); err != nil {
			return err
		}
		mode := in.Mode
		if p.Kind == authn.KindAPIKey {
			mode = p.Mode
		} else if mode == "" {
			mode = "test"
		}
		c, err := m.Svc.SaveCard(req.Context(), mid, mode, in)
		if err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "card.save", "card", c.ID, map[string]any{"last4": c.Last4, "customerRef": c.CustomerRef}))
		httpx.JSON(w, http.StatusCreated, c)
		return nil
	}, authn.Require(authn.PermPaymentsWrite))

	g.GET("", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		q := req.URL.Query()
		mode := q.Get("mode")
		if p.Kind == authn.KindAPIKey {
			mode = p.Mode
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		list, err := m.Svc.ListCards(req.Context(), mid, mode, q.Get("customerRef"), limit)
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": list})
		return nil
	}, authn.Require(authn.PermPaymentsRead))

	g.GET("/{id}", func(w http.ResponseWriter, req *http.Request) error {
		_, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		c, err := m.Svc.GetCard(req.Context(), mid, req.PathValue("id"))
		if err != nil {
			return err
		}
		httpx.JSON(w, http.StatusOK, c)
		return nil
	}, authn.Require(authn.PermPaymentsRead))

	g.DELETE("/{id}", func(w http.ResponseWriter, req *http.Request) error {
		p, mid, err := authn.Scope(req)
		if err != nil {
			return err
		}
		id := req.PathValue("id")
		if err := m.Svc.DeleteCard(req.Context(), mid, id); err != nil {
			return err
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "card.delete", "card", id, nil))
		w.WriteHeader(http.StatusNoContent)
		return nil
	}, authn.Require(authn.PermPaymentsWrite))
}

func bankView(res *QueryResult) map[string]any {
	b := res.Bank
	if b.State == "" {
		b.State = vpos.SearchUnknown
	}
	return map[string]any{"found": b.Found, "state": b.State, "amount": b.Amount, "code": b.Code, "message": b.Message, "authCode": b.AuthCode, "rrn": b.RRN}
}

// op kapama/iptal/iade uçları için ortak gövde ayrıştırma + sonuç eşleme.
func (m *Module) op(w http.ResponseWriter, req *http.Request, name string, run func(a Actor, id string, amount *int64) (*OpResult, error)) error {
	p, mid, err := authn.Scope(req)
	if err != nil {
		return err
	}
	var body struct {
		Amount *int64 `json:"amount"`
		Mode   string `json:"mode"`
	}
	if req.ContentLength != 0 {
		if err := httpx.Decode(req, &body); err != nil {
			return err
		}
	}
	act := m.actor(req, p, mid, "")
	id := req.PathValue("id")
	res, err := run(act, id, body.Amount)
	if err != nil {
		return err
	}
	m.audit.Record(req.Context(), audit.ByPrincipal(req, p, mid, "payment."+name, "payment", id, map[string]any{"status": res.Transaction.Status, "amount": res.Transaction.Amount}))
	out := map[string]any{"payment": ToView(res.Payment), "transaction": res.Transaction}
	if res.Transaction.Status != "approved" {
		e := httpx.NewError(http.StatusUnprocessableEntity, "provider_"+res.Transaction.Status, res.Transaction.Message)
		e.Details = out
		return e
	}
	httpx.JSON(w, http.StatusOK, out)
	return nil
}

// Routes:
//
//	POST   /v1/payments                     ödeme başlat (3D / 3D'siz / ön provizyon / puanlı)
//	GET    /v1/payments                     liste
//	GET    /v1/payments/{id}                detay (+denemeler, hareketler)
//	POST   /v1/payments/{id}/capture        ön provizyon kapama
//	POST   /v1/payments/{id}/cancel         iptal
//	POST   /v1/payments/{id}/refund         iade (kısmi olabilir)
//	POST   /v1/payments/{id}/query          sağlayıcıda sorgula (Search)
//	POST   /v1/payments/points/inquiry      puan sorgulama
//	ANY    /v1/3ds/callback/{id}/{token}    bankanın 3D dönüşü (kimlik doğrulamasız)
//
// Aynı uçlar panel için /v1/me/payments ve personel için /v1/admin/merchants/{mid}/payments altında da bağlıdır.
func (m *Module) Routes(r *httpx.Router) {
	auth := m.auth.Middleware()
	m.mount(r.Group("/v1/payments", auth))
	authn.Scoped(r, auth, "/payments", m.mount)
	m.mountCards(r.Group("/v1/cards", auth))
	authn.Scoped(r, auth, "/cards", m.mountCards)

	// Yönetici: tüm üye işyerlerinin işlemleri
	r.GET("/v1/admin/payments", func(w http.ResponseWriter, req *http.Request) error {
		list, total, err := m.Svc.repo.List(req.Context(), listFilter(req, req.URL.Query().Get("merchantId")))
		if err != nil {
			return err
		}
		views := make([]View, len(list))
		for i := range list {
			views[i] = ToView(&list[i])
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"data": views, "total": total})
		return nil
	}, auth, authn.Require(authn.PermAdminPayments))

	cb := func(w http.ResponseWriter, req *http.Request) error {
		if err := req.ParseForm(); err != nil {
			return httpx.BadRequest("invalid_form", "Geçersiz form verisi")
		}
		params := map[string]string{}
		for k := range req.Form {
			params[k] = req.Form.Get(k)
		}
		p, err := m.Svc.Complete3DS(req.Context(), req.PathValue("id"), req.PathValue("token"), params)
		if err != nil {
			return err
		}
		m.Finish(w, req, p)
		return nil
	}
	r.POST("/v1/3ds/callback/{id}/{token}", cb)
	r.GET("/v1/3ds/callback/{id}/{token}", cb)

	// Sağlayıcı bildirimleri (ör. PayTR mağaza panelindeki "Bildirim URL": https://api.../v1/notify/paytr).
	// Kimlik doğrulaması yoktur; imza ödemenin hesabına ait anahtarla doğrulanır.
	r.POST("/v1/notify/{provider}", func(w http.ResponseWriter, req *http.Request) error {
		if err := req.ParseForm(); err != nil {
			return httpx.BadRequest("invalid_form", "Geçersiz form verisi")
		}
		form := map[string]string{}
		for k := range req.PostForm {
			form[k] = req.PostForm.Get(k)
		}
		reply, err := m.Svc.HandleNotify(req.Context(), req.PathValue("provider"), form)
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(reply))
		return nil
	})
	// HTML türü 3D sayfası (iyzico vb.): müşteri tarayıcısı buraya yönlendirilir.
	r.GET("/v1/3ds/start/{id}/{token}", func(w http.ResponseWriter, req *http.Request) error {
		page, err := m.Svc.TDSPage(req.Context(), req.PathValue("id"), req.PathValue("token"))
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		_, _ = w.Write([]byte(page))
		return nil
	})
}

// Detail ödeme + deneme ve hareket geçmişi.
func (s *Service) Detail(ctx context.Context, merchantID, id string) (*View, error) {
	p, err := s.repo.Get(ctx, merchantID, id)
	if err != nil {
		return nil, httpx.NotFound("Ödeme bulunamadı")
	}
	v := ToView(p)
	if v.Attempts, err = s.repo.Attempts(ctx, id); err != nil {
		return nil, err
	}
	if v.Transactions, err = s.repo.Txns(ctx, id); err != nil {
		return nil, err
	}
	return &v, nil
}

// DefaultFinish 3D dönüşünde müşteriyi return_url'e yönlendirir; yoksa basit bir sonuç sayfası gösterir.
func DefaultFinish(w http.ResponseWriter, r *http.Request, p *Payment) {
	if p.ReturnURL != "" {
		if u, err := url.Parse(p.ReturnURL); err == nil {
			q := u.Query()
			q.Set("paymentId", p.ID)
			q.Set("status", string(p.Status))
			if p.MerchantOrderID != "" {
				q.Set("orderId", p.MerchantOrderID)
			}
			u.RawQuery = q.Encode()
			http.Redirect(w, r, u.String(), http.StatusSeeOther)
			return
		}
	}
	ResultPage(w, p)
}

// ResultPage bağımsız sonuç sayfası (return_url yoksa).
func ResultPage(w http.ResponseWriter, p *Payment) {
	ok := p.Status == StatusCaptured || p.Status == StatusAuthorized
	title, msg := "Ödeme tamamlanamadı", p.ErrorMessage
	if ok {
		title, msg = "Ödeme başarılı", "İşleminiz başarıyla tamamlandı."
	} else if p.Status == StatusPending {
		title, msg = "Ödeme işleniyor", "Ödemenizin sonucu doğrulanıyor. Lütfen bu sayfayı kapatabilirsiniz."
	}
	color := "#b42318"
	if ok {
		color = "#067647"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="tr"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title>
<style>body{font-family:system-ui,sans-serif;background:#f6f7f9;display:grid;place-items:center;min-height:100vh;margin:0}.c{background:#fff;padding:40px;border-radius:16px;max-width:420px;text-align:center;box-shadow:0 4px 24px #0001}h1{color:%s;font-size:22px}p{color:#475467}small{color:#98a2b3}</style></head>
<body><div class="c"><h1>%s</h1><p>%s</p><small>İşlem no: %s</small></div></body></html>`, html.EscapeString(title), color, html.EscapeString(title), html.EscapeString(msg), html.EscapeString(p.ID))
}
