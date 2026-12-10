// Package idgen, önekli ve zamana göre sıralanabilir kimlikler üretir: "pay_01J8ZK3M4N5P6Q7R8S9T0V1W2X".
// 48 bit milisaniye + 80 bit rastgelelik (ULID düzeni, Crockford base32).
package idgen

import (
	"crypto/rand"
	"strings"
	"time"
)

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// New "prefix_ULID" üretir.
func New(prefix string) string { return prefix + "_" + ULID(time.Now()) }

// ULID 26 karakterlik zaman-sıralı kimlik.
func ULID(t time.Time) string {
	var b [16]byte
	ms := uint64(t.UnixMilli())
	b[0], b[1], b[2], b[3], b[4], b[5] = byte(ms>>40), byte(ms>>32), byte(ms>>24), byte(ms>>16), byte(ms>>8), byte(ms)
	_, _ = rand.Read(b[6:])
	return encode(b)
}

// 128 bit -> 26 karakter base32 (ilk karakter 3 bit).
func encode(b [16]byte) string {
	var out [26]byte
	// bit akışı: 2 bit dolgu + 128 bit = 130 bit = 26 * 5
	var acc uint
	bits := 2
	idx := 0
	acc = 0
	for i := 0; i < 26; i++ {
		for bits < 5 && idx < 16 {
			acc = acc<<8 | uint(b[idx])
			idx++
			bits += 8
		}
		bits -= 5
		out[i] = crockford[(acc>>uint(bits))&31]
	}
	return string(out[:])
}

// Prefix kimliğin önekini verir ("pay_..." -> "pay").
func Prefix(id string) string {
	p, _, _ := strings.Cut(id, "_")
	return p
}
