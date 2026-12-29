package secretmessage_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"

	"context"
	"github.com/gin-gonic/gin"
	"github.com/jarcoal/httpmock"
	"github.com/joshiatharva93/psstmsg/pkg/secretmessage"
	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/slack-go/slack"
)

var _ = Describe("/psst", func() {
	responseURL := "https://fake-webhooks.fakeslack.com/response_url_1"
	teamID := "T1234ABCD"
	accessToken := "xoxb-1234"
	var requestBody = url.Values{}
	var mr *miniredis.Miniredis
	var store *secretmessage.RedisStore
	ctx := context.Background()
	var ctl *secretmessage.PublicController
	var router *gin.Engine
	var serverResponse *httptest.ResponseRecorder

	BeforeEach(func() {
		requestBody = url.Values{
			"command":         []string{"/psst"},
			"team_domain":     []string{"myteam"},
			"enterprise_id":   []string{"E0001"},
			"enterprise_name": []string{"Globular%20Construct%20Inc"},
			"channel_id":      []string{"C1234ABCD"},
			"text":            []string{"this is my secret"},
			"team_id":         []string{teamID},
			"user_id":         []string{"U1234ABCD"},
			"user_name":       []string{"imafish"},
			"response_url":    []string{responseURL},
			"token":           []string{accessToken},
			"channel_name":    []string{"fishbowl"},
			"trigger_id":      []string{"0000000000.1111111111.222222222222aaaaaaaaaaaaaa"},
		}

		httpmock.Activate()
		mr, store = newTestStore()
		ctl = secretmessage.NewController(
			secretmessage.Config{SkipSignatureValidation: true},
			store,
			nil,
		)
	})
	JustBeforeEach(func() {
		router = ctl.ConfigureRoutes()
		serverResponse = doHttpRequest(router, strings.NewReader(requestBody.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, "POST", "/slash")
	})

	AfterEach(func() {
		httpmock.DeactivateAndReset()
		mr.Close()
	})

	Context("on happy path with team and access token present in DB", func() {
		BeforeEach(func() {
			httpmock.RegisterResponder("POST", responseURL, httpmock.NewStringResponder(200, `ok`))
			Expect(store.SaveTeam(ctx, &secretmessage.Team{ID: teamID, AccessToken: accessToken})).To(Succeed())
		})
		It("should have a zero byte body", func() {
			b, _ := io.ReadAll(serverResponse.Body)
			Expect(len(b)).To(BeZero())
		})
		It("should respond with 200", func() {
			Expect(serverResponse.Code).To(Equal(http.StatusOK))
		})
		It("should POST to Slack at responseURL exactly once", func() {
			Expect(httpmock.GetTotalCallCount()).To(Equal(1))
		})
		It("should store the encrypted message with a 7 day TTL", func() {
			var secretKeys []string
			for _, k := range mr.Keys() {
				if strings.HasPrefix(k, "psst:secret:") {
					secretKeys = append(secretKeys, k)
				}
			}
			Expect(secretKeys).To(HaveLen(1))
			Expect(secretKeys[0]).To(MatchRegexp(`^psst:secret:[a-f0-9]{64}$`))
			val, _ := mr.Get(secretKeys[0])
			Expect(val).To(MatchRegexp(`^v2:[a-f0-9]{1,}$`))
			Expect(val).NotTo(ContainSubstring("this is my secret"))
			Expect(mr.TTL(secretKeys[0])).To(BeNumerically("~", 7*24*time.Hour, time.Minute))
		})
	})
	Context("with shutdown notice configured via survey link", func() {
		var capturedMessage slack.Message
		BeforeEach(func() {
			ctl = secretmessage.NewController(
				secretmessage.Config{
					SkipSignatureValidation: true,
					SurveyLink:              "https://psstmsg.com",
				},
				store,
				nil,
			)
			httpmock.RegisterResponder("POST", responseURL, func(req *http.Request) (*http.Response, error) {
				body, _ := io.ReadAll(req.Body)
				json.Unmarshal(body, &capturedMessage)
				return httpmock.NewStringResponse(200, "ok"), nil
			})
			Expect(store.SaveTeam(ctx, &secretmessage.Team{ID: teamID, AccessToken: accessToken})).To(Succeed())
		})
		It("should include the shutdown notice in the envelope footer", func() {
			Expect(len(capturedMessage.Attachments)).To(BeNumerically(">", 0))
			Expect(capturedMessage.Attachments[0].Footer).To(ContainSubstring(secretmessage.DefaultShutdownNoticeMessage))
			Expect(capturedMessage.Attachments[0].Footer).To(ContainSubstring("https://psstmsg.com"))
		})
	})

	Context("on happy path with team not in DB", func() {
		BeforeEach(func() {
			httpmock.RegisterResponder("POST", responseURL, httpmock.NewStringResponder(200, `ok`))
			_, err := store.GetTeam(ctx, teamID)
			Expect(err).To(MatchError(secretmessage.ErrNotFound))
		})
		It("should have a zero byte body", func() {
			b, _ := io.ReadAll(serverResponse.Body)
			Expect(len(b)).To(BeZero())
		})
		It("should respond with 200", func() {
			Expect(serverResponse.Code).To(Equal(http.StatusOK))
		})
		It("should POST to Slack at responseURL exactly twice", func() {
			Expect(httpmock.GetTotalCallCount()).To(BeEquivalentTo(2))
		})
	})

	Context("on store error saving secret", func() {
		BeforeEach(func() {
			// Stop Redis early to force an error
			mr.Close()
		})
		It("should return a useful error message", func() {
			var msg slack.Message
			b, _ := io.ReadAll(serverResponse.Body)
			json.Unmarshal(b, &msg)
			Expect(msg.Attachments[0].Text).To(MatchRegexp(`An error occurred`))
		})
		It("should respond with 200", func() {
			Expect(serverResponse.Code).To(Equal(http.StatusOK))
		})
	})

	Context("on empty text given", func() {
		BeforeEach(func() {
			requestBody = url.Values{
				"command":         []string{"/psst"},
				"team_domain":     []string{"myteam"},
				"enterprise_id":   []string{"E0001"},
				"enterprise_name": []string{"Globular%20Construct%20Inc"},
				"channel_id":      []string{"C1234ABCD"},
				"text":            []string{""},
				"team_id":         []string{teamID},
				"user_id":         []string{"U1234ABCD"},
				"user_name":       []string{"imafish"},
				"response_url":    []string{responseURL},
				"token":           []string{"xoxb-1234"},
				"channel_name":    []string{"fishbowl"},
				"trigger_id":      []string{"0000000000.1111111111.222222222222aaaaaaaaaaaaaa"},
			}
			Expect(store.SaveTeam(ctx, &secretmessage.Team{ID: teamID, AccessToken: accessToken})).To(Succeed())

			httpmock.RegisterResponder("POST", "https://slack.com/api/views.open", httpmock.NewStringResponder(200, `{"ok": true}`))
		})
		It("should POST to views.open", func() {
			Expect(httpmock.GetTotalCallCount()).To(Equal(1))
		})
		It("should respond with 200", func() {
			Expect(serverResponse.Code).To(Equal(http.StatusOK))
		})
	})
	Context("on empty text given and the workspace isn't installed", func() {
		BeforeEach(func() {
			requestBody.Set("text", "")
			httpmock.RegisterResponder("POST", "https://slack.com/api/views.open", httpmock.NewStringResponder(200, `{"ok": true}`))
			httpmock.RegisterResponder("POST", responseURL, httpmock.NewStringResponder(200, `ok`))
		})
		It("responds once with an empty 200 ack", func() {
			Expect(serverResponse.Code).To(Equal(http.StatusOK))
			Expect(serverResponse.Body.Len()).To(BeZero())
		})
		It("asks the user to reinstall instead of opening the form", func() {
			info := httpmock.GetCallCountInfo()
			Expect(info["POST https://slack.com/api/views.open"]).To(Equal(0))
			Expect(info["POST "+responseURL]).To(Equal(1))
		})
	})
	Context("on error sending responseURL POST msg to slack", func() {
		BeforeEach(func() {
			httpmock.RegisterResponder("POST", responseURL, httpmock.NewStringResponder(503, `ok`))
		})
		It("should return a useful error message", func() {
			var msg slack.Message
			b, _ := io.ReadAll(serverResponse.Body)
			json.Unmarshal(b, &msg)
			Expect(msg.Attachments[0].Text).To(MatchRegexp(`An error occurred`))
		})
		It("should respond with 200", func() {
			Expect(serverResponse.Code).To(Equal(http.StatusOK))
		})
	})
})
