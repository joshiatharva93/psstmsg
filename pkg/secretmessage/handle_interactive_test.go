package secretmessage_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/jarcoal/httpmock"
	"github.com/joshiatharva93/psstmsg/pkg/secretmessage"
	"github.com/joshiatharva93/psstmsg/pkg/secretmessage/actions"
	. "github.com/onsi/ginkgo"
	. "github.com/onsi/gomega"
	"github.com/slack-go/slack"
)

var _ = Describe("/interactive", func() {
	var mr *miniredis.Miniredis
	var store *secretmessage.RedisStore
	ctx := context.Background()
	var ctl *secretmessage.PublicController
	var router *gin.Engine
	var serverResponse *httptest.ResponseRecorder
	secretID := "monkey"
	secretIDHashed := "000c285457fc971f862a79b786476c78812c8897063c6fa9c045f579a3b2d63f"
	encryptedPayload := "30303030303030303030303029c9922a9be75ba2e6be5afd32d19387baea51fa577c0c51dc9809a54adb9085490f109237d15a3262a585"

	Describe("Get Secret", func() {
		interactionPayload := slack.InteractionCallback{
			CallbackID: fmt.Sprintf("%s:%v", actions.ReadMessage, secretID),
		}
		interactionBytes, err := json.Marshal(interactionPayload)
		if err != nil {
			panic(err)
		}
		requestBody := url.Values{
			"payload": []string{string(interactionBytes)},
		}

		BeforeEach(func() {
			mr, store = newTestStore()
			ctl = secretmessage.NewController(
				secretmessage.Config{SkipSignatureValidation: true},
				store,
				nil,
			)
		})
		JustBeforeEach(func() {
			router = ctl.ConfigureRoutes()
			serverResponse = doHttpRequest(router, strings.NewReader(requestBody.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, "POST", "/interactive")
		})
		AfterEach(func() {
			mr.Close()
		})

		Context("on happy path", func() {
			BeforeEach(func() {
				Expect(store.SaveSecret(ctx, &secretmessage.Secret{ID: secretIDHashed, Value: encryptedPayload, ExpiresAt: time.Now().Add(time.Hour)})).To(Succeed())
			})
			It("should return decrypted secret", func() {
				var msg slack.Message
				b, _ := io.ReadAll(serverResponse.Body)
				json.Unmarshal(b, &msg)
				Expect(serverResponse.Code).To(Equal(http.StatusOK))
				Expect(msg.Attachments[0].Text).To(MatchRegexp(`the password is baseball123`))
			})
			It("should delete secret from the store", func() {
				Expect(mr.Exists("psst:secret:" + secretIDHashed)).To(BeFalse())
			})
		})
		Context("on happy path with shutdown notice", func() {
			BeforeEach(func() {
				ctl = secretmessage.NewController(
					secretmessage.Config{
						SkipSignatureValidation: true,
						SurveyLink:              "https://psstmsg.com",
					},
					store,
					nil,
				)
				Expect(store.SaveSecret(ctx, &secretmessage.Secret{ID: secretIDHashed, Value: encryptedPayload, ExpiresAt: time.Now().Add(time.Hour)})).To(Succeed())
			})
			It("should include shutdown notice in footer", func() {
				var msg slack.Message
				b, _ := io.ReadAll(serverResponse.Body)
				json.Unmarshal(b, &msg)
				Expect(serverResponse.Code).To(Equal(http.StatusOK))
				Expect(msg.Attachments[0].Footer).To(ContainSubstring(secretmessage.DefaultShutdownNoticeMessage))
			})
		})

		Context("on secret not found in store", func() {
			It("should return error message", func() {
				var msg slack.Message
				b, _ := io.ReadAll(serverResponse.Body)
				json.Unmarshal(b, &msg)
				Expect(serverResponse.Code).To(Equal(http.StatusOK))
				Expect(msg.Attachments[0].Text).To(MatchRegexp(`This Secret has already been retrieved or has expired`))
				Expect(msg.DeleteOriginal).To(BeTrue())
			})
		})
		Context("on secret expired", func() {
			BeforeEach(func() {
				Expect(store.SaveSecret(ctx, &secretmessage.Secret{ID: secretIDHashed, Value: encryptedPayload, ExpiresAt: time.Now().Add(time.Hour)})).To(Succeed())
				mr.FastForward(time.Hour + time.Second)
			})
			It("should return the not-found message", func() {
				var msg slack.Message
				b, _ := io.ReadAll(serverResponse.Body)
				json.Unmarshal(b, &msg)
				Expect(serverResponse.Code).To(Equal(http.StatusOK))
				Expect(msg.Attachments[0].Text).To(MatchRegexp(`This Secret has already been retrieved or has expired`))
				Expect(msg.DeleteOriginal).To(BeTrue())
			})
		})
		Context("on store error", func() {
			BeforeEach(func() {
				// force an error by stopping Redis
				mr.Close()
			})
			It("should return error message", func() {
				var msg slack.Message
				b, _ := io.ReadAll(serverResponse.Body)
				json.Unmarshal(b, &msg)
				Expect(serverResponse.Code).To(Equal(http.StatusOK))
				Expect(msg.Attachments[0].Text).To(MatchRegexp(`An error occurred attempting to retrieve secret`))
				Expect(msg.DeleteOriginal).To(BeFalse())
			})
		})
	})

	Describe("Delete Secret", func() {
		interactionPayload := slack.InteractionCallback{
			CallbackID: fmt.Sprintf("%s:%v", actions.DeleteMessage, secretID),
		}
		interactionBytes, err := json.Marshal(interactionPayload)
		if err != nil {
			log.Fatal(err)
		}
		requestBody := url.Values{
			"payload": []string{string(interactionBytes)},
		}

		BeforeEach(func() {
			// Configuration
			mr, store = newTestStore()
			ctl = secretmessage.NewController(
				secretmessage.Config{SkipSignatureValidation: true},
				store,
				nil,
			)
		})
		JustBeforeEach(func() {
			// creation of objects
			router = ctl.ConfigureRoutes()
			serverResponse = doHttpRequest(router, strings.NewReader(requestBody.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, "POST", "/interactive")
		})
		AfterEach(func() {
			mr.Close()
		})

		Context("on happy path", func() {
			It("should return deleteOriginal", func() {
				var msg slack.Message
				b, _ := io.ReadAll(serverResponse.Body)
				json.Unmarshal(b, &msg)
				Expect(serverResponse.Code).To(Equal(http.StatusOK))
				Expect(msg.DeleteOriginal).To(BeTrue())
			})
		})
	})

	Describe("Modal Submit", func() {
		// setup httpmock for responseURl from privatemetadata
		responseURL := "https://hooks.slack.com/actions/T00000000/1234567890/abcdefghijklmnopqrstuvwxyz"

		interactionPayload := slack.InteractionCallback{
			Type: slack.InteractionTypeViewSubmission,
			View: slack.View{
				PrivateMetadata: responseURL,
				Type:            "modal",
				CallbackID:      "test_modal_submit",
				State: &slack.ViewState{
					Values: map[string]map[string]slack.BlockAction{
						"secret_text_input": {
							"secret_text_input": slack.BlockAction{
								Value: "example secret text",
							},
						},
						"expiry_date_input": {
							"expiry_date_input": slack.BlockAction{
								SelectedDate: time.Now().UTC().Format("2006-01-02"),
							},
						},
					},
				},
			},
		}
		interactionBytes, err := json.Marshal(interactionPayload)
		if err != nil {
			log.Fatal(err)
		}
		requestBody := url.Values{
			"payload": []string{string(interactionBytes)},
		}

		BeforeEach(func() {
			// Configuration
			httpmock.Activate()

			mr, store = newTestStore()
			ctl = secretmessage.NewController(
				secretmessage.Config{SkipSignatureValidation: true},
				store,
				nil,
			)

		})
		JustBeforeEach(func() {
			// creation of objects
			router = ctl.ConfigureRoutes()
			serverResponse = doHttpRequest(router, strings.NewReader(requestBody.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, "POST", "/interactive")
		})
		AfterEach(func() {
			httpmock.DeactivateAndReset()
			mr.Close()
		})

		Context("on happy path", func() {
			BeforeEach(func() {
				httpmock.RegisterResponder("POST", responseURL, httpmock.NewStringResponder(200, `ok`))

			})
			It("should return 200", func() {
				Expect(serverResponse.Code).To(Equal(http.StatusOK))
			})
			It("should keep a secret picked for today until the end of the day", func() {
				keys := secretKeys(mr)
				Expect(keys).To(HaveLen(1))
				endOfDay := time.Now().UTC().Truncate(24 * time.Hour).Add(24*time.Hour - time.Second)
				Expect(mr.TTL(keys[0])).To(BeNumerically("~", time.Until(endOfDay), 5*time.Second))
			})
		})
	})
	Describe("Modal Submit validation", func() {
		responseURL := "https://hooks.slack.com/actions/T00000000/1234567890/abcdefghijklmnopqrstuvwxyz"
		var pickedDate string

		BeforeEach(func() {
			httpmock.Activate()
			httpmock.RegisterResponder("POST", responseURL, httpmock.NewStringResponder(200, `ok`))
			mr, store = newTestStore()
			ctl = secretmessage.NewController(secretmessage.Config{SkipSignatureValidation: true}, store, nil)
		})
		JustBeforeEach(func() {
			payload := slack.InteractionCallback{
				Type: slack.InteractionTypeViewSubmission,
				View: slack.View{
					PrivateMetadata: responseURL,
					Type:            "modal",
					CallbackID:      "test_modal_submit",
					State: &slack.ViewState{Values: map[string]map[string]slack.BlockAction{
						"secret_text_input": {"secret_text_input": slack.BlockAction{Value: "example secret text"}},
						"expiry_date_input": {"expiry_date_input": slack.BlockAction{SelectedDate: pickedDate}},
					}},
				},
			}
			b, err := json.Marshal(payload)
			Expect(err).NotTo(HaveOccurred())
			body := url.Values{"payload": []string{string(b)}}
			router = ctl.ConfigureRoutes()
			serverResponse = doHttpRequest(router, strings.NewReader(body.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, "POST", "/interactive")
		})
		AfterEach(func() {
			httpmock.DeactivateAndReset()
			mr.Close()
		})

		Context("when the picked date is in the past", func() {
			BeforeEach(func() { pickedDate = time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02") })
			It("keeps the modal open with an error on the date field", func() {
				Expect(serverResponse.Code).To(Equal(http.StatusOK))
				Expect(serverResponse.Body.String()).To(ContainSubstring(`"response_action":"errors"`))
				Expect(serverResponse.Body.String()).To(ContainSubstring(`"expiry_date_input":"Pick today or a later date."`))
			})
			It("stores nothing and posts nothing", func() {
				Expect(mr.Keys()).To(BeEmpty())
				Expect(httpmock.GetTotalCallCount()).To(Equal(0))
			})
		})

		Context("when no date is picked", func() {
			BeforeEach(func() { pickedDate = "" })
			It("uses the default 7 day expiry", func() {
				Expect(serverResponse.Code).To(Equal(http.StatusOK))
				keys := secretKeys(mr)
				Expect(keys).To(HaveLen(1))
				Expect(mr.TTL(keys[0])).To(BeNumerically("~", 7*24*time.Hour, time.Minute))
			})
		})

		Context("when the store is down", func() {
			BeforeEach(func() {
				pickedDate = time.Now().UTC().Format("2006-01-02")
				mr.Close()
			})
			It("keeps the modal open with an error instead of a 500", func() {
				Expect(serverResponse.Code).To(Equal(http.StatusOK))
				Expect(serverResponse.Body.String()).To(ContainSubstring(`"secret_text_input":"Sorry, something went wrong`))
			})
		})
	})
})
