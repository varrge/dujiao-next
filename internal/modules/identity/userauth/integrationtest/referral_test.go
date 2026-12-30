package integrationtest

import (
	"context"
	"errors"
	"testing"

	"github.com/dujiao-next/internal/constants"
	invitecodedomain "github.com/dujiao-next/internal/modules/identity/invitecode/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userauthapp "github.com/dujiao-next/internal/modules/identity/userauth/application"
	userauthstore "github.com/dujiao-next/internal/modules/identity/userauth/infrastructure/gormstore"
	referralcontract "github.com/dujiao-next/internal/modules/referral/contract"
	referraldomain "github.com/dujiao-next/internal/modules/referral/domain"
	referralstore "github.com/dujiao-next/internal/modules/referral/infrastructure/gormstore"

	"gorm.io/gorm"
)

func setupReferralInviter(t *testing.T, svc *userauthapp.Service, db *gorm.DB) uint {
	t.Helper()
	if err := db.AutoMigrate(&referraldomain.Account{}, &referraldomain.Binding{}, &referraldomain.Policy{}); err != nil {
		t.Fatal(err)
	}
	inviter := userdomain.User{Email: "inviter@example.com", Status: constants.UserStatusActive, PasswordHash: "test"}
	if err := db.Create(&inviter).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&referraldomain.Account{UserID: inviter.ID, Code: "TEST1234"}).Error; err != nil {
		t.Fatal(err)
	}
	svc.SetAuthUnitOfWork(userauthstore.New(db).WithReferrals(referralstore.UseTransaction))
	store := referralstore.New(db)
	p := referraldomain.DefaultPolicy()
	p.Enabled = true
	if err := store.SetPolicy(p); err != nil {
		t.Fatal(err)
	}
	svc.SetReferralCodeChecker(store)
	return inviter.ID
}

func checkReferral(t *testing.T, db *gorm.DB, inviterID, inviteeID uint) {
	t.Helper()
	var binding referraldomain.Binding
	if err := db.Where("invitee_id = ?", inviteeID).First(&binding).Error; err != nil {
		t.Fatal(err)
	}
	if binding.InviterID != inviterID || binding.RewardPercent != 5 || binding.HoldHours != 24 || binding.OrderID != nil {
		t.Fatalf("unexpected referral: %+v", binding)
	}
}

func TestReferralRegistrationAndSiteBoundaries(t *testing.T) {
	svc, _, db := newRegistrationDomainPolicyAuthService(t)
	inviter := setupReferralInviter(t, svc, db)
	if err := svc.WithReferralCode("BAD").SendVerifyCode(context.Background(), "new@example.com", constants.VerifyPurposeRegister, constants.LocaleZhCN, ""); !errors.Is(err, referralcontract.ErrInvalidCode) {
		t.Fatalf("invalid referral should be rejected before email delivery: %v", err)
	}
	for _, accountSite := range []uint{0, 7} {
		if _, _, _, err := svc.ForSite(7, accountSite).WithReferralCode("TEST1234").Register("new@example.com", "Secret123", "", "", true, false); !errors.Is(err, referralcontract.ErrInvalidCode) {
			t.Fatalf("reseller signup accepted referral for account site %d: %v", accountSite, err)
		}
	}
	user, _, _, err := svc.WithReferralCode(" test1234 ").Register("new@example.com", "Secret123", "", "", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if user.InviteCodeID != nil {
		t.Fatal("referral used as a registration access code")
	}
	checkReferral(t, db, inviter, user.ID)
	if _, _, _, err := svc.Register("plain@example.com", "Secret123", "", "", true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.WithReferralCode("TEST1234").LoginStep1("plain@example.com", "Secret123", false); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&referraldomain.Binding{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("referral leaked into another request or login: count=%d err=%v", count, err)
	}
}

func TestReferralRequiresAccessCodeAndRollsBackWithRegistration(t *testing.T) {
	svc, db := setupInviteOnlyService(t)
	inviter := setupReferralInviter(t, svc, db)
	createInviteCode(t, db, "ACCESS", 1)
	if _, _, _, err := svc.WithReferralCode("TEST1234").Register("new@example.com", "Secret123", "", "", true, false); !errors.Is(err, userauthapp.ErrInviteCodeRequired) {
		t.Fatalf("referral bypassed invite-only registration: %v", err)
	}
	// Force the invalid code to be detected inside the transaction after the user's insert.
	svc.SetReferralCodeChecker(nil)
	if _, _, _, err := svc.WithReferralCode("INVALID").Register("new@example.com", "Secret123", "", "ACCESS", true, false); !errors.Is(err, referralcontract.ErrInvalidCode) {
		t.Fatalf("expected binding error, got %v", err)
	}
	var code invitecodedomain.InviteCode
	if err := db.Where("code = ?", "ACCESS").First(&code).Error; err != nil || code.UsedCount != 0 || countUsers(t, db) != 1 {
		t.Fatalf("access code or new account escaped rollback: %+v err=%v", code, err)
	}
	user, _, _, err := svc.WithReferralCode("TEST1234").Register("new@example.com", "Secret123", "", "ACCESS", true, false)
	if err != nil || user.InviteCodeID == nil || *user.InviteCodeID != code.ID {
		t.Fatalf("valid registration with both codes failed: %v", err)
	}
	checkReferral(t, db, inviter, user.ID)
}

func TestReferralSurvivesInviteTicketAndBotProvision(t *testing.T) {
	svc, db := setupInviteOnlyService(t)
	inviter := setupReferralInviter(t, svc, db)
	createInviteCode(t, db, "ACCESS", 3)
	for _, provider := range []string{"google", "telegram"} {
		t.Run(provider, func(t *testing.T) {
			login := func(code string) (*userauthapp.UserLoginResult, error) {
				auth := svc.WithReferralCode(code)
				if provider == "google" {
					return auth.LoginVerifiedGoogle(verifiedGoogleIdentity("new@gmail.com", "new-google-subject", true))
				}
				return auth.LoginVerifiedTelegram(tgIdentity("71001"))
			}
			start, err := login("TEST1234")
			if err != nil || !start.InviteRequired || start.InviteTicket == "" {
				t.Fatalf("expected pending invitation: %v", err)
			}
			done, err := svc.WithReferralCode("INVALID").CompleteInviteRegistration(context.Background(), start.InviteTicket, "ACCESS")
			if err != nil {
				t.Fatalf("failed to use signed referral: %v", err)
			}
			checkReferral(t, db, inviter, done.User.ID)
			next, err := login("INVALID")
			if err != nil || next.User.ID != done.User.ID {
				t.Fatalf("existing login should ignore new referral: %v", err)
			}
		})
	}
	botUser, _, created, err := svc.ProvisionTelegramChannelIdentity(userauthapp.TelegramChannelIdentityInput{
		ChannelUserID: "71002", InviteCode: "ACCESS", ReferralCode: "TEST1234",
	})
	if err != nil || !created {
		t.Fatalf("bot provisioning failed: %v", err)
	}
	checkReferral(t, db, inviter, botUser.ID)
}

func TestEnabledResellerRegistrationOnlyAcceptsItsOwnReferral(t *testing.T) {
	for _, accountSite := range []uint{0, 7} {
		svc, _, db := newRegistrationDomainPolicyAuthService(t)
		inviter := setupReferralInviter(t, svc, db)
		if accountSite != 0 {
			user := userdomain.User{SiteResellerID: 7, Email: "local@example.com", Status: constants.UserStatusActive, PasswordHash: "test"}
			if err := db.Create(&user).Error; err != nil {
				t.Fatal(err)
			}
			inviter = user.ID
		}
		site := referralstore.New(db).ForSite(7)
		p := referraldomain.DefaultPolicy()
		p.Enabled = true
		if err := site.SetPolicy(p); err != nil {
			t.Fatal(err)
		}
		a, err := site.Account(inviter, true)
		if err != nil {
			t.Fatal(err)
		}
		local := svc.ForSite(7, accountSite)
		if _, _, _, err := local.WithReferralCode("TEST1234").Register("local-new@example.com", "Secret123", "", "", true, false); !errors.Is(err, referralcontract.ErrInvalidCode) {
			t.Fatalf("accepted main site code: %v", err)
		}
		buyer, _, _, err := local.WithReferralCode(a.Code).Register("local-new@example.com", "Secret123", "", "", true, false)
		if err != nil {
			t.Fatal(err)
		}
		if buyer.SiteResellerID != accountSite || buyer.RegisteredResellerID != 7 {
			t.Fatal("registration scope lost")
		}
		rows, count, err := site.Bindings(referralcontract.Filter{UserID: inviter, Page: 1, PageSize: 10})
		if err != nil || count != 1 || rows[0].InviteeID != buyer.ID {
			t.Fatalf("registration did not bind to the store: %v %v", rows, err)
		}
	}
}
