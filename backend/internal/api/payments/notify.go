package payments

import (
	"context"
	"net/http"

	"paymentgateway/internal/vpos"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
)

// HandleNotify sağlayıcının sunucudan sunucuya bildirimini işler (ör. PayTR "Bildirim URL").
// İmza, ödemenin bağlı olduğu hesabın kimlik bilgileriyle doğrulanır; geçerliyse sağlayıcının beklediği yanıt döner.
// Bildirim yalnızca sonucu henüz kesinleşmemiş (3D bekleyen / pending / zaman aşımına uğramış) ödemeleri sonuca bağlar.
func (s *Service) HandleNotify(ctx context.Context, providerCode string, form map[string]string) (string, error) {
	prov, ok := vpos.Lookup(providerCode)
	if !ok {
		return "", httpx.NotFound("Sağlayıcı bulunamadı")
	}
	n, ok := prov.(vpos.Notifier)
	if !ok {
		return "", httpx.NotFound("Bu sağlayıcı bildirim desteklemiyor")
	}
	orderID := n.NotifyOrderID(form)
	if orderID == "" {
		return "", httpx.BadRequest("invalid_notify", "Sipariş numarası yok")
	}
	p, err := s.repo.ByProviderOrder(ctx, providerCode, orderID)
	if err != nil {
		if dbx.IsNoRows(err) {
			return "", httpx.NotFound("Ödeme bulunamadı")
		}
		return "", err
	}
	rt, _, err := s.provider(ctx, p)
	if err != nil {
		return "", err
	}
	res, valid := n.VerifyNotify(s.env(rt), form)
	if !valid || res == nil {
		s.log.Warn("geçersiz sağlayıcı bildirimi", "provider", providerCode, "payment", p.ID)
		return "", httpx.NewError(http.StatusBadRequest, "invalid_signature", "Bildirim imzası geçersiz")
	}
	claimed, err := s.repo.ClaimForResolve(ctx, p.ID, []string{string(StatusRequiresAction), string(StatusPending), string(StatusFailed)})
	if err != nil {
		return "", err
	}
	if !claimed {
		return n.NotifyReply(), nil // zaten kesinleşmiş: tekrar gelen bildirim
	}
	if p, err = s.repo.GetAny(ctx, p.ID); err != nil {
		return "", err
	}
	delete(p.State, "cardSealed")
	if res.Approved {
		if res.Amount > 0 && res.Amount < p.Amount {
			// Tahsil edilen tutar sipariş tutarından düşük: otomatik onaylama, incelemeye bırak.
			p.ErrorKind, p.ErrorCode, p.ErrorMessage = "unknown_outcome", "AMOUNT_MISMATCH", "Sağlayıcının bildirdiği tutar ödeme tutarından farklı; manuel inceleme gerekli"
			_ = s.repo.Save(ctx, p)
			return n.NotifyReply(), nil
		}
		s.finalizeApproved(ctx, p, rt, &vpos.TxResult{Status: vpos.StatusApproved, Code: res.Code, Message: "sağlayıcı bildirimi ile doğrulandı", Raw: res.Raw})
	} else {
		s.fail(ctx, p, string(vpos.ErrDeclined), res.Code, firstNonEmpty(res.Message, "Ödeme sağlayıcıda başarısız oldu"))
	}
	return n.NotifyReply(), nil
}
