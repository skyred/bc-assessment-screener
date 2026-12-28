package sheets

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type TokenSource interface {
	Token() (string, error)
}

type staticToken string

func (s staticToken) Token() (string, error) { return string(s), nil }

func StaticToken(token string) TokenSource { return staticToken(token) }

type serviceAccountFile struct {
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

type serviceAccountSource struct {
	email    string
	key      *rsa.PrivateKey
	tokenURI string
	client   *http.Client

	mu     sync.Mutex
	token  string
	expiry time.Time
}

func ServiceAccountSource(raw []byte, client *http.Client) (TokenSource, error) {
	var sa serviceAccountFile
	if err := json.Unmarshal(raw, &sa); err != nil {
		return nil, fmt.Errorf("parse service account JSON: %w", err)
	}
	if sa.ClientEmail == "" || sa.PrivateKey == "" {
		return nil, fmt.Errorf("service account JSON missing client_email or private_key")
	}
	key, err := parseRSAPrivateKey(sa.PrivateKey)
	if err != nil {
		return nil, err
	}
	tokenURI := sa.TokenURI
	if tokenURI == "" {
		tokenURI = "https://oauth2.googleapis.com/token"
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &serviceAccountSource{email: sa.ClientEmail, key: key, tokenURI: tokenURI, client: client}, nil
}

func (s *serviceAccountSource) Token() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && time.Now().Before(s.expiry.Add(-1*time.Minute)) {
		return s.token, nil
	}
	now := time.Now()
	assertion, err := signJWT(s.email, s.tokenURI, s.key, now)
	if err != nil {
		return "", err
	}
	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
	form.Set("assertion", assertion)
	tok, exp, err := exchangeToken(s.client, s.tokenURI, form)
	if err != nil {
		return "", err
	}
	s.token = tok
	s.expiry = exp
	return s.token, nil
}

type refreshSource struct {
	clientID     string
	clientSecret string
	refreshToken string
	tokenURL     string
	client       *http.Client

	mu     sync.Mutex
	token  string
	expiry time.Time
}

func RefreshTokenSource(clientID, clientSecret, refreshToken, tokenURL string, client *http.Client) TokenSource {
	if tokenURL == "" {
		tokenURL = "https://oauth2.googleapis.com/token"
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &refreshSource{
		clientID:     clientID,
		clientSecret: clientSecret,
		refreshToken: refreshToken,
		tokenURL:     tokenURL,
		client:       client,
	}
}

func (s *refreshSource) Token() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && time.Now().Before(s.expiry.Add(-1*time.Minute)) {
		return s.token, nil
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("client_id", s.clientID)
	form.Set("client_secret", s.clientSecret)
	form.Set("refresh_token", s.refreshToken)
	tok, exp, err := exchangeToken(s.client, s.tokenURL, form)
	if err != nil {
		return "", err
	}
	s.token = tok
	s.expiry = exp
	return s.token, nil
}

func exchangeToken(client *http.Client, tokenURL string, form url.Values) (string, time.Time, error) {
	resp, err := client.Post(tokenURL, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		return "", time.Time{}, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", time.Time{}, fmt.Errorf("oauth token HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", time.Time{}, err
	}
	if parsed.AccessToken == "" {
		return "", time.Time{}, fmt.Errorf("oauth token response missing access_token")
	}
	exp := time.Now().Add(time.Duration(parsed.ExpiresIn) * time.Second)
	if parsed.ExpiresIn == 0 {
		exp = time.Now().Add(50 * time.Minute)
	}
	return parsed.AccessToken, exp, nil
}

func parseRSAPrivateKey(pemKey string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemKey))
	if block == nil {
		return nil, fmt.Errorf("invalid private_key PEM")
	}
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rsaKey, ok := key.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("private_key is not RSA")
		}
		return rsaKey, nil
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse private_key: %w", err)
	}
	return key, nil
}

func signJWT(email, audience string, key *rsa.PrivateKey, now time.Time) (string, error) {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims := map[string]any{
		"iss":   email,
		"scope": "https://www.googleapis.com/auth/spreadsheets",
		"aud":   audience,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	body := header + "." + base64.RawURLEncoding.EncodeToString(payload)
	sum := sha256.Sum256([]byte(body))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return body + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}
