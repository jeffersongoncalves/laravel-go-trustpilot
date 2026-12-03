![Laravel Go Trustpilot](banners/laravel-go-trustpilot.png)

# Laravel Go Trustpilot

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-trustpilot?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-trustpilot/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-trustpilot/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-trustpilot/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-trustpilot?style=flat-square)](LICENSE.md)

Trustpilot REST API client for [Laravel for Go](https://laravel.com/go): business units, reviews (public and private), replies, invitations and tags. Built on the framework's HTTP client, so `httpclienttest` fakes work in your tests.

Go port of [jeffersongoncalves/laravel-trustpilot](https://github.com/jeffersongoncalves/laravel-trustpilot).

> Laravel for Go is in beta (0.x). This package follows it and may break with it until 1.0.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-trustpilot
```

```go
import trustpilot "github.com/jeffersongoncalves/laravel-go-trustpilot"

laravel.Options{
	Packages: []laravel.Package{trustpilot.New()},
}
```

## Configuration

| Env | Default | Meaning |
|---|---|---|
| `TRUSTPILOT_API_KEY` | — | Authenticates the public endpoints (`apikey` header) |
| `TRUSTPILOT_API_SECRET` | — | With the key, mints the OAuth token for private endpoints |
| `TRUSTPILOT_BUSINESS_UNIT_ID` | — | Default business unit when a method gets `""` |
| `TRUSTPILOT_BASE_URL` | `https://api.trustpilot.com/v1` | |

The OAuth access token is cached in memory until 60 seconds before it expires.

## Usage

```go
func reviews(r *web.Request) *web.Response {
	tp := trustpilot.From(r)

	tp.BusinessUnits().Search(r, "example.com", 5)
	tp.Reviews().List(r, "", trustpilot.ReviewFilter{PerPage: 20, OrderBy: "createdat.desc", Stars: 5, Language: "en"})
	tp.Reviews().Latest(r, 10)

	// Private endpoints (need the secret)
	tp.Reviews().Private(r, "", trustpilot.ReviewFilter{PerPage: 20})
	tp.Reviews().Reply(r, "review-id", "Thanks for the feedback!")
	tp.Invitations().Create(r, "ada@example.com", "Ada", "order-1", "https://example.com", nil, "")
	tp.Tags().Add(r, "review-id", "source", "email")

	// Anything else
	tp.Get(r, "/business-units/find", url.Values{"name": {"example.com"}}, trustpilot.APIKey)
	// ...
}
```

Every call returns the JSON object Trustpilot sent (`trustpilot.Object`). Errors: `trustpilot.ErrNotConfigured` (no business unit id, or no secret for a private call), `*trustpilot.APIError{Status, Message}` (non-2xx), or the HTTP client's own errors. The PHP package returned `null` instead.

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
