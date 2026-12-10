package idgen

import (
	"sort"
	"strings"
	"testing"
	"time"
)

func TestNewFormatAndUniqueness(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 5000; i++ {
		id := New("pay")
		if !strings.HasPrefix(id, "pay_") || len(id) != len("pay_")+26 {
			t.Fatalf("beklenmeyen biçim: %q", id)
		}
		if seen[id] {
			t.Fatalf("çakışma: %s", id)
		}
		seen[id] = true
		if Prefix(id) != "pay" {
			t.Fatalf("önek hatalı")
		}
	}
}

func TestULIDsSortByTime(t *testing.T) {
	base := time.Now()
	var ids []string
	for i := 0; i < 50; i++ {
		ids = append(ids, ULID(base.Add(time.Duration(i)*time.Millisecond)))
	}
	sorted := append([]string{}, ids...)
	sort.Strings(sorted)
	for i := range ids {
		if ids[i] != sorted[i] {
			t.Fatalf("zaman sırası korunmadı: %v", ids)
		}
	}
}
