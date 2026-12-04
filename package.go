package activitylog

import (
	"context"
	"flag"
	"fmt"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/web"
)

// Config preserves the PHP package's model, resolver and action extension points.
type Config struct {
	Enabled                 bool
	DefaultLogName          string
	CleanAfterDays          int
	DefaultExceptAttributes []string
	Buffer                  bool
	Connection              string
	Store                   Store
	SkipMigrations          bool
	CauserResolver          func(context.Context) (*Reference, error)
	ResolveDescription      func(*Activity, *Reference, *Reference) string
	TransformChanges        Hook
	BeforeLogging           []Hook
	LogAction               LogAction
	CleanAction             CleanAction
}

// Defaults enables immediate logging to activity_log with a 365-day retention policy.
func Defaults() Config {
	return Config{Enabled: true, DefaultLogName: "default", CleanAfterDays: 365, Store: SQLStore{}}
}

// Package installs activity logging, the migration and the cleanup command.
type Package struct{ configure []func(*Config) }
type service struct{ cfg Config }

func New(configure ...func(*Config)) *Package { return &Package{configure: configure} }

func (p *Package) Register(app *laravel.Registrar) error {
	cfg := Defaults()
	cfg.Enabled = app.Env().Bool("ACTIVITYLOG_ENABLED", true)
	cfg.Buffer = app.Env().Bool("ACTIVITYLOG_BUFFER_ENABLED", false)
	for _, change := range p.configure {
		change(&cfg)
	}
	if cfg.CleanAfterDays <= 0 || cfg.CleanAfterDays > 3650000 {
		return fmt.Errorf("activitylog: invalid clean-after days")
	}
	if cfg.Store == nil {
		return fmt.Errorf("activitylog: store must not be nil")
	}
	app.Services(&service{cfg})
	if !cfg.SkipMigrations {
		app.Migrations(Migrations()...)
	}
	app.Commands(&CleanCommand{days: cfg.CleanAfterDays})
	if cfg.Buffer {
		app.Middleware(func(m *laravel.Middleware) {
			m.Global.Append(web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
				logger := NewLogger(cfg)
				r = r.WithContext(WithLogger(r, logger))
				response := next(r)
				if err := logger.Flush(r); err != nil {
					return web.Fail(err)
				}
				return response
			}))
		})
	}
	return nil
}

// From returns the scoped logger, or a fresh immediate logger using the app's configuration.
// Jobs with buffering enabled must retain this logger, pass WithLogger to model writes and Flush it.
func From(ctx context.Context) *Logger {
	if logger, ok := ctx.Value(loggerKey).(*Logger); ok {
		return logger
	}
	return NewLogger(laravel.ServicesOf[*service](ctx).cfg)
}

// AuthCauser resolves the current native auth user with a concrete model type.
// Configure this instead of guessing the application's polymorphic user name.
// It resolves nil when the route authenticates another user type, so applications
// with several user models can combine one resolver per type with FirstCauser.
func AuthCauser[T any](kind string, attributes func(*T) Attributes) func(context.Context) (*Reference, error) {
	return func(ctx context.Context) (*Reference, error) {
		id := auth.ID(ctx)
		if id == "" {
			return nil, nil
		}
		user, ok := authUser[T](ctx)
		if !ok {
			return nil, nil
		}
		ref := &Reference{Type: kind, ID: id}
		if attributes != nil {
			ref.Attributes = attributes(user)
		}
		return ref, nil
	}
}

// FirstCauser returns the first non-nil causer, or the first error, from resolvers in order.
func FirstCauser(resolvers ...func(context.Context) (*Reference, error)) func(context.Context) (*Reference, error) {
	return func(ctx context.Context) (*Reference, error) {
		for _, resolve := range resolvers {
			ref, err := resolve(ctx)
			if err != nil || ref != nil {
				return ref, err
			}
		}
		return nil, nil
	}
}

// authUser reports false instead of panicking when the route's guard authenticates another type.
func authUser[T any](ctx context.Context) (user *T, ok bool) {
	defer func() {
		if recover() != nil {
			user, ok = nil, false
		}
	}()
	return auth.User[T](ctx), true
}

// CleanCommand exposes the configured cleanup action as activitylog:clean.
type CleanCommand struct {
	days  int
	force bool
}

func (*CleanCommand) Name() string        { return "activitylog:clean" }
func (*CleanCommand) Description() string { return "Delete old activity records" }
func (c *CleanCommand) Flags(f *flag.FlagSet) {
	f.IntVar(&c.days, "days", c.days, "Retention in days")
	f.BoolVar(&c.force, "force", false, "Allow cleanup in production")
}
func (*CleanCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "log", Description: "Only clean this log"}}
}
func (c *CleanCommand) Run(ctx context.Context, out *console.Console) error {
	if config.From(ctx).App.Env == "production" && !c.force {
		return fmt.Errorf("activitylog: use --force to clean in production")
	}
	var log *string
	if len(out.Args) > 0 {
		log = &out.Args[0]
	}
	n, err := From(ctx).Clean(ctx, c.days, log)
	if err != nil {
		return err
	}
	out.Infof("Deleted %d record(s) from the activity log.", n)
	return nil
}
