package secretmessage_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/jarcoal/httpmock"
	"github.com/joshiatharva93/psstmsg/pkg/secretmessage"
	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"
	"golang.org/x/oauth2"
)

var _ = Describe("/auth/slack/callback", func() {
	var mr *miniredis.Miniredis
	var store *secretmessage.RedisStore
	ctx := context.Background()
	var ctl *secretmessage.PublicController
	var router *gin.Engine
	var serverResponse *httptest.ResponseRecorder
	var callbackURI string
	var callbackHeaders = make(map[string]string)
	var teamID = "T0000001"
	var teamName = "foobar"
	var accessToken = "xoxb-foobar"
	var scopes = "scope1,scope2,scope3"
	BeforeEach(func() {
		httpmock.Activate()
		mr, store = newTestStore()
		ctl = secretmessage.NewController(
			secretmessage.Config{
				SkipSignatureValidation: true,
				SiteURL:                 "https://psstmsg.com",
				OauthConfig: &oauth2.Config{
					ClientID:     "myclientID",
					ClientSecret: "myClientSecret",
					RedirectURL:  "https://localhost/foo",
					Scopes:       []string{"anyscope", "anotherscope"},
					Endpoint: oauth2.Endpoint{
						AuthURL:  "https://testingslack.com/oauth/v2/authorize",
						TokenURL: "https://testingslack.com/api/oauth.v2.access",
					},
				},
			},
			store,
			nil,
		)
		callbackURI = "/auth/slack/callback"
		// error=access_denied&state=7wos7tXr2zj9t7oU3mXGK7
		// code=foo
	})

	JustBeforeEach(func() {
		// creation of objects
		router = ctl.ConfigureRoutes()
		// Call our server route!
		serverResponse = doHttpRequest(router, nil, callbackHeaders, "GET", callbackURI)
	})
	AfterEach(func() {
		httpmock.DeactivateAndReset()
		mr.Close()
	})
	Context("on happy path", func() {
		BeforeEach(func() {
			callbackHeaders["Cookie"] = "state=abc;"
			callbackURI = "/auth/slack/callback?state=abc&code=123"
			httpmock.RegisterResponder("POST", "https://testingslack.com/api/oauth.v2.access", httpmock.NewJsonResponderOrPanic(200, OauthToken{
				AccessToken: accessToken,
				Scope:       scopes,
				Team: struct {
					Name string `json:"name"`
					ID   string `json:"id"`
				}{
					Name: teamName,
					ID:   teamID,
				},
			}))
		})
		Context("when team does not exist in store", func() {
			It("redirects to success page and saves the team", func() {
				team, err := store.GetTeam(ctx, teamID)
				Expect(err).NotTo(HaveOccurred())
				Expect(team.AccessToken).To(Equal(accessToken))
				Expect(team.Name).To(Equal(teamName))
				Expect(team.Scope).To(Equal(scopes))
				Expect(team.CreatedAt).To(BeTemporally("~", time.Now(), time.Minute))
				stored := mr.HGet("psst:team:"+teamID, "access_token")
				Expect(stored).To(HavePrefix("v1:"))
				Expect(stored).NotTo(ContainSubstring(accessToken))
				Expect(serverResponse.Code).To(Equal(http.StatusFound))
				Expect(serverResponse.Result().Header.Get("Location")).To(Equal("https://psstmsg.com/success"))
			})
		})
		Context("when team already exists in store", func() {
			createdAt := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
			BeforeEach(func() {
				mr.HSet("psst:team:"+teamID, "access_token", "xoxb-old", "created_at", createdAt)
			})
			It("updates the token and keeps the original created_at", func() {
				team, err := store.GetTeam(ctx, teamID)
				Expect(err).NotTo(HaveOccurred())
				Expect(team.AccessToken).To(Equal(accessToken))
				Expect(team.CreatedAt.Format(time.RFC3339)).To(Equal(createdAt))
				Expect(serverResponse.Code).To(Equal(http.StatusFound))
				Expect(serverResponse.Result().Header.Get("Location")).To(MatchRegexp(`/success`))
			})
		})

	})

	Context("when state cookie doesn't match state query-string ", func() {
		BeforeEach(func() {
			callbackHeaders["Cookie"] = "state=nope;"
			callbackURI = "/auth/slack/callback?state=abc"
		})
		It("redirects to error page", func() {
			Expect(serverResponse.Code).To(Equal(http.StatusFound))
			Expect(serverResponse.Result().Header.Get("Location")).To(MatchRegexp(`/error`))
		})
	})

	Context("when state cookie missing", func() {
		BeforeEach(func() {
			callbackHeaders["Cookie"] = "foo=bar;"
			callbackURI = "/auth/slack/callback?state=abc"
		})
		It("redirects to error page", func() {
			Expect(serverResponse.Code).To(Equal(http.StatusFound))
			Expect(serverResponse.Result().Header.Get("Location")).To(MatchRegexp(`/error`))
		})
	})

	Context("when state query-string param missing", func() {
		BeforeEach(func() {
			callbackHeaders["Cookie"] = "state=abc;"
			callbackURI = "/auth/slack/callback"
		})
		It("redirects to error page", func() {
			Expect(serverResponse.Code).To(Equal(http.StatusFound))
			Expect(serverResponse.Result().Header.Get("Location")).To(MatchRegexp(`/error`))
		})
	})

	Context("when token parse error", func() {
		BeforeEach(func() {
			callbackHeaders["Cookie"] = "state=abc;"
			callbackURI = "/auth/slack/callback?state=abc"
			httpmock.RegisterResponder("POST", "https://testingslack.com/api/oauth.v2.access", httpmock.NewJsonResponderOrPanic(200, OauthToken{
				AccessToken: accessToken,
				// Team is missing
			}))
		})
		It("redirects to error page", func() {
			Expect(serverResponse.Code).To(Equal(http.StatusFound))
			Expect(serverResponse.Result().Header.Get("Location")).To(MatchRegexp(`/error`))
		})
	})

	Context("when http error from Slack on Token Exchange", func() {
		BeforeEach(func() {
			callbackHeaders["Cookie"] = "state=abc;"
			callbackURI = "/auth/slack/callback?state=abc"
			httpmock.RegisterResponder("POST", "https://testingslack.com/api/oauth.v2.access", httpmock.NewStringResponder(503, "something bad happened"))
		})
		It("redirects to error page", func() {
			Expect(serverResponse.Code).To(Equal(http.StatusFound))
			Expect(serverResponse.Result().Header.Get("Location")).To(MatchRegexp(`/error`))
		})
	})

})
