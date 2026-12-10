package payments

import (
	"encoding/json"
	"errors"

	"paymentgateway/internal/vpos"
)

// Bazı sağlayıcılar (ör. PayFlex/MPI) provizyonu 3D dönüşünden sonra kart bilgisiyle gönderir.
// Kart bu aralıkta yalnızca ödeme kaydında AES-GCM ile mühürlü (AAD = ödeme kimliği) tutulur:
//   - callback sahiplenilirken aynı UPDATE ile kalıcı kayıttan silinir (tek kullanım),
//   - terk edilen 3D ödemelerde zaman aşımı işlemi de siler,
//   - hiçbir yanıtta, logda veya webhook'ta görünmez.

var errNoSealer = errors.New("kart mühürleme anahtarı yapılandırılmamış")

func (s *Service) sealCard(paymentID string, c vpos.Card) (string, error) {
	if s.secret == nil {
		return "", errNoSealer
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return s.secret.Seal(raw, "3dscard:"+paymentID)
}

func (s *Service) openCard(paymentID, sealed string) (vpos.Card, error) {
	var c vpos.Card
	if s.secret == nil {
		return c, errNoSealer
	}
	raw, err := s.secret.Open(sealed, "3dscard:"+paymentID)
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(raw, &c)
}
