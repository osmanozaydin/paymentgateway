package payments

import (
	"context"
	"fmt"
	"strings"
	"time"

	"paymentgateway/internal/vpos"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/idgen"
)

// Kart kasası. Tasarım kuralları:
//   - Kart numarası yalnızca şifreli saklanır (AES-256-GCM, sürümlü ana anahtar, AAD = kart kimliği); CVV asla saklanmaz.
//   - Kart her zaman bir üye işyeri + ortam (test/live) + müşteri kimliğine bağlıdır; başka üye işyeri/ortam kullanamaz.
//   - Ödemeyle kaydedilen kart önce "pending" yazılır; ödeme onaylanınca "active" olur, reddedilirse silinir.
//   - Aynı müşteri için aynı kart tekrar kaydedilirse (anahtarlı parmak izi) mevcut kayıt kullanılır.

// Card kasadaki kartın dışa açık görünümüdür (numara içermez).
type Card struct {
	ID          string     `db:"id" json:"id"`
	MerchantID  string     `db:"merchant_id" json:"-"`
	Mode        string     `db:"mode" json:"mode"`
	CustomerRef string     `db:"customer_ref" json:"customerRef"`
	Status      string     `db:"status" json:"status"`
	PanEnc      string     `db:"pan_enc" json:"-"`
	Fingerprint string     `db:"fingerprint" json:"-"`
	BIN         string     `db:"bin" json:"bin"`
	Last4       string     `db:"last4" json:"last4"`
	Brand       string     `db:"brand" json:"brand"`
	CardType    string     `db:"card_type" json:"type"`
	Issuer      string     `db:"issuer" json:"issuer"`
	Origin      string     `db:"origin" json:"origin"`
	ExpMonth    string     `db:"exp_month" json:"expMonth"`
	ExpYear     string     `db:"exp_year" json:"expYear"`
	Holder      string     `db:"holder" json:"holder"`
	PaymentID   *string    `db:"payment_id" json:"-"`
	LastUsedAt  *time.Time `db:"last_used_at" json:"lastUsedAt"`
	CreatedAt   time.Time  `db:"created_at" json:"createdAt"`
	UpdatedAt   time.Time  `db:"updated_at" json:"-"`
}

const cardCols = `id, merchant_id, mode, customer_ref, status, pan_enc, fingerprint, bin, last4, brand, card_type, issuer, origin, exp_month, exp_year, holder,
	payment_id, last_used_at, created_at, updated_at`

func (c *Card) expired(now time.Time) bool {
	y, m := atoi(c.ExpYear), atoi(c.ExpMonth)
	return y < now.Year() || (y == now.Year() && m < int(now.Month()))
}

// SaveCardInput doğrudan kart kaydı (ödemesiz). Kart, sonraki ödemelerde doğrulanır.
type SaveCardInput struct {
	Card        CardInput `json:"card"`
	CustomerRef string    `json:"customerRef"`
	Mode        string    `json:"mode"` // yalnızca panel; API anahtarında anahtarın modu kullanılır
}

func validCustomerRef(ref string) bool {
	ref = strings.TrimSpace(ref)
	return ref != "" && len(ref) <= 64 && !strings.ContainsAny(ref, "\r\n\t")
}

// storeCard kartı şifreleyip yazar. Aynı müşteride aynı kart aktifse onu döndürür.
func (s *Service) storeCard(ctx context.Context, q dbx.Querier, merchantID, mode, customerRef, status string, c CardInput, paymentID *string) (*Card, error) {
	if s.secret == nil {
		return nil, fmt.Errorf("kart kasası şifreleme anahtarı yapılandırılmamış")
	}
	num := vpos.DigitsOnly(c.Number)
	fp := s.secret.Fingerprint("card", merchantID+"|"+mode+"|"+num)
	if status == "active" {
		if ex, err := dbx.One[Card](ctx, q, `select `+cardCols+` from cards where merchant_id=$1 and mode=$2 and customer_ref=$3 and fingerprint=$4 and status='active'`,
			merchantID, mode, customerRef, fp); err == nil {
			_, _ = q.Exec(ctx, `update cards set exp_month=$2, exp_year=$3, holder=case when $4='' then holder else $4 end, updated_at=now() where id=$1`,
				ex.ID, c.ExpMonth, c.ExpYear, c.Holder)
			return ex, nil
		}
	}
	id := idgen.New("card")
	enc, err := s.secret.Seal([]byte(num), "card:"+id)
	if err != nil {
		return nil, err
	}
	info := s.bins.Resolve(num)
	return dbx.One[Card](ctx, q, `insert into cards (id, merchant_id, mode, customer_ref, status, pan_enc, fingerprint, bin, last4, brand, card_type, issuer, origin, exp_month, exp_year, holder, payment_id)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17) returning `+cardCols,
		id, merchantID, mode, customerRef, status, enc, fp, info.BIN, last4(num), info.Brand, info.Type, info.IssuerKey, info.Origin, c.ExpMonth, c.ExpYear, strings.TrimSpace(c.Holder), paymentID)
}

// SaveCard ödemesiz kart kaydı (API / panel).
func (s *Service) SaveCard(ctx context.Context, merchantID, mode string, in SaveCardInput) (*Card, error) {
	v := httpx.NewValidation()
	v.Check(mode == "test" || mode == "live", "mode", "test veya live olmalı")
	v.Check(validCustomerRef(in.CustomerRef), "customerRef", "zorunlu, en fazla 64 karakter")
	num := vpos.DigitsOnly(in.Card.Number)
	v.Check(vpos.Luhn(num), "card.number", "geçersiz kart numarası")
	m, y := atoi(in.Card.ExpMonth), atoi(in.Card.ExpYear)
	if y > 0 && y < 100 {
		y += 2000
	}
	now := s.now()
	v.Check(m >= 1 && m <= 12 && (y > now.Year() || (y == now.Year() && m >= int(now.Month()))), "card.expMonth", "son kullanma tarihi geçersiz veya geçmiş")
	if err := v.Err(); err != nil {
		return nil, err
	}
	in.Card.Number, in.Card.ExpMonth, in.Card.ExpYear, in.Card.CVV = num, fmt.Sprintf("%02d", m), fmt.Sprintf("%04d", y), ""
	return s.storeCard(ctx, s.db, merchantID, mode, strings.TrimSpace(in.CustomerRef), "active", in.Card, nil)
}

// GetCard kartın görünümünü döndürür.
func (s *Service) GetCard(ctx context.Context, merchantID, id string) (*Card, error) {
	c, err := dbx.One[Card](ctx, s.db, `select `+cardCols+` from cards where id=$1 and merchant_id=$2 and status='active'`, id, merchantID)
	if dbx.IsNoRows(err) {
		return nil, httpx.NotFound("Kayıtlı kart bulunamadı")
	}
	return c, err
}

// ListCards müşteriye (verilmişse) göre aktif kartları listeler.
func (s *Service) ListCards(ctx context.Context, merchantID, mode, customerRef string, limit int) ([]Card, error) {
	var w dbx.Where
	w.Add("merchant_id = ?", merchantID)
	w.Add("status = 'active'")
	if mode != "" {
		w.Add("mode = ?", mode)
	}
	if customerRef != "" {
		w.Add("customer_ref = ?", customerRef)
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	lim := w.Next(limit)
	return dbx.Many[Card](ctx, s.db, `select `+cardCols+` from cards where `+w.SQL()+` order by created_at desc limit `+lim, w.Args...)
}

// DeleteCard kartı siler: şifreli numara da kalıcı olarak temizlenir.
func (s *Service) DeleteCard(ctx context.Context, merchantID, id string) error {
	tag, err := s.db.Exec(ctx, `update cards set status='deleted', pan_enc='', updated_at=now() where id=$1 and merchant_id=$2 and status='active'`, id, merchantID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.NotFound("Kayıtlı kart bulunamadı")
	}
	return nil
}

// cardForPayment kayıtlı kartın numarasını çözer (yalnızca ödeme anında, bellekte).
func (s *Service) cardForPayment(ctx context.Context, merchantID, mode, id string) (*Card, string, error) {
	c, err := dbx.One[Card](ctx, s.db, `select `+cardCols+` from cards where id=$1 and merchant_id=$2 and status='active'`, id, merchantID)
	if err != nil {
		if dbx.IsNoRows(err) {
			return nil, "", httpx.Unprocessable(map[string]string{"cardId": "kayıtlı kart bulunamadı"})
		}
		return nil, "", err
	}
	if c.Mode != mode {
		return nil, "", httpx.Unprocessable(map[string]string{"cardId": "kart " + c.Mode + " ortamında kaydedilmiş; " + mode + " ödemede kullanılamaz"})
	}
	if c.expired(s.now()) {
		return nil, "", httpx.Unprocessable(map[string]string{"cardId": "kayıtlı kartın son kullanma tarihi geçmiş"})
	}
	if s.secret == nil {
		return nil, "", fmt.Errorf("kart kasası şifreleme anahtarı yapılandırılmamış")
	}
	pan, err := s.secret.Open(c.PanEnc, "card:"+c.ID)
	if err != nil {
		return nil, "", fmt.Errorf("kayıtlı kart çözülemedi: %w", err)
	}
	return c, string(pan), nil
}

// activatePendingCard ödeme onaylandığında bekleyen kartı etkinleştirir; aynı kart zaten kayıtlıysa onu kullanır.
func (s *Service) activatePendingCard(ctx context.Context, p *Payment) {
	if p.CardID == nil {
		return
	}
	c, err := dbx.One[Card](ctx, s.db, `select `+cardCols+` from cards where id=$1 and status='pending'`, *p.CardID)
	if err != nil {
		return // kayıtlı kartla ödeme (zaten aktif) ya da kayıt yok
	}
	if ex, err := dbx.One[Card](ctx, s.db, `select `+cardCols+` from cards where merchant_id=$1 and mode=$2 and customer_ref=$3 and fingerprint=$4 and status='active'`,
		c.MerchantID, c.Mode, c.CustomerRef, c.Fingerprint); err == nil {
		_, _ = s.db.Exec(ctx, `update cards set exp_month=$2, exp_year=$3, updated_at=now() where id=$1`, ex.ID, c.ExpMonth, c.ExpYear)
		_, _ = s.db.Exec(ctx, `delete from cards where id=$1`, c.ID)
		id := ex.ID
		p.CardID = &id
		return
	}
	if _, err := s.db.Exec(ctx, `update cards set status='active', payment_id=null, last_used_at=now(), updated_at=now() where id=$1 and status='pending'`, c.ID); err != nil {
		s.log.Error("kart etkinleştirilemedi", "card", c.ID, "err", err)
	}
}

// discardPendingCard reddedilen/başarısız ödemenin bekleyen kart kaydını siler.
func (s *Service) discardPendingCard(ctx context.Context, p *Payment) {
	if p.CardID == nil {
		return
	}
	tag, _ := s.db.Exec(ctx, `delete from cards where id=$1 and status='pending'`, *p.CardID)
	if tag.RowsAffected() > 0 {
		p.CardID = nil
	}
}

// purgeStalePendingCards sonuçlanmamış ödemelerden kalan eski bekleyen kartları temizler (mutabakat işçisi).
func (s *Service) purgeStalePendingCards(ctx context.Context) {
	_, err := s.db.Exec(ctx, `delete from cards c where c.status='pending' and c.created_at < now() - interval '1 day'
		and not exists (select 1 from payments p where p.id = c.payment_id and p.status in ('captured','authorized','partially_refunded','refunded'))`)
	if err != nil {
		s.log.Error("bekleyen kartlar temizlenemedi", "err", err)
	}
}

func (s *Service) touchCard(ctx context.Context, id string) {
	_, _ = s.db.Exec(ctx, `update cards set last_used_at=now() where id=$1`, id)
}
