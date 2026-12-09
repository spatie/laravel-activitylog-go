---
title: Customizing actions
weight: 7
---

The package uses action functions for its core operations. You can replace these to customize behavior.

## Available actions

### LogAction

Called every time an activity is logged. It receives the activity after description replacement and hooks, and a `SaveFunc` for saving it.

### CleanAction

Called by the `activitylog:clean` command. Handles deleting old activity records.

## Overriding an action

```go
func activityPackage() *activitylog.Package {
	return activitylog.New(func(cfg *activitylog.Config) {
		cfg.LogAction = func(ctx context.Context, a *activitylog.Activity, save activitylog.SaveFunc) (activitylog.Record, error) {
			a.Description = "audit: " + a.Description
			return save(ctx, a)
		}
	})
}
```

Use `ResolveDescription` to replace placeholder formatting, `TransformChanges` to redact changes, and `BeforeLogging` to enrich records. To dispatch a custom queue job, implement the action in your application, register that job with `app.Jobs` and serialize only activity data. The package does not ship a job class or assume your queue policy.

## Manipulating changes

```go
func redactPasswords() *activitylog.Package {
	return activitylog.New(func(cfg *activitylog.Config) {
		cfg.TransformChanges = func(ctx context.Context, a *activitylog.Activity) error {
			for _, key := range []string{"attributes", "old"} {
				if values, ok := a.AttributeChanges[key].(activitylog.Attributes); ok {
					delete(values, "password")
				}
			}
			return nil
		}
	})
}
```

Observer-generated change maps are `Attributes` before saving. If you supplied decoded JSON manually, its nested maps are `map[string]any`, so handle that type too. Selecting safe attributes is preferable to redacting after capture.

## Custom activity models

Set `Config.Store` to a type implementing `Store`. Its `Save` can construct your native model and return it as a `Record`. Embed `Activity` in that model to inherit `ActivityData`. `Query` returns the same concrete record type. `Clean` implements retention for that model's destination.

Implement `Query(context.Context, Filter) ([]Record, error)` and `Clean(context.Context, time.Time, *string) (int64, error)` too. Register your schema with application migrations and set `SkipMigrations` if you do not want the default table. If you implement `BatchStore`, its `SaveBatch` must use the same model and destination as `Save`.

## Overridable behavior

| PHP extension point | Go replacement |
| --- | --- |
| activity model | `Store` and `Record` |
| `resolveDescription`, `replacePlaceholders` | `Config.ResolveDescription` |
| `transformChanges` | `Config.TransformChanges` |
| subject `beforeActivityLogged` | `Observer.BeforeLogging` |
| global `beforeLogging` | `Config.BeforeLogging` |
| `save` | `Config.LogAction` receives a `SaveFunc` that saves through the configured store or adds the activity to the buffer |
| `deferUntilAfterCommit` | Automatic when `Config.Buffer` is enabled or `Config.Connection` is set. See [database transactions](../installation-and-setup.md#database-transactions) |
| `shouldBuffer` | `Config.Buffer`, or an explicit `Logger.Buffered()` scope. Explicit scopes must call `Flush` |
| cleanup cutoff and deletion | `Config.CleanAction`, `Store.Clean` |
| causer resolver | `Config.CauserResolver`, `WithCauser` |
