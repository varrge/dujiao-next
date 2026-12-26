package userauthwiring

import (
	"context"
	"fmt"
	userauthgormstore "github.com/dujiao-next/internal/modules/identity/userauth/infrastructure/gormstore"
	"testing"
	"time"

	"github.com/dujiao-next/internal/config"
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

// 在分销站注册/登录拿到的凭证必须带上该站点标识，否则中间件会把分销站用户全部拒之门外。
func TestLoginAdapterBindsTokenToRequestReseller(t *testing.T) {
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
	adapter := userLoginTransportAdapter{auth: auth, settings: settings}
	ctx := resellercontract.WithTenantContext(context.Background(), resellercontract.ResellerTenantContext("shop.example.test", 7, 70, "shop.example.test"))

	assertRID := func(name, token string) {
		t.Helper()
		claims, err := auth.ParseUserJWT(token)
		if err != nil || claims.ResellerID != 7 {
			t.Fatalf("%s token must carry rid=7, got claims=%+v err=%v", name, claims, err)
		}
	}
	_, token, _, err := adapter.Register(ctx, "wiring@example.com", "Secret123", "", "", true, false)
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

// 各站账号独立：同一邮箱可在每个站点各注册一次，登录、重复注册和 2FA 都只看本站账号。
func TestAccountsAreIsolatedPerSite(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:userauth_isolation_%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&userdomain.User{}, &externalidentitydomain.Identity{}, &emailverificationdomain.Code{}, &settingsstore.SettingRecord{}); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	cfg := &config.Config{
		App:     config.AppConfig{SecretKey: "test-app-secret-isolation"},
		UserJWT: config.JWTConfig{SecretKey: "user-jwt-isolation-secret", ExpireHours: 24},
		Email:   config.EmailConfig{VerifyCode: config.VerifyCodeConfig{ExpireMinutes: 10, SendIntervalSeconds: 60, MaxAttempts: 5, Length: 6}},
	}
	settings := settingsapp.NewService(settingsstore.New(db))
	users := userstore.New(db)
	auth := userauthapp.NewService(cfg, users, externalidentitystore.New(db), emailverificationstore.New(db), settings, noopVerifySender{}, nil)
	auth.SetAuthUnitOfWork(userauthgormstore.New(db))
	login := userLoginTransportAdapter{auth: auth, settings: settings}
	password := userPasswordTransportAdapter{auth: auth, settings: settings}
	verify := userVerifyTransportAdapter{auth: auth, settings: settings}
	twoFactor := user2FAAuthTransportAdapter{auth: auth, users: users}

	site := func(id uint) context.Context {
		if id == 0 {
			return resellercontract.WithTenantContext(context.Background(), resellercontract.MainTenantContext("main.example.test"))
		}
		host := fmt.Sprintf("shop%d.example.test", id)
		return resellercontract.WithTenantContext(context.Background(), resellercontract.ResellerTenantContext(host, id, id*10, host))
	}
	const email = "same@example.com"
	ids := map[uint]uint{}
	for _, siteID := range []uint{0, 7, 8} {
		user, _, _, err := login.Register(site(siteID), email, fmt.Sprintf("Secret123-%d", siteID), "", "", true, false)
		if err != nil {
			t.Fatalf("register on site %d failed: %v", siteID, err)
		}
		if user.SiteResellerID != siteID {
			t.Fatalf("account must belong to site %d, got %d", siteID, user.SiteResellerID)
		}
		ids[siteID] = user.ID
		if _, _, _, err := login.Register(site(siteID), email, "Secret123-again", "", "", true, false); err == nil {
			t.Fatalf("duplicate registration on site %d must be rejected", siteID)
		}
	}
	if ids[0] == ids[7] || ids[7] == ids[8] {
		t.Fatalf("each site must own a separate account: %+v", ids)
	}
	if _, err := login.LoginStep1(site(8), email, "Secret123-7", false); err == nil {
		t.Fatalf("password of another site must not log in")
	}
	if _, err := twoFactor.CompleteLoginAfter2FA(site(8), ids[7], false); err == nil {
		t.Fatalf("2FA challenge of another site must not complete")
	}

	// 在 7 号站申请的重置码只能重置 7 号站的账号。
	if err := verify.SendVerifyCode(site(7), email, "reset", "zh-CN", ""); err != nil {
		t.Fatalf("send reset code failed: %v", err)
	}
	var code emailverificationdomain.Code
	if err := db.Where("purpose = ?", "reset").Last(&code).Error; err != nil {
		t.Fatalf("load reset code failed: %v", err)
	}
	if err := password.ResetPassword(site(0), email, code.Code, "Changed123"); err == nil {
		t.Fatalf("reset code of site 7 must not work on the main site")
	}
	if err := password.ResetPassword(site(7), email, code.Code, "Changed123"); err != nil {
		t.Fatalf("reset on site 7 failed: %v", err)
	}
	if _, err := login.LoginStep1(site(0), email, "Secret123-0", false); err != nil {
		t.Fatalf("main account must keep its own password: %v", err)
	}
	if _, err := login.LoginStep1(site(7), email, "Changed123", false); err != nil {
		t.Fatalf("site 7 account must use the new password: %v", err)
	}
}
