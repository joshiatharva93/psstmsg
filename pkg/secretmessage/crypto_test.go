package secretmessage

import (
	"bytes"
	"encoding/hex"
	"reflect"
	"strings"
	"testing"
)

func Test_hash(t *testing.T) {
	type args struct {
		s string
	}
	tests := []struct {
		name string
		args args
		want string
	}{
		{
			name: "should return sha256 hash as hex",
			args: args{
				s: "my input string",
			},
			want: "9baecb53f4696b523d6de5c1e1942387383ecaf667c229602a12b79314a618e5",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hash(tt.args.s); got != tt.want {
				t.Errorf("hash() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_deriveCryptoKeyLegacy(t *testing.T) {
	want, _ := hex.DecodeString("8af774dc91d8be77e2baccfb8856c103")
	if got := deriveCryptoKeyLegacy("my input string"); !reflect.DeepEqual(got, want) {
		t.Errorf("deriveCryptoKeyLegacy() = %x, want %x", got, want)
	}
}

func Test_deriveKeyV2(t *testing.T) {
	k, err := deriveKeyV2("my input string")
	if err != nil || len(k) != 32 {
		t.Fatalf("deriveKeyV2() = %x, %v; want a 32-byte key", k, err)
	}
	if reflect.DeepEqual(k[:16], deriveCryptoKeyLegacy("my input string")) {
		t.Error("v2 key must not be the MD5 key")
	}
	if hex.EncodeToString(k) == hash("my input string") {
		t.Error("v2 key must not equal the stored lookup hash")
	}
}

func Test_v2RoundTripAndFormat(t *testing.T) {
	enc, err := encryptWithReader(bytes.NewReader([]byte("000000000000")), "the password is baseball123", "monkey")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "v2:") {
		t.Fatalf("new secrets must use v2, got %q", enc)
	}
	got, err := decrypt(enc, "monkey")
	if err != nil || got != "the password is baseball123" {
		t.Fatalf("decrypt(v2) = %q, %v", got, err)
	}
	if _, err := decrypt(enc, "wrong"); err == nil {
		t.Error("wrong secret ID must not decrypt")
	}
	// A v2 ciphertext with its prefix stripped must not open through the legacy path.
	if _, err := decrypt(strings.TrimPrefix(enc, "v2:"), "monkey"); err == nil {
		t.Error("v2 ciphertext must not decrypt as legacy")
	}
}

func Test_decryptRejectsShortInput(t *testing.T) {
	for _, in := range []string{"00", "v2:00", "v2:"} {
		if _, err := decrypt(in, "monkey"); err == nil {
			t.Errorf("decrypt(%q) should fail", in)
		}
	}
}

func Test_decrypt(t *testing.T) {
	type args struct {
		input      string
		passphrase string
	}
	tests := []struct {
		name    string
		args    args
		want    string
		wantErr bool
	}{
		{
			name: "decrypts legacy (MD5-key) secrets sent before v2",
			args: args{
				input:      "30303030303030303030303029c9922a9be75ba2e6be5afd32d19387baea51fa577c0c51dc9809a54adb9085490f109237d15a3262a585",
				passphrase: "monkey",
			},
			want: "the password is baseball123",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := decrypt(tt.args.input, tt.args.passphrase)
			if (err != nil) != tt.wantErr {
				t.Errorf("decrypt() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("decrypt() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_encrypt_decrypt(t *testing.T) {
	type args struct {
		input      string
		passphrase string
	}
	tests := []struct {
		name    string
		args    args
		want    string
		wantErr bool
	}{
		{
			name: "Successful encryption and decryption",
			args: args{
				input:      "this is my secret",
				passphrase: "my passphrase",
			},
			want: "this is my secret",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encrypted, err := encrypt(tt.args.input, tt.args.passphrase)
			got, err := decrypt(encrypted, tt.args.passphrase)
			if (err != nil) != tt.wantErr {
				t.Errorf("encrypt() or decrypt() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("decrypt() = %v, want %v", got, tt.want)
			}
		})
	}
}
