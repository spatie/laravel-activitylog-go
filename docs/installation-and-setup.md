---
title: Installation and setup
weight: 4
---

## Upgrading to v0.1.6

Upgrade Laravel Go to v0.7.0 with this package. Apply the [v0.6 and v0.7 migration steps](https://github.com/laravel/go-framework/blob/v0.7.0/docs/upgrade.md) in order. Check inferred table and resource parameter names, custom commands and jobs, and decimal comparisons before deploying.

The package can be installed with Go modules:

```sh
go get github.com/spatie/laravel-activitylog-go@v0.1.6
```

Requires Go 1.27 or newer and Laravel Go `go.laravel.com v0.7.0`. Register the package explicitly in `bootstrap/app.go`:

```go
import (
	activitylog "github.com/spatie/laravel-activitylog-go"
	laravel "go.laravel.com"
)

func Options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{activitylog.New()},
	}
}
```

The package registers its migration with the normal framework migrator. Run your application's migration command:

```sh
go run . migrate
```

The default table uses text subject and causer IDs, so integer IDs, UUIDs and ULIDs work without changing the migration.

## Configuration

You can optionally customize the configuration:

```go
func activityPackage() *activitylog.Package {
	return activitylog.New(func(cfg *activitylog.Config) {
		cfg.DefaultLogName = "application"
		cfg.CleanAfterDays = 365
		cfg.DefaultExceptAttributes = []string{"password", "remember_token"}
		cfg.CauserResolver = activitylog.AuthCauser[User]("user", func(user *User) activitylog.Attributes {
			return activitylog.Attributes{"name": user.Name}
		})
	})
}
```

`User` is your application's native model. Configure `AuthCauser` to use the authenticated user. Without a resolver or an explicit causer, activities are anonymous.

## Custom table name or database connection

Set `Config.Store` to `activitylog.SQLStore{Table: "audit_entries"}` to use a custom table. Set `Config.Connection` to use a configured audit connection. Add your own migration for the custom table and set `SkipMigrations` to omit the default table.

## Sharing the table with the PHP package

An application that shares its database with a PHP app can use the PHP package's `activity_log` table. Set `SkipMigrations`, since the PHP app owns the table. With version 5 of the PHP package, keep the default `SQLStore`.

Version 4 of the PHP package has no `attribute_changes` column. Set `Config.Store` to `activitylog.V4Store{}` for its table. It saves `AttributeChanges` under the `attributes` and `old` keys of `properties`, as version 4 logs model events, and reads those keys back into `AttributeChanges`. It reads `batch_uuid` into `Extra`, so activities from a PHP `LogBatch` can be grouped, and saves an `Extra["batch_uuid"]` set by a [before-logging hook](advanced-usage/before-logging-hook.md#example-batch-uuid).

## Database transactions

Pass the context from `db.Transaction` to model operations and logging. Without buffering, activities on the same connection as their subject are rolled back together.

When using a different connection or [buffering activities](advanced-usage/buffering.md), the package waits until the subject's transaction commits. If it rolls back, the activities are discarded. These activities have no ID until they are saved, after commit or the next buffer flush.

Writes to separate databases are not atomic. If saving an activity fails after commit, the subject's changes remain saved.
