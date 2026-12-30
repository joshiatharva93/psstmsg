package secretmessage

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/slack-go/slack"
)

func TestSplitText(t *testing.T) {
	if got := splitText("", 3); len(got) != 0 {
		t.Errorf("empty text: got %q", got)
	}
	got := splitText("aé😀bcdé", 3)
	want := []string{"aé😀", "bcd", "é"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("splitText = %q, want %q", got, want)
	}
}

func TestRevealedMessageSplitsLongSecrets(t *testing.T) {
	secret := strings.Repeat("é", 7001)
	msg := revealedMessage(secret, "")
	var joined strings.Builder
	sections := 0
	for _, b := range msg.Attachments[0].Blocks.BlockSet {
		s, ok := b.(*slack.SectionBlock)
		if !ok || s.Text.Type != slack.PlainTextType {
			continue
		}
		sections++
		if n := utf8.RuneCountInString(s.Text.Text); n > maxSectionText {
			t.Errorf("section has %d characters, limit %d", n, maxSectionText)
		}
		joined.WriteString(s.Text.Text)
	}
	if sections != 3 || joined.String() != secret {
		t.Errorf("got %d sections, text intact: %v", sections, joined.String() == secret)
	}
	if _, err := json.Marshal(msg); err != nil {
		t.Fatal(err)
	}
}

func TestEnvelopeEscapesUserName(t *testing.T) {
	msg := envelopeMessage("<!channel> *bob*", "id", time.Now(), "https://psstmsg.com", "")
	b, _ := json.Marshal(msg)
	if strings.Contains(string(b), "<!channel>") {
		t.Errorf("user name must not be able to ping the channel: %s", b)
	}
}
