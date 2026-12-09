---
title: Logging activity
weight: 1
---

This is the most basic way to log activity:

```go
func logActivity(ctx context.Context) (activitylog.Record, error) {
	return activitylog.From(ctx).Activity().Log(ctx, "Look mum, I logged something")
}
```

You can retrieve activities using `From(ctx).Query(ctx, Filter{})`. Handle the returned error before using the result. A disabled log returns a nil record without an error.

## Setting a subject

Start an activity for a saved application model:

```go
func logEdit(ctx context.Context, article *Article) (activitylog.Record, error) {
	return activitylog.Log(ctx, article, "edited")
}
```

Save the model first. `Log` uses its primary key and morph name. Implement `MorphName() string` when existing records use a different alias.

Pass callbacks to configure the pending activity in order:

```go
func logPublished(ctx context.Context, article *Article) (activitylog.Record, error) {
	return activitylog.Log(ctx, article, "published", func(pending *activitylog.Pending) {
		pending.InLog("news").Event("published").WithProperty("source", "editor")
	})
}
```

Use `activitylog.For(ctx, article)` when you need to retain the builder, for example to call `Tap`. For external identities, use `PerformedOn(activitylog.Reference{Type: "article", ID: "007"})` on a pending activity.

## Setting a causer

You can set who or what caused the activity with `CausedBy`. Use `ModelReference` for a saved model:

```go
func logUserEdit(ctx context.Context, article *Article, user *User) (activitylog.Record, error) {
	causer, err := activitylog.ModelReference(user, nil)
	if err != nil {
		return nil, err
	}
	return activitylog.Log(ctx, article, "edited", func(pending *activitylog.Pending) {
		pending.CausedBy(causer)
	})
}
```

Without an explicit causer, the package calls the configured resolver when `Log` is called, not when the builder is created. Calling `Tap` resolves it before the callback runs. Use `Anonymous()` if you don't want to associate a causer.

## Setting custom properties

```go
func logImport(ctx context.Context) (activitylog.Record, error) {
	return activitylog.From(ctx).Activity().
		WithProperties(activitylog.Attributes{"request": activitylog.Attributes{"ip": "127.0.0.1"}}).
		WithProperty("source", "import").
		Log(ctx, "edited")
}
```

`record.ActivityData().Property("request.ip", "unknown")` reads a dot-separated property. A missing key returns the supplied fallback. Explicit JSON null stays nil. Properties are separate from `AttributeChanges`.

`WithProperty` adds or overwrites one key. `WithProperties` replaces all properties that were already set, so call it before adding individual properties you want to keep:

```go
func logProperties(ctx context.Context) (activitylog.Record, error) {
	return activitylog.From(ctx).Activity().
		WithProperty("a", 1).
		WithProperties(activitylog.Attributes{"b": 2}).
		WithProperty("c", 3).
		Log(ctx, "edited")
}
```

The saved properties contain only `b` and `c`. `WithProperties` removes `a`.

Empty properties and changes are stored as `[]`, as the PHP package stores an empty collection. A JSON list written by PHP, such as `withProperties(['go', 'php'])`, is read with its indexes as keys, so `Property("1", nil)` returns `"php"`.

## Setting attribute changes

When you [log model events](../advanced-usage/logging-model-events.md), the package records old and new values in `AttributeChanges`. Use `WithChanges` to supply the same format when logging manually:

```go
func logStatusChange(ctx context.Context, article *Article) (activitylog.Record, error) {
	return activitylog.Log(ctx, article, "status changed", func(pending *activitylog.Pending) {
		pending.WithChanges(activitylog.Attributes{
			"attributes": activitylog.Attributes{"status": "published"},
			"old":        activitylog.Attributes{"status": "draft"},
		})
	})
}
```

Read the saved values from `record.ActivityData().AttributeChanges`. Like `WithProperties`, `WithChanges` replaces the entire map rather than merging it with previously supplied changes. It does not change custom properties.

## Setting custom created date

Use `CreatedAt(date.Now(ctx).AddDate(0, 0, -10))` for historical records. Otherwise the package uses the framework's testable clock.

## Setting custom event

Use `Event("verified")`. The built-in constants are `Created`, `Updated`, `Deleted` and `Restored`. Custom event names work too.

## Tap Activity before logged

```go
func logTapped(ctx context.Context) (activitylog.Record, error) {
	pending := activitylog.From(ctx).Activity()
	if err := pending.Tap(ctx, func(ctx context.Context, a *activitylog.Activity) error {
		a.Properties["source"] = "import"
		return nil
	}); err != nil {
		return nil, err
	}
	return pending.Log(ctx, "edited")
}
```

The causer is available inside the callback, and changes to it are preserved when the activity is logged. Put custom database columns in `Extra` after adding them with an application migration.
