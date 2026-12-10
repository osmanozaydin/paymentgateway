package recurring

import (
	"testing"
	"time"
)

func TestAdvanceKeepsMonthEnd(t *testing.T) {
	jan31 := time.Date(2027, 1, 31, 9, 30, 0, 0, time.UTC)
	cases := []struct {
		unit string
		n    int
		want time.Time
	}{
		{"month", 1, time.Date(2027, 2, 28, 9, 30, 0, 0, time.UTC)},
		{"month", 2, time.Date(2027, 3, 31, 9, 30, 0, 0, time.UTC)}, // kayma yok: çapa tarihinden hesaplanır
		{"month", 13, time.Date(2028, 2, 29, 9, 30, 0, 0, time.UTC)},
		{"year", 1, time.Date(2028, 1, 31, 9, 30, 0, 0, time.UTC)},
		{"week", 2, time.Date(2027, 2, 14, 9, 30, 0, 0, time.UTC)},
		{"day", 1, time.Date(2027, 2, 1, 9, 30, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		if got := advance(jan31, c.unit, c.n); !got.Equal(c.want) {
			t.Errorf("%s×%d: %v, beklenen %v", c.unit, c.n, got, c.want)
		}
	}
	feb29 := time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)
	if got := advance(feb29, "year", 1); !got.Equal(time.Date(2029, 2, 28, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("artık yıl: %v", got)
	}
}
