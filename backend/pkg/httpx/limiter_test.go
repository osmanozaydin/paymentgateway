package httpx

import (
	"testing"
	"time"
)

func TestLimiterPeekDoesNotConsume(t *testing.T) {
	l := NewLimiter(1.0/3600, 2) // saatte 2
	for i := 0; i < 5; i++ {
		if !l.Peek("ip") {
			t.Fatalf("Peek token harcamamalı (deneme %d)", i)
		}
	}
	if !l.Allow("ip") || !l.Allow("ip") {
		t.Fatal("ilk iki Allow geçmeli")
	}
	if l.Peek("ip") || l.Allow("ip") {
		t.Fatal("kota bitince Peek ve Allow reddetmeli")
	}
	if !l.Allow("baska-ip") {
		t.Fatal("sınır anahtar başına olmalı")
	}
}

// Saatlik bir sınırda, 10 dakika boşta kalan kova silinip dolu olarak yeniden yaratılmamalı.
func TestLimiterGCDoesNotResetSlowBuckets(t *testing.T) {
	l := NewLimiter(1.0/3600, 2)
	l.Allow("ip")
	l.Allow("ip")
	// 20 dk önce son kullanılmış gibi göster ve GC'yi tetikle.
	l.mu.Lock()
	l.buckets["ip"].last = time.Now().Add(-20 * time.Minute)
	l.lastGC = time.Now().Add(-time.Hour)
	l.mu.Unlock()
	if l.Allow("ip") {
		t.Fatal("20 dakikada saatlik kota yenilenmemeli (GC kovayı sıfırladı)")
	}
	// Kova tamamen dolacak kadar (2 saat) boşta kaldıysa silinmesi doğru.
	l.mu.Lock()
	l.buckets["ip"].last = time.Now().Add(-3 * time.Hour)
	l.lastGC = time.Now().Add(-time.Hour)
	l.mu.Unlock()
	if !l.Allow("ip") {
		t.Fatal("tamamen dolma süresi geçince izin verilmeli")
	}
}
