// Package identity, SSO'nun kullanıcı sistemidir: kullanıcılar, kiracılar (üye işyeri hesapları), üyelikler/roller,
// oturumlar, parola politikası, TOTP çok faktörlü doğrulama, parola sıfırlama ve davetler.
package identity

import "time"

type User struct {
	ID                 string     `db:"id" json:"id"`
	Email              string     `db:"email" json:"email"`
	Name               string     `db:"name" json:"name"`
	PasswordHash       string     `db:"password_hash" json:"-"`
	EmailVerified      bool       `db:"email_verified" json:"emailVerified"`
	Status             string     `db:"status" json:"status"`
	PlatformRoles      []string   `db:"platform_roles" json:"platformRoles"`
	TOTPSecretEnc      string     `db:"totp_secret_enc" json:"-"`
	TOTPPendingEnc     string     `db:"totp_pending_enc" json:"-"`
	TOTPEnabled        bool       `db:"totp_enabled" json:"mfaEnabled"`
	TOTPLastStep       int64      `db:"totp_last_step" json:"-"`
	BackupCodes        []string   `db:"backup_codes" json:"-"`
	MustChangePassword bool       `db:"must_change_password" json:"mustChangePassword"`
	FailedAttempts     int        `db:"failed_attempts" json:"-"`
	LockedUntil        *time.Time `db:"locked_until" json:"-"`
	LastLoginAt        *time.Time `db:"last_login_at" json:"lastLoginAt"`
	CreatedAt          time.Time  `db:"created_at" json:"createdAt"`
	UpdatedAt          time.Time  `db:"updated_at" json:"updatedAt"`
}

// IsStaff platform personeli midir.
func (u *User) IsStaff() bool { return len(u.PlatformRoles) > 0 }

type Tenant struct {
	ID        string    `db:"id" json:"id"`
	Name      string    `db:"name" json:"name"`
	Status    string    `db:"status" json:"status"`
	CreatedAt time.Time `db:"created_at" json:"createdAt"`
}

// Membership kullanıcının bir kiracıdaki rolüdür.
type Membership struct {
	UserID     string    `db:"user_id" json:"userId"`
	TenantID   string    `db:"tenant_id" json:"tenantId"`
	TenantName string    `db:"tenant_name" json:"tenantName"`
	Role       string    `db:"role" json:"role"`
	CreatedAt  time.Time `db:"created_at" json:"createdAt"`
}

// Member kiracı üyesi görünümü (ekip yönetimi).
type Member struct {
	UserID    string    `db:"user_id" json:"userId"`
	Email     string    `db:"email" json:"email"`
	Name      string    `db:"name" json:"name"`
	Role      string    `db:"role" json:"role"`
	MFA       bool      `db:"totp_enabled" json:"mfaEnabled"`
	Status    string    `db:"status" json:"status"`
	CreatedAt time.Time `db:"created_at" json:"createdAt"`
}

type Session struct {
	IDHash         string     `db:"id_hash"`
	UserID         string     `db:"user_id"`
	ActiveTenantID *string    `db:"active_tenant_id"`
	MFAVerified    bool       `db:"mfa_verified"`
	IP             string     `db:"ip"`
	UserAgent      string     `db:"user_agent"`
	CreatedAt      time.Time  `db:"created_at"`
	LastSeenAt     time.Time  `db:"last_seen_at"`
	ExpiresAt      time.Time  `db:"expires_at"`
	RevokedAt      *time.Time `db:"revoked_at"`
}

type Invitation struct {
	TokenHash  string     `db:"token_hash" json:"-"`
	TenantID   string     `db:"tenant_id" json:"tenantId"`
	Email      string     `db:"email" json:"email"`
	Role       string     `db:"role" json:"role"`
	InvitedBy  string     `db:"invited_by" json:"invitedBy"`
	ExpiresAt  time.Time  `db:"expires_at" json:"expiresAt"`
	AcceptedAt *time.Time `db:"accepted_at" json:"acceptedAt"`
	CreatedAt  time.Time  `db:"created_at" json:"createdAt"`
}

// Platform ve kiracı rolleri.
var (
	PlatformRoles = []string{"super_admin", "admin", "support", "finance"}
	TenantRoles   = []string{"owner", "admin", "developer", "finance", "viewer"}
	InviteRoles   = []string{"admin", "developer", "finance", "viewer"}
)
