package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"golang.org/x/crypto/argon2"

	"signalbox/internal/store"
)

// Argon2id parameters from TDS section 5.9: the OWASP minimum of 19 MiB, 2 passes, 1 lane.
const (
	// argonMemoryKiB is the Argon2id memory cost in KiB (19 MiB).
	argonMemoryKiB = 19 * 1024
	// argonTime is the Argon2id pass count.
	argonTime = 2
	// argonThreads is the Argon2id lane count.
	argonThreads = 1
	// argonKeyLen is the derived key length in bytes.
	argonKeyLen = 32
	// argonSaltLen is the random salt length in bytes.
	argonSaltLen = 16
)

// minPasswordLen is the shortest accepted admin password.
const minPasswordLen = 12

// maxPasswordLen is the longest accepted admin password, in characters; the
// login request enforces the same maximum.
const maxPasswordLen = 256

// sessionTTL is the lifetime of one admin session.
const sessionTTL = 7 * 24 * time.Hour

// hashPassword returns the Argon2id hash of password as a PHC-style string
// with a random salt: $argon2id$v=19$m=..,t=..,p=..$salt$hash.
func hashPassword(password string) (string, error) {
	// salt holds the random per-hash salt.
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	// key holds the derived key.
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemoryKiB, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// verifyPassword checks password against a PHC-style hash, using the cost
// parameters stored in the hash. A malformed hash never matches.
func verifyPassword(password, encoded string) bool {
	// parts holds the empty prefix, algorithm, version, cost, salt, and key fields.
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	// version, memory, passes, and lanes hold the parsed cost parameters.
	var version, memory, passes, lanes int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &passes, &lanes); err != nil {
		return false
	}
	// salt and want hold the decoded salt and expected key.
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false
	}
	// got holds the key derived from the candidate password.
	got := argon2.IDKey([]byte(password), salt, uint32(passes), uint32(memory), uint8(lanes), uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// sessionHash returns the stored form of a session cookie value: the SHA-256 hex.
func sessionHash(cookieValue string) string {
	// sum holds the digest of the cookie value.
	sum := sha256.Sum256([]byte(cookieValue))
	return hex.EncodeToString(sum[:])
}

// BootstrapAdmin creates the admin user from SIGNALBOX_ADMIN_PASSWORD when
// no admin exists yet. It reports whether it created the user.
func BootstrapAdmin(ctx context.Context, st *store.Store, password string) (bool, error) {
	// has reports whether setup already completed.
	has, err := st.HasAdmin(ctx)
	if err != nil || has {
		return false, err
	}
	if len(password) < minPasswordLen {
		return false, fmt.Errorf("SIGNALBOX_ADMIN_PASSWORD needs at least %d characters", minPasswordLen)
	}
	if utf8.RuneCountInString(password) > maxPasswordLen {
		return false, fmt.Errorf("SIGNALBOX_ADMIN_PASSWORD allows at most %d characters", maxPasswordLen)
	}
	// hash holds the Argon2id hash of the password.
	hash, err := hashPassword(password)
	if err != nil {
		return false, err
	}
	if err := st.CreateFirstAdmin(ctx, []byte(hash), ""); err != nil {
		if errors.Is(err, store.ErrAdminExists) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// SetupInput is the first-run setup request.
type SetupInput struct {
	// Body holds the admin password and the public base URL.
	Body struct {
		// Password is the new admin password.
		Password string `json:"password" minLength:"12" maxLength:"256"`
		// PublicURL is the public base URL, for example https://signalbox.example.
		PublicURL string `json:"publicURL" format:"uri" pattern:"^https?://"`
	}
}

// LoginInput is the login request.
type LoginInput struct {
	// Body holds the admin password.
	Body struct {
		// Password is the admin password.
		Password string `json:"password" minLength:"1" maxLength:"256"`
	}
}

// SetupStatusOutput reports whether first-run setup is still open.
type SetupStatusOutput struct {
	// Body holds the setup state.
	Body struct {
		// Required is true while no admin user exists.
		Required bool `json:"required"`
	}
}

// ChangePasswordInput is the admin password change request.
type ChangePasswordInput struct {
	// Body holds the current and the new password.
	Body struct {
		// CurrentPassword is the admin password in effect.
		CurrentPassword string `json:"currentPassword" minLength:"1" maxLength:"256"`
		// NewPassword replaces the admin password.
		NewPassword string `json:"newPassword" minLength:"12" maxLength:"256"`
	}
}

// CookieOutput carries a session cookie and no body.
type CookieOutput struct {
	// SetCookie sets or clears the session cookie.
	SetCookie http.Cookie `header:"Set-Cookie"`
}

// MeOutput reports the authenticated admin.
type MeOutput struct {
	// Body holds the admin identity.
	Body struct {
		// ID is the admin user ID.
		ID string `json:"id"`
	}
}

// registerAuth registers the /auth operations.
func (s *service) registerAuth(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "setup", Method: http.MethodPost, Path: "/auth/setup",
		Summary: "Create the admin user on first run", Tags: []string{"auth"},
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusConflict},
	}, s.setup)
	huma.Register(api, huma.Operation{
		OperationID: "get-setup-status", Method: http.MethodGet, Path: "/auth/setup",
		Summary: "Report whether first-run setup is required", Tags: []string{"auth"},
	}, s.setupStatus)
	huma.Register(api, huma.Operation{
		OperationID: "login", Method: http.MethodPost, Path: "/auth/login",
		Summary: "Start an admin session", Tags: []string{"auth"},
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusUnauthorized},
	}, s.login)
	huma.Register(api, huma.Operation{
		OperationID: "logout", Method: http.MethodPost, Path: "/auth/logout",
		Summary: "End the admin session", Tags: []string{"auth"}, Security: authed,
		DefaultStatus: http.StatusNoContent,
	}, s.logout)
	huma.Register(api, huma.Operation{
		OperationID: "change-password", Method: http.MethodPost, Path: "/auth/password",
		Summary: "Change the admin password", Tags: []string{"auth"}, Security: authed,
		DefaultStatus: http.StatusNoContent, Errors: []int{http.StatusForbidden},
	}, s.changePassword)
	huma.Register(api, huma.Operation{
		OperationID: "me", Method: http.MethodGet, Path: "/auth/me",
		Summary: "Return the authenticated admin", Tags: []string{"auth"}, Security: authed,
	}, s.me)
}

// setupStatus reports whether no admin user exists yet.
func (s *service) setupStatus(ctx context.Context, _ *struct{}) (*SetupStatusOutput, error) {
	// has reports whether setup already completed.
	has, err := s.Store.HasAdmin(ctx)
	if err != nil {
		return nil, err
	}
	// out holds the response.
	out := &SetupStatusOutput{}
	out.Body.Required = !has
	return out, nil
}

// changePassword verifies the current password, stores the new hash, and
// revokes every other admin session; the calling session stays valid.
func (s *service) changePassword(ctx context.Context, in *ChangePasswordInput) (*struct{}, error) {
	// admin holds the single admin user.
	admin, err := s.Store.GetAdminUser(ctx)
	if err != nil {
		return nil, err
	}
	if !verifyPassword(in.Body.CurrentPassword, string(admin.PasswordHash)) {
		return nil, huma.Error403Forbidden("validation failed", &huma.ErrorDetail{
			Location: "body.currentPassword", Message: "current password is wrong",
		})
	}
	// hash holds the Argon2id hash of the new password.
	hash, err := hashPassword(in.Body.NewPassword)
	if err != nil {
		return nil, err
	}
	if err := s.Store.ChangeAdminPassword(ctx, admin.ID, []byte(hash), sessionOf(ctx)); err != nil {
		return nil, err
	}
	s.audit(ctx, "admin.password_changed", "admin", admin.ID, "Admin password changed")
	return nil, nil
}

// setup creates the admin user while none exists.
func (s *service) setup(ctx context.Context, in *SetupInput) (*struct{}, error) {
	if !validPublicURL(in.Body.PublicURL) {
		return nil, fieldError("body.publicURL", "must be an absolute http or https URL")
	}
	// has reports whether setup already ran; the check skips the costly hash.
	// CreateFirstAdmin repeats it atomically for concurrent setups.
	has, err := s.Store.HasAdmin(ctx)
	if err != nil {
		return nil, err
	}
	if has {
		return nil, huma.Error409Conflict("setup already completed")
	}
	// hash holds the Argon2id hash of the password.
	hash, err := hashPassword(in.Body.Password)
	if err != nil {
		return nil, err
	}
	// The admin and the public URL commit together, so the Host check never
	// stays open with an admin present, and a repeated setup cannot overwrite the URL.
	if err := s.Store.CreateFirstAdmin(ctx, []byte(hash), in.Body.PublicURL); err != nil {
		if errors.Is(err, store.ErrAdminExists) {
			return nil, huma.Error409Conflict("setup already completed")
		}
		return nil, err
	}
	if s.OnSetup != nil {
		s.OnSetup()
	}
	s.audit(ctx, "auth.setup", "admin", "", "Admin user created")
	return nil, nil
}

// login verifies the password and starts a session.
func (s *service) login(ctx context.Context, in *LoginInput) (*CookieOutput, error) {
	// admin holds the single admin user; none before setup.
	admin, err := s.Store.GetAdminUser(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, huma.Error401Unauthorized("invalid credentials")
		}
		return nil, err
	}
	// Take a slot so concurrent logins cannot exhaust memory in Argon2id.
	select {
	case s.loginSlots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// verified reports whether the password matches the stored hash.
	verified := verifyPassword(in.Body.Password, string(admin.PasswordHash))
	<-s.loginSlots
	if !verified {
		return nil, huma.Error401Unauthorized("invalid credentials")
	}
	// raw holds the random session ID that only the cookie carries.
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	// value holds the cookie value.
	value := base64.RawURLEncoding.EncodeToString(raw)
	// expires holds the session expiry time.
	expires := time.Now().Add(sessionTTL)
	if err := s.Store.CreateAdminSession(ctx, sessionHash(value), admin.ID, expires); err != nil {
		return nil, err
	}
	return &CookieOutput{SetCookie: http.Cookie{
		Name: cookieName, Value: value, Path: "/", Expires: expires, MaxAge: int(sessionTTL.Seconds()),
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: isHTTPS(s.publicURL(ctx)),
	}}, nil
}

// logout revokes the session and clears the cookie.
func (s *service) logout(ctx context.Context, _ *struct{}) (*CookieOutput, error) {
	if err := s.Store.RevokeAdminSession(ctx, sessionOf(ctx)); err != nil {
		return nil, err
	}
	return &CookieOutput{SetCookie: http.Cookie{
		Name: cookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: isHTTPS(s.publicURL(ctx)),
	}}, nil
}

// me returns the admin of the current session.
func (s *service) me(ctx context.Context, _ *struct{}) (*MeOutput, error) {
	// admin holds the single admin user.
	admin, err := s.Store.GetAdminUser(ctx)
	if err != nil {
		return nil, err
	}
	// out holds the response.
	out := &MeOutput{}
	out.Body.ID = admin.ID
	return out, nil
}
