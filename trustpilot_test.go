package trustpilot_test

import (
	"errors"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	trustpilot "github.com/jeffersongoncalves/laravel-go-trustpilot"
)

func cfg() trustpilot.Config {
	return trustpilot.Config{APIKey: "key", APISecret: "secret", BusinessUnitID: "bu-1"}
}

func newApp(t *testing.T, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	return laraveltest.New(t, laravel.Options{Packages: []laravel.Package{trustpilot.New()}}, with...)
}

func TestBusinessUnitIDFallsBackToTheDefault(t *testing.T) {
	tp := trustpilot.WithConfig(cfg())
	if id, _ := tp.BusinessUnitID("x"); id != "x" {
		t.Errorf("id = %q", id)
	}
	if id, _ := tp.BusinessUnitID(""); id != "bu-1" {
		t.Errorf("default id = %q", id)
	}
	if _, err := trustpilot.WithConfig(trustpilot.Config{}).BusinessUnitID(""); !errors.Is(err, trustpilot.ErrNotConfigured) {
		t.Errorf("err = %v", err)
	}
}

func TestPublicEndpointsUseTheAPIKeyAndDropEmptyFilters(t *testing.T) {
	client := newApp(t)
	fake := httpclienttest.New(client).Respond("*/reviews*", httpclienttest.JSON(map[string]any{"reviews": []any{}}))

	_, err := trustpilot.WithConfig(cfg()).Reviews().
		List(client.Context(), "", trustpilot.ReviewFilter{PerPage: 20, OrderBy: "createdat.desc", Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return strings.HasPrefix(req.URL, "https://api.trustpilot.com/v1/business-units/bu-1/reviews?") &&
			strings.Contains(req.URL, "language=en") && !strings.Contains(req.URL, "stars") &&
			req.HasHeader("apikey", "key")
	})
}

func TestPrivateEndpointsMintAndCacheABearerToken(t *testing.T) {
	client := newApp(t)
	fake := httpclienttest.New(client).
		Respond("*/accesstoken", httpclienttest.JSON(map[string]any{"access_token": "tok", "expires_in": "3600"})).
		Respond("*/tags*", httpclienttest.JSON(map[string]any{}))
	tp := trustpilot.WithConfig(cfg())

	if _, err := tp.Tags().Add(client.Context(), "r1", "g", "v"); err != nil {
		t.Fatal(err)
	}
	if _, err := tp.Tags().Remove(client.Context(), "r1", "g", "v"); err != nil {
		t.Fatal(err)
	}

	tokens := 0
	for _, req := range fake.Sent() {
		if strings.HasSuffix(req.URL, "/accesstoken") {
			tokens++
			if !strings.Contains(string(req.Body), "grant_type=client_credentials") {
				t.Errorf("token body = %q", req.Body)
			}
		}
	}
	if tokens != 1 {
		t.Errorf("token minted %d times, want 1 (cached)", tokens)
	}
	fake.AssertSent(func(req *httpclienttest.Request) bool {
		return strings.HasSuffix(req.URL, "/private/reviews/r1/tags?group=g&value=v") &&
			req.HasHeader("Authorization", "Bearer tok")
	})
}

func TestErrorsCarryTheAPIMessage(t *testing.T) {
	client := newApp(t)
	httpclienttest.New(client).Respond("*", httpclienttest.JSON(map[string]any{"message": "Not found"}).WithStatus(404))

	var apiErr *trustpilot.APIError
	_, err := trustpilot.WithConfig(cfg()).Reviews().Find(client.Context(), "x")
	if !errors.As(err, &apiErr) || apiErr.Status != 404 || apiErr.Message != "Not found" {
		t.Errorf("err = %v", err)
	}
}

func TestPackageReadsTheEnvironment(t *testing.T) {
	client := newApp(t, laraveltest.Env(map[string]string{"TRUSTPILOT_BUSINESS_UNIT_ID": "env-bu"}))
	if id, _ := trustpilot.From(client.Context()).BusinessUnitID(""); id != "env-bu" {
		t.Errorf("id = %q", id)
	}
}
