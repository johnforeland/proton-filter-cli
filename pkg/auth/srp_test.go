package auth

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	srp "github.com/ProtonMail/go-srp"
)

// testModulus is the signed SRP modulus from go-srp's own tests.
const testModulus = `-----BEGIN PGP SIGNED MESSAGE-----
Hash: SHA256

W2z5HBi8RvsfYzZTS7qBaUxxPhsfHJFZpu3Kd6s1JafNrCCH9rfvPLrfuqocxWPgWDH2R8neK7PkNvjxto9TStuY5z7jAzWRvFWN9cQhAKkdWgy0JY6ywVn22+HFpF4cYesHrqFIKUPDMSSIlWjBVmEJZ/MusD44ZT29xcPrOqeZvwtCffKtGAIjLYPZIEbZKnDM1Dm3q2K/xS5h+xdhjnndhsrkwm9U9oyA2wxzSXFL+pdfj2fOdRwuR5nW0J2NFrq3kJjkRmpO/Genq1UW+TEknIWAb6VzJJJA244K/H8cnSx2+nSNZO3bbo6Ys228ruV9A8m6DhxmS+bihN3ttQ==
-----BEGIN PGP SIGNATURE-----
Version: ProtonMail
Comment: https://protonmail.com

wl4EARYIABAFAlwB1j0JEDUFhcTpUY8mAAD8CgEAnsFnF4cF0uSHKkXa1GIa
GO86yMV4zDZEZcDSJo0fgr8A/AlupGN9EdHlsrZLmTA1vhIx+rOgxdEff28N
kvNM7qIK
=q6vu
-----END PGP SIGNATURE-----`

const testPassword = "correct horse"

// fakeProton is a login server that does real SRP.
type fakeProton struct {
	twoFA        int  // 2FA.Enabled bits
	badProof     bool // return a wrong server proof
	infoCode     int  // error code for /auth/v4/info
	twoFAReached bool
	// captcha makes /auth/v4/info ask for a CAPTCHA until it gets this
	// token back in the human verification headers.
	captcha    string
	captchaHit int
}

func (f *fakeProton) start(t *testing.T) string {
	t.Helper()
	salt := []byte("0123456789")
	verifierAuth, err := srp.NewAuthForVerifier([]byte(testPassword), testModulus, salt)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := verifierAuth.GenerateVerifier(srpBitLength)
	if err != nil {
		t.Fatal(err)
	}
	server, err := srp.NewServerFromSigned(testModulus, verifier, srpBitLength)
	if err != nil {
		t.Fatal(err)
	}
	challenge, err := server.GenerateChallenge()
	if err != nil {
		t.Fatal(err)
	}

	reply := func(w http.ResponseWriter, status int, body map[string]any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/v4/info", func(w http.ResponseWriter, r *http.Request) {
		if f.captcha != "" && (r.Header.Get("x-pm-human-verification-token") != f.captcha ||
			r.Header.Get("x-pm-human-verification-token-type") != "captcha") {
			f.captchaHit++
			reply(w, http.StatusUnprocessableEntity, map[string]any{
				"Code": 9001, "Error": "Human verification required",
				"Details": map[string]any{"HumanVerificationToken": f.captcha, "HumanVerificationMethods": []string{"captcha", "email"}},
			})
			return
		}
		if f.infoCode != 0 {
			reply(w, http.StatusUnprocessableEntity, map[string]any{"Code": f.infoCode, "Error": "refused"})
			return
		}
		reply(w, http.StatusOK, map[string]any{
			"Code": 1000, "Version": 4, "Modulus": testModulus, "SRPSession": "srp-session",
			"ServerEphemeral": base64.StdEncoding.EncodeToString(challenge),
			"Salt":            base64.StdEncoding.EncodeToString(salt),
		})
	})
	mux.HandleFunc("POST /auth/v4", func(w http.ResponseWriter, r *http.Request) {
		var req authRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		ephemeral, _ := base64.StdEncoding.DecodeString(req.ClientEphemeral)
		clientProof, _ := base64.StdEncoding.DecodeString(req.ClientProof)
		proof, err := server.VerifyProofs(ephemeral, clientProof)
		if err != nil {
			reply(w, http.StatusUnprocessableEntity, map[string]any{"Code": 8002, "Error": "Incorrect login credentials"})
			return
		}
		if f.badProof {
			proof[0] ^= 0xff
		}
		reply(w, http.StatusOK, map[string]any{
			"Code": 1000, "UID": "uid", "AccessToken": "access", "RefreshToken": "refresh",
			"ServerProof": base64.StdEncoding.EncodeToString(proof),
			"2FA":         map[string]any{"Enabled": f.twoFA},
		})
	})
	mux.HandleFunc("POST /auth/v4/2fa", func(w http.ResponseWriter, r *http.Request) {
		f.twoFAReached = true
		if r.Header.Get("x-pm-uid") != "uid" || r.Header.Get("Authorization") != "Bearer access" {
			t.Errorf("two-factor request is not authenticated: %v", r.Header)
		}
		var req twoFARequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.TwoFactorCode != "123456" {
			reply(w, http.StatusUnprocessableEntity, map[string]any{"Code": 8002, "Error": "Incorrect code"})
			return
		}
		reply(w, http.StatusOK, map[string]any{"Code": 1000, "Scope": "full"})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func code(c string) TOTPFunc { return func() (string, error) { return c, nil } }

func TestLogin(t *testing.T) {
	never := func() (string, error) {
		t.Error("asked for a two-factor code")
		return "", nil
	}
	tests := []struct {
		name     string
		server   fakeProton
		password string
		totp     TOTPFunc
		wantErr  string // empty means success
	}{
		{name: "no 2FA", totp: never},
		{name: "wrong password", password: "nope", totp: never, wantErr: "Incorrect login credentials"},
		{name: "TOTP", server: fakeProton{twoFA: 1}, totp: code("123456")},
		{name: "TOTP with spaces", server: fakeProton{twoFA: 1}, totp: code(" 123 456\n")},
		{name: "TOTP and security key", server: fakeProton{twoFA: 3}, totp: code("123456")},
		{name: "wrong TOTP", server: fakeProton{twoFA: 1}, totp: code("000000"), wantErr: "Incorrect code"},
		{name: "empty TOTP", server: fakeProton{twoFA: 1}, totp: code("\n"), wantErr: "code is required"},
		{name: "security key only", server: fakeProton{twoFA: 2}, totp: never, wantErr: "security keys"},
		{name: "CAPTCHA", server: fakeProton{infoCode: 9001}, totp: never, wantErr: "CAPTCHA"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			password := tt.password
			if password == "" {
				password = testPassword
			}
			creds, err := LoginWithTOTP(tt.server.start(t), "user", []byte(password), tt.totp)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if want := (Credentials{UID: "uid", AccessToken: "access", RefreshToken: "refresh"}); *creds != want {
				t.Errorf("credentials = %+v, want %+v", *creds, want)
			}
		})
	}
}

func TestLogin_TwoFactorWithoutPrompt(t *testing.T) {
	t.Parallel()
	f := fakeProton{twoFA: 1}
	if _, err := Login(f.start(t), "user", []byte(testPassword)); !errors.Is(err, ErrTwoFactorRequired) {
		t.Errorf("error = %v, want ErrTwoFactorRequired", err)
	}
}

func TestLogin_BadServerProofStopsBeforeTwoFactor(t *testing.T) {
	t.Parallel()
	f := fakeProton{twoFA: 1, badProof: true}
	_, err := LoginWithTOTP(f.start(t), "user", []byte(testPassword), code("123456"))
	if err == nil || !strings.Contains(err.Error(), "proof mismatch") {
		t.Errorf("error = %v, want a proof mismatch", err)
	}
	if f.twoFAReached {
		t.Error("sent the two-factor code to an unverified server")
	}
}

func TestLogin_ZeroesPassword(t *testing.T) {
	t.Parallel()
	f := fakeProton{}
	pw := []byte(testPassword)
	if _, err := Login(f.start(t), "user", pw); err != nil {
		t.Fatal(err)
	}
	if strings.Trim(string(pw), "\x00") != "" {
		t.Error("password was not zeroed")
	}
}

func TestLogin_CAPTCHA(t *testing.T) {
	t.Parallel()
	f := fakeProton{captcha: "hv token"}
	var shown string
	creds, err := LoginWithVerification(f.start(t), "user", []byte(testPassword), nil, func(url string) error {
		shown = url
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if creds.UID != "uid" {
		t.Errorf("credentials = %+v", *creds)
	}
	if want := "https://verify.proton.me/?methods=captcha&token=hv+token"; shown != want {
		t.Errorf("CAPTCHA link = %q, want %q", shown, want)
	}
	if f.captchaHit != 1 {
		t.Errorf("asked for a CAPTCHA %d times, want 1", f.captchaHit)
	}
}

func TestLogin_CAPTCHAWithoutPrompt(t *testing.T) {
	t.Parallel()
	f := fakeProton{captcha: "hv"}
	_, err := LoginWithTOTP(f.start(t), "user", []byte(testPassword), nil)
	var hv *HumanVerificationError
	if !errors.As(err, &hv) || !strings.Contains(err.Error(), "CAPTCHA") {
		t.Errorf("error = %v, want a HumanVerificationError", err)
	}
}

func TestLogin_CAPTCHAGivenUp(t *testing.T) {
	t.Parallel()
	f := fakeProton{captcha: "hv"}
	stop := errors.New("no terminal")
	if _, err := LoginWithVerification(f.start(t), "user", []byte(testPassword), nil, func(string) error { return stop }); !errors.Is(err, stop) {
		t.Errorf("error = %v, want %v", err, stop)
	}
}
