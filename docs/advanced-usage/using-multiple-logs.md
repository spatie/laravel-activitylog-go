---
title: Using multiple logs
weight: 5
---

## The default log

Without specifying a log name, activities are logged on `default`. Change `Config.DefaultLogName` to use a different name.

## Specifying a log

```go
func logGreeting(ctx context.Context) (activitylog.Record, error) {
	return activitylog.From(ctx).Activity().InLog("other-log").Log(ctx, "hi")
}
```

## Specifying a log for each model

Set `LogOptions.LogName` to a string pointer. Nil uses the package default.

## Using a string constant as log name

Go uses strings rather than PHP backed enums. Convert a custom string type with `string(value)` when calling `InLog`.

## Retrieving activity

```go
func activities(ctx context.Context) ([]activitylog.Record, error) {
	return activitylog.From(ctx).Query(ctx, activitylog.Filter{
		Logs: []string{"default", "other-log"},
	})
}
```

Leave `Logs` empty to retrieve activity from every log.

Log names are strings in Go. A row the PHP package wrote with a NULL log name or event, such as `activity()->inLog(null)->log(...)`, reads as an empty `LogName` or `Event`.
