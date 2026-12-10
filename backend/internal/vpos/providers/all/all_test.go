package all_test

import (
	"testing"

	"paymentgateway/internal/vpos"
	_ "paymentgateway/internal/vpos/providers/all"
)

// Her sağlayıcının bildirdiği yetenekler, uyguladığı arayüzlerle tutarlı olmalıdır.
func TestRegistryConsistency(t *testing.T) {
	if len(vpos.Definitions()) == 0 {
		t.Fatal("hiç sağlayıcı kayıtlı değil")
	}
	for _, err := range vpos.ValidateRegistry() {
		t.Error(err)
	}
}

func TestDefinitionsHaveUniqueCodesAndCredentialFields(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range vpos.Definitions() {
		if seen[d.Code] {
			t.Errorf("tekrarlanan kod: %s", d.Code)
		}
		seen[d.Code] = true
		keys := map[string]bool{}
		for _, f := range d.CredentialFields {
			if f.Key == "" || f.Label == "" {
				t.Errorf("%s: anahtar/etiket boş alan var", d.Code)
			}
			if keys[f.Key] {
				t.Errorf("%s: tekrarlanan alan %s", d.Code, f.Key)
			}
			keys[f.Key] = true
		}
	}
}
