package payments

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"paymentgateway/internal/api/accounts"
	"paymentgateway/internal/api/bins"
	"paymentgateway/internal/api/routing"
	"paymentgateway/internal/vpos"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/idgen"
)

// OpResult kapama/iptal/iade sonucudur.
type OpResult struct {
	Payment     *Payment
	Transaction *Txn
}

// mutate ödeme satırını kilitleyerek (select ... for update) işlem yapar: eşzamanlı iade/iptal çakışmalarını önler.
// fn içindeki sağlayıcı çağrısı kilit altında yapılır; sonuç ne olursa olsun (red dahil) defter kaydı işlenir.
func (s *Service) mutate(ctx context.Context, merchantID, id string, fn func(tx *Repo, p *Payment, rt *accounts.Runtime, prov vpos.Provider) (events []string, res *OpResult, err error)) (*OpResult, error) {
	// Sağlayıcı/hesap bilgisi kilitten ÖNCE çözülür (kilit altında başka sorgu çalıştırmamak için).
	p0, err := s.repo.Get(ctx, merchantID, id)
	if err != nil {
		if dbx.IsNoRows(err) {
			return nil, httpx.NotFound("Ödeme bulunamadı")
		}
		return nil, err
	}
	rt, prov, err := s.provider(ctx, p0)
	if err != nil {
		return nil, err
	}
	var out *OpResult
	var events []string
	err = s.db.InTx(ctx, func(tx pgx.Tx) error {
		p, err := dbx.One[Payment](ctx, tx, `select `+payCols+` from payments where id=$1 and merchant_id=$2 for update`, id, merchantID)
		if err != nil {
			if dbx.IsNoRows(err) {
				return httpx.NotFound("Ödeme bulunamadı")
			}
			return err
		}
		ev, res, err := fn(NewRepo(tx), p, rt, prov)
		if err != nil {
			return err
		}
		events, out = ev, res
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out != nil && out.Payment != nil {
		for _, e := range events {
			s.publish(ctx, out.Payment, e)
		}
	}
	return out, nil
}

// provider ödemenin hesabını ve sağlayıcısını getirir.
func (s *Service) provider(ctx context.Context, p *Payment) (*accounts.Runtime, vpos.Provider, error) {
	if p.AccountID == nil || p.ProviderCode == nil {
		return nil, nil, httpx.Conflict("no_provider", "Bu ödeme bir sanal POS ile ilişkilendirilmemiş")
	}
	rt, err := s.accounts.RuntimeByID(ctx, p.MerchantID, *p.AccountID)
	if err != nil {
		return nil, nil, httpx.Conflict("account_missing", "Ödemenin sanal POS hesabı silinmiş veya erişilemiyor")
	}
	prov, ok := vpos.Lookup(rt.Def.Code)
	if !ok {
		return nil, nil, httpx.Conflict("no_provider", "Sağlayıcı bulunamadı")
	}
	return rt, prov, nil
}

func (s *Service) followUp(p *Payment) vpos.FollowUp {
	ip, _ := p.Customer["ip"].(string)
	return vpos.FollowUp{OrderID: deref(p.ProviderOrderID), Currency: vpos.Currency(p.Currency), OriginalAmount: p.Amount, Refs: p.ProviderRefs, CustomerIP: ip, Installment: p.Installment, TransactionDate: p.CreatedAt}
}

func txnOf(p *Payment, typ string, amount int64, res *vpos.TxResult, by string) *Txn {
	t := &Txn{ID: idgen.New("txn"), PaymentID: p.ID, MerchantID: p.MerchantID, Type: typ, Amount: amount, CreatedBy: by, Refs: map[string]string{}}
	switch {
	case res.Approved():
		t.Status = "approved"
	case res.Status == vpos.StatusDeclined:
		t.Status = "declined"
	default:
		t.Status = "error"
	}
	t.Code, t.Message, t.RRN = res.Code, res.Message, res.RRN
	if res.Ambiguous {
		t.Message = "Sonuç belirsiz (sağlayıcıdan yanıt alınamadı); ödemeyi sorgulayarak durumu doğrulayın. " + res.Message
	}
	for k, v := range res.Refs {
		t.Refs[k] = v
	}
	return t
}

// Capture ön provizyonu kapatır (tahsil eder). amount nil ise tam tutar.
func (s *Service) Capture(ctx context.Context, act Actor, id string, amount *int64) (*OpResult, error) {
	return s.mutate(ctx, act.MerchantID, id, func(tx *Repo, p *Payment, rt *accounts.Runtime, prov vpos.Provider) ([]string, *OpResult, error) {
		if p.Status != StatusAuthorized {
			return nil, nil, httpx.Conflict("invalid_state", fmt.Sprintf("Yalnızca 'authorized' ödemeler kapatılabilir (durum: %s)", p.Status))
		}
		amt := p.Amount
		if amount != nil {
			amt = *amount
		}
		if amt <= 0 || amt > p.Amount {
			return nil, nil, httpx.Unprocessable(map[string]string{"amount": "0'dan büyük ve ön provizyon tutarını aşmayan kuruş tutarı olmalı"})
		}
		pa, ok := prov.(vpos.PostAuthorizer)
		if !ok {
			return nil, nil, httpx.Conflict("unsupported", "Bu sağlayıcı ön provizyon kapamayı desteklemiyor")
		}
		cctx, cancel := context.WithTimeout(ctx, providerTimeout)
		defer cancel()
		res := pa.PostAuth(cctx, s.env(rt), &vpos.PostAuthRequest{FollowUp: s.followUp(p), Amount: amt})
		t := txnOf(p, "capture", amt, res, act.By)
		if err := tx.AddTxn(ctx, *t); err != nil {
			return nil, nil, err
		}
		var events []string
		if res.Approved() {
			now := s.now()
			p.Status, p.CapturedAmount, p.CompletedAt = StatusCaptured, amt, &now
			mergeRefs(p, res)
			p.AuthCode, p.RRN = firstNonEmpty(res.AuthCode, p.AuthCode), firstNonEmpty(res.RRN, p.RRN)
			s.applyCommission(p, rt, amt)
			if err := tx.Save(ctx, p); err != nil {
				return nil, nil, err
			}
			events = []string{"payment.captured"}
		}
		return events, &OpResult{Payment: p, Transaction: t}, nil
	})
}

// Cancel ödemeyi iptal eder (aynı gün içi; sonrasında iade kullanılır).
func (s *Service) Cancel(ctx context.Context, act Actor, id string) (*OpResult, error) {
	return s.mutate(ctx, act.MerchantID, id, func(tx *Repo, p *Payment, rt *accounts.Runtime, prov vpos.Provider) ([]string, *OpResult, error) {
		if (p.Status != StatusAuthorized && p.Status != StatusCaptured) || p.RefundedAmount > 0 {
			return nil, nil, httpx.Conflict("invalid_state", fmt.Sprintf("Bu ödeme iptal edilemez (durum: %s); iade edilmiş ödemeler iptal edilemez", p.Status))
		}
		c, ok := prov.(vpos.Canceller)
		if !ok {
			return nil, nil, httpx.Conflict("unsupported", "Bu sağlayıcı iptal işlemini desteklemiyor")
		}
		cctx, cancel := context.WithTimeout(ctx, providerTimeout)
		defer cancel()
		res := c.Cancel(cctx, s.env(rt), &vpos.CancelRequest{FollowUp: s.followUp(p)})
		amt := p.Amount
		t := txnOf(p, "cancel", amt, res, act.By)
		if err := tx.AddTxn(ctx, *t); err != nil {
			return nil, nil, err
		}
		var events []string
		if res.Approved() {
			p.Status = StatusCancelled
			if err := tx.Save(ctx, p); err != nil {
				return nil, nil, err
			}
			events = []string{"payment.cancelled"}
		}
		return events, &OpResult{Payment: p, Transaction: t}, nil
	})
}

// Refund tam veya kısmi iade yapar (puanlı satışlarda puan iadesi de bankada gerçekleşir).
func (s *Service) Refund(ctx context.Context, act Actor, id string, amount *int64) (*OpResult, error) {
	return s.mutate(ctx, act.MerchantID, id, func(tx *Repo, p *Payment, rt *accounts.Runtime, prov vpos.Provider) ([]string, *OpResult, error) {
		if p.Status != StatusCaptured && p.Status != StatusPartiallyRefund {
			return nil, nil, httpx.Conflict("invalid_state", fmt.Sprintf("Yalnızca tahsil edilmiş ödemeler iade edilebilir (durum: %s)", p.Status))
		}
		remaining := p.CapturedAmount - p.RefundedAmount
		amt := remaining
		if amount != nil {
			amt = *amount
		}
		if amt <= 0 || amt > remaining {
			return nil, nil, httpx.Unprocessable(map[string]string{"amount": fmt.Sprintf("0'dan büyük ve iade edilebilir tutarı (%d) aşmayan kuruş tutarı olmalı", remaining)})
		}
		rf, ok := prov.(vpos.Refunder)
		if !ok {
			return nil, nil, httpx.Conflict("unsupported", "Bu sağlayıcı iade işlemini desteklemiyor")
		}
		cctx, cancel := context.WithTimeout(ctx, providerTimeout)
		defer cancel()
		res := rf.Refund(cctx, s.env(rt), &vpos.RefundRequest{FollowUp: s.followUp(p), Amount: amt, Points: p.PointsUsed > 0})
		t := txnOf(p, "refund", amt, res, act.By)
		if err := tx.AddTxn(ctx, *t); err != nil {
			return nil, nil, err
		}
		var events []string
		if res.Approved() {
			p.RefundedAmount += amt
			if p.RefundedAmount >= p.CapturedAmount {
				p.Status = StatusRefunded
			} else {
				p.Status = StatusPartiallyRefund
			}
			if err := tx.Save(ctx, p); err != nil {
				return nil, nil, err
			}
			events = []string{"payment.refunded"}
		}
		return events, &OpResult{Payment: p, Transaction: t}, nil
	})
}

func mergeRefs(p *Payment, res *vpos.TxResult) {
	if p.ProviderRefs == nil {
		p.ProviderRefs = map[string]string{}
	}
	for k, v := range res.Refs {
		if v != "" {
			p.ProviderRefs[k] = v
		}
	}
}

// QueryResult sağlayıcıdaki gerçek durum ile kayıtlı durumun karşılaştırmasıdır.
type QueryResult struct {
	Payment *Payment
	Bank    *vpos.SearchResult
}

// Query ödemeyi sağlayıcıda sorgular ("Search"); bekleyen ödemeyi sonuca bağlar.
func (s *Service) Query(ctx context.Context, merchantID, id string) (*QueryResult, error) {
	p, err := s.repo.Get(ctx, merchantID, id)
	if err != nil {
		if dbx.IsNoRows(err) {
			return nil, httpx.NotFound("Ödeme bulunamadı")
		}
		return nil, err
	}
	rt, prov, err := s.provider(ctx, p)
	if err != nil {
		return nil, err
	}
	searcher, ok := prov.(vpos.Searcher)
	if !ok {
		return nil, httpx.Conflict("unsupported", "Bu sağlayıcı sorgulamayı desteklemiyor")
	}
	cctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	sr := searcher.Search(cctx, s.env(rt), &vpos.SearchRequest{FollowUp: s.followUp(p)})
	if p.Status == StatusPending && sr.ErrorKind == "" {
		s.applySearch(ctx, p, rt, sr)
	}
	return &QueryResult{Payment: p, Bank: sr}, nil
}

// applySearch bekleyen bir ödemeyi sağlayıcı sorgu sonucuna göre kesinleştirir.
func (s *Service) applySearch(ctx context.Context, p *Payment, rt *accounts.Runtime, sr *vpos.SearchResult) {
	switch {
	case sr.Found && (sr.State == vpos.SearchApproved || sr.State == vpos.SearchPreauth):
		s.finalizeApproved(ctx, p, rt, &vpos.TxResult{Status: vpos.StatusApproved, AuthCode: sr.AuthCode, RRN: sr.RRN, Message: "sorgu ile doğrulandı"})
	case !sr.Found || sr.State == vpos.SearchDeclined:
		// Bankada kayıt yok / red: yeterince beklendiyse başarısız say.
		if s.now().Sub(p.UpdatedAt) > 3*time.Minute {
			s.fail(ctx, p, "declined", firstNonEmpty(sr.Code, "NOT_FOUND"), firstNonEmpty(sr.Message, "Bankada işlem kaydı bulunamadı"))
		}
	}
}

// Reconcile bekleyen ödemeleri sağlayıcıda sorgulayıp kesinleştirir (arka plan işçisi).
func (s *Service) Reconcile(ctx context.Context) (int, error) {
	list, err := s.repo.Stale(ctx, 2*time.Minute, 50)
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range list {
		p := &list[i]
		rt, prov, err := s.provider(ctx, p)
		if err != nil {
			s.fail(ctx, p, "config", "ACCOUNT_GONE", "Ödemenin sanal POS hesabı erişilemiyor")
			continue
		}
		searcher, ok := prov.(vpos.Searcher)
		if !ok {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, providerTimeout)
		sr := searcher.Search(cctx, s.env(rt), &vpos.SearchRequest{FollowUp: s.followUp(p)})
		cancel()
		if sr.ErrorKind != "" {
			continue
		}
		before := p.Status
		s.applySearch(ctx, p, rt, sr)
		if p.Status != before {
			n++
		}
	}
	// Tahsilatı sağlayıcıda tamamlanan (3D Pay) modellerde müşteri geri dönmese de para çekilmiş olabilir:
	// bu ödemeler zaman aşımına uğratılmaz; 10 dk sonra "pending"e alınıp yukarıdaki sorgu döngüsüyle kesinleştirilir.
	async := asyncProviders()
	if len(async) > 0 {
		stuck, err := s.repo.StaleRequiresAction(ctx, async, 10*time.Minute, 50)
		if err != nil {
			return n, err
		}
		for i := range stuck {
			if ok, err := s.repo.ClaimForResolve(ctx, stuck[i].ID, []string{string(StatusRequiresAction)}); err == nil && ok {
				n++
			}
		}
	}
	s.purgeStalePendingCards(ctx)
	expired, err := s.repo.ExpireRequiresAction(ctx, 30*time.Minute, async)
	if err != nil {
		return n, err
	}
	return n + int(expired), nil
}

// asyncProviders tahsilatı 3D adımında sağlayıcıda tamamlanan sağlayıcı kodları.
func asyncProviders() []string {
	var out []string
	for _, d := range vpos.Definitions() {
		if p, ok := vpos.Lookup(d.Code); ok {
			if a, ok := p.(vpos.AsyncConfirmer); ok && a.ConfirmsAsync() {
				out = append(out, d.Code)
			}
		}
	}
	return out
}

// ---------- Puan sorgulama ----------

type PointsInquiryInput struct {
	Card      CardInput `json:"card"`
	Currency  string    `json:"currency"`
	AccountID string    `json:"accountId"`
	Mode      string    `json:"mode"`
}

type PointsInquiryOutput struct {
	AccountID    string              `json:"accountId"`
	ProviderCode string              `json:"providerCode"`
	OK           bool                `json:"ok"`
	Balances     []vpos.PointBalance `json:"balances"`
	TotalAmount  int64               `json:"totalAmount"`
	Message      string              `json:"message,omitempty"`
}

// PointsInquiry kartın puan bakiyesini sorgular (Bonus / World / Maximum ...).
func (s *Service) PointsInquiry(ctx context.Context, act Actor, in PointsInquiryInput) (*PointsInquiryOutput, error) {
	if act.Mode != "test" && act.Mode != "live" {
		return nil, httpx.Unprocessable(map[string]string{"mode": "test veya live olmalı"})
	}
	num := vpos.DigitsOnly(in.Card.Number)
	if !vpos.Luhn(num) {
		return nil, httpx.Unprocessable(map[string]string{"card.number": "geçersiz kart numarası"})
	}
	if in.Currency == "" {
		in.Currency = "TRY"
	}
	info := s.bins.Resolve(num)
	if info.Type == "" {
		info.Type = "credit"
	}
	if info.Origin == "" {
		info.Origin = "domestic"
	}
	var rt *accounts.Runtime
	if in.AccountID != "" {
		r, err := s.accounts.RuntimeByID(ctx, act.MerchantID, in.AccountID)
		if err != nil {
			return nil, httpx.Unprocessable(map[string]string{"accountId": "hesap bulunamadı"})
		}
		rt = r
	} else {
		d, err := s.router.Route(ctx, act.MerchantID, act.Mode, routingQuery(info, in.Currency))
		if err != nil {
			return nil, err
		}
		for _, c := range d.Candidates {
			if c.Account.Def.Has(vpos.CapPointsInquiry) {
				rt = c.Account
				break
			}
		}
	}
	if rt == nil {
		return nil, httpx.Conflict("no_provider", "Puan sorgulamayı destekleyen uygun bir sanal POS hesabı yok")
	}
	prov, _ := vpos.Lookup(rt.Def.Code)
	pi, ok := prov.(vpos.PointsInquirer)
	if !ok {
		return nil, httpx.Conflict("unsupported", "Bu sağlayıcı puan sorgulamayı desteklemiyor")
	}
	card := vpos.Card{Number: num, ExpMonth: fmt.Sprintf("%02d", atoi(in.Card.ExpMonth)), ExpYear: fmt.Sprintf("%04d", normYear(atoi(in.Card.ExpYear))), CVV: in.Card.CVV, Holder: in.Card.Holder}
	cctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	res := pi.PointsInquiry(cctx, s.env(rt), &vpos.PointsInquiryRequest{OrderID: vpos.NewOrderID(), Card: card, Customer: vpos.Customer{IP: act.IP}, Currency: vpos.Currency(in.Currency), Amount: 100})
	return &PointsInquiryOutput{AccountID: rt.ID(), ProviderCode: rt.Def.Code, OK: res.OK, Balances: res.Balances, TotalAmount: res.TotalAmount, Message: res.Message}, nil
}

func routingQuery(info bins.Info, currency string) routing.Query {
	return routing.Query{Card: info.CardInfo, Currency: currency, Amount: 100, Installment: 1, Capability: vpos.CapPointsInquiry, IgnoreSecure: true}
}

func normYear(y int) int {
	if y > 0 && y < 100 {
		return y + 2000
	}
	return y
}
