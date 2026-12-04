---
title: Causer resolver
weight: 11
---

The causer resolver handles resolving who caused an activity. For most use cases, use a scoped causer with `WithCauser`. See [define causer for runtime](define-causer-for-runtime.md).

## Advanced usage

For custom resolution, configure `Config.CauserResolver` with a context-aware function:

```go
func activityPackage() *activitylog.Package {
	return activitylog.New(func(cfg *activitylog.Config) {
		cfg.CauserResolver = func(ctx context.Context) (*activitylog.Reference, error) {
			return &activitylog.Reference{Type: "system", ID: "importer"}, nil
		}
	})
}
```

For native authentication, use `AuthCauser[User]("user", attributes)`. It reads the authenticated ID at log time. The optional attributes function supplies safe user values for placeholders. Pass nil when only ID and type are needed. On a route that authenticates another user type, `AuthCauser` resolves nil.

When an application has several user models, such as admins on the dashboard and customers on the API, combine one resolver per model with `FirstCauser`. It returns the first causer found, as PHP stores the morph class of whichever model the guard returns:

```go
func activityPackage() *activitylog.Package {
	return activitylog.New(func(cfg *activitylog.Config) {
		cfg.CauserResolver = activitylog.FirstCauser(
			activitylog.AuthCauser[models.Admin]("App\\Models\\Admin", nil),
			activitylog.AuthCauser[models.User]("App\\Models\\User", nil),
		)
	})
}
```

An explicit builder causer takes priority over `WithCauser`, which takes priority over the resolver. Return nil for an anonymous activity. Resolver errors are returned to the caller.
