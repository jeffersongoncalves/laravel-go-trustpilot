// Package trustpilot is a Trustpilot REST API client for Laravel for Go:
// business units, reviews (public and private), replies, invitations and tags.
//
// Public endpoints are signed with the apikey header; private ones with an
// OAuth client-credentials bearer token minted from the key + secret and
// cached until shortly before it expires.
package trustpilot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/httpclient"
)

// Object is a JSON object as returned by Trustpilot.
type Object = map[string]any

// Config holds the package settings, read from TRUSTPILOT_* env vars.
type Config struct {
	// APIKey authenticates every public endpoint. TRUSTPILOT_API_KEY.
	APIKey string
	// APISecret is only needed by the private endpoints. TRUSTPILOT_API_SECRET.
	APISecret string
	// BusinessUnitID is the default for methods called with an empty id. TRUSTPILOT_BUSINESS_UNIT_ID.
	BusinessUnitID string
	// BaseURL is TRUSTPILOT_BASE_URL, default https://api.trustpilot.com/v1.
	BaseURL string
}

// ErrNotConfigured is returned when the business unit id or the secret is missing.
var ErrNotConfigured = errors.New("trustpilot: not configured")

// APIError is a non-2xx answer.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("trustpilot API error (%d): %s", e.Status, e.Message)
}

// Auth picks the credentials a call uses.
type Auth int

const (
	// APIKey sends the apikey header (public endpoints).
	APIKey Auth = iota
	// Bearer sends the OAuth access token (private endpoints).
	Bearer
)

// Trustpilot is the package and the client.
type Trustpilot struct {
	configure []func(cfg *Config)
	config    Config

	// ponytail: per-process token cache; move to the cache store if several processes share a token budget.
	mu      sync.Mutex
	token   string
	expires time.Time
}

// New returns the package. Configure functions run after the env is read.
func New(configure ...func(cfg *Config)) *Trustpilot {
	return &Trustpilot{configure: configure}
}

// WithConfig returns a client for cfg, without the package's env reading.
func WithConfig(cfg Config) *Trustpilot {
	return &Trustpilot{config: cfg}
}

// Register reads TRUSTPILOT_* and installs the client.
func (t *Trustpilot) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := Config{
		APIKey:         env.String("TRUSTPILOT_API_KEY", ""),
		APISecret:      env.String("TRUSTPILOT_API_SECRET", ""),
		BusinessUnitID: env.String("TRUSTPILOT_BUSINESS_UNIT_ID", ""),
		BaseURL:        env.String("TRUSTPILOT_BASE_URL", ""),
	}
	for _, configure := range t.configure {
		configure(&cfg)
	}
	t.config = cfg
	app.Services(t)
	return nil
}

// From returns the Trustpilot installed on ctx's application.
func From(ctx context.Context) *Trustpilot {
	return laravel.ServicesOf[*Trustpilot](ctx)
}

func (t *Trustpilot) baseURL() string {
	if t.config.BaseURL == "" {
		return "https://api.trustpilot.com/v1"
	}
	return strings.TrimRight(t.config.BaseURL, "/")
}

// BusinessUnitID returns id, else the configured default.
func (t *Trustpilot) BusinessUnitID(id string) (string, error) {
	if id == "" {
		id = t.config.BusinessUnitID
	}
	if id == "" {
		return "", fmt.Errorf("%w: no business unit id given and none configured", ErrNotConfigured)
	}
	return id, nil
}

// AccessToken returns the OAuth token for private endpoints, minted once and cached.
func (t *Trustpilot) AccessToken(ctx context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.token != "" && time.Now().Before(t.expires) {
		return t.token, nil
	}
	if t.config.APISecret == "" {
		return "", fmt.Errorf("%w: the secret is required for the private endpoints", ErrNotConfigured)
	}
	client := httpclient.BaseURL(t.baseURL()).AcceptJSON().
		BasicAuth(t.config.APIKey, t.config.APISecret).
		Form(url.Values{"grant_type": {"client_credentials"}})
	data, err := send(ctx, client, "POST", "/oauth/oauth-business-users-for-applications/accesstoken")
	if err != nil {
		return "", err
	}
	token, _ := data["access_token"].(string)
	if token == "" {
		return "", &APIError{Status: 200, Message: errorMessage(data, "Trustpilot returned no access token.")}
	}
	// expires_in comes as a string of seconds; keep a 60s safety margin.
	lifetime := 3600
	switch v := data["expires_in"].(type) {
	case string:
		if n, err := strconv.Atoi(v); err == nil {
			lifetime = n
		}
	case float64:
		lifetime = int(v)
	}
	t.token, t.expires = token, time.Now().Add(time.Duration(max(lifetime-60, 60))*time.Second)
	return token, nil
}

func (t *Trustpilot) client(ctx context.Context, auth Auth) (*httpclient.Client, error) {
	client := httpclient.BaseURL(t.baseURL()).AcceptJSON()
	if auth == Bearer {
		token, err := t.AccessToken(ctx)
		if err != nil {
			return nil, err
		}
		return client.Token(token), nil
	}
	return client.Header("apikey", t.config.APIKey), nil
}

func send(ctx context.Context, client *httpclient.Client, method, uri string) (Object, error) {
	res, err := client.Send(ctx, method, uri)
	if err != nil {
		return nil, err
	}
	var body Object
	_ = json.Unmarshal(res.Body, &body)
	if res.Failed() {
		return nil, &APIError{Status: res.Status, Message: errorMessage(body, res.Text())}
	}
	if body == nil {
		body = Object{}
	}
	return body, nil
}

func errorMessage(body Object, fallback string) string {
	for _, key := range []string{"message", "error_description", "error"} {
		if message, ok := body[key].(string); ok {
			return message
		}
	}
	return fallback
}

func (t *Trustpilot) call(ctx context.Context, method, uri string, query url.Values, body any, auth Auth) (Object, error) {
	client, err := t.client(ctx, auth)
	if err != nil {
		return nil, err
	}
	if len(query) > 0 {
		client = client.Query(query)
	}
	if body != nil {
		client = client.JSON(body)
	}
	return send(ctx, client, method, uri)
}

// Get sends a GET with query parameters.
func (t *Trustpilot) Get(ctx context.Context, uri string, query url.Values, auth Auth) (Object, error) {
	return t.call(ctx, "GET", uri, query, nil, auth)
}

// Post sends a POST with a JSON body.
func (t *Trustpilot) Post(ctx context.Context, uri string, body any, auth Auth) (Object, error) {
	return t.call(ctx, "POST", uri, nil, body, auth)
}

// Put sends a PUT with a JSON body.
func (t *Trustpilot) Put(ctx context.Context, uri string, body any, auth Auth) (Object, error) {
	return t.call(ctx, "PUT", uri, nil, body, auth)
}

// Delete sends a DELETE with its parameters in the query string, as Trustpilot expects.
func (t *Trustpilot) Delete(ctx context.Context, uri string, query url.Values, auth Auth) (Object, error) {
	return t.call(ctx, "DELETE", uri, query, nil, auth)
}

// BusinessUnits returns the business unit lookups.
func (t *Trustpilot) BusinessUnits() BusinessUnits { return BusinessUnits{t} }

// Reviews returns the review endpoints.
func (t *Trustpilot) Reviews() Reviews { return Reviews{t} }

// Invitations returns the invitation endpoints.
func (t *Trustpilot) Invitations() Invitations { return Invitations{t} }

// Tags returns the review tag endpoints.
func (t *Trustpilot) Tags() Tags { return Tags{t} }

// BusinessUnits are the business unit lookups. An empty id means the configured default.
type BusinessUnits struct{ t *Trustpilot }

func (b BusinessUnits) Search(ctx context.Context, query string, limit int) (Object, error) {
	return b.t.Get(ctx, "/business-units/search", url.Values{"query": {query}, "limit": {strconv.Itoa(limit)}}, APIKey)
}

func (b BusinessUnits) unit(ctx context.Context, id, suffix string, query url.Values) (Object, error) {
	id, err := b.t.BusinessUnitID(id)
	if err != nil {
		return nil, err
	}
	return b.t.Get(ctx, "/business-units/"+id+suffix, query, APIKey)
}

func (b BusinessUnits) Find(ctx context.Context, id string) (Object, error) {
	return b.unit(ctx, id, "", nil)
}
func (b BusinessUnits) Profile(ctx context.Context, id string) (Object, error) {
	return b.unit(ctx, id, "/profileinfo", nil)
}
func (b BusinessUnits) Categories(ctx context.Context, id string) (Object, error) {
	return b.unit(ctx, id, "/categories", nil)
}
func (b BusinessUnits) WebLinks(ctx context.Context, locale, id string) (Object, error) {
	return b.unit(ctx, id, "/web-links", url.Values{"locale": {locale}})
}

// ReviewFilter narrows Reviews.List. Zero values are left out.
type ReviewFilter struct {
	PerPage  int
	OrderBy  string
	Stars    int
	Language string
}

func (f ReviewFilter) values() url.Values {
	query := url.Values{}
	if f.PerPage > 0 {
		query.Set("perPage", strconv.Itoa(f.PerPage))
	}
	if f.OrderBy != "" {
		query.Set("orderBy", f.OrderBy)
	}
	if f.Stars > 0 {
		query.Set("stars", strconv.Itoa(f.Stars))
	}
	if f.Language != "" {
		query.Set("language", f.Language)
	}
	return query
}

// Reviews are the public and private reviews, and replies.
type Reviews struct{ t *Trustpilot }

func (r Reviews) List(ctx context.Context, id string, filter ReviewFilter) (Object, error) {
	id, err := r.t.BusinessUnitID(id)
	if err != nil {
		return nil, err
	}
	return r.t.Get(ctx, "/business-units/"+id+"/reviews", filter.values(), APIKey)
}
func (r Reviews) Find(ctx context.Context, reviewID string) (Object, error) {
	return r.t.Get(ctx, "/reviews/"+reviewID, nil, APIKey)
}
func (r Reviews) Latest(ctx context.Context, count int) (Object, error) {
	return r.t.Get(ctx, "/reviews/latest", url.Values{"count": {strconv.Itoa(count)}}, APIKey)
}
func (r Reviews) Private(ctx context.Context, id string, filter ReviewFilter) (Object, error) {
	id, err := r.t.BusinessUnitID(id)
	if err != nil {
		return nil, err
	}
	return r.t.Get(ctx, "/private/business-units/"+id+"/reviews", filter.values(), Bearer)
}
func (r Reviews) Reply(ctx context.Context, reviewID, message string) (Object, error) {
	return r.t.Post(ctx, "/private/reviews/"+reviewID+"/reply", Object{"message": message}, Bearer)
}
func (r Reviews) DeleteReply(ctx context.Context, reviewID string) (Object, error) {
	return r.t.Delete(ctx, "/private/reviews/"+reviewID+"/reply", nil, Bearer)
}

// Invitations are the service review invitations.
type Invitations struct{ t *Trustpilot }

// Create sends an email invitation. attributes are merged into the body.
func (i Invitations) Create(ctx context.Context, email, name, reference, redirectURI string, attributes Object, id string) (Object, error) {
	id, err := i.t.BusinessUnitID(id)
	if err != nil {
		return nil, err
	}
	body := Object{"consumerEmail": email, "consumerName": name, "referenceNumber": reference, "redirectUri": redirectURI}
	for key, value := range attributes {
		body[key] = value
	}
	return i.t.Post(ctx, "/private/business-units/"+id+"/email-invitations", body, Bearer)
}
func (i Invitations) Link(ctx context.Context, email, name, reference, redirectURI, id string) (Object, error) {
	id, err := i.t.BusinessUnitID(id)
	if err != nil {
		return nil, err
	}
	body := Object{"email": email, "name": name, "referenceId": reference, "redirectUri": redirectURI}
	return i.t.Post(ctx, "/private/business-units/"+id+"/invitation-links", body, Bearer)
}
func (i Invitations) Templates(ctx context.Context, id string) (Object, error) {
	id, err := i.t.BusinessUnitID(id)
	if err != nil {
		return nil, err
	}
	return i.t.Get(ctx, "/private/business-units/"+id+"/templates", nil, Bearer)
}

// Tags are the private review tags.
type Tags struct{ t *Trustpilot }

func (g Tags) Find(ctx context.Context, reviewID string) (Object, error) {
	return g.t.Get(ctx, "/private/reviews/"+reviewID+"/tags", nil, Bearer)
}
func (g Tags) Add(ctx context.Context, reviewID, group, value string) (Object, error) {
	body := Object{"tags": []Object{{"group": group, "value": value}}}
	return g.t.Put(ctx, "/private/reviews/"+reviewID+"/tags", body, Bearer)
}
func (g Tags) Remove(ctx context.Context, reviewID, group, value string) (Object, error) {
	return g.t.Delete(ctx, "/private/reviews/"+reviewID+"/tags", url.Values{"group": {group}, "value": {value}}, Bearer)
}
