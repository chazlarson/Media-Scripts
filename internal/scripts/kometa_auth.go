package scripts

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/chazlarson/media-scripts/internal/runner"
)

func registerKometaAuth(reg *runner.Registry) {
	reg.Register(&runner.ScriptDef{
		ID:          "kometa-trakt-auth",
		Category:    "kometa",
		Name:        "Kometa Trakt Auth",
		Description: "Generate the Trakt OAuth YAML block for Kometa config.yml. Step 1: leave PIN blank to get the authorization URL. Step 2: paste the PIN and re-run.",
		Params: []runner.ParamSpec{
			{Key: "client_id", Label: "Trakt Client ID", Placeholder: "Your Trakt Client ID"},
			{Key: "client_secret", Label: "Trakt Client Secret", Placeholder: "Your Trakt Client Secret", Secret: true},
			{Key: "pin", Label: "Trakt PIN (leave blank on step 1)", Placeholder: "Paste PIN after authorizing"},
		},
		Run: runKometaTraktAuth,
	})

	reg.Register(&runner.ScriptDef{
		ID:          "kometa-mal-auth",
		Category:    "kometa",
		Name:        "Kometa MAL Auth",
		Description: "Generate the MyAnimeList OAuth YAML block for Kometa config.yml. Step 1: leave Redirect URL blank to generate a PKCE verifier and auth URL. Step 2: paste the redirect URL & verifier.",
		Params: []runner.ParamSpec{
			{Key: "client_id", Label: "MAL Client ID", Placeholder: "Your MyAnimeList Client ID"},
			{Key: "client_secret", Label: "MAL Client Secret", Placeholder: "Your MyAnimeList Client Secret", Secret: true},
			{Key: "code_verifier", Label: "Code Verifier (auto-generated on step 1)", Placeholder: "Paste verifier from step 1"},
			{Key: "redirect_url", Label: "Redirect URL (leave blank on step 1)", Placeholder: "http://localhost/?code=..."},
		},
		Run: runKometaMALAuth,
	})
}

func runKometaTraktAuth(ctx context.Context, env *runner.Env) error {
	clientID := env.Param("client_id", "")
	clientSecret := env.Param("client_secret", "")
	pin := env.Param("pin", "")
	if clientID == "" || clientSecret == "" {
		return fmt.Errorf("client_id and client_secret are required")
	}

	redirectURI := "urn:ietf:wg:oauth:2.0:oob"
	if pin == "" {
		authURL := fmt.Sprintf("https://trakt.tv/oauth/authorize?response_type=code&client_id=%s&redirect_uri=%s",
			url.QueryEscape(clientID), url.QueryEscape(redirectURI))
		env.Logf("Step 1: Open this URL in your browser and authorize:")
		env.Logf("  %s", authURL)
		env.Logf("Step 2: Copy the PIN shown by Trakt, paste it into the 'pin' parameter, and run again.")
		return nil
	}

	payload, _ := json.Marshal(map[string]string{
		"code":          pin,
		"client_id":     clientID,
		"client_secret": clientSecret,
		"redirect_uri":  redirectURI,
		"grant_type":    "authorization_code",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.trakt.tv/oauth/token", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Trakt token exchange failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var tok struct {
		AccessToken  string `json:"access_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int    `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
		Scope        string `json:"scope"`
		CreatedAt    int64  `json:"created_at"`
	}
	if err := json.Unmarshal(body, &tok); err != nil {
		return err
	}

	env.Logf("Copy the following into your Kometa config.yml:")
	env.Logf("############################################")
	env.Logf("trakt:")
	env.Logf("  client_id: %s", clientID)
	env.Logf("  client_secret: %s", clientSecret)
	env.Logf("  authorization:")
	env.Logf("    access_token: %s", tok.AccessToken)
	env.Logf("    token_type: %s", tok.TokenType)
	env.Logf("    expires_in: %d", tok.ExpiresIn)
	env.Logf("    refresh_token: %s", tok.RefreshToken)
	env.Logf("    scope: %s", tok.Scope)
	env.Logf("    created_at: %d", tok.CreatedAt)
	env.Logf("  pin:")
	env.Logf("############################################")
	return nil
}

var malCodeRe = regexp.MustCompile(`code=([^&]+)`)

func runKometaMALAuth(ctx context.Context, env *runner.Env) error {
	clientID := env.Param("client_id", "")
	clientSecret := env.Param("client_secret", "")
	verifier := env.Param("code_verifier", "")
	redirectURL := env.Param("redirect_url", "")
	if clientID == "" || clientSecret == "" {
		return fmt.Errorf("client_id and client_secret are required")
	}

	if redirectURL == "" {
		if verifier == "" {
			buf := make([]byte, 96)
			_, _ = rand.Read(buf)
			verifier = base64.RawURLEncoding.EncodeToString(buf)
			if len(verifier) > 128 {
				verifier = verifier[:128]
			}
		}
		authURL := fmt.Sprintf("https://myanimelist.net/v1/oauth2/authorize?response_type=code&client_id=%s&code_challenge=%s",
			url.QueryEscape(clientID), url.QueryEscape(verifier))
		env.Logf("Step 1: Open this URL in your browser and click Allow:")
		env.Logf("  %s", authURL)
		env.Logf("Step 2: Copy the localhost redirect URL, paste it into 'redirect_url', and paste this into 'code_verifier':")
		env.Logf("  %s", verifier)
		return nil
	}

	if verifier == "" {
		return fmt.Errorf("code_verifier from step 1 is required")
	}
	m := malCodeRe.FindStringSubmatch(redirectURL)
	if len(m) < 2 {
		return fmt.Errorf("could not find 'code=...' in redirect_url")
	}
	code := m[1]

	form := url.Values{
		"client_id":     {clientID},
		"client_secret": {clientSecret},
		"code":          {code},
		"code_verifier": {verifier},
		"grant_type":    {"authorization_code"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://myanimelist.net/v1/oauth2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("MAL token exchange failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var tok struct {
		AccessToken  string `json:"access_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int    `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &tok); err != nil {
		return err
	}

	env.Logf("Copy the following into your Kometa config.yml:")
	env.Logf("############################################")
	env.Logf("mal:")
	env.Logf("  client_id: %s", clientID)
	env.Logf("  client_secret: %s", clientSecret)
	env.Logf("  authorization:")
	env.Logf("    access_token: %s", tok.AccessToken)
	env.Logf("    token_type: %s", tok.TokenType)
	env.Logf("    expires_in: %d", tok.ExpiresIn)
	env.Logf("    refresh_token: %s", tok.RefreshToken)
	env.Logf("############################################")
	return nil
}
