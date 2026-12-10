package bins

import (
	"context"
	"embed"
	"encoding/csv"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"

	"paymentgateway/internal/api/audit"
	"paymentgateway/internal/api/authn"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

//go:embed seed/tr_bins.csv
var seedCSV []byte

// Module kernel.Module: BIN veritabanı, sorgu ve yönetici içe aktarma.
type Module struct {
	Index *Index
	db    dbx.Querier
	log   *slog.Logger
	audit *audit.Service
	auth  *authn.Authenticator
}

func NewModule(db dbx.Querier, log *slog.Logger, auditSvc *audit.Service) *Module {
	return &Module{Index: NewIndex(), db: db, log: log, audit: auditSvc}
}

func (m *Module) SetAuthenticator(a *authn.Authenticator) { m.auth = a }
func (m *Module) Name() string                            { return "bins" }
func (m *Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationsFS, "migrations")
	return sub
}

// Start: tablo boşsa seed verisini yükler, ardından tüm kayıtları belleğe alır.
func (m *Module) Start(ctx context.Context) error {
	var n int
	if err := m.db.QueryRow(ctx, `select count(*) from bins`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		cnt, err := m.ImportCSV(ctx, strings.NewReader(string(seedCSV)), "seed")
		if err != nil {
			return fmt.Errorf("BIN seed yüklenemedi: %w", err)
		}
		m.log.Info("BIN seed yüklendi", "count", cnt)
	}
	return m.Reload(ctx)
}

// Reload veritabanındaki tüm BIN'leri belleğe alır.
func (m *Module) Reload(ctx context.Context) error {
	list, err := dbx.Many[Entry](ctx, m.db, `select bin, brand, card_type, family, issuer_key, issuer_name, country, source from bins`)
	if err != nil {
		return err
	}
	m.Index.Replace(list)
	m.log.Info("BIN indeksi yüklendi", "count", len(list))
	return nil
}

// Upsert tek kayıt yazar ve indekse ekler (sağlayıcı BIN sorgusundan öğrenilen kayıtlar için).
func (m *Module) Upsert(ctx context.Context, e Entry) error {
	if err := upsertBatch(ctx, m.db, []Entry{e}); err != nil {
		return err
	}
	m.Index.Put(e)
	return nil
}

// ImportCSV başlıklı CSV'yi içe aktarır. Başlıklar (büyük/küçük harf duyarsız): bin, brand, type, category, issuer, country|iso, family, issuer_key.
func (m *Module) ImportCSV(ctx context.Context, r io.Reader, source string) (int, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	header, err := cr.Read()
	if err != nil {
		return 0, fmt.Errorf("başlık okunamadı: %w", err)
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	if _, ok := col["bin"]; !ok {
		return 0, fmt.Errorf("CSV'de 'bin' sütunu yok")
	}
	get := func(rec []string, names ...string) string {
		for _, n := range names {
			if i, ok := col[n]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
		}
		return ""
	}
	var batch []Entry
	total := 0
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := upsertBatch(ctx, m.db, batch); err != nil {
			return err
		}
		total += len(batch)
		batch = batch[:0]
		return nil
	}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return total, err
		}
		bin := digits(get(rec, "bin"))
		if len(bin) < 6 || len(bin) > 8 {
			continue
		}
		issuer := get(rec, "issuer", "issuer_name", "bank")
		key := get(rec, "issuer_key")
		if key == "" {
			key = IssuerKeyFromName(issuer)
		}
		country := strings.ToUpper(get(rec, "country", "iso", "isocode2"))
		if country == "" {
			country = "TR"
		}
		batch = append(batch, Entry{
			BIN: bin, Brand: NormalizeBrand(get(rec, "brand")), CardType: NormalizeType(get(rec, "type", "card_type"), get(rec, "category")),
			Family: strings.ToLower(get(rec, "family")), IssuerKey: key, IssuerName: issuer, Country: country, Source: source,
		})
		if len(batch) >= 400 {
			if err := flush(); err != nil {
				return total, err
			}
		}
	}
	if err := flush(); err != nil {
		return total, err
	}
	return total, nil
}

func upsertBatch(ctx context.Context, db dbx.Querier, list []Entry) error {
	if len(list) == 0 {
		return nil
	}
	var sb strings.Builder
	args := make([]any, 0, len(list)*8)
	sb.WriteString(`insert into bins (bin, brand, card_type, family, issuer_key, issuer_name, country, source) values `)
	for i, e := range list {
		if i > 0 {
			sb.WriteString(",")
		}
		base := i * 8
		fmt.Fprintf(&sb, "($%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d)", base+1, base+2, base+3, base+4, base+5, base+6, base+7, base+8)
		args = append(args, e.BIN, e.Brand, e.CardType, e.Family, e.IssuerKey, e.IssuerName, e.Country, e.Source)
	}
	sb.WriteString(` on conflict (bin) do update set brand = excluded.brand, card_type = excluded.card_type, family = excluded.family,
		issuer_key = excluded.issuer_key, issuer_name = excluded.issuer_name, country = excluded.country, source = excluded.source, updated_at = now()`)
	_, err := db.Exec(ctx, sb.String(), args...)
	return err
}

// Routes:
//
//	GET  /v1/bins/{bin}           BIN sorgusu (kimlik doğrulamalı)
//	POST /v1/admin/bins/import    CSV içe aktarma (admin:bins)
//	GET  /v1/admin/bins/stats     indeks istatistikleri
func (m *Module) Routes(r *httpx.Router) {
	auth := m.auth.Middleware()
	r.GET("/v1/bins/{bin}", func(w http.ResponseWriter, req *http.Request) error {
		bin := digits(req.PathValue("bin"))
		if len(bin) < 6 {
			return httpx.BadRequest("invalid_bin", "En az 6 haneli BIN gerekli")
		}
		httpx.JSON(w, http.StatusOK, m.Index.Resolve(bin))
		return nil
	}, auth, authn.Require(authn.PermPaymentsRead))

	r.POST("/v1/admin/bins/import", func(w http.ResponseWriter, req *http.Request) error {
		p, _ := authn.Must(req)
		req.Body = http.MaxBytesReader(w, req.Body, 64<<20)
		n, err := m.ImportCSV(req.Context(), req.Body, "import")
		if err != nil {
			return httpx.BadRequest("import_failed", err.Error())
		}
		if err := m.Reload(req.Context()); err != nil {
			return httpx.Internal(err)
		}
		m.audit.Record(req.Context(), audit.ByPrincipal(req, p, "", "bins.import", "bins", "", map[string]any{"count": n}))
		httpx.JSON(w, http.StatusOK, map[string]any{"imported": n, "total": m.Index.Len()})
		return nil
	}, auth, authn.Require(authn.PermAdminBins))

	r.GET("/v1/admin/bins/stats", func(w http.ResponseWriter, req *http.Request) error {
		httpx.JSON(w, http.StatusOK, map[string]any{"total": m.Index.Len()})
		return nil
	}, auth, authn.Require(authn.PermAdminBins))
}
