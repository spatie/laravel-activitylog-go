# Log activity in your Laravel Go application

[![Latest version](https://img.shields.io/github/v/release/spatie/laravel-activitylog-go?style=flat-square)](https://github.com/spatie/laravel-activitylog-go/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/spatie/laravel-activitylog-go/ci.yml?branch=main&style=flat-square)](https://github.com/spatie/laravel-activitylog-go/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/spatie/laravel-activitylog-go.svg)](https://pkg.go.dev/github.com/spatie/laravel-activitylog-go)

The `laravel-activitylog-go` package provides functions to log the activities of the users of your app. It can also automatically log native model events. Activities are stored in the `activity_log` table.

```go
func logEdit(ctx context.Context, article *Article) (activitylog.Record, error) {
	return activitylog.Log(ctx, article, "Look mum, I logged something", func(pending *activitylog.Pending) {
		pending.WithProperty("customProperty", "customValue")
	})
}
```

Import `context` and `github.com/spatie/laravel-activitylog-go`. `Article` is your saved application model. Omit the callback for a plain log.

## Support us

[<img src="https://spatie.be/github-ad-image/laravel-activitylog-go.jpg" alt="Support Spatie's open source work" width="419px" />](https://spatie.be/github-ad-click/laravel-activitylog-go)

We invest a lot of resources into creating [best in class open source packages](https://spatie.be/open-source). You can support us by [buying one of our paid products](https://spatie.be/open-source/support-us).

We highly appreciate you sending us a postcard from your hometown, mentioning which of our package(s) you are using. You'll find our address on [our contact page](https://spatie.be/about-us). We publish all received postcards on [our virtual postcard wall](https://spatie.be/open-source/postcards).

## Installation

Requires Go 1.27 or newer and Laravel Go `go.laravel.com v0.5.0`.

```sh
go get github.com/spatie/laravel-activitylog-go@v0.1.5
```

Install the package explicitly in `bootstrap/app.go`:

```go
import (
	"github.com/spatie/laravel-activitylog-go"
	laravel "go.laravel.com"
)

func Options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{activitylog.New()},
	}
}
```

Run `go run . migrate` to create the package table. See [installation and setup](docs/installation-and-setup.md) for configuration and database transactions.

## Usage

```go
func recentActivity(ctx context.Context) ([]activitylog.Record, error) {
	return activitylog.From(ctx).Query(ctx, activitylog.Filter{
		Logs:  []string{"default"},
		Limit: 20,
	})
}
```

The package can also [log model events](docs/advanced-usage/logging-model-events.md). Select the attributes you want to log with [log options](docs/advanced-usage/log-options.md).

See the [documentation](https://spatie.be/docs/laravel-activitylog-go/v1/introduction).

## Testing

```sh
go test -race ./...
```

## Changelog

Please see [CHANGELOG](CHANGELOG.md) for more information on what has changed recently.

## Contributing

Please see [CONTRIBUTING](CONTRIBUTING.md) for details. Coding agents should read [AGENTS.md](AGENTS.md) and load the relevant skills in `.agents/skills/`.

## Security Vulnerabilities

Please review [our security policy](SECURITY.md) on how to report security vulnerabilities.

## Credits

- [Freek Van der Herten](https://github.com/freekmurze)
- [Sebastian De Deyne](https://github.com/sebastiandedeyne)
- [All Contributors](https://github.com/spatie/laravel-activitylog-go/graphs/contributors)

## License

The MIT License (MIT). Please see [License File](LICENSE.md) for more information.
