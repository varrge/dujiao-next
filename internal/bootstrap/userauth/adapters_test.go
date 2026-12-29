package userauthwiring

import (
	"context"
	"fmt"
	userauthgormstore "github.com/dujiao-next/internal/modules/identity/userauth/infrastructure/gormstore"
	"testing"
	"time"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	emailverificationdomain "github.com/dujiao-next/internal/modules/identity/emailverification/domain"
	emailverificationstore "github.com/dujiao-next/internal/modules/identity/emailverification/infrastructure/gormstore"
	externalidentitydomain "github.com/dujiao-next/internal/modules/identity/externalidentity/domain"
	externalidentitystore "github.com/dujiao-next/internal/modules/identity/externalidentity/infrastructure/gormstore"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"
	userauthapp "github.com/dujiao-next/internal/modules/identity/userauth/application"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/mailbrand"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type noopVerifySender struct{}

func (noopVerifySender) SendVerifyCode(_, _, _, _ string, _ mailbrand.Brand) error { return nil }

func newSiteLoginAdapter(t *testing.T) (userLoginTransportAdapter, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:userauth_wiring_%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&userdomain.User{}, &externalidentitydomain.Identity{}, &emailverificationdomain.Code{}, &settingsstore.SettingRecord{}); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	cfg := &config.Config{
		App:     config.AppConfig{SecretKey: "test-app-secret-wiring"},
		UserJWT: config.JWTConfig{SecretKey: "user-jwt-wiring-secret", ExpireHours: 24},
	}
	settings := settingsapp.NewService(settingsstore.New(db))
	auth := userauthapp.NewService(cfg, userstore.New(db), externalidentitystore.New(db), emailverificationstore.New(db), settings, noopVerifySender{}, nil)
	auth.SetAuthUnitOfWork(userauthgormstore.New(db))
	return userLoginTransportAdapter{auth: auth, settings: settings}, db
}

// 在分销站注册/登录拿到的凭证必须带上该站点标识，否则中间件会把分销站用户全部拒之门外。
func TestLoginAdapterBindsTokenToRequestReseller(t *testing.T) {
	adapter, _ := newSiteLoginAdapter(t)
	auth := adapter.auth
	ctx := resellercontract.WithTenantContext(context.Background(), resellercontract.ResellerTenantContext("shop.example.test", 7, 70, "shop.example.test"))

	assertRID := func(name, token string) {
		t.Helper()
		claims, err := auth.ParseUserJWT(token)
		if err != nil || claims.ResellerID != 7 {
			t.Fatalf("%s token must carry rid=7, got claims=%+v err=%v", name, claims, err)
		}
	}
	_, token, _, err := adapter.Register(ctx, "wiring@example.com", "Secret123", "", "", "", true, false)
	if err != nil {
		t.Fatalf("register failed: %v", err)
	}
	assertRID("register", token)

	result, err := adapter.LoginStep1(ctx, "wiring@example.com", "Secret123", false)
	if err != nil || result == nil {
		t.Fatalf("login failed: %v", err)
	}
	assertRID("login", result.Token)
}

func TestIndependentAccountsEmailAndTwoFactor(t *testing.T) {
	login, db := newSiteLoginAdapter(t)
	verify := userVerifyTransportAdapter{auth: login.auth, settings: login.settings}
	password := userPasswordTransportAdapter{auth: login.auth, settings: login.settings}
	emailChange := userEmailTransportAdapter{service: login.auth}
	twoFA := user2FAAuthTransportAdapter{auth: login.auth, users: userstore.New(db)}
	codes := emailverificationstore.New(db)
	code := func(siteID uint, email, purpose string) string {
		t.Helper()
		record, err := codes.GetLatest(siteID, email, purpose)
		if err != nil || record == nil || record.Code == "" {
			t.Fatalf("missing code %d/%s: %v", siteID, purpose, err)
		}
		return record.Code
	}
	site := func(id uint, independent bool) context.Context {
		tenant := resellercontract.ResellerTenantContext("shop.example.test", id, 70, "shop.example.test")
		tenant.IndependentAccounts = independent
		return resellercontract.WithTenantContext(context.Background(), tenant)
	}
	main, shared, a, b := context.Background(), site(7, false), site(7, true), site(8, true)
	const email = "buyer@example.test"
	old, _, _, err := login.Register(shared, email, "OldPass123", "", "", "", true, false)
	if err != nil || old.SiteResellerID != 0 || old.RegisteredResellerID != 7 {
		t.Fatalf("shared registration: %v", err)
	}
	if _, err := login.LoginStep1(a, email, "OldPass123", false); err == nil {
		t.Fatal("shared password accepted on independent site")
	}
	if err := verify.SendVerifyCode(a, email, constants.VerifyPurposeRegister, "", "", ""); err != nil {
		t.Fatal(err)
	}
	registration := code(7, email, constants.VerifyPurposeRegister)
	if _, _, _, err := login.Register(b, email, "SiteB123", registration, "", "", true, true); err == nil {
		t.Fatal("cross-site registration code accepted")
	}
	other, _, _, err := login.Register(b, email, "SiteB123", "", "", "", true, false)
	if err != nil || other.SiteResellerID != 8 {
		t.Fatalf("site B registration: %v", err)
	}
	user, _, _, err := login.Register(a, email, "SiteA123", registration, "", "", true, true)
	if err != nil || user.SiteResellerID != 7 || user.RegisteredResellerID != 7 || user.ID == old.ID || user.ID == other.ID {
		t.Fatalf("independent registration: %v", err)
	}
	if _, _, _, err := login.Register(a, email, "Other123", "", "", "", true, false); err == nil {
		t.Fatal("duplicate registration allowed")
	}
	if err := verify.SendVerifyCode(a, email, constants.VerifyPurposeReset, "", "", ""); err != nil {
		t.Fatal(err)
	}
	reset := code(7, email, constants.VerifyPurposeReset)
	for _, ctx := range []context.Context{main, b} {
		if err := password.ResetPassword(ctx, email, reset, "ResetPass123"); err == nil {
			t.Fatal("cross-site password reset allowed")
		}
	}
	if err := password.ResetPassword(a, email, reset, "ResetPass123"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ctx  context.Context
		pass string
		id   uint
	}{{main, "OldPass123", old.ID}, {a, "ResetPass123", user.ID}, {b, "SiteB123", other.ID}} {
		res, err := login.LoginStep1(tc.ctx, email, tc.pass, false)
		if err != nil || res.User.ID != tc.id {
			t.Fatalf("wrong account for user %d: %v", tc.id, err)
		}
	}

	const replacement = "new@example.test"
	if err := emailChange.SendChangeEmailCode(b, user.ID, "old", "", ""); err == nil {
		t.Fatal("cross-site email request allowed")
	}
	if err := emailChange.SendChangeEmailCode(a, user.ID, "old", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := emailChange.SendChangeEmailCode(a, user.ID, "new", replacement, ""); err != nil {
		t.Fatal(err)
	}
	oldCode, newCode := code(7, email, constants.VerifyPurposeChangeEmailOld), code(7, replacement, constants.VerifyPurposeChangeEmailNew)
	if _, err := emailChange.ChangeEmail(b, other.ID, replacement, oldCode, newCode); err == nil {
		t.Fatal("cross-site change codes accepted")
	}
	if _, err := emailChange.ChangeEmail(a, user.ID, replacement, oldCode, newCode); err != nil {
		t.Fatal(err)
	}

	if err := db.Model(&userdomain.User{}).Where("id = ?", user.ID).Update("totp_enabled_at", time.Now()).Error; err != nil {
		t.Fatal(err)
	}
	res, err := login.LoginStep1(a, replacement, "ResetPass123", true)
	if err != nil || !res.RequiresTOTP {
		t.Fatalf("expected challenge: %v", err)
	}
	for _, ctx := range []context.Context{main, shared, b} {
		if _, err := twoFA.ParseUserChallengeToken(ctx, res.ChallengeToken); err == nil {
			t.Fatal("cross-site challenge accepted")
		}
		if _, err := twoFA.CompleteLoginAfter2FA(ctx, user.ID, true); err == nil {
			t.Fatal("cross-site login completion allowed")
		}
	}
	claims, err := twoFA.ParseUserChallengeToken(a, res.ChallengeToken)
	if err != nil || claims.UserID != user.ID || !claims.RememberMe {
		t.Fatalf("same-site challenge rejected: %v", err)
	}
	completed, err := twoFA.CompleteLoginAfter2FA(a, user.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	jwt, err := login.auth.ParseUserJWT(completed.Token)
	if err != nil || jwt.ResellerID != 7 || jwt.UserID != user.ID {
		t.Fatalf("wrong 2FA token site: %v", err)
	}
}
