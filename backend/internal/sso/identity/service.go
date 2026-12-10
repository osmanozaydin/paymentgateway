package identity

import (
	"context"
	"fmt"
	"log/slog"
	"net/mail"
	"slices"
	"strings"
	"time"

	"paymentgateway/pkg/cryptox"
	"paymentgateway/pkg/dbx"
	"paymentgateway/pkg/httpx"
	"paymentgateway/pkg/idgen"
)

const (
	MaxFailedAttempts = 5
	LockDuration      = 15 * time.Minute
	SessionTTL        = 12 * time.Hour
	sessionIdle       = 8 * time.Hour
)

// Mailer e-posta gönderici arayüzü (mailer paketi uygular). nil ise bağlantılar loglanır.
type Mailer interface {
	Send(ctx context.Context, to, subject, textBody string) error
	Configured() bool
}

// Service kimlik iş kuralları.
type Service struct {
	db      *dbx.DB
	repo    *Repo
	secret  *cryptox.SecretBox
	mail    Mailer
	log     *slog.Logger
	baseURL string // https://sso.paymentgateway.com.tr
	issuer  string // TOTP başlığı
	// LogMailBodies SMTP yapılandırılmamışken e-posta gövdelerini (bağlantılar dahil) loglar. Üretimde asla açılmamalı.
	LogMailBodies bool
}

func NewService(db *dbx.DB, secret *cryptox.SecretBox, mail Mailer, log *slog.Logger, baseURL string) *Service {
	return &Service{db: db, repo: NewRepo(db), secret: secret, mail: mail, log: log, baseURL: strings.TrimRight(baseURL, "/"), issuer: "PaymentGateway"}
}

func (s *Service) Repo() *Repo { return s.repo }

// ---------- Parola politikası ----------

var commonPasswords = map[string]bool{"password": true, "12345678": true, "123456789": true, "1234567890": true, "qwertyuiop": true, "password1": true, "iloveyou": true,
	"admin123": true, "welcome1": true, "letmein123": true, "sifre1234": true, "parola123": true, "12341234": true, "11111111": true, "qwerty123": true, "passw0rd": true}

// ValidatePassword parola politikasını denetler; hata mesajı kullanıcıya gösterilir.
func ValidatePassword(pw, email string) error {
	if len(pw) < 10 {
		return fmt.Errorf("parola en az 10 karakter olmalı")
	}
	if len(pw) > 128 {
		return fmt.Errorf("parola en fazla 128 karakter olabilir")
	}
	lower := strings.ToLower(pw)
	if commonPasswords[lower] {
		return fmt.Errorf("bu parola çok yaygın; daha güçlü bir parola seçin")
	}
	if local, _, ok := strings.Cut(strings.ToLower(email), "@"); ok && len(local) >= 4 && strings.Contains(lower, local) {
		return fmt.Errorf("parola e-posta adresinizi içermemeli")
	}
	var hasLetter, hasDigit, hasOther bool
	for _, r := range pw {
		switch {
		case r >= '0' && r <= '9':
			hasDigit = true
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r > 127:
			hasLetter = true
		default:
			hasOther = true
		}
	}
	classes := 0
	for _, b := range []bool{hasLetter, hasDigit, hasOther} {
		if b {
			classes++
		}
	}
	if classes < 2 && len(pw) < 16 {
		return fmt.Errorf("parola harf, rakam ve/veya sembol içermeli (ya da en az 16 karakter olmalı)")
	}
	return nil
}

func normEmail(e string) (string, error) {
	e = strings.TrimSpace(e)
	a, err := mail.ParseAddress(e)
	if err != nil || a.Address != e || len(e) > 254 {
		return "", fmt.Errorf("geçersiz e-posta adresi")
	}
	return e, nil
}

// ---------- Kayıt ----------

type RegisterInput struct {
	Email    string
	Password string
	Name     string
	Company  string
}

// Register yeni üye işyeri kaydı: kullanıcı + kiracı + owner üyeliği (tek transaction).
func (s *Service) Register(ctx context.Context, in RegisterInput) (*User, *Tenant, error) {
	v := httpx.NewValidation()
	email, err := normEmail(in.Email)
	if err != nil {
		v.Add("email", err.Error())
	}
	in.Name, in.Company = strings.TrimSpace(in.Name), strings.TrimSpace(in.Company)
	v.Check(len(in.Name) >= 2 && len(in.Name) <= 100, "name", "2-100 karakter olmalı")
	v.Check(len(in.Company) >= 2 && len(in.Company) <= 150, "company", "2-150 karakter olmalı")
	if err == nil {
		if perr := ValidatePassword(in.Password, email); perr != nil {
			v.Add("password", perr.Error())
		}
	}
	if err := v.Err(); err != nil {
		return nil, nil, err
	}
	u := &User{ID: idgen.New("usr"), Email: email, Name: in.Name, PasswordHash: cryptox.HashPassword(in.Password), Status: "active", PlatformRoles: []string{}}
	t := &Tenant{ID: idgen.New("ten"), Name: in.Company, Status: "active"}
	err = s.db.InTx(ctx, func(tx pgxTx) error {
		r := NewRepo(tx)
		if err := r.InsertUser(ctx, u); err != nil {
			return err
		}
		if err := r.InsertTenant(ctx, t); err != nil {
			return err
		}
		return r.UpsertMembership(ctx, u.ID, t.ID, "owner")
	})
	if err != nil {
		if _, dup := dbx.IsUniqueViolation(err); dup {
			return nil, nil, httpx.Unprocessable(map[string]string{"email": "bu e-posta adresi zaten kayıtlı"})
		}
		return nil, nil, err
	}
	s.event(ctx, u.ID, "register", "", "", nil)
	return u, t, nil
}

// ---------- Kimlik doğrulama ----------

// ErrInvalidCredentials hatalı e-posta/parola (hangisinin hatalı olduğu belli edilmez).
var ErrInvalidCredentials = httpx.Unauthorized("E-posta veya parola hatalı")

// Authenticate parolayı doğrular; kilitleme ve zamanlama saldırısı korumaları içerir.
func (s *Service) Authenticate(ctx context.Context, email, password, ip, ua string) (*User, error) {
	u, err := s.repo.UserByEmail(ctx, strings.TrimSpace(email))
	if err != nil {
		if dbx.IsNoRows(err) {
			cryptox.DummyVerify(password) // zamanlama farkını gizle
			s.event(ctx, "", "login_failed", ip, ua, map[string]any{"reason": "unknown_user"})
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if u.LockedUntil != nil && time.Now().Before(*u.LockedUntil) {
		s.event(ctx, u.ID, "login_blocked", ip, ua, nil)
		return nil, httpx.NewError(429, "account_locked", "Çok fazla hatalı deneme. Hesap geçici olarak kilitlendi; lütfen daha sonra tekrar deneyin.")
	}
	if !cryptox.VerifyPassword(password, u.PasswordHash) {
		fails, err := s.repo.RegisterFailure(ctx, u.ID, MaxFailedAttempts, LockDuration)
		s.event(ctx, u.ID, "login_failed", ip, ua, map[string]any{"attempts": fails})
		if err != nil {
			s.log.Error("başarısız deneme kaydedilemedi", "err", err)
		}
		return nil, ErrInvalidCredentials
	}
	if u.Status != "active" {
		return nil, httpx.Forbidden("Hesabınız devre dışı bırakılmış")
	}
	if err := s.repo.RegisterSuccess(ctx, u.ID); err != nil {
		return nil, err
	}
	s.event(ctx, u.ID, "login_ok", ip, ua, nil)
	return u, nil
}

// ---------- Oturumlar ----------

// CreateSession oturum açar; ham çerez değeri döner (yalnızca özeti saklanır).
func (s *Service) CreateSession(ctx context.Context, u *User, ip, ua string, mfaVerified bool) (string, error) {
	raw := cryptox.RandomToken(32)
	sess := Session{IDHash: cryptox.SHA256Hex(raw), UserID: u.ID, MFAVerified: mfaVerified, IP: ip, UserAgent: truncate(ua, 300), ExpiresAt: time.Now().Add(SessionTTL)}
	// Tek kiracısı olan kullanıcı için aktif kiracıyı otomatik seç.
	ms, err := s.repo.MembershipsOf(ctx, u.ID)
	if err != nil {
		return "", err
	}
	if len(ms) == 1 {
		sess.ActiveTenantID = &ms[0].TenantID
	}
	if err := s.repo.InsertSession(ctx, sess); err != nil {
		return "", err
	}
	return raw, nil
}

// SessionUser çerez değerinden oturum + kullanıcıyı çözer; süresi dolmuş/iptal edilmiş oturum nil döner.
func (s *Service) SessionUser(ctx context.Context, raw string) (*Session, *User, error) {
	if raw == "" {
		return nil, nil, nil
	}
	sess, err := s.repo.SessionByHash(ctx, cryptox.SHA256Hex(raw))
	if err != nil {
		if dbx.IsNoRows(err) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	now := time.Now()
	if sess.RevokedAt != nil || now.After(sess.ExpiresAt) || now.Sub(sess.LastSeenAt) > sessionIdle {
		return nil, nil, nil
	}
	u, err := s.repo.UserByID(ctx, sess.UserID)
	if err != nil || u.Status != "active" {
		return nil, nil, nil
	}
	if now.Sub(sess.LastSeenAt) > time.Minute {
		_ = s.repo.TouchSession(ctx, sess.IDHash)
	}
	return sess, u, nil
}

func (s *Service) RevokeSession(ctx context.Context, raw string) {
	if raw != "" {
		_ = s.repo.RevokeSession(ctx, cryptox.SHA256Hex(raw))
	}
}

func (s *Service) SetActiveTenant(ctx context.Context, sess *Session, tenantID string) error {
	ms, err := s.repo.MembershipsOf(ctx, sess.UserID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(ms, func(m Membership) bool { return m.TenantID == tenantID }) {
		return httpx.Forbidden("Bu hesaba üye değilsiniz")
	}
	return s.repo.SetSessionTenant(ctx, sess.IDHash, tenantID)
}

func (s *Service) MarkMFAVerified(ctx context.Context, sess *Session) error {
	return s.repo.SetSessionMFA(ctx, sess.IDHash)
}

// ---------- MFA (TOTP) ----------

// BeginMFAEnroll yeni bir TOTP sırrı üretir (henüz etkin değil) ve otpauth adresini döndürür.
func (s *Service) BeginMFAEnroll(ctx context.Context, u *User) (secret, uri string, err error) {
	// Bekleyen bir kurulum varsa aynı sır kullanılır (sayfa yenilense de QR geçerli kalır).
	if fresh, ferr := s.repo.UserByID(ctx, u.ID); ferr == nil && fresh.TOTPPendingEnc != "" {
		if plain, oerr := s.secret.Open(fresh.TOTPPendingEnc, u.ID+":pending"); oerr == nil {
			return string(plain), cryptox.TOTPURI(s.issuer, u.Email, string(plain)), nil
		}
	}
	secret = cryptox.NewTOTPSecret()
	enc, err := s.secret.Seal([]byte(secret), u.ID+":pending")
	if err != nil {
		return "", "", err
	}
	if err := s.repo.SetTOTPPending(ctx, u.ID, enc); err != nil {
		return "", "", err
	}
	return secret, cryptox.TOTPURI(s.issuer, u.Email, secret), nil
}

// ConfirmMFAEnroll kodu doğrular, MFA'yı etkinleştirir ve tek seferlik yedek kodları döndürür.
func (s *Service) ConfirmMFAEnroll(ctx context.Context, u *User, code string) ([]string, error) {
	fresh, err := s.repo.UserByID(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if fresh.TOTPPendingEnc == "" {
		return nil, httpx.BadRequest("no_enrollment", "Önce MFA kurulumunu başlatın")
	}
	plain, err := s.secret.Open(fresh.TOTPPendingEnc, u.ID+":pending")
	if err != nil {
		return nil, err
	}
	step, ok := cryptox.VerifyTOTP(string(plain), code, time.Now())
	if !ok {
		return nil, httpx.Unprocessable(map[string]string{"code": "kod hatalı veya süresi dolmuş"})
	}
	enc, err := s.secret.Seal(plain, u.ID)
	if err != nil {
		return nil, err
	}
	codes := make([]string, 10)
	hashes := make([]string, 10)
	for i := range codes {
		codes[i] = cryptox.RandomHex(5)
		hashes[i] = cryptox.SHA256Hex(codes[i])
	}
	if err := s.repo.EnableTOTP(ctx, u.ID, enc, hashes, step); err != nil {
		return nil, err
	}
	s.event(ctx, u.ID, "mfa_enabled", "", "", nil)
	return codes, nil
}

// VerifyMFA TOTP kodunu ya da bir yedek kodu doğrular. Aynı TOTP adımı tekrar kullanılamaz.
func (s *Service) VerifyMFA(ctx context.Context, u *User, code string) bool {
	fresh, err := s.repo.UserByID(ctx, u.ID)
	if err != nil || !fresh.TOTPEnabled {
		return false
	}
	code = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), " ", ""))
	if len(code) == 6 {
		plain, err := s.secret.Open(fresh.TOTPSecretEnc, u.ID)
		if err != nil {
			return false
		}
		step, ok := cryptox.VerifyTOTP(string(plain), code, time.Now())
		if !ok || step <= fresh.TOTPLastStep {
			return false
		}
		return s.repo.AdvanceTOTPStep(ctx, u.ID, step) == nil
	}
	// yedek kod (10 hex karakter)
	h := cryptox.SHA256Hex(code)
	if !slices.Contains(fresh.BackupCodes, h) {
		return false
	}
	return s.repo.ConsumeBackupCode(ctx, u.ID, h) == nil
}

// DisableMFA parolayı doğrulayarak MFA'yı kapatır.
func (s *Service) DisableMFA(ctx context.Context, u *User, password string) error {
	if !cryptox.VerifyPassword(password, u.PasswordHash) {
		return httpx.Unprocessable(map[string]string{"password": "parola hatalı"})
	}
	if err := s.repo.DisableTOTP(ctx, u.ID); err != nil {
		return err
	}
	s.event(ctx, u.ID, "mfa_disabled", "", "", nil)
	return nil
}

// ---------- Parola değiştirme / sıfırlama ----------

func (s *Service) ChangePassword(ctx context.Context, u *User, current, next string) error {
	if !cryptox.VerifyPassword(current, u.PasswordHash) {
		return httpx.Unprocessable(map[string]string{"current": "mevcut parola hatalı"})
	}
	if err := ValidatePassword(next, u.Email); err != nil {
		return httpx.Unprocessable(map[string]string{"password": err.Error()})
	}
	if err := s.repo.SetPassword(ctx, u.ID, cryptox.HashPassword(next), false); err != nil {
		return err
	}
	_ = s.repo.RevokeUserSessions(ctx, u.ID, "") // tüm oturumları kapat
	s.event(ctx, u.ID, "password_changed", "", "", nil)
	return nil
}

// RequestPasswordReset e-posta kayıtlıysa sıfırlama bağlantısı gönderir; kayıtlı olup olmadığını belli etmez.
func (s *Service) RequestPasswordReset(ctx context.Context, email, ip string) error {
	u, err := s.repo.UserByEmail(ctx, strings.TrimSpace(email))
	if err != nil {
		if dbx.IsNoRows(err) {
			return nil
		}
		return err
	}
	if u.Status != "active" {
		return nil
	}
	raw := cryptox.RandomToken(32)
	if err := s.repo.InsertReset(ctx, cryptox.SHA256Hex(raw), u.ID, time.Now().Add(time.Hour)); err != nil {
		return err
	}
	link := s.baseURL + "/reset?token=" + raw
	s.event(ctx, u.ID, "reset_requested", ip, "", nil)
	return s.send(ctx, u.Email, "Parola sıfırlama", "Merhaba "+u.Name+",\n\nParolanızı sıfırlamak için bağlantı (1 saat geçerli):\n"+link+"\n\nBu isteği siz yapmadıysanız bu e-postayı yok sayabilirsiniz.")
}

func (s *Service) ResetPassword(ctx context.Context, token, next string) error {
	hash := cryptox.SHA256Hex(token)
	uid, err := s.repo.ConsumeReset(ctx, hash)
	if err != nil {
		if dbx.IsNoRows(err) {
			return httpx.BadRequest("invalid_token", "Bağlantı geçersiz veya süresi dolmuş")
		}
		return err
	}
	u, err := s.repo.UserByID(ctx, uid)
	if err != nil {
		return err
	}
	if err := ValidatePassword(next, u.Email); err != nil {
		// belirteç tüketildi; yeniden istenmeli — kullanıcıya net mesaj
		return httpx.Unprocessable(map[string]string{"password": err.Error()})
	}
	if err := s.repo.SetPassword(ctx, uid, cryptox.HashPassword(next), false); err != nil {
		return err
	}
	_ = s.repo.UnlockUser(ctx, uid)
	_ = s.repo.RevokeUserSessions(ctx, uid, "")
	s.event(ctx, uid, "password_reset", "", "", nil)
	return nil
}

// ---------- E-posta doğrulama ----------

const (
	EmailVerificationTTL = 24 * time.Hour
	// EmailVerificationResendGap aynı kullanıcıya iki doğrulama e-postası arasındaki en kısa süre.
	EmailVerificationResendGap = time.Minute
)

// SendEmailVerification kullanıcıya tek kullanımlık doğrulama bağlantısı gönderir.
// Son gönderimden bu yana EmailVerificationResendGap geçmediyse 429 döner.
func (s *Service) SendEmailVerification(ctx context.Context, u *User, ip string) error {
	if u.EmailVerified {
		return nil
	}
	last, err := s.repo.LastEmailVerificationAt(ctx, u.ID)
	if err != nil {
		return err
	}
	if time.Since(last) < EmailVerificationResendGap {
		return httpx.TooManyRequests("Doğrulama e-postası az önce gönderildi. Lütfen bir dakika bekleyip tekrar deneyin.")
	}
	raw := cryptox.RandomToken(32)
	if err := s.repo.InsertEmailVerification(ctx, cryptox.SHA256Hex(raw), u.ID, time.Now().Add(EmailVerificationTTL)); err != nil {
		return err
	}
	link := s.baseURL + "/verify-email?token=" + raw
	s.event(ctx, u.ID, "verification_sent", ip, "", nil)
	return s.send(ctx, u.Email, "E-posta adresinizi doğrulayın",
		"Merhaba "+u.Name+",\n\nPaymentGateway hesabınızı etkinleştirmek için e-posta adresinizi doğrulayın (24 saat geçerli):\n"+link+
			"\n\nBu hesabı siz oluşturmadıysanız bu e-postayı yok sayabilirsiniz.")
}

// VerifyEmail doğrulama bağlantısındaki belirteci tüketir ve e-postayı doğrulanmış işaretler.
func (s *Service) VerifyEmail(ctx context.Context, token, ip string) (*User, error) {
	if token == "" {
		return nil, httpx.BadRequest("invalid_token", "Bağlantı geçersiz veya süresi dolmuş")
	}
	uid, err := s.repo.ConsumeEmailVerification(ctx, cryptox.SHA256Hex(token))
	if err != nil {
		if dbx.IsNoRows(err) {
			return nil, httpx.BadRequest("invalid_token", "Bağlantı geçersiz, süresi dolmuş ya da daha önce kullanılmış")
		}
		return nil, err
	}
	s.event(ctx, uid, "email_verified", ip, "", nil)
	return s.repo.UserByID(ctx, uid)
}

func (s *Service) send(ctx context.Context, to, subject, body string) error {
	if s.mail == nil || !s.mail.Configured() {
		if s.LogMailBodies {
			// Yalnızca geliştirme ortamı: SMTP yokken bağlantılar test edilebilsin diye gövde loglanır.
			s.log.Warn("e-posta servisi yapılandırılmamış; mesaj loglandı (geliştirme)", "to", to, "subject", subject, "body", body)
			return nil
		}
		s.log.Warn("e-posta servisi yapılandırılmamış; mesaj gönderilmedi", "to", to, "subject", subject)
		return nil
	}
	return s.mail.Send(ctx, to, subject, body)
}

// MailConfigured e-posta gönderimi mümkün mü (arayüzde bilgi vermek için).
func (s *Service) MailConfigured() bool { return s.mail != nil && s.mail.Configured() }

// ---------- Ekip / davetler ----------

// Invite kiracıya e-posta ile davet oluşturur; bağlantı döner (e-posta yapılandırılmışsa ayrıca gönderilir).
func (s *Service) Invite(ctx context.Context, tenantID, invitedBy, email, role string) (string, error) {
	e, err := normEmail(email)
	if err != nil {
		return "", httpx.Unprocessable(map[string]string{"email": err.Error()})
	}
	if !slices.Contains(InviteRoles, role) {
		return "", httpx.Unprocessable(map[string]string{"role": "admin, developer, finance veya viewer olmalı"})
	}
	t, err := s.repo.TenantByID(ctx, tenantID)
	if err != nil {
		return "", httpx.NotFound("Hesap bulunamadı")
	}
	raw := cryptox.RandomToken(32)
	if err := s.repo.InsertInvitation(ctx, Invitation{TokenHash: cryptox.SHA256Hex(raw), TenantID: tenantID, Email: e, Role: role, InvitedBy: invitedBy, ExpiresAt: time.Now().Add(7 * 24 * time.Hour)}); err != nil {
		return "", err
	}
	link := s.baseURL + "/invite?token=" + raw
	_ = s.send(ctx, e, t.Name+" hesabına davet edildiniz", t.Name+" hesabına '"+role+"' rolüyle davet edildiniz.\n\nKabul etmek için (7 gün geçerli):\n"+link)
	return link, nil
}

func (s *Service) InvitationByToken(ctx context.Context, token string) (*Invitation, *Tenant, error) {
	inv, err := s.repo.InvitationByHash(ctx, cryptox.SHA256Hex(token))
	if err != nil || inv.AcceptedAt != nil || time.Now().After(inv.ExpiresAt) {
		return nil, nil, httpx.BadRequest("invalid_invitation", "Davet geçersiz veya süresi dolmuş")
	}
	t, err := s.repo.TenantByID(ctx, inv.TenantID)
	if err != nil {
		return nil, nil, err
	}
	return inv, t, nil
}

// AcceptInvite daveti kabul eder: hesap yoksa (parola ile) oluşturur, varsa üyeliği ekler.
func (s *Service) AcceptInvite(ctx context.Context, token, name, password string) (*User, error) {
	inv, _, err := s.InvitationByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	u, err := s.repo.UserByEmail(ctx, inv.Email)
	switch {
	case err == nil:
		// mevcut kullanıcı: parola doğrulaması gerekir (davet bağlantısı tek başına yetki vermez)
		if !cryptox.VerifyPassword(password, u.PasswordHash) {
			return nil, httpx.Unprocessable(map[string]string{"password": "mevcut hesabınızın parolasını girin"})
		}
	case dbx.IsNoRows(err):
		if perr := ValidatePassword(password, inv.Email); perr != nil {
			return nil, httpx.Unprocessable(map[string]string{"password": perr.Error()})
		}
		if len(strings.TrimSpace(name)) < 2 {
			return nil, httpx.Unprocessable(map[string]string{"name": "ad soyad gerekli"})
		}
		u = &User{ID: idgen.New("usr"), Email: inv.Email, Name: strings.TrimSpace(name), PasswordHash: cryptox.HashPassword(password), Status: "active", EmailVerified: true, PlatformRoles: []string{}}
		if err := s.repo.InsertUser(ctx, u); err != nil {
			return nil, err
		}
	default:
		return nil, err
	}
	if err := s.db.InTx(ctx, func(tx pgxTx) error {
		r := NewRepo(tx)
		if err := r.UpsertMembership(ctx, u.ID, inv.TenantID, inv.Role); err != nil {
			return err
		}
		return r.AcceptInvitation(ctx, inv.TokenHash)
	}); err != nil {
		return nil, err
	}
	s.event(ctx, u.ID, "invite_accepted", "", "", map[string]any{"tenant": inv.TenantID, "role": inv.Role})
	return u, nil
}

// SetMemberRole kiracı üyesinin rolünü değiştirir (owner değiştirilemez/atanamaz; son owner korunur).
func (s *Service) SetMemberRole(ctx context.Context, tenantID, userID, role string) error {
	if !slices.Contains(InviteRoles, role) {
		return httpx.Unprocessable(map[string]string{"role": "admin, developer, finance veya viewer olmalı"})
	}
	cur, err := s.repo.MemberRole(ctx, tenantID, userID)
	if err != nil {
		return httpx.NotFound("Üye bulunamadı")
	}
	if cur == "owner" {
		return httpx.Forbidden("Hesap sahibinin rolü değiştirilemez")
	}
	return s.repo.UpsertMembership(ctx, userID, tenantID, role)
}

func (s *Service) RemoveMember(ctx context.Context, tenantID, userID string) error {
	cur, err := s.repo.MemberRole(ctx, tenantID, userID)
	if err != nil {
		return httpx.NotFound("Üye bulunamadı")
	}
	if cur == "owner" {
		return httpx.Forbidden("Hesap sahibi çıkarılamaz")
	}
	return s.repo.RemoveMembership(ctx, tenantID, userID)
}

// ---------- Yönetici işlemleri ----------

type AdminCreateUser struct {
	Email         string   `json:"email"`
	Name          string   `json:"name"`
	Password      string   `json:"password"`
	PlatformRoles []string `json:"platformRoles"`
}

// AdminCreate personel/kullanıcı oluşturur. Parola boşsa güçlü rastgele parola üretilir ve ilk girişte değiştirilmesi zorunlu olur.
func (s *Service) AdminCreate(ctx context.Context, in AdminCreateUser) (*User, string, error) {
	email, err := normEmail(in.Email)
	if err != nil {
		return nil, "", httpx.Unprocessable(map[string]string{"email": err.Error()})
	}
	for _, r := range in.PlatformRoles {
		if !slices.Contains(PlatformRoles, r) {
			return nil, "", httpx.Unprocessable(map[string]string{"platformRoles": "geçersiz rol: " + r})
		}
	}
	gen := ""
	pw := in.Password
	if pw == "" {
		pw = cryptox.RandomToken(12)
		gen = pw
	} else if err := ValidatePassword(pw, email); err != nil {
		return nil, "", httpx.Unprocessable(map[string]string{"password": err.Error()})
	}
	roles := in.PlatformRoles
	if roles == nil {
		roles = []string{}
	}
	u := &User{ID: idgen.New("usr"), Email: email, Name: strings.TrimSpace(in.Name), PasswordHash: cryptox.HashPassword(pw), Status: "active", EmailVerified: true, PlatformRoles: roles, MustChangePassword: gen != ""}
	if err := s.repo.InsertUser(ctx, u); err != nil {
		if _, dup := dbx.IsUniqueViolation(err); dup {
			return nil, "", httpx.Unprocessable(map[string]string{"email": "bu e-posta adresi zaten kayıtlı"})
		}
		return nil, "", err
	}
	return u, gen, nil
}

// AdminResetPassword geçici parola üretir (ilk girişte değiştirilmesi zorunlu) ve tüm oturumları kapatır.
func (s *Service) AdminResetPassword(ctx context.Context, userID string) (string, error) {
	u, err := s.repo.UserByID(ctx, userID)
	if err != nil {
		return "", httpx.NotFound("Kullanıcı bulunamadı")
	}
	pw := cryptox.RandomToken(12)
	if err := s.repo.SetPassword(ctx, u.ID, cryptox.HashPassword(pw), true); err != nil {
		return "", err
	}
	_ = s.repo.UnlockUser(ctx, u.ID)
	_ = s.repo.RevokeUserSessions(ctx, u.ID, "")
	s.event(ctx, u.ID, "admin_password_reset", "", "", nil)
	return pw, nil
}

func (s *Service) event(ctx context.Context, userID, event, ip, ua string, meta map[string]any) {
	if err := s.repo.AddEvent(ctx, userID, event, ip, truncate(ua, 300), meta); err != nil {
		s.log.Error("olay kaydı yazılamadı", "event", event, "err", err)
	}
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
