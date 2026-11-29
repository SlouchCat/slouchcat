package api

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/slouchcat/slouchcat/server/internal/model"
	"github.com/slouchcat/slouchcat/server/internal/notify"
	"github.com/slouchcat/slouchcat/server/internal/visibility"
	"github.com/slouchcat/slouchcat/server/internal/visibility/vistest"
)

// Guard test of sandbox mode at the API (concept 29 8.4, ADR 0057): the test messages and the
// Telegram link answer 409 sandbox on a server whose notify service runs in sandbox mode, before any
// sender is called; with the switch off they do not.
func TestSandboxNotifyRefusedAtTheAPI(t *testing.T) {
	t.Parallel()
	for _, sandbox := range []bool{false, true} {
		t.Run(fmt.Sprintf("sandbox=%v", sandbox), func(t *testing.T) {
			t.Parallel()
			pf := newProfileFixture(t)
			log := vistest.Logger()
			senders := &contractSenders{}
			svc := notify.New(pf.f.DB, visibility.New(pf.f.DB, log), log, notify.WithQueue(pf.queue),
				notify.WithSenders(notify.Senders{Email: senders, Push: senders, Telegram: senders}),
				notify.WithAttemptLimit(pf.a.AllowAttempt), notify.WithSandbox(sandbox))
			svc.SetConfig(&contractNotifyConfig{})
			pf.admin.WithEmailTester(svc)
			if _, err := pf.admin.UpdateSettings(context.Background(), model.AdminSettingsUpdate{Email: &model.EmailSettingsUpdate{
				Host: "mail.example.test", Port: 587, From: "slouchcat@example.test", TLS: "starttls"}}); err != nil {
				t.Fatal(err)
			}
			o := pf.opts
			o.Notify = svc
			h := NewHandler(o)
			if rec := send(t, h, http.MethodPut, BasePath+"/me/channels/email", "p18", `{"enabled":true,"events":["errors"]}`, nil); rec.Code != http.StatusOK {
				t.Fatalf("e-mail on: %d %s", rec.Code, rec.Body.String())
			}
			for _, c := range []struct{ op, path, body string }{
				{"testMyChannel", "/me/channels/email/test", ""},
				{"sendTestEmail", "/admin/settings/email/test", `{}`},
				{"createTelegramLink", "/me/channels/telegram/link", ""},
			} {
				rec := send(t, h, http.MethodPost, BasePath+c.path, "p18", c.body, nil)
				refused := rec.Code == http.StatusConflict && problemCode(t, rec) == "sandbox"
				if refused != sandbox || (!sandbox && rec.Code == http.StatusConflict) {
					t.Errorf("%s: %d %s", c.op, rec.Code, rec.Body.String())
				}
			}
			// Authorisation first (review C-6): a profile other than the primary one gets its 403
			// in sandbox mode too, not 409 sandbox.
			for _, path := range []string{"/me/channels/email/test", "/me/channels/telegram/link"} {
				if rec := send(t, h, http.MethodPost, BasePath+path, "p6", "", nil); rec.Code != http.StatusForbidden {
					t.Errorf("%s by a child profile: %d %s, want 403", path, rec.Code, rec.Body.String())
				}
			}
			want := 2 // the test message and the test mail
			if sandbox {
				want = 0
			}
			if mails := senders.sentMails(); len(mails) != want {
				t.Errorf("mails = %v, want %d", mails, want)
			}
		})
	}
}
