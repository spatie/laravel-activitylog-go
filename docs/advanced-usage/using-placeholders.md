---
title: Using placeholders
weight: 4
---

When logging an activity you may use placeholders that start with `:subject`, `:causer`, or `:properties`. These placeholders will be replaced with values from the given subject, causer, or properties.

```go
func logWithPlaceholders(ctx context.Context) (activitylog.Record, error) {
	return activitylog.From(ctx).Activity().
		PerformedOn(activitylog.Reference{Type: "article", ID: "1", Attributes: activitylog.Attributes{"name": "article name"}}).
		CausedBy(activitylog.Reference{Type: "user", ID: "2", Attributes: activitylog.Attributes{"name": "user name"}}).
		WithProperty("laravel", "awesome").
		Log(ctx, "The subject name is :subject.name, the causer name is :causer.name and Laravel is :properties.laravel")
}
```

This logs "The subject name is article name, the causer name is user name and Laravel is awesome". Supply model attributes with `ModelReference(model, attributes)` when using saved models. The package does not load them automatically.

A numeric segment indexes into a list, as PHP's `data_get` does. With `WithProperty("files", []string{"a.csv", "b.csv"})`, `:properties.files.1` becomes "b.csv" and `Property("files.1", nil)` returns "b.csv".
