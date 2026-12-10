// Package httpx, ince bir HTTP çerçevesidir: yönlendirici, middleware zinciri, hata modeli ve JSON yardımcıları.
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// Error istemciye dönen yapılandırılmış hatadır.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
	Err     error  `json:"-"` // dahili neden (loglanır, istemciye gitmez)
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Err)
	}
	return e.Code + ": " + e.Message
}
func (e *Error) Unwrap() error { return e.Err }

func NewError(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

func BadRequest(code, msg string) *Error { return NewError(http.StatusBadRequest, code, msg) }
func Unauthorized(msg string) *Error     { return NewError(http.StatusUnauthorized, "unauthorized", msg) }
func Forbidden(msg string) *Error        { return NewError(http.StatusForbidden, "forbidden", msg) }
func NotFound(msg string) *Error         { return NewError(http.StatusNotFound, "not_found", msg) }
func Conflict(code, msg string) *Error   { return NewError(http.StatusConflict, code, msg) }
func TooManyRequests(msg string) *Error {
	return NewError(http.StatusTooManyRequests, "rate_limited", msg)
}
func Unprocessable(details any) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Message: "İstek doğrulanamadı", Details: details}
}

// Internal dahili hata: istemciye ayrıntı verilmez.
func Internal(err error) *Error {
	return &Error{Status: http.StatusInternalServerError, Code: "internal_error", Message: "Beklenmeyen bir hata oluştu", Err: err}
}

// WithErr dahili nedeni ekler.
func (e *Error) WithErr(err error) *Error { c := *e; c.Err = err; return &c }

// AsError herhangi bir hatayı *Error'a çevirir (bilinmeyenler 500 olur).
func AsError(err error) *Error {
	var he *Error
	if errors.As(err, &he) {
		return he
	}
	return Internal(err)
}

// JSON yanıt yazar.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// Decode istek gövdesini JSON olarak okur (boyut sınırlı, bilinmeyen alanlar reddedilir).
func Decode(r *http.Request, dst any) error {
	const max = 1 << 20
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, max))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return BadRequest("invalid_body", "İstek gövdesi boş")
		}
		return BadRequest("invalid_json", "Geçersiz JSON: "+err.Error())
	}
	if dec.More() {
		return BadRequest("invalid_json", "Gövdede birden fazla JSON değeri var")
	}
	return nil
}

// DecodeLenient bilinmeyen alanlara izin verir (webhook/dış giriş için).
func DecodeLenient(r *http.Request, dst any) error {
	if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(dst); err != nil {
		return BadRequest("invalid_json", "Geçersiz JSON: "+err.Error())
	}
	return nil
}
