package activitylog_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	al "github.com/spatie/laravel-activitylog-go"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/schema"
	"go.laravel.com/web"
)

func newApp(t testing.TB, pkg laravel.Package, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	options := []laraveltest.Option{laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite::memory:"}), laraveltest.RefreshDatabase}
	return laraveltest.New(t, laravel.Options{Drivers: []db.Driver{sqlite.Driver}, Packages: []laravel.Package{pkg},
		Routes: laravel.Routes{Bare: func(route *routing.Router, _ *config.Config) {
			route.Get("/log", func(r *web.Request) *web.Response {
				record, err := al.From(r).Activity().Log(r, "Look mum, I logged something")
				if err != nil {
					return web.Fail(err)
				}
				if record == nil {
					return web.Text("disabled")
				}
				return web.Text(record.ActivityData().LogName)
			})
		}},
	}, append(options, with...)...)
}

func requireLog(t *testing.T, ctx context.Context, p *al.Pending, description string) al.Record {
	t.Helper()
	record, err := p.Log(ctx, description)
	if err != nil {
		t.Fatal(err)
	}
	if record == nil {
		t.Fatal("unexpected disabled log")
	}
	return record
}
func records(t *testing.T, ctx context.Context, l *al.Logger, filter al.Filter) []al.Record {
	t.Helper()
	rows, err := l.Query(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestPackageDefaultsEnvironmentOverridesAndIsolation(t *testing.T) {
	pkg := al.New()
	first := newApp(t, pkg, laraveltest.Env(map[string]string{"ACTIVITYLOG_ENABLED": "false"}))
	second := newApp(t, pkg)
	first.Get("/log").AssertOK().AssertSee("disabled")
	second.Get("/log").AssertOK().AssertSee("default")
	first.AssertDatabaseCount("activity_log", 0)
	second.AssertDatabaseCount("activity_log", 1)
	override := newApp(t, al.New(func(c *al.Config) { c.Enabled = true; c.DefaultLogName = "application" }), laraveltest.Env(map[string]string{"ACTIVITYLOG_ENABLED": "false"}))
	override.Get("/log").AssertOK().AssertSee("application")
}

func TestLoggingPropertiesPlaceholdersHooksAndPolymorphicFilters(t *testing.T) {
	client := newApp(t, al.New(func(c *al.Config) {
		c.BeforeLogging = []al.Hook{func(_ context.Context, a *al.Activity) error { a.Properties["hook"] = true; return nil }}
	}))
	ctx := client.Context()
	logger := al.From(ctx)
	subject := al.Reference{Type: "article", ID: "007", Attributes: al.Attributes{"name": "Original"}}
	causer := al.Reference{Type: "user", ID: "9", Attributes: al.Attributes{"name": "Freek"}}
	p := logger.Activity().PerformedOn(subject).CausedBy(causer).Event("published").InLog("news").WithProperties(al.Attributes{"nested": al.Attributes{"key": "value"}})
	if err := p.Tap(ctx, func(_ context.Context, a *al.Activity) error { a.Properties["tap"] = a.CauserID != nil; return nil }); err != nil {
		t.Fatal(err)
	}
	saved := requireLog(t, ctx, p, ":causer.name published :subject.name. :properties.nested.key :properties.missing :unknown.name").ActivityData()
	if saved.ID == 0 || saved.Description != "Freek published Original. value :properties.missing :unknown.name" {
		t.Fatalf("unexpected activity: %+v", saved)
	}
	requireLog(t, ctx, logger.Activity().PerformedOn(al.Reference{Type: "user", ID: "007"}).Event("published").InLog("news"), "decoy")
	event := "published"
	found := records(t, ctx, logger, al.Filter{Logs: []string{"news", "system"}, Subject: &subject, Causer: &causer, Event: &event})
	if len(found) != 1 || found[0].ActivityData().Property("nested.key", nil) != "value" || found[0].ActivityData().Property("tap", nil) != true {
		t.Fatalf("wrong result: %+v", found)
	}
	if saved.Property("missing", "fallback") != "fallback" {
		t.Fatal("missing property default")
	}
	scalars := requireLog(t, ctx, logger.Activity().WithProperties(nil).
		WithProperty("list", []string{"private"}).WithProperty("flag", true), ":properties.list :properties.flag").ActivityData()
	if scalars.Description != ":properties.list true" {
		t.Fatalf("non-scalar placeholder expanded: %s", scalars.Description)
	}
}

func TestCauserResolutionAtLogAndTapAndContextScopes(t *testing.T) {
	actor := "first"
	client := newApp(t, al.New(func(c *al.Config) {
		c.CauserResolver = func(context.Context) (*al.Reference, error) { return &al.Reference{Type: "user", ID: actor}, nil }
	}))
	ctx := client.Context()
	logger := al.From(ctx)
	p := logger.Activity()
	actor = "second"
	if got := *requireLog(t, ctx, p, "late").ActivityData().CauserID; got != "second" {
		t.Fatal(got)
	}
	p = logger.Activity()
	if err := p.Tap(ctx, func(_ context.Context, a *al.Activity) error {
		if *a.CauserID != "second" {
			t.Fatal("tap missing causer")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	actor = "third"
	if got := *requireLog(t, ctx, p, "frozen").ActivityData().CauserID; got != "second" {
		t.Fatal(got)
	}
	anonymous := al.WithCauser(ctx, nil)
	if requireLog(t, anonymous, logger.Activity(), "anonymous").ActivityData().CauserID != nil {
		t.Fatal("anonymous override ignored")
	}
	if r, err := logger.Activity().Log(al.WithoutLogging(ctx), "not saved"); r != nil || err != nil {
		t.Fatalf("disabled: %v %v", r, err)
	}
	if *requireLog(t, ctx, logger.Activity(), "restored").ActivityData().CauserID != "third" {
		t.Fatal("scope leaked")
	}
}

func TestNativeAuthCauserResolvesAuthenticatedUserAndGuest(t *testing.T) {
	client := newApp(t, al.New(func(c *al.Config) {
		c.CauserResolver = al.AuthCauser[Article]("author", func(a *Article) al.Attributes {
			return al.Attributes{"name": a.Name}
		})
	}))
	ctx := client.ActingAs(&Article{ID: 42, Name: "Freek"}).Context()
	logged := requireLog(t, ctx, al.From(ctx).Activity(), ":causer.name edited").ActivityData()
	if logged.Description != "Freek edited" || *logged.CauserID != "42" || *logged.CauserType != "author" {
		t.Fatalf("wrong authenticated causer: %+v", logged)
	}
	guest := client.Context()
	if requireLog(t, guest, al.From(guest).Activity(), "guest").ActivityData().CauserID != nil {
		t.Fatal("authenticated user leaked into guest context")
	}
}

type Article struct {
	ID        int64      `json:"id"`
	Name      string     `json:"name"`
	Text      string     `json:"text"`
	DeletedAt *time.Time `json:"deleted_at"`
}

func (Article) TableName() string { return "articles" }

func (a Article) AuthIdentifier() string  { return strconv.FormatInt(a.ID, 10) }
func (Article) AuthPassword() string      { return "" }
func (Article) AuthRememberToken() string { return "" }

type routedArticle struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
}

func (routedArticle) MorphName() string    { return "articles" }
func (routedArticle) RouteKeyName() string { return "slug" }

func TestModelActivitiesUsePrimaryKeysAndMorphNames(t *testing.T) {
	client := newApp(t, al.New())
	ctx := client.Context()
	article := routedArticle{ID: "007", Slug: "not-the-primary-key"}
	pending, err := al.For(ctx, &article)
	if err != nil {
		t.Fatal(err)
	}
	saved := requireLog(t, ctx, pending, "edited").ActivityData()
	if *saved.SubjectType != "articles" || *saved.SubjectID != "007" {
		t.Fatalf("wrong model identity: %+v", saved)
	}
	ref, err := al.ModelReference(&article, al.Attributes{"title": "News"})
	if err != nil || ref.Attributes["title"] != "News" || ref.ID != "007" {
		t.Fatalf("model reference: %+v %v", ref, err)
	}
	if _, err := al.For(ctx, &routedArticle{}); err == nil {
		t.Fatal("unsaved model accepted")
	}
	if _, err := al.ModelReference[routedArticle](nil, nil); err == nil {
		t.Fatal("nil model accepted")
	}
}

func TestOneCallLogUsesScopedLoggerAndPendingConfiguration(t *testing.T) {
	client := newApp(t, al.New(func(c *al.Config) {
		c.BeforeLogging = []al.Hook{func(_ context.Context, a *al.Activity) error {
			a.Description = "hook " + a.Description
			return nil
		}}
	}))
	ctx := client.Context()
	logger := al.From(ctx).Buffered()
	ctx = al.WithLogger(ctx, logger)
	causer := al.Reference{Type: "users", ID: "91"}
	ctx = al.WithCauser(ctx, &causer)
	article := routedArticle{ID: "007", Slug: "not-the-primary-key"}
	record, err := al.Log(ctx, &article, "edited :properties.source", func(p *al.Pending) {
		p.InLog("news").WithProperty("source", "draft")
	}, func(p *al.Pending) {
		p.WithProperty("source", "editor").Event("updated")
	})
	if err != nil || record == nil {
		t.Fatalf("log: %v %v", record, err)
	}
	client.AssertDatabaseCount("activity_log", 0)
	if logger.PendingCount() != 1 {
		t.Fatal("scoped buffer bypassed")
	}
	if err := logger.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	rows := records(t, ctx, logger, al.Filter{})
	if len(rows) != 1 {
		t.Fatalf("got %d activities, want one", len(rows))
	}
	a := rows[0].ActivityData()
	if *a.SubjectType != "articles" || *a.SubjectID != "007" || *a.CauserID != "91" || a.LogName != "news" || a.Description != "hook edited editor" || a.Event != "updated" {
		t.Fatalf("shortcut lost configuration: %+v", a)
	}
	if record, err := al.Log(al.WithoutLogging(ctx), &article, "disabled"); err != nil || record != nil {
		t.Fatalf("disabled log: %v %v", record, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := al.Log(canceled, &article, "canceled"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	for _, invalid := range []*routedArticle{nil, {}} {
		if _, err := al.Log(ctx, invalid, "invalid", func(*al.Pending) { t.Fatal("configured invalid model") }); err == nil {
			t.Fatal("invalid model accepted")
		}
	}
}

func articleObserver(options func(Article) al.LogOptions) al.Observer[Article] {
	return al.Observer[Article]{Options: options, Snapshot: func(_ context.Context, a Article, changes []model.Change) (al.Snapshot, *al.Snapshot, error) {
		current := al.Snapshot{Reference: al.Reference{Type: "article", ID: strconv.FormatInt(a.ID, 10)}, Attributes: al.Attributes{"name": a.Name, "text": a.Text, "secret": "hidden", "preferences": al.Attributes{"enabled": true}}, Fillable: []string{"name", "text"}, Guarded: []string{"secret"}}
		old := current
		old.Attributes = al.Attributes{}
		for key, value := range current.Attributes {
			old.Attributes[key] = value
		}
		for _, change := range changes {
			old.Attributes[change.Column] = change.Old
		}
		return current, &old, nil
	}}
}
func articleSetup(observer al.Observer[Article]) laraveltest.Option {
	return laraveltest.OptionFunc(func(_ testing.TB, o *laravel.Options) {
		o.Migrations = append(o.Migrations, db.Migration{Name: "2026_12_02_000002_create_articles", Run: func(ctx context.Context) error {
			return schema.Create(ctx, "articles", func(t *schema.Blueprint) {
				t.ID()
				t.String("name")
				t.Text("text")
				t.Timestamp("deleted_at").Nullable()
			})
		}})
		o.Listeners = append(o.Listeners, al.Observe(observer)...)
	})
}

func TestNativeModelEventsTrackDirtyChangesAndRollback(t *testing.T) {
	observer := articleObserver(func(Article) al.LogOptions {
		o := al.DefaultOptions()
		o.Attributes = []string{"name", "text"}
		o.OnlyDirty = true
		o.LogEmpty = false
		o.IgnoreOnly = []string{"text"}
		return o
	})
	client := newApp(t, al.New(), articleSetup(observer))
	ctx := client.Context()
	article := Article{Name: "one", Text: "body"}
	if err := model.Create(ctx, &article); err != nil {
		t.Fatal(err)
	}
	if err := model.Update(ctx, &article, db.Values{"name": "two"}); err != nil {
		t.Fatal(err)
	}
	if err := model.Update(ctx, &article, db.Values{"text": "ignored"}); err != nil {
		t.Fatal(err)
	}
	stop := errors.New("rollback")
	if err := db.Transaction(ctx, func(tx context.Context) error {
		if err := model.Update(tx, &article, db.Values{"name": "rolled back"}); err != nil {
			return err
		}
		return stop
	}); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if err := model.Delete(ctx, &article); err != nil {
		t.Fatal(err)
	}
	rows := records(t, ctx, al.From(ctx), al.Filter{})
	if len(rows) != 3 {
		t.Fatalf("got %d activities", len(rows))
	}
	if got := rows[1].ActivityData().AttributeChanges; !reflect.DeepEqual(got, al.Attributes{"attributes": map[string]any{"name": "two"}, "old": map[string]any{"name": "one"}}) {
		t.Fatalf("wrong changes: %#v", got)
	}
	if rows[2].ActivityData().Event != al.Deleted || rows[2].ActivityData().AttributeChanges["attributes"] != nil {
		t.Fatal("delete should log only old values")
	}
}

func TestRestorationCustomEventsAndSubjectHook(t *testing.T) {
	observer := articleObserver(func(Article) al.LogOptions {
		o := al.DefaultOptions()
		o.Events = []string{al.Restored, "published"}
		o.Description = func(event string) string { return "article " + event }
		return o
	})
	observer.BeforeLogging = func(_ context.Context, article Article, a *al.Activity) error {
		a.Properties["name"] = article.Name
		return nil
	}
	client := newApp(t, al.New(), articleSetup(observer))
	ctx := client.Context()
	deleted := date.Now(ctx)
	article := Article{Name: "restorable", Text: "body", DeletedAt: &deleted}
	if err := model.Create(ctx, &article); err != nil {
		t.Fatal(err)
	}
	if err := model.Update(ctx, &article, db.Values{"deleted_at": nil}); err != nil {
		t.Fatal(err)
	}
	if err := al.RecordEvent(ctx, observer, article, "published"); err != nil {
		t.Fatal(err)
	}
	rows := records(t, ctx, al.From(ctx), al.Filter{})
	if len(rows) != 2 || rows[0].ActivityData().Event != al.Restored || rows[1].ActivityData().Description != "article published" || rows[0].ActivityData().Property("name", nil) != "restorable" {
		t.Fatalf("wrong restoration or custom event: %+v", rows)
	}
}

func TestModelOptionsSelectRelatedRawJSONAndGlobalExclusions(t *testing.T) {
	client := newApp(t, al.New(func(c *al.Config) { c.DefaultExceptAttributes = []string{"secret"} }))
	ctx := client.Context()
	observer := al.Observer[Article]{Options: func(Article) al.LogOptions {
		o := al.DefaultOptions()
		o.Attributes = []string{"*", "author.name", "preferences->enabled"}
		o.RawValues = []string{"name"}
		o.Except = []string{"preferences"}
		o.Fillable = true
		o.Unguarded = true
		return o
	}, Snapshot: func(context.Context, Article, []model.Change) (al.Snapshot, *al.Snapshot, error) {
		return al.Snapshot{Reference: al.Reference{Type: "article", ID: "42"}, Attributes: al.Attributes{"name": "Formatted", "secret": "never", "author": al.Attributes{"name": "Author"}, "preferences": al.Attributes{"enabled": true, "private": "omit"}}, Raw: al.Attributes{"name": "raw"}, Fillable: []string{"name"}}, nil, nil
	}}
	if err := al.RecordEvent(ctx, observer, Article{}, al.Created); err != nil {
		t.Fatal(err)
	}
	changes := records(t, ctx, al.From(ctx), al.Filter{})[0].ActivityData().AttributeChanges["attributes"].(map[string]any)
	if changes["name"] != "raw" || changes["secret"] != nil || changes["author.name"] != "Author" {
		t.Fatalf("wrong changes: %#v", changes)
	}
	if !reflect.DeepEqual(changes["preferences"], map[string]any{"enabled": true}) {
		t.Fatalf("JSON path: %#v", changes)
	}
}

func TestBufferCommitsSavepointsSnapshotsAndFlush(t *testing.T) {
	client := newApp(t, al.New())
	ctx := client.Context()
	logger := al.From(ctx).Buffered()
	stop := errors.New("rollback")
	err := db.Transaction(ctx, func(tx context.Context) error {
		props := al.Attributes{"name": "original", "large": int64(9007199254740993)}
		returned := requireLog(t, tx, logger.Activity().WithProperties(props), "first")
		props["name"] = "mutated"
		returned.ActivityData().Properties["name"] = "returned record mutation"
		err := db.Transaction(tx, func(nested context.Context) error { requireLog(t, nested, logger.Activity(), "discarded"); return stop })
		if !errors.Is(err, stop) {
			return fmt.Errorf("wrong savepoint error: %w", err)
		}
		requireLog(t, tx, logger.Activity(), "second")
		if logger.PendingCount() != 0 {
			t.Fatal("buffered before commit")
		}
		return logger.Flush(tx)
	})
	if err != nil {
		t.Fatal(err)
	}
	rows := records(t, ctx, logger, al.Filter{})
	if len(rows) != 2 || rows[0].ActivityData().Property("name", nil) != "original" || rows[1].ActivityData().Description != "second" || logger.PendingCount() != 0 {
		t.Fatalf("wrong flush: %+v", rows)
	}
	if got := rows[0].ActivityData().Property("large", nil); got != json.Number("9007199254740993") {
		t.Fatalf("lost numeric precision: %v", got)
	}
	if err := db.Transaction(ctx, func(tx context.Context) error { requireLog(t, tx, logger.Activity(), "discard outer"); return stop }); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if logger.PendingCount() != 0 {
		t.Fatal("rolled back activity survived")
	}
}

func TestBufferedHTTPRequestFlushesAndDoesNotLeak(t *testing.T) {
	client := newApp(t, al.New(), laraveltest.Env(map[string]string{"ACTIVITYLOG_BUFFER_ENABLED": "true"}))
	client.Get("/log").AssertOK()
	client.Get("/log").AssertOK()
	client.AssertDatabaseCount("activity_log", 2)
}

func TestNamedDestinationWaitsForSourceCommitAndDiscardsRollback(t *testing.T) {
	client := newApp(t, al.New(func(c *al.Config) { c.Connection = "audit" }), laraveltest.OptionFunc(func(_ testing.TB, o *laravel.Options) {
		o.Configure = func(c *config.Config, _ *config.Env) {
			c.Database.Connections = map[string]config.Connection{"audit": {URL: "sqlite::memory:", MaxConnections: 1}}
		}
	}))
	ctx := client.Context()
	if _, err := (db.Migrator{DB: db.From(db.Connection(ctx, "audit")), Migrations: al.Migrations()}).Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	logger := al.From(ctx)
	stop := errors.New("rollback")
	for _, commit := range []bool{false, true} {
		err := db.Transaction(ctx, func(tx context.Context) error {
			requireLog(t, tx, logger.Activity(), "committed only")
			if len(records(t, ctx, logger, al.Filter{})) != 0 {
				t.Fatal("activity escaped before source commit")
			}
			if !commit {
				return stop
			}
			return nil
		})
		if commit && err != nil || !commit && !errors.Is(err, stop) {
			t.Fatal(err)
		}
	}
	rows := records(t, ctx, logger, al.Filter{})
	if len(rows) != 1 || rows[0].ActivityData().Description != "committed only" {
		t.Fatalf("wrong named destination records: %+v", rows)
	}
	client.AssertDatabaseCount("activity_log", 0)
}

func TestBulkBufferPreservesOrderAcrossDifferentCustomColumns(t *testing.T) {
	client := newApp(t, al.New(), laraveltest.OptionFunc(func(_ testing.TB, o *laravel.Options) {
		o.Migrations = append(o.Migrations, db.Migration{Name: "2026_12_02_000004_add_tenant", Run: func(ctx context.Context) error {
			return schema.Alter(ctx, "activity_log", func(t *schema.Blueprint) { t.String("tenant").Nullable() })
		}})
	}))
	ctx := client.Context()
	logger := al.From(ctx).Buffered()
	for i := range 120 {
		pending := logger.Activity()
		if i < 60 {
			if err := pending.Tap(ctx, func(_ context.Context, a *al.Activity) error { a.Extra["tenant"] = "shop"; return nil }); err != nil {
				t.Fatal(err)
			}
		}
		requireLog(t, ctx, pending, strconv.Itoa(i))
	}
	if err := logger.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	rows := records(t, ctx, logger, al.Filter{})
	if len(rows) != 120 {
		t.Fatalf("got %d records", len(rows))
	}
	for i, row := range rows {
		if row.ActivityData().Description != strconv.Itoa(i) {
			t.Fatalf("order changed at %d: %s", i, row.ActivityData().Description)
		}
	}
	count, err := db.Table("activity_log").WhereEq("tenant", "shop").Count(ctx)
	if err != nil || count != 60 {
		t.Fatalf("custom columns: %d %v", count, err)
	}
}

func TestCleanupStrictBoundaryAndNamedLog(t *testing.T) {
	client := newApp(t, al.New())
	client.FreezeSecond()
	ctx := client.Context()
	logger := al.From(ctx)
	now := date.Now(ctx)
	requireLog(t, ctx, logger.Activity().InLog("news").CreatedAt(now.AddDate(0, 0, -31)), "old")
	requireLog(t, ctx, logger.Activity().InLog("news").CreatedAt(now.AddDate(0, 0, -30)), "boundary")
	requireLog(t, ctx, logger.Activity().InLog("other").CreatedAt(now.AddDate(0, 0, -31)), "other log")
	client.Command("activitylog:clean --days=30 news").AssertSuccessful().AssertErrorOutputContains("Deleted 1 record")
	rows := records(t, ctx, logger, al.Filter{})
	if len(rows) != 2 || rows[0].ActivityData().Description != "boundary" {
		t.Fatalf("wrong survivors: %+v", rows)
	}
	if _, err := logger.Clean(ctx, 0, nil); err == nil {
		t.Fatal("invalid retention accepted")
	}
}

type Audit struct {
	al.Activity
	Tenant string `json:"tenant"`
}

func (Audit) TableName() string { return "audits" }

type auditStore struct{}

func (auditStore) Save(ctx context.Context, a *al.Activity) (al.Record, error) {
	record := &Audit{Activity: *a, Tenant: "tenant-a"}
	return record, model.Create(ctx, record)
}
func (auditStore) Query(ctx context.Context, f al.Filter) ([]al.Record, error) {
	rows, err := f.Apply(db.Table("audits")).Get[Audit](ctx)
	result := make([]al.Record, len(rows))
	for i := range rows {
		result[i] = &rows[i]
	}
	return result, err
}
func (auditStore) Clean(ctx context.Context, cutoff time.Time, log *string) (int64, error) {
	return (al.SQLStore{Table: "audits"}).Clean(ctx, cutoff, log)
}

func TestCustomNativeModelUsedForSaveQueryBufferAndCleanupActions(t *testing.T) {
	pkg := al.New(func(c *al.Config) {
		c.Store = auditStore{}
		c.LogAction = func(ctx context.Context, a *al.Activity, save al.SaveFunc) (al.Record, error) {
			a.Description = "custom " + a.Description
			return save(ctx, a)
		}
		c.CleanAction = func(ctx context.Context, s al.Store, cutoff time.Time, log *string) (int64, error) {
			return s.Clean(ctx, cutoff, log)
		}
	})
	client := newApp(t, pkg, laraveltest.OptionFunc(func(_ testing.TB, o *laravel.Options) {
		o.Migrations = append(o.Migrations, db.Migration{Name: "2026_12_02_000003_create_audits", Run: func(ctx context.Context) error {
			return schema.Create(ctx, "audits", func(t *schema.Blueprint) {
				t.ID()
				t.String("log_name")
				t.Text("description")
				t.String("subject_type").Nullable()
				t.String("subject_id").Nullable()
				t.String("causer_type").Nullable()
				t.String("causer_id").Nullable()
				t.String("event")
				t.JSON("attribute_changes")
				t.JSON("properties")
				t.Timestamps()
				t.String("tenant")
			})
		}})
	}))
	ctx := client.Context()
	logger := al.From(ctx)
	article := routedArticle{ID: "007"}
	record, err := al.Log(ctx, &article, "immediate", func(p *al.Pending) {
		p.CreatedAt(date.Now(ctx).AddDate(0, 0, -400))
	})
	if err != nil {
		t.Fatal(err)
	}
	if record.(*Audit).Tenant != "tenant-a" {
		t.Fatal("wrong returned model")
	}
	buffer := logger.Buffered()
	requireLog(t, ctx, buffer.Activity(), "buffered")
	if err := buffer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	rows := records(t, ctx, logger, al.Filter{})
	if len(rows) != 2 || rows[1].(*Audit).Description != "custom buffered" {
		t.Fatal("custom model not queried")
	}
	n, err := logger.Clean(ctx, 365, nil)
	if err != nil || n != 1 {
		t.Fatalf("cleanup: %d %v", n, err)
	}
	client.AssertDatabaseCount("activity_log", 0)
	client.AssertDatabaseCount("audits", 1)
}

type failingStore struct {
	sql  al.SQLStore
	fail bool
}

func (s *failingStore) Save(ctx context.Context, a *al.Activity) (al.Record, error) {
	if s.fail && a.Description == "second" {
		return nil, errors.New("write failed")
	}
	return s.sql.Save(ctx, a)
}

func (s *failingStore) Query(ctx context.Context, f al.Filter) ([]al.Record, error) {
	return s.sql.Query(ctx, f)
}
func (s *failingStore) Clean(ctx context.Context, t time.Time, log *string) (int64, error) {
	return s.sql.Clean(ctx, t, log)
}

func TestFlushFailureRollsBackAndRetainsBufferForRetry(t *testing.T) {
	store := &failingStore{fail: true}
	client := newApp(t, al.New(func(c *al.Config) { c.Store = store }))
	ctx := client.Context()
	logger := al.From(ctx).Buffered()
	requireLog(t, ctx, logger.Activity(), "first")
	requireLog(t, ctx, logger.Activity(), "second")
	if err := logger.Flush(ctx); err == nil {
		t.Fatal("expected failure")
	}
	client.AssertDatabaseCount("activity_log", 0)
	if logger.PendingCount() != 2 {
		t.Fatal("failed flush lost records")
	}
	store.fail = false
	if err := logger.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseCount("activity_log", 2)
}

func TestCancellationHookErrorsAndConcurrentBuilders(t *testing.T) {
	denied := errors.New("hook denied")
	client := newApp(t, al.New(func(c *al.Config) {
		c.BeforeLogging = []al.Hook{func(_ context.Context, a *al.Activity) error {
			if a.Description == "deny" {
				return denied
			}
			return nil
		}}
	}))
	ctx := client.Context()
	logger := al.From(ctx)
	if _, err := logger.Activity().Log(ctx, "deny"); !errors.Is(err, denied) {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := logger.Activity().Log(canceled, "cancel"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			if _, err := logger.Activity().WithProperty("index", i).Log(ctx, "concurrent"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	client.AssertDatabaseCount("activity_log", 8)
}

func ExampleActivity_Property() {
	activity := al.Activity{Properties: al.Attributes{"request": al.Attributes{"ip": "127.0.0.1"}}}
	fmt.Println(activity.Property("request.ip", nil))
	fmt.Println(activity.Property("missing", "default"))
	// Output:
	// 127.0.0.1
	// default
}
