package secretmessage_test

import (
	"context"
	"net/http"
	"net/url"
	"sync"

	"github.com/alicebob/miniredis/v2"
	"github.com/jarcoal/httpmock"
	"github.com/joshiatharva93/psstmsg/pkg/secretmessage"
	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"
	"golang.org/x/oauth2"
)

var _ = Describe("install notifications", func() {
	const (
		ownerTeam    = "TOWNER"
		ownerToken   = "xoxb-owner"
		notifyChan   = "CINSTALLS"
		installTeam  = "T0000009"
		postMessage  = "https://slack.com/api/chat.postMessage"
		tokenURL     = "https://testingslack.com/api/oauth.v2.access"
		callbackPath = "/auth/slack/callback?state=abc&code=123"
	)
	var (
		mr       *miniredis.Miniredis
		store    *secretmessage.RedisStore
		ctl      *secretmessage.PublicController
		mu       sync.Mutex
		posted   []url.Values
		notifyOn bool
		ctx      = context.Background()
	)

	posts := func() []url.Values {
		mu.Lock()
		defer mu.Unlock()
		return append([]url.Values(nil), posted...)
	}

	BeforeEach(func() {
		notifyOn = true
		posted = nil
		httpmock.Activate()
		mr, store = newTestStore()
		Expect(store.SaveTeam(ctx, &secretmessage.Team{ID: ownerTeam, AccessToken: ownerToken, Name: "Owner HQ"})).To(Succeed())

		httpmock.RegisterResponder("POST", tokenURL, httpmock.NewJsonResponderOrPanic(200, map[string]any{
			"access_token": "xoxb-new",
			"scope":        "chat:write,commands",
			"team":         map[string]string{"id": installTeam, "name": "Acme <Corp>"},
		}))
		httpmock.RegisterResponder("POST", postMessage, func(req *http.Request) (*http.Response, error) {
			_ = req.ParseForm()
			mu.Lock()
			posted = append(posted, req.PostForm)
			mu.Unlock()
			return httpmock.NewStringResponse(200, `{"ok":true,"channel":"CINSTALLS","ts":"1.1"}`), nil
		})
	})

	JustBeforeEach(func() {
		conf := secretmessage.Config{
			SkipSignatureValidation: true,
			SiteURL:                 "https://psstmsg.com",
			OauthConfig: &oauth2.Config{
				ClientID: "id", ClientSecret: "secret", RedirectURL: "https://localhost/cb",
				Endpoint: oauth2.Endpoint{AuthURL: "https://testingslack.com/oauth/v2/authorize", TokenURL: tokenURL},
			},
		}
		if notifyOn {
			conf.NotifyTeamID = ownerTeam
			conf.NotifyChannelID = notifyChan
		}
		ctl = secretmessage.NewController(conf, store, nil)
		resp := doHttpRequest(ctl.ConfigureRoutes(), nil, map[string]string{"Cookie": "state=abc;"}, "GET", callbackPath)
		Expect(resp.Code).To(Equal(http.StatusFound))
	})

	AfterEach(func() {
		httpmock.DeactivateAndReset()
		mr.Close()
	})

	Context("when a new workspace installs", func() {
		It("posts to the owner's channel with the owner's token and the install count", func() {
			Eventually(posts).Should(HaveLen(1))
			p := posts()[0]
			Expect(p.Get("channel")).To(Equal(notifyChan))
			Expect(p.Get("token")).To(Equal(ownerToken))
			Expect(p.Get("text")).To(ContainSubstring("New workspace: *Acme &lt;Corp&gt;*"))
			Expect(p.Get("text")).To(ContainSubstring("*2* in total, 8 to go"))
		})
	})

	Context("when a workspace reinstalls", func() {
		BeforeEach(func() {
			Expect(store.SaveTeam(ctx, &secretmessage.Team{ID: installTeam, AccessToken: "xoxb-old", Name: "Acme"})).To(Succeed())
		})
		It("says it was a reinstall", func() {
			Eventually(posts).Should(HaveLen(1))
			Expect(posts()[0].Get("text")).To(ContainSubstring("reinstalled Psst"))
		})
	})

	Context("when notifications aren't configured", func() {
		BeforeEach(func() { notifyOn = false })
		It("posts nothing", func() {
			Consistently(posts, "200ms").Should(BeEmpty())
		})
	})
})
