package activitylog_test

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"testing"

	al "github.com/spatie/laravel-activitylog-go"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
)

type Admin struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func (Admin) TableName() string { return "admins" }

func (a Admin) AuthIdentifier() string  { return strconv.FormatInt(a.ID, 10) }
func (Admin) AuthPassword() string      { return "" }
func (Admin) AuthRememberToken() string { return "" }

func adminOrAuthor() func(c *al.Config) {
	return func(c *al.Config) {
		c.CauserResolver = al.FirstCauser(
			al.AuthCauser[Admin]("App\\Models\\Admin", nil),
			al.AuthCauser[Article]("author", func(a *Article) al.Attributes { return al.Attributes{"name": a.Name} }),
		)
	}
}

func TestAuthCauserResolvesNilForAnotherUserType(t *testing.T) {
	client := newApp(t, al.New(adminOrAuthor()))
	author := client.ActingAs(&Article{ID: 42, Name: "Freek"}).Context()
	logged := requireLog(t, author, al.From(author).Activity(), ":causer.name edited").ActivityData()
	if logged.Description != "Freek edited" || *logged.CauserType != "author" || *logged.CauserID != "42" {
		t.Fatalf("author causer: %+v", logged)
	}
	admin := client.ActingAs(&Admin{ID: 7, Name: "Admin"}).Context()
	logged = requireLog(t, admin, al.From(admin).Activity(), "exported").ActivityData()
	if *logged.CauserType != "App\\Models\\Admin" || *logged.CauserID != "7" {
		t.Fatalf("admin causer: %+v", logged)
	}
	onlyAuthors := newApp(t, al.New(func(c *al.Config) { c.CauserResolver = al.AuthCauser[Article]("author", nil) }))
	other := onlyAuthors.ActingAs(&Admin{ID: 7}).Context()
	if requireLog(t, other, al.From(other).Activity(), "exported").ActivityData().CauserID != nil {
		t.Fatal("an admin was logged as an author")
	}
	guest := client.Context()
	if requireLog(t, guest, al.From(guest).Activity(), "guest").ActivityData().CauserID != nil {
		t.Fatal("guest has a causer")
	}
}

func TestFirstCauserStopsAtTheFirstCauserOrError(t *testing.T) {
	client := newApp(t, al.New())
	ctx := client.Context()
	calls := 0
	none := func(context.Context) (*al.Reference, error) { calls++; return nil, nil }
	found := func(context.Context) (*al.Reference, error) {
		calls++
		return &al.Reference{Type: "user", ID: "1"}, nil
	}
	failing := func(context.Context) (*al.Reference, error) { calls++; return nil, errors.New("lookup failed") }
	if ref, err := al.FirstCauser(none, found, failing)(ctx); err != nil || ref.ID != "1" || calls != 2 {
		t.Fatalf("found %+v %v after %d calls", ref, err, calls)
	}
	if ref, err := al.FirstCauser(none, failing, found)(ctx); err == nil || ref != nil {
		t.Fatalf("error %+v %v", ref, err)
	}
	if ref, err := al.FirstCauser()(ctx); err != nil || ref != nil {
		t.Fatalf("empty %+v %v", ref, err)
	}
}

func TestPHPRoundTripOfAuthCauser(t *testing.T) {
	path := phpDatabase(t)
	client := laraveltest.New(t, laravel.Options{Drivers: []db.Driver{sqlite.Driver}, Packages: []laravel.Package{al.New(adminOrAuthor(), func(c *al.Config) { c.SkipMigrations = true })}},
		laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite://" + filepath.ToSlash(path)}))
	ctx := client.ActingAs(&Admin{ID: 1, Name: "Admin"}).Context()
	saved := requireLog(t, ctx, al.From(ctx).Activity().InLog("auth"), "login").ActivityData()
	read := phpRead(t, path)[saved.ID]
	if read.CauserType == nil || *read.CauserType != "App\\Models\\Admin" || read.Causer == nil || *read.Causer != 1 {
		t.Fatalf("PHP read %+v", read)
	}
}
