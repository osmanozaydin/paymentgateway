package dbx

import (
	"context"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// One tek satırı struct'a okur (db etiketleriyle, sütun adı eşleşmesi). Kayıt yoksa pgx.ErrNoRows döner (IsNoRows).
func One[T any](ctx context.Context, q Querier, sql string, args ...any) (*T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	v, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[T])
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// Many tüm satırları struct dilimine okur.
func Many[T any](ctx context.Context, q Querier, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[T])
}

// Where dinamik filtre birleştirir: w.Add("status = ?", "active") -> "status = $1".
type Where struct {
	conds []string
	Args  []any
}

// Add koşulu ekler; sorgu metnindeki her '?' sıradaki $n parametresine çevrilir.
func (w *Where) Add(cond string, vals ...any) {
	for _, v := range vals {
		w.Args = append(w.Args, v)
		cond = strings.Replace(cond, "?", "$"+strconv.Itoa(len(w.Args)), 1)
	}
	w.conds = append(w.conds, cond)
}

// SQL "a and b" biçiminde koşul döner (koşul yoksa "true").
func (w *Where) SQL() string {
	if len(w.conds) == 0 {
		return "true"
	}
	return strings.Join(w.conds, " and ")
}

// Next bir sonraki parametre yer tutucusunu ($n) döndürür ve değeri ekler (limit/offset için).
func (w *Where) Next(v any) string {
	w.Args = append(w.Args, v)
	return "$" + strconv.Itoa(len(w.Args))
}
