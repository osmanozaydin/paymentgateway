// Package cryptox, güvenlik temel taşlarını içerir: AES-GCM sır kutusu, argon2id parola özeti,
// güvenli rastgele üretim, sabit zamanlı karşılaştırma, TOTP.
package cryptox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

// ---------- Sır kutusu (AES-256-GCM, sürümlü anahtar) ----------

// SecretBox üye işyeri kimlik bilgileri gibi sırları şifreli saklar.
// Biçim: "v1.<anahtarID>.<base64url(nonce||ciphertext)>". Anahtar dönüşümü (rotation) için
// eski anahtarlar ring'de kalır; yeni yazımlar her zaman güncel anahtarla yapılır.
type SecretBox struct {
	current int
	keys    map[int]cipher.AEAD
	derive  []byte // parmak izi türetme kökü: ring'deki en küçük kimlikli anahtar (dönüşümde değişmez)
}

// Fingerprint ana anahtardan türetilmiş anahtarla deterministik HMAC-SHA256 (hex) üretir.
// Aynı değeri (ör. kart numarası) şifre çözmeden tanımak için kullanılır; label amaç ayrımı yapar.
func (s *SecretBox) Fingerprint(label, data string) string {
	k := hmac.New(sha256.New, s.derive)
	k.Write([]byte("pgw-fingerprint:" + label))
	m := hmac.New(sha256.New, k.Sum(nil))
	m.Write([]byte(data))
	return hex.EncodeToString(m.Sum(nil))
}

// NewSecretBox anahtarları (32 bayt, hex) ve güncel anahtar ID'sini alır. Örn: keys="1:abcd...,2:ef01..." current=2.
func NewSecretBox(spec string, current int) (*SecretBox, error) {
	sb := &SecretBox{current: current, keys: map[int]cipher.AEAD{}}
	minID := 0
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, hexKey, ok := strings.Cut(part, ":")
		if !ok {
			return nil, fmt.Errorf("master key biçimi 'id:hex' olmalı")
		}
		n, err := strconv.Atoi(id)
		if err != nil {
			return nil, fmt.Errorf("master key id sayı olmalı: %w", err)
		}
		raw, err := hex.DecodeString(hexKey)
		if err != nil || len(raw) != 32 {
			return nil, fmt.Errorf("master key %d: 64 hex karakter (32 bayt) olmalı", n)
		}
		block, err := aes.NewCipher(raw)
		if err != nil {
			return nil, err
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		sb.keys[n] = gcm
		if sb.derive == nil || n < minID {
			sb.derive, minID = raw, n
		}
	}
	if _, ok := sb.keys[current]; !ok {
		return nil, fmt.Errorf("güncel anahtar (%d) ring'de yok", current)
	}
	return sb, nil
}

// Seal düz metni şifreler; aad (ilişkili veri) bağlamı (ör. hesap ID'si) bütünlüğe dahil eder.
func (s *SecretBox) Seal(plain []byte, aad string) (string, error) {
	gcm := s.keys[s.current]
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nonce, nonce, plain, []byte(aad))
	return fmt.Sprintf("v1.%d.%s", s.current, base64.RawURLEncoding.EncodeToString(ct)), nil
}

// Open şifreyi çözer.
func (s *SecretBox) Open(sealed, aad string) ([]byte, error) {
	parts := strings.SplitN(sealed, ".", 3)
	if len(parts) != 3 || parts[0] != "v1" {
		return nil, errors.New("geçersiz şifreli veri biçimi")
	}
	id, err := strconv.Atoi(parts[1])
	if err != nil {
		return nil, errors.New("geçersiz anahtar kimliği")
	}
	gcm, ok := s.keys[id]
	if !ok {
		return nil, fmt.Errorf("anahtar %d bulunamadı", id)
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(raw) < gcm.NonceSize() {
		return nil, errors.New("bozuk şifreli veri")
	}
	nonce, ct := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	return gcm.Open(nil, nonce, ct, []byte(aad))
}

// NeedsRotation verinin güncel anahtarla şifrelenmemiş olup olmadığını söyler.
func (s *SecretBox) NeedsRotation(sealed string) bool {
	return !strings.HasPrefix(sealed, fmt.Sprintf("v1.%d.", s.current))
}

// ---------- Parola (argon2id) ----------

const (
	argonTime    = 2
	argonMemory  = 64 * 1024
	argonThreads = 2
	argonKeyLen  = 32
	argonSaltLen = 16
)

// HashPassword PHC biçiminde argon2id özeti üretir.
func HashPassword(pw string) string {
	salt := make([]byte, argonSaltLen)
	_, _ = rand.Read(salt)
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

// VerifyPassword parolayı sabit zamanlı doğrular.
func VerifyPassword(pw, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m uint32
	var t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// DummyVerify kullanıcı bulunamadığında zamanlama farkını gizlemek için sahte doğrulama yapar.
func DummyVerify(pw string) {
	_ = argon2.IDKey([]byte(pw), make([]byte, argonSaltLen), argonTime, argonMemory, argonThreads, argonKeyLen)
}

// ---------- Rastgele / özet ----------

// RandomBytes kriptografik rastgele bayt.
func RandomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

// RandomToken URL-güvenli rastgele belirteç (n bayt entropi).
func RandomToken(n int) string { return base64.RawURLEncoding.EncodeToString(RandomBytes(n)) }

// RandomHex n bayttan hex dizge.
func RandomHex(n int) string { return hex.EncodeToString(RandomBytes(n)) }

// SHA256Hex özet (API anahtarı, refresh token saklama için).
func SHA256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// HMACSHA256Hex imza.
func HMACSHA256Hex(key, data string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(data))
	return hex.EncodeToString(m.Sum(nil))
}

// Equal sabit zamanlı dizge karşılaştırması.
func Equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// ---------- TOTP (RFC 6238) ----------

// NewTOTPSecret base32 (20 bayt) sır üretir.
func NewTOTPSecret() string {
	return strings.TrimRight(base32.StdEncoding.EncodeToString(RandomBytes(20)), "=")
}

// TOTPCode verilen zaman için 6 haneli kod üretir.
func TOTPCode(secret string, t time.Time) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.ReplaceAll(secret, " ", "")))
	if err != nil {
		return "", err
	}
	counter := uint64(t.Unix() / 30)
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	code := (uint32(sum[off]&0x7f)<<24 | uint32(sum[off+1])<<16 | uint32(sum[off+2])<<8 | uint32(sum[off+3])) % 1_000_000
	return fmt.Sprintf("%06d", code), nil
}

// VerifyTOTP ±1 adım toleransla kodu doğrular ve eşleşen adımı döndürür (tekrar kullanımı engellemek için).
func VerifyTOTP(secret, code string, now time.Time) (step int64, ok bool) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return 0, false
	}
	for _, d := range []int64{-1, 0, 1} {
		t := now.Add(time.Duration(d*30) * time.Second)
		want, err := TOTPCode(secret, t)
		if err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return t.Unix() / 30, true
		}
	}
	return 0, false
}

// TOTPURI authenticator uygulamaları için otpauth:// adresi.
func TOTPURI(issuer, account, secret string) string {
	return fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s&algorithm=SHA1&digits=6&period=30", issuer, account, secret, issuer)
}
