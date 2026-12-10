package oidc

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"sync"
	"time"

	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/idgen"
)

// JWK ES256 açık anahtar gösterimi (RFC 7517).
type JWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

type signingKey struct {
	kid  string
	priv *ecdsa.PrivateKey
	jwk  JWK
}

// Keys imzalama anahtarı yöneticisidir: aktif anahtar imzalar, tüm (emekli olmayan) açık anahtarlar JWKS'te yayınlanır.
type Keys struct {
	db     dbx.Querier
	secret *cryptox.SecretBox

	mu     sync.RWMutex
	active *signingKey
	public map[string]*ecdsa.PublicKey
	jwks   []JWK
}

func NewKeys(db dbx.Querier, secret *cryptox.SecretBox) *Keys {
	return &Keys{db: db, secret: secret, public: map[string]*ecdsa.PublicKey{}}
}

type keyRow struct {
	Kid        string          `db:"kid"`
	PrivateEnc string          `db:"private_enc"`
	PublicJWK  json.RawMessage `db:"public_jwk"`
	CreatedAt  time.Time       `db:"created_at"`
}

// Load anahtarları veritabanından yükler; hiç yoksa yeni bir ES256 anahtarı üretir.
func (k *Keys) Load(ctx context.Context) error {
	rows, err := dbx.Many[keyRow](ctx, k.db, `select kid, private_enc, public_jwk, created_at from oidc_keys where retired_at is null order by created_at desc`)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		if err := k.generate(ctx); err != nil {
			return err
		}
		return k.Load(ctx)
	}
	pub := map[string]*ecdsa.PublicKey{}
	var jwks []JWK
	var active *signingKey
	for i, r := range rows {
		pem, err := k.secret.Open(r.PrivateEnc, "oidc-key:"+r.Kid)
		if err != nil {
			return fmt.Errorf("imzalama anahtarı %s çözülemedi: %w", r.Kid, err)
		}
		priv, err := parseECPrivate(pem)
		if err != nil {
			return err
		}
		var jwk JWK
		if err := json.Unmarshal(r.PublicJWK, &jwk); err != nil {
			return err
		}
		pub[r.Kid] = &priv.PublicKey
		jwks = append(jwks, jwk)
		if i == 0 { // en yeni aktif anahtar imzalar
			active = &signingKey{kid: r.Kid, priv: priv, jwk: jwk}
		}
	}
	k.mu.Lock()
	k.active, k.public, k.jwks = active, pub, jwks
	k.mu.Unlock()
	return nil
}

func (k *Keys) generate(ctx context.Context) error {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return err
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	kid := idgen.ULID(time.Now())
	enc, err := k.secret.Seal(pemBytes, "oidc-key:"+kid)
	if err != nil {
		return err
	}
	jwk := JWK{Kty: "EC", Crv: "P-256", Kid: kid, Use: "sig", Alg: "ES256",
		X: base64.RawURLEncoding.EncodeToString(padTo32(priv.PublicKey.X.Bytes())), Y: base64.RawURLEncoding.EncodeToString(padTo32(priv.PublicKey.Y.Bytes()))}
	jb, _ := json.Marshal(jwk)
	_, err = k.db.Exec(ctx, `insert into oidc_keys (kid, private_enc, public_jwk) values ($1,$2,$3::jsonb)`, kid, enc, string(jb))
	return err
}

// Rotate yeni bir imzalama anahtarı üretir; eskisi JWKS'te kalır (mevcut tokenlar doğrulanabilsin).
func (k *Keys) Rotate(ctx context.Context) error {
	if err := k.generate(ctx); err != nil {
		return err
	}
	return k.Load(ctx)
}

func padTo32(b []byte) []byte {
	if len(b) >= 32 {
		return b
	}
	out := make([]byte, 32)
	copy(out[32-len(b):], b)
	return out
}

func parseECPrivate(pemBytes []byte) (*ecdsa.PrivateKey, error) {
	blk, _ := pem.Decode(pemBytes)
	if blk == nil {
		return nil, fmt.Errorf("geçersiz PEM")
	}
	key, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		return nil, err
	}
	ec, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("EC anahtarı bekleniyordu")
	}
	return ec, nil
}

// Active imzalama anahtarını verir.
func (k *Keys) Active() (kid string, key *ecdsa.PrivateKey) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.active.kid, k.active.priv
}

// Public kid'e göre açık anahtarı verir.
func (k *Keys) Public(kid string) (*ecdsa.PublicKey, bool) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	p, ok := k.public[kid]
	return p, ok
}

// JWKS yayınlanacak anahtar kümesi.
func (k *Keys) JWKS() []JWK {
	k.mu.RLock()
	defer k.mu.RUnlock()
	return append([]JWK{}, k.jwks...)
}
