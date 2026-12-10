package identity

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"paymentgateway/pkg/dbx"
)

type pgxTx = pgx.Tx

// Repo veritabanı erişimi; iş kuralı içermez.
type Repo struct{ db dbx.Querier }

func NewRepo(db dbx.Querier) *Repo { return &Repo{db: db} }

const userCols = `id, email, name, password_hash, email_verified, status, platform_roles, totp_secret_enc, totp_pending_enc, totp_enabled, totp_last_step,
	backup_codes, must_change_password, failed_attempts, locked_until, last_login_at, created_at, updated_at`

var errNoChange = errors.New("kayıt değişmedi")

func (r *Repo) InsertUser(ctx context.Context, u *User) error {
	_, err := r.db.Exec(ctx, `insert into users (id, email, name, password_hash, email_verified, status, platform_roles, must_change_password)
		values ($1,$2,$3,$4,$5,$6,$7,$8)`, u.ID, u.Email, u.Name, u.PasswordHash, u.EmailVerified, u.Status, u.PlatformRoles, u.MustChangePassword)
	return err
}

func (r *Repo) UserByEmail(ctx context.Context, email string) (*User, error) {
	return dbx.One[User](ctx, r.db, `select `+userCols+` from users where lower(email) = lower($1)`, email)
}

func (r *Repo) UserByID(ctx context.Context, id string) (*User, error) {
	return dbx.One[User](ctx, r.db, `select `+userCols+` from users where id = $1`, id)
}

func (r *Repo) UserCount(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `select count(*) from users`).Scan(&n)
	return n, err
}

func (r *Repo) RegisterFailure(ctx context.Context, id string, max int, lock time.Duration) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `update users set failed_attempts = failed_attempts + 1,
		locked_until = case when failed_attempts + 1 >= $2 then now() + ($3 * interval '1 second') else locked_until end where id = $1 returning failed_attempts`,
		id, max, int(lock.Seconds())).Scan(&n)
	return n, err
}

func (r *Repo) RegisterSuccess(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `update users set failed_attempts = 0, locked_until = null, last_login_at = now() where id = $1`, id)
	return err
}

func (r *Repo) UnlockUser(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `update users set failed_attempts = 0, locked_until = null where id = $1`, id)
	return err
}

func (r *Repo) SetPassword(ctx context.Context, id, hash string, mustChange bool) error {
	_, err := r.db.Exec(ctx, `update users set password_hash = $2, must_change_password = $3, updated_at = now() where id = $1`, id, hash, mustChange)
	return err
}

func (r *Repo) UpdateUser(ctx context.Context, id string, name *string, status *string, roles []string, rolesSet bool) (*User, error) {
	u, err := r.UserByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if name != nil {
		u.Name = strings.TrimSpace(*name)
	}
	if status != nil {
		u.Status = *status
	}
	if rolesSet {
		if roles == nil {
			roles = []string{}
		}
		u.PlatformRoles = roles
	}
	_, err = r.db.Exec(ctx, `update users set name=$2, status=$3, platform_roles=$4, updated_at=now() where id=$1`, id, u.Name, u.Status, u.PlatformRoles)
	return u, err
}

func (r *Repo) ListUsers(ctx context.Context, q string, staffOnly bool, limit, offset int) ([]User, int, error) {
	var w dbx.Where
	if q = strings.TrimSpace(q); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		w.Add("(lower(email) like ? or lower(name) like ?)", like, like)
	}
	if staffOnly {
		w.Add("cardinality(platform_roles) > 0")
	}
	var total int
	if err := r.db.QueryRow(ctx, `select count(*) from users where `+w.SQL(), w.Args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	lim, off := w.Next(limit), w.Next(offset)
	list, err := dbx.Many[User](ctx, r.db, `select `+userCols+` from users where `+w.SQL()+` order by created_at desc limit `+lim+` offset `+off, w.Args...)
	return list, total, err
}

// ---- TOTP ----

func (r *Repo) SetTOTPPending(ctx context.Context, id, enc string) error {
	_, err := r.db.Exec(ctx, `update users set totp_pending_enc = $2 where id = $1`, id, enc)
	return err
}

func (r *Repo) EnableTOTP(ctx context.Context, id, enc string, backupHashes []string, step int64) error {
	_, err := r.db.Exec(ctx, `update users set totp_secret_enc=$2, totp_pending_enc='', totp_enabled=true, backup_codes=$3, totp_last_step=$4, updated_at=now() where id=$1`,
		id, enc, backupHashes, step)
	return err
}

func (r *Repo) DisableTOTP(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `update users set totp_secret_enc='', totp_pending_enc='', totp_enabled=false, backup_codes='{}', totp_last_step=0, updated_at=now() where id=$1`, id)
	return err
}

// AdvanceTOTPStep aynı 30 sn adımının tekrar kullanımını engeller.
func (r *Repo) AdvanceTOTPStep(ctx context.Context, id string, step int64) error {
	tag, err := r.db.Exec(ctx, `update users set totp_last_step = $2 where id = $1 and totp_last_step < $2`, id, step)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNoChange
	}
	return nil
}

func (r *Repo) ConsumeBackupCode(ctx context.Context, id, hash string) error {
	tag, err := r.db.Exec(ctx, `update users set backup_codes = array_remove(backup_codes, $2) where id = $1 and $2 = any(backup_codes)`, id, hash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNoChange
	}
	return nil
}

// ---- Kiracılar / üyelikler ----

func (r *Repo) InsertTenant(ctx context.Context, t *Tenant) error {
	_, err := r.db.Exec(ctx, `insert into tenants (id, name, status) values ($1,$2,$3)`, t.ID, t.Name, t.Status)
	return err
}

func (r *Repo) TenantByID(ctx context.Context, id string) (*Tenant, error) {
	return dbx.One[Tenant](ctx, r.db, `select id, name, status, created_at from tenants where id = $1`, id)
}

func (r *Repo) ListTenants(ctx context.Context, q string, limit, offset int) ([]Tenant, int, error) {
	var w dbx.Where
	if q = strings.TrimSpace(q); q != "" {
		w.Add("lower(name) like ?", "%"+strings.ToLower(q)+"%")
	}
	var total int
	if err := r.db.QueryRow(ctx, `select count(*) from tenants where `+w.SQL(), w.Args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	lim, off := w.Next(limit), w.Next(offset)
	list, err := dbx.Many[Tenant](ctx, r.db, `select id, name, status, created_at from tenants where `+w.SQL()+` order by created_at desc limit `+lim+` offset `+off, w.Args...)
	return list, total, err
}

func (r *Repo) UpsertMembership(ctx context.Context, userID, tenantID, role string) error {
	_, err := r.db.Exec(ctx, `insert into memberships (user_id, tenant_id, role) values ($1,$2,$3) on conflict (user_id, tenant_id) do update set role = excluded.role`, userID, tenantID, role)
	return err
}

func (r *Repo) MembershipsOf(ctx context.Context, userID string) ([]Membership, error) {
	return dbx.Many[Membership](ctx, r.db, `select m.user_id, m.tenant_id, t.name as tenant_name, m.role, m.created_at from memberships m
		join tenants t on t.id = m.tenant_id where m.user_id = $1 and t.status = 'active' order by m.created_at`, userID)
}

func (r *Repo) MemberRole(ctx context.Context, tenantID, userID string) (string, error) {
	var role string
	err := r.db.QueryRow(ctx, `select role from memberships where tenant_id = $1 and user_id = $2`, tenantID, userID).Scan(&role)
	return role, err
}

func (r *Repo) RemoveMembership(ctx context.Context, tenantID, userID string) error {
	_, err := r.db.Exec(ctx, `delete from memberships where tenant_id = $1 and user_id = $2`, tenantID, userID)
	return err
}

func (r *Repo) Members(ctx context.Context, tenantID string) ([]Member, error) {
	return dbx.Many[Member](ctx, r.db, `select u.id as user_id, u.email, u.name, m.role, u.totp_enabled, u.status, m.created_at from memberships m
		join users u on u.id = m.user_id where m.tenant_id = $1 order by m.created_at`, tenantID)
}

// ---- Oturumlar ----

func (r *Repo) InsertSession(ctx context.Context, s Session) error {
	_, err := r.db.Exec(ctx, `insert into sessions (id_hash, user_id, active_tenant_id, mfa_verified, ip, user_agent, expires_at) values ($1,$2,$3,$4,$5,$6,$7)`,
		s.IDHash, s.UserID, s.ActiveTenantID, s.MFAVerified, s.IP, s.UserAgent, s.ExpiresAt)
	return err
}

func (r *Repo) SessionByHash(ctx context.Context, hash string) (*Session, error) {
	return dbx.One[Session](ctx, r.db, `select id_hash, user_id, active_tenant_id, mfa_verified, ip, user_agent, created_at, last_seen_at, expires_at, revoked_at from sessions where id_hash = $1`, hash)
}

func (r *Repo) TouchSession(ctx context.Context, hash string) error {
	_, err := r.db.Exec(ctx, `update sessions set last_seen_at = now() where id_hash = $1`, hash)
	return err
}

func (r *Repo) RevokeSession(ctx context.Context, hash string) error {
	_, err := r.db.Exec(ctx, `update sessions set revoked_at = now() where id_hash = $1 and revoked_at is null`, hash)
	return err
}

// RevokeUserSessions kullanıcının tüm oturumlarını kapatır (exceptHash hariç).
func (r *Repo) RevokeUserSessions(ctx context.Context, userID, exceptHash string) error {
	_, err := r.db.Exec(ctx, `update sessions set revoked_at = now() where user_id = $1 and revoked_at is null and id_hash <> $2`, userID, exceptHash)
	return err
}

func (r *Repo) SetSessionTenant(ctx context.Context, hash, tenantID string) error {
	_, err := r.db.Exec(ctx, `update sessions set active_tenant_id = nullif($2, '') where id_hash = $1`, hash, tenantID)
	return err
}

func (r *Repo) SetSessionMFA(ctx context.Context, hash string) error {
	_, err := r.db.Exec(ctx, `update sessions set mfa_verified = true where id_hash = $1`, hash)
	return err
}

// ---- Sıfırlama / davet ----

func (r *Repo) InsertReset(ctx context.Context, hash, userID string, exp time.Time) error {
	_, err := r.db.Exec(ctx, `insert into password_resets (token_hash, user_id, expires_at) values ($1,$2,$3)`, hash, userID, exp)
	return err
}

func (r *Repo) ConsumeReset(ctx context.Context, hash string) (string, error) {
	var uid string
	err := r.db.QueryRow(ctx, `update password_resets set used_at = now() where token_hash = $1 and used_at is null and expires_at > now() returning user_id`, hash).Scan(&uid)
	return uid, err
}

func (r *Repo) InsertEmailVerification(ctx context.Context, hash, userID string, exp time.Time) error {
	_, err := r.db.Exec(ctx, `insert into email_verifications (token_hash, user_id, expires_at) values ($1,$2,$3)`, hash, userID, exp)
	return err
}

// LastEmailVerificationAt kullanıcıya en son ne zaman doğrulama bağlantısı üretildiğini verir (yeniden gönderim sınırı için).
func (r *Repo) LastEmailVerificationAt(ctx context.Context, userID string) (time.Time, error) {
	var t time.Time
	err := r.db.QueryRow(ctx, `select coalesce(max(created_at), 'epoch'::timestamptz) from email_verifications where user_id = $1`, userID).Scan(&t)
	return t, err
}

// ConsumeEmailVerification belirteci tek kullanımlık tüketir ve kullanıcının e-postasını doğrulanmış işaretler.
func (r *Repo) ConsumeEmailVerification(ctx context.Context, hash string) (string, error) {
	var uid string
	err := r.db.QueryRow(ctx, `with t as (
			update email_verifications set used_at = now() where token_hash = $1 and used_at is null and expires_at > now() returning user_id)
		update users set email_verified = true, updated_at = now() from t where users.id = t.user_id returning users.id`, hash).Scan(&uid)
	return uid, err
}

func (r *Repo) InsertInvitation(ctx context.Context, i Invitation) error {
	_, err := r.db.Exec(ctx, `insert into invitations (token_hash, tenant_id, email, role, invited_by, expires_at) values ($1,$2,$3,$4,$5,$6)`,
		i.TokenHash, i.TenantID, i.Email, i.Role, i.InvitedBy, i.ExpiresAt)
	return err
}

func (r *Repo) InvitationByHash(ctx context.Context, hash string) (*Invitation, error) {
	return dbx.One[Invitation](ctx, r.db, `select token_hash, tenant_id, email, role, invited_by, expires_at, accepted_at, created_at from invitations where token_hash = $1`, hash)
}

func (r *Repo) AcceptInvitation(ctx context.Context, hash string) error {
	_, err := r.db.Exec(ctx, `update invitations set accepted_at = now() where token_hash = $1`, hash)
	return err
}

func (r *Repo) PendingInvitations(ctx context.Context, tenantID string) ([]Invitation, error) {
	return dbx.Many[Invitation](ctx, r.db, `select token_hash, tenant_id, email, role, invited_by, expires_at, accepted_at, created_at from invitations
		where tenant_id = $1 and accepted_at is null and expires_at > now() order by created_at desc`, tenantID)
}

// Cleanup süresi dolmuş oturum, sıfırlama ve davet kayıtlarını siler.
func (r *Repo) Cleanup(ctx context.Context) error {
	for _, q := range []string{
		`delete from sessions where expires_at < now() - interval '1 day' or revoked_at < now() - interval '7 days'`,
		`delete from password_resets where expires_at < now() - interval '1 day'`,
		`delete from email_verifications where expires_at < now() - interval '1 day'`,
		`delete from auth_events where created_at < now() - interval '400 days'`,
	} {
		if _, err := r.db.Exec(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

// ---- Olay günlüğü ----

func (r *Repo) AddEvent(ctx context.Context, userID, event, ip, ua string, meta map[string]any) error {
	m, _ := json.Marshal(meta)
	if meta == nil {
		m = []byte("{}")
	}
	_, err := r.db.Exec(ctx, `insert into auth_events (user_id, event, ip, user_agent, meta) values ($1,$2,$3,$4,$5::jsonb)`, userID, event, ip, ua, string(m))
	return err
}

type AuthEvent struct {
	ID        int64          `db:"id" json:"id"`
	UserID    string         `db:"user_id" json:"userId"`
	Event     string         `db:"event" json:"event"`
	IP        string         `db:"ip" json:"ip"`
	UserAgent string         `db:"user_agent" json:"userAgent"`
	Meta      map[string]any `db:"meta" json:"meta"`
	CreatedAt time.Time      `db:"created_at" json:"createdAt"`
}

func (r *Repo) Events(ctx context.Context, userID string, limit int) ([]AuthEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var w dbx.Where
	if userID != "" {
		w.Add("user_id = ?", userID)
	}
	lim := w.Next(limit)
	return dbx.Many[AuthEvent](ctx, r.db, `select id, user_id, event, ip, user_agent, meta, created_at from auth_events where `+w.SQL()+` order by id desc limit `+lim, w.Args...)
}
