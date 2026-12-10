package billing

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"paymentgateway/internal/api/checkout"
	"paymentgateway/internal/api/payments"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/idgen"
)

// Otomatik abonelik tahsilatı.
//
// Abonelik ücretleri, platformun Platform üzerinde kayıtlı kendi üye işyeri hesabıyla (kendi sanal POS'u) tahsil edilir:
//   - Ücretli pakete ilk geçişte ödeme sayfası (3D Secure) açılır; kart bu ödemeyle platform hesabının kart kasasına
//     customer_ref = abone üye işyeri kimliğiyle kaydedilir. Ödeme onaylanınca paket ve dönem başlar.
//   - Dönem sonunda kayıtlı karttan 3D'siz (üye işyeri başlatımlı) tahsil edilir. Başarısızsa abonelik past_due olur,
//     24 saatte bir yeniden denenir; 15 gün içinde ödenmezse varsayılan (ücretsiz) pakete geçirilir.
//   - Daha yüksek ücretli pakete geçişte kalan gün oranında fark tahsil edilir; daha düşük pakete geçişte sınır hemen,
//     yeni ücret bir sonraki dönemden geçerli olur (iade yok).
// Gateway yapılandırılmamışsa (PGW_BILLING_MERCHANT_ID boş) paket değişiklikleri eskisi gibi anında uygulanır, tahsilat yapılmaz.

// Gateway platformun tahsilat hesabıdır.
type Gateway struct {
	Pay        *payments.Service
	Checkout   *checkout.Module
	MerchantID string // platformun kendi üye işyeri kaydı
	Mode       string // live | test
	PanelURL   string // ödeme sonrası dönüş adresi (https://panel...)
	VATRate    int    // yüzde (varsayılan 20)
	Log        *slog.Logger
}

const (
	graceDays      = 15
	retryEvery     = 24 * time.Hour
	minCharge      = 100 // 1 TL altındaki fark tahsil edilmez
	cardCheckTotal = 100 // kart güncellemede alınıp iade edilen doğrulama tutarı
)

// SetGateway otomatik tahsilatı etkinleştirir (composition root'ta payments/checkout kurulduktan sonra çağrılır).
func (s *Service) SetGateway(g *Gateway) {
	if g == nil || g.MerchantID == "" {
		return
	}
	if g.Mode == "" {
		g.Mode = "live"
	}
	if g.VATRate == 0 {
		g.VATRate = 20
	}
	g.PanelURL = strings.TrimRight(g.PanelURL, "/")
	if g.Log == nil {
		g.Log = slog.Default()
	}
	s.gw = g
}

// AutoCharge otomatik tahsilat etkin mi?
func (s *Service) AutoCharge() bool { return s.gw != nil }

// Notifier panel kullanıcılarına bildirim gönderir (notify modülü uygular).
type Notifier interface {
	Notify(ctx context.Context, merchantID, typ, dedupeKey, subject, body string)
}

// SetNotifier bildirim gönderimini etkinleştirir (composition root'ta notify modülü kurulduktan sonra çağrılır).
func (s *Service) SetNotifier(n Notifier) { s.notifier = n }

// periodKey bir aboneliğin dönemini bildirim tekilleştirmesi için anahtara çevirir.
func periodKey(sub *Subscription) string {
	if sub.CurrentPeriodEnd == nil {
		return ""
	}
	return sub.CurrentPeriodEnd.Format(time.RFC3339)
}

func panelLink(gw *Gateway, path string) string {
	if gw == nil || gw.PanelURL == "" {
		return ""
	}
	return "\n\n" + gw.PanelURL + path
}

// pendingChange ödeme onaylanınca uygulanacak paket değişikliği (sözleşme onay delili dahil).
type pendingChange struct {
	PlanCode         string    `json:"planCode"`
	PlanName         string    `json:"planName"`
	PriceMonthly     int64     `json:"priceMonthly"`
	DailyLimit       *int64    `json:"dailyLimit"`
	AgreementVersion string    `json:"agreementVersion"`
	AgreementHash    string    `json:"agreementHash"`
	AgreementText    string    `json:"agreementText"`
	AcceptedAt       time.Time `json:"acceptedAt"`
	Actor            string    `json:"actor"`
	ActorIP          string    `json:"actorIp"`
	UserAgent        string    `json:"userAgent"`
}

func (pc pendingChange) toMap() map[string]any {
	b, _ := json.Marshal(pc)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func pendingFrom(m map[string]any) (pendingChange, bool) {
	var pc pendingChange
	b, _ := json.Marshal(m)
	if err := json.Unmarshal(b, &pc); err != nil || pc.PlanCode == "" {
		return pc, false
	}
	return pc, true
}

// SubscribeResult paket değişikliğinin sonucu: ya hemen uygulanır ya da ödeme gerekir.
type SubscribeResult struct {
	Status       string        `json:"status"` // active | payment_required
	Subscription *Subscription `json:"subscription,omitempty"`
	Invoice      *Invoice      `json:"invoice,omitempty"`
	CheckoutURL  string        `json:"checkoutUrl,omitempty"`
	Message      string        `json:"message,omitempty"`
}

func (s *Service) vat(subtotal int64) (int64, int64) {
	v := int64(math.Round(float64(subtotal) * float64(s.gw.VATRate) / 100))
	return v, subtotal + v
}

const invCols = `id, merchant_id, kind, plan_code, plan_name, period_start, period_end, subtotal, vat_rate, vat, total, status, payment_id, checkout_session_id,
	checkout_url, attempts, last_error, pending, created_at, updated_at, paid_at`

func (s *Service) newInvoice(ctx context.Context, q dbx.Querier, inv Invoice) (*Invoice, error) {
	inv.VATRate = s.gw.VATRate
	inv.VAT, inv.Total = s.vat(inv.Subtotal)
	if inv.Kind == "card_update" {
		inv.VATRate, inv.VAT, inv.Total = 0, 0, inv.Subtotal
	}
	pj, _ := json.Marshal(nz(inv.Pending))
	return dbx.One[Invoice](ctx, q, `insert into billing_invoices (id, merchant_id, kind, plan_code, plan_name, period_start, period_end, subtotal, vat_rate, vat, total, pending)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb) returning `+invCols,
		idgen.New("inv"), inv.MerchantID, inv.Kind, inv.PlanCode, inv.PlanName, inv.PeriodStart, inv.PeriodEnd, inv.Subtotal, inv.VATRate, inv.VAT, inv.Total, string(pj))
}

func nz(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// subscribePaid ücretli pakete geçiş (Gateway etkinken). Dönen nil sonuç "doğrudan uygula" demektir.
func (s *Service) subscribePaid(ctx context.Context, merchantID string, cur *Subscription, p *Plan, pc pendingChange) (*SubscribeResult, error) {
	now := s.now()
	activePaid := cur != nil && cur.PriceMonthly > 0 && cur.Status == "active" && cur.CurrentPeriodEnd != nil && cur.CurrentPeriodEnd.After(now) && cur.CurrentPeriodStart != nil
	inv := Invoice{MerchantID: merchantID, PlanCode: p.Code, PlanName: p.Name, Pending: pc.toMap()}
	if activePaid {
		if p.PriceMonthly <= cur.PriceMonthly {
			return nil, nil // düşürme: sınır hemen, ücret sonraki dönemden
		}
		total := cur.CurrentPeriodEnd.Sub(*cur.CurrentPeriodStart)
		left := cur.CurrentPeriodEnd.Sub(now)
		diff := int64(math.Round(float64(p.PriceMonthly-cur.PriceMonthly) * left.Seconds() / total.Seconds()))
		if diff < minCharge {
			return nil, nil
		}
		inv.Kind, inv.Subtotal, inv.PeriodStart, inv.PeriodEnd = "upgrade", diff, &now, cur.CurrentPeriodEnd
	} else {
		end := addMonth(now)
		inv.Kind, inv.Subtotal, inv.PeriodStart, inv.PeriodEnd = "new", p.PriceMonthly, &now, &end
	}
	// Önceki ödenmemiş geçiş talepleri geçersizleşir.
	if err := s.voidOpen(ctx, merchantID, "new", "upgrade"); err != nil {
		return nil, err
	}
	created, err := s.newInvoice(ctx, s.db, inv)
	if err != nil {
		return nil, err
	}
	msg := ""
	if cur != nil && cur.CardID != nil && s.cardUsable(ctx, *cur.CardID) {
		if paid, reason := s.chargeInvoice(ctx, created, *cur.CardID); paid {
			sub, _ := s.repo.Subscription(ctx, merchantID)
			inv2, _ := s.invoice(ctx, merchantID, created.ID)
			return &SubscribeResult{Status: "active", Subscription: sub, Invoice: inv2}, nil
		} else {
			msg = "Kayıtlı kartınızdan tahsilat yapılamadı (" + reason + "). Lütfen ödeme sayfasından başka bir kartla ödeyin."
		}
	}
	url, err := s.checkoutFor(ctx, created)
	if err != nil {
		return nil, err
	}
	created.CheckoutURL = url
	return &SubscribeResult{Status: "payment_required", Invoice: created, CheckoutURL: url, Message: msg}, nil
}

func addMonth(t time.Time) time.Time {
	y, m, d := t.Date()
	first := time.Date(y, m+1, 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(d, last)-1)
}

func (s *Service) voidOpen(ctx context.Context, merchantID string, kinds ...string) error {
	rows, err := dbx.Many[Invoice](ctx, s.db, `update billing_invoices set status='void', updated_at=now() where merchant_id=$1 and status in ('open','failed') and kind = any($2) returning `+invCols, merchantID, kinds)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.CheckoutSessionID != nil {
			_, _ = s.db.Exec(ctx, `update checkout_sessions set status='cancelled' where id=$1 and status='open'`, *r.CheckoutSessionID)
		}
	}
	return nil
}

func (s *Service) cardUsable(ctx context.Context, cardID string) bool {
	var ok bool
	_ = s.db.QueryRow(ctx, `select exists(select 1 from cards where id=$1 and status='active')`, cardID).Scan(&ok)
	return ok
}

func (s *Service) cardInfo(ctx context.Context, cardID *string) *CardInfo {
	if cardID == nil {
		return nil
	}
	var c CardInfo
	if err := s.db.QueryRow(ctx, `select last4, brand, exp_month, exp_year from cards where id=$1 and status='active'`, *cardID).Scan(&c.Last4, &c.Brand, &c.ExpMonth, &c.ExpYear); err != nil {
		return nil
	}
	return &c
}

func (s *Service) description(inv *Invoice) string {
	switch inv.Kind {
	case "card_update":
		return "PaymentGateway kart doğrulama (iade edilir)"
	case "upgrade":
		return "PaymentGateway " + inv.PlanName + " paket farkı"
	}
	return "PaymentGateway " + inv.PlanName + " aylık abonelik"
}

// chargeInvoice kayıtlı karttan tahsil eder; onaylanırsa tahsilatı işler.
func (s *Service) chargeInvoice(ctx context.Context, inv *Invoice, cardID string) (bool, string) {
	var attempts int
	if err := s.db.QueryRow(ctx, `update billing_invoices set attempts=attempts+1, updated_at=now() where id=$1 returning attempts`, inv.ID).Scan(&attempts); err != nil {
		return false, "iç hata"
	}
	pay, err := s.gw.Pay.ChargeStoredCard(ctx, payments.ChargeInput{
		MerchantID: s.gw.MerchantID, Mode: s.gw.Mode, CardID: cardID, Amount: inv.Total, Currency: "TRY",
		Description: s.description(inv), MerchantOrderID: inv.ID,
		IdempotencyKey: fmt.Sprintf("inv:%s:%d", inv.ID, attempts),
		Metadata:       map[string]any{"pgw_invoice": inv.ID, "subscriber": inv.MerchantID},
		By:             "billing",
	})
	reason := ""
	switch {
	case err != nil:
		reason = httpx.AsError(err).Message
		if he := httpx.AsError(err); he.Status == 500 {
			s.gw.Log.Error("abonelik tahsilatı başarısız", "invoice", inv.ID, "err", err)
		}
	case pay.Status == payments.StatusCaptured || pay.Status == payments.StatusAuthorized:
		if err := s.settle(ctx, inv.ID, pay.ID, pay.CardID); err != nil {
			s.gw.Log.Error("tahsilat işlenemedi", "invoice", inv.ID, "err", err)
		}
		return true, ""
	case pay.Status == payments.StatusPending:
		reason = "sonuç bekleniyor"
	default:
		reason = firstNonEmpty(pay.ErrorMessage, "ödeme reddedildi")
	}
	_, _ = s.db.Exec(ctx, `update billing_invoices set last_error=$2, payment_id=coalesce($3, payment_id), updated_at=now() where id=$1`, inv.ID, reason, payID(pay))
	return false, reason
}

func payID(p *payments.Payment) *string {
	if p == nil {
		return nil
	}
	return &p.ID
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// checkoutFor tahsilat için ödeme sayfası açar (kart bu ödemeyle kaydedilir).
func (s *Service) checkoutFor(ctx context.Context, inv *Invoice) (string, error) {
	party, _ := s.party(ctx, inv.MerchantID)
	cust := map[string]any{}
	if party != nil {
		cust["name"], cust["email"] = firstNonEmpty(party.LegalName, party.Name), party.Email
	}
	ret := ""
	if s.gw.PanelURL != "" {
		ret = s.gw.PanelURL + "/subscription?invoice=" + inv.ID
	}
	sess, err := s.gw.Checkout.CreateSession(ctx, s.gw.MerchantID, s.gw.Mode, checkout.SessionInput{
		Amount: inv.Total, Currency: "TRY", MerchantOrderID: inv.ID, Description: s.description(inv), Customer: cust,
		Metadata: map[string]any{"pgw_invoice": inv.ID, "subscriber": inv.MerchantID}, ReturnURL: ret, MaxInstallment: 1,
		ExpiresInMin: 60 * 24 * 2, SaveCard: true, CustomerRef: inv.MerchantID,
	})
	if err != nil {
		return "", err
	}
	if _, err := s.db.Exec(ctx, `update billing_invoices set checkout_session_id=$2, checkout_url=$3, updated_at=now() where id=$1`, inv.ID, sess.ID, sess.URL); err != nil {
		return "", err
	}
	return sess.URL, nil
}

// settle onaylanan ödemeyi tahsilat kaydına işler ve aboneliği günceller (idempotent).
func (s *Service) settle(ctx context.Context, invoiceID, paymentID string, cardID *string) error {
	var inv *Invoice
	err := s.db.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		inv, err = dbx.One[Invoice](ctx, tx, `update billing_invoices set status=case when kind='card_update' then 'void' else 'paid' end, payment_id=$2, paid_at=now(), last_error='', updated_at=now()
			where id=$1 and status in ('open','failed','void') and paid_at is null returning `+invCols, invoiceID, paymentID)
		if dbx.IsNoRows(err) {
			inv = nil
			return nil // zaten işlenmiş
		}
		if err != nil {
			return err
		}
		switch inv.Kind {
		case "card_update":
			if cardID != nil {
				_, err = tx.Exec(ctx, `update subscriptions set card_id=$2, updated_at=now() where merchant_id=$1`, inv.MerchantID, *cardID)
			}
			return err
		case "renewal":
			_, err = tx.Exec(ctx, `update subscriptions set current_period_start=$2, current_period_end=$3, status='active', past_due_since=null, retry_count=0,
				next_retry_at=null, card_id=coalesce($4, card_id), updated_at=now() where merchant_id=$1`, inv.MerchantID, inv.PeriodStart, inv.PeriodEnd, cardID)
			return err
		}
		pc, ok := pendingFrom(inv.Pending)
		if !ok {
			return fmt.Errorf("tahsilat %s: bekleyen paket değişikliği yok", inv.ID)
		}
		if _, err := s.repo.UpsertSubscription(ctx, tx, Subscription{MerchantID: inv.MerchantID, PlanCode: pc.PlanCode, PriceMonthly: pc.PriceMonthly, Source: "merchant",
			AgreementVersion: pc.AgreementVersion, AgreementHash: pc.AgreementHash, AcceptedAt: &pc.AcceptedAt, AcceptedBy: pc.Actor, AcceptedIP: pc.ActorIP}); err != nil {
			return err
		}
		start := inv.PeriodStart
		if inv.Kind == "upgrade" {
			start = nil // mevcut dönem korunur
		}
		if _, err := tx.Exec(ctx, `update subscriptions set status='active', past_due_since=null, retry_count=0, next_retry_at=null,
			current_period_start=coalesce($2, current_period_start), current_period_end=$3, card_id=coalesce($4, card_id), updated_at=now() where merchant_id=$1`,
			inv.MerchantID, start, inv.PeriodEnd, cardID); err != nil {
			return err
		}
		if inv.Kind == "new" {
			// Yeni dönem başladı: önceki dönemin ödenmemiş yenilemesi geçersiz.
			if _, err := tx.Exec(ctx, `update billing_invoices set status='void', updated_at=now() where merchant_id=$1 and kind='renewal' and status in ('open','failed')`, inv.MerchantID); err != nil {
				return err
			}
		}
		return s.repo.AddChange(ctx, tx, Change{MerchantID: inv.MerchantID, PlanCode: pc.PlanCode, PlanName: pc.PlanName, PriceMonthly: pc.PriceMonthly, DailyLimit: pc.DailyLimit,
			Source: "merchant", AgreementVersion: pc.AgreementVersion, AgreementHash: pc.AgreementHash, AgreementText: pc.AgreementText,
			Actor: pc.Actor, ActorIP: pc.ActorIP, UserAgent: pc.UserAgent, Note: "Ödeme: " + inv.ID})
	})
	if err != nil {
		return err
	}
	s.invalidate()
	if inv != nil && inv.Kind == "card_update" {
		if _, err := s.gw.Pay.Refund(ctx, payments.Actor{MerchantID: s.gw.MerchantID, Mode: s.gw.Mode, By: "billing"}, paymentID, nil); err != nil {
			s.gw.Log.Error("kart doğrulama tutarı iade edilemedi", "payment", paymentID, "err", err)
		}
	}
	return nil
}

// refreshOpen ödeme sayfasıyla ödenmiş ama henüz işlenmemiş tahsilatları işler (dönüşte ve işçide).
func (s *Service) refreshOpen(ctx context.Context, merchantID string) {
	if s.gw == nil {
		return
	}
	var w dbx.Where
	w.Add("i.status in ('open','failed','void') and i.paid_at is null and i.checkout_session_id is not null and i.created_at > now() - interval '7 days'")
	if merchantID != "" {
		w.Add("i.merchant_id = ?", merchantID)
	}
	w.Add("p.merchant_id = ?", s.gw.MerchantID)
	rows, err := s.db.Query(ctx, `select i.id, p.id, p.card_id from billing_invoices i join payments p on p.checkout_session_id = i.checkout_session_id
		where `+w.SQL()+` and p.status in ('captured','authorized','partially_refunded','refunded') limit 100`, w.Args...)
	if err != nil {
		s.gw.Log.Error("açık tahsilatlar okunamadı", "err", err)
		return
	}
	type hit struct {
		inv, pay string
		card     *string
	}
	var hits []hit
	for rows.Next() {
		var h hit
		if err := rows.Scan(&h.inv, &h.pay, &h.card); err == nil {
			hits = append(hits, h)
		}
	}
	rows.Close()
	for _, h := range hits {
		if err := s.settle(ctx, h.inv, h.pay, h.card); err != nil {
			s.gw.Log.Error("tahsilat işlenemedi", "invoice", h.inv, "err", err)
		}
	}
}

// ---- Panel işlemleri ----

func (s *Service) invoice(ctx context.Context, merchantID, id string) (*Invoice, error) {
	inv, err := dbx.One[Invoice](ctx, s.db, `select `+invCols+` from billing_invoices where id=$1 and merchant_id=$2`, id, merchantID)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("Tahsilat kaydı bulunamadı")
	}
	return inv, err
}

// Invoices üye işyerinin tahsilat kayıtları (kart doğrulamaları hariç).
func (s *Service) Invoices(ctx context.Context, merchantID string, limit int) ([]Invoice, error) {
	return dbx.Many[Invoice](ctx, s.db, `select `+invCols+` from billing_invoices where merchant_id=$1 and kind <> 'card_update' order by created_at desc limit $2`, merchantID, limit)
}

// BillingState panelde gösterilen tahsilat özeti.
type BillingState struct {
	AutoCharge bool      `json:"autoCharge"`
	Card       *CardInfo `json:"card"`
	Invoices   []Invoice `json:"invoices"`
	VATRate    int       `json:"vatRate"`
}

func (s *Service) Billing(ctx context.Context, merchantID string, sub *Subscription) (*BillingState, error) {
	out := &BillingState{AutoCharge: s.gw != nil, Invoices: []Invoice{}}
	if s.gw == nil {
		return out, nil
	}
	s.refreshOpen(ctx, merchantID)
	out.VATRate = s.gw.VATRate
	if fresh, err := s.repo.Subscription(ctx, merchantID); err == nil {
		sub = fresh // yenileme aboneliği/kartı değiştirmiş olabilir
	}
	if sub != nil {
		out.Card = s.cardInfo(ctx, sub.CardID)
	}
	list, err := s.Invoices(ctx, merchantID, 24)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Status != "open" && list[i].Status != "failed" {
			list[i].CheckoutURL = ""
		}
	}
	out.Invoices = list
	return out, nil
}

// PayInvoice ödenmemiş tahsilat için ödeme sayfası adresi verir.
func (s *Service) PayInvoice(ctx context.Context, merchantID, id string) (string, error) {
	if s.gw == nil {
		return "", httpx.Conflict("billing_disabled", "Otomatik tahsilat etkin değil")
	}
	inv, err := s.invoice(ctx, merchantID, id)
	if err != nil {
		return "", err
	}
	if inv.Status != "open" && inv.Status != "failed" {
		return "", httpx.Conflict("invoice_closed", "Bu tahsilat ödenmiş veya geçersiz")
	}
	if inv.CheckoutSessionID != nil {
		var status string
		var exp time.Time
		if err := s.db.QueryRow(ctx, `select status, expires_at from checkout_sessions where id=$1`, *inv.CheckoutSessionID).Scan(&status, &exp); err == nil && status == "open" && exp.After(s.now().Add(10*time.Minute)) {
			return inv.CheckoutURL, nil
		}
	}
	return s.checkoutFor(ctx, inv)
}

// UpdateCard kart değiştirme: 1 TL doğrulama ödemesi alınır, kart kaydedilir ve tutar iade edilir.
func (s *Service) UpdateCard(ctx context.Context, merchantID string) (string, error) {
	if s.gw == nil {
		return "", httpx.Conflict("billing_disabled", "Otomatik tahsilat etkin değil")
	}
	_, p, err := s.Current(ctx, merchantID)
	if err != nil {
		return "", err
	}
	if err := s.voidOpen(ctx, merchantID, "card_update"); err != nil {
		return "", err
	}
	inv, err := s.newInvoice(ctx, s.db, Invoice{MerchantID: merchantID, Kind: "card_update", PlanCode: p.Code, PlanName: p.Name, Subtotal: cardCheckTotal})
	if err != nil {
		return "", err
	}
	return s.checkoutFor(ctx, inv)
}

// ---- Yenileme işçisi ----

// RunCollection vadesi gelen abonelikleri yeniler, gecikenleri yeniden dener, süresi dolanları ücretsiz pakete geçirir.
func (s *Service) RunCollection(ctx context.Context) (int, error) {
	if s.gw == nil {
		return 0, nil
	}
	s.refreshOpen(ctx, "")
	due, err := dbx.Many[Subscription](ctx, s.db, `update subscriptions set next_retry_at = now() + interval '10 minutes'
		where merchant_id in (select merchant_id from subscriptions where source='merchant' and price_monthly > 0 and current_period_end is not null
			and current_period_end <= now() and (next_retry_at is null or next_retry_at <= now()) order by current_period_end limit 20 for update skip locked)
		returning `+subCols)
	if err != nil {
		return 0, err
	}
	for i := range due {
		if ctx.Err() != nil {
			break
		}
		s.renew(ctx, &due[i])
	}
	return len(due), nil
}

func (s *Service) renew(ctx context.Context, sub *Subscription) {
	now := s.now()
	if sub.PastDueSince != nil && now.Sub(*sub.PastDueSince) >= graceDays*24*time.Hour {
		s.downgradeUnpaid(ctx, sub)
		return
	}
	plan, err := s.plan(ctx, sub.PlanCode)
	if err != nil {
		s.gw.Log.Error("yenileme: paket bulunamadı", "merchant", sub.MerchantID, "plan", sub.PlanCode)
		return
	}
	start := *sub.CurrentPeriodEnd
	end := addMonth(start)
	inv, err := dbx.One[Invoice](ctx, s.db, `select `+invCols+` from billing_invoices where merchant_id=$1 and kind='renewal' and period_start=$2`, sub.MerchantID, start)
	if dbx.IsNoRows(err) {
		inv, err = s.newInvoice(ctx, s.db, Invoice{MerchantID: sub.MerchantID, Kind: "renewal", PlanCode: plan.Code, PlanName: plan.Name, PeriodStart: &start, PeriodEnd: &end, Subtotal: sub.PriceMonthly})
	}
	if err != nil {
		s.gw.Log.Error("yenileme kaydı oluşturulamadı", "merchant", sub.MerchantID, "err", err)
		return
	}
	if inv.Status == "void" {
		// Yenileme geçersizleştirilmiş (ör. yeni paketle yeni dönem başladı); bir sonraki çalıştırmada güncel dönem okunur.
		_, _ = s.db.Exec(ctx, `update subscriptions set next_retry_at=null where merchant_id=$1`, sub.MerchantID)
		return
	}
	reason := "kayıtlı kart yok"
	if sub.CardID != nil && s.cardUsable(ctx, *sub.CardID) {
		var paid bool
		if paid, reason = s.chargeInvoice(ctx, inv, *sub.CardID); paid {
			return
		}
	}
	_, _ = s.db.Exec(ctx, `update billing_invoices set status='failed', last_error=$2, updated_at=now() where id=$1 and status='open'`, inv.ID, reason)
	firstTime := sub.PastDueSince == nil
	if _, err := s.db.Exec(ctx, `update subscriptions set status='past_due', past_due_since=coalesce(past_due_since, now()), retry_count=retry_count+1,
		next_retry_at=$2, updated_at=now() where merchant_id=$1`, sub.MerchantID, now.Add(retryEvery)); err != nil {
		s.gw.Log.Error("abonelik gecikme durumu yazılamadı", "merchant", sub.MerchantID, "err", err)
	}
	s.gw.Log.Warn("abonelik yenileme tahsilatı başarısız", "merchant", sub.MerchantID, "invoice", inv.ID, "reason", reason)
	if firstTime && s.notifier != nil {
		subject := "Abonelik ücreti tahsil edilemedi"
		body := fmt.Sprintf("Merhaba,\n\n%s paketi için abonelik ücreti kayıtlı karttan tahsil edilemedi (%s).\nTahsilat 24 saat içinde bir kez daha denenecek. %d gün içinde ödenmezse hesabınız ücretsiz pakete geçirilecektir.\n\nKartınızı güncellemek veya elle ödemek için panele girin.%s\n\nPaymentGateway",
			plan.Name, reason, graceDays, panelLink(s.gw, "/subscription"))
		s.notifier.Notify(ctx, sub.MerchantID, "subscription_past_due", periodKey(sub), subject, body)
	}
}

// downgradeUnpaid ödeme süresi dolan aboneliği varsayılan pakete geçirir.
func (s *Service) downgradeUnpaid(ctx context.Context, sub *Subscription) {
	def, err := s.DefaultPlan(ctx)
	if err != nil {
		return
	}
	err = s.db.InTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `update subscriptions set plan_code=$2, price_monthly=$3, source='system', status='active', current_period_start=null, current_period_end=null,
			past_due_since=null, retry_count=0, next_retry_at=null, started_at=now(), updated_at=now() where merchant_id=$1`, sub.MerchantID, def.Code, def.PriceMonthly); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update billing_invoices set status='void', updated_at=now() where merchant_id=$1 and kind='renewal' and status in ('open','failed')`, sub.MerchantID); err != nil {
			return err
		}
		return s.repo.AddChange(ctx, tx, Change{MerchantID: sub.MerchantID, PlanCode: def.Code, PlanName: def.Name, PriceMonthly: def.PriceMonthly, DailyLimit: def.DailyLimit,
			Source: "system", Actor: "sistem", Note: fmt.Sprintf("Abonelik ücreti %d gün içinde ödenmediği için varsayılan pakete geçildi", graceDays)})
	})
	if err != nil {
		s.gw.Log.Error("ödenmeyen abonelik düşürülemedi", "merchant", sub.MerchantID, "err", err)
		return
	}
	s.invalidate()
	s.gw.Log.Warn("ödenmeyen abonelik varsayılan pakete geçirildi", "merchant", sub.MerchantID)
	if s.notifier != nil {
		subject := "Abonelik ücretsiz pakete geçirildi"
		body := fmt.Sprintf("Merhaba,\n\nAbonelik ücreti %d gün içinde ödenmediği için hesabınız otomatik olarak %s paketine geçirildi. Verileriniz ve ayarlarınız korunmaktadır; istediğiniz zaman panelden tekrar ücretli pakete geçebilirsiniz.%s\n\nPaymentGateway",
			graceDays, def.Name, panelLink(s.gw, "/subscription"))
		s.notifier.Notify(ctx, sub.MerchantID, "subscription_downgraded", periodKey(sub), subject, body)
	}
}

// AdminInvoices yönetici: tüm tahsilat kayıtları.
func (s *Service) AdminInvoices(ctx context.Context, status string, limit, offset int) ([]Invoice, int, error) {
	var w dbx.Where
	w.Add("i.kind <> 'card_update'")
	if status != "" {
		w.Add("i.status = ?", status)
	}
	var total int
	if err := s.db.QueryRow(ctx, `select count(*) from billing_invoices i where `+w.SQL(), w.Args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	lim, off := w.Next(limit), w.Next(max(offset, 0))
	rows, err := s.db.Query(ctx, `select i.id, i.merchant_id, coalesce(nullif(m.legal_name,''), m.name), i.kind, i.plan_name, i.total, i.status, i.last_error, i.created_at, i.paid_at
		from billing_invoices i join merchants m on m.id = i.merchant_id where `+w.SQL()+` order by i.created_at desc limit `+lim+` offset `+off, w.Args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Invoice{}
	for rows.Next() {
		var i Invoice
		if err := rows.Scan(&i.ID, &i.MerchantID, &i.MerchantName, &i.Kind, &i.PlanName, &i.Total, &i.Status, &i.LastError, &i.CreatedAt, &i.PaidAt); err != nil {
			return nil, 0, err
		}
		out = append(out, i)
	}
	return out, total, rows.Err()
}
