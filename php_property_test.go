package activitylog_test

import (
	"reflect"
	"testing"

	al "github.com/spatie/laravel-activitylog-go"
)

func TestPropertyPathsIndexIntoLists(t *testing.T) {
	client := newApp(t, al.New())
	ctx := client.Context()
	logged := requireLog(t, ctx, al.From(ctx).Activity().
		WithProperty("tags", []string{"go", "php"}).
		WithProperty("rows", []any{al.Attributes{"id": 7}}), ":properties.tags.1 :properties.rows.0.id :properties.tags.2 :properties.tags.01").ActivityData()
	if logged.Description != "php 7 :properties.tags.2 :properties.tags.01" {
		t.Fatalf("description %q", logged.Description)
	}
	read := records(t, ctx, al.From(ctx), al.Filter{})[0].ActivityData()
	if read.Property("tags.0", nil) != "go" || read.Property("rows.0.id", nil).(interface{ String() string }).String() != "7" || read.Property("tags.-1", "none") != "none" || read.Property("tags.x", "none") != "none" {
		t.Fatalf("properties %+v", read.Properties)
	}
}

func TestPHPRoundTripOfPropertyPathsIntoLists(t *testing.T) {
	path := phpDatabase(t)
	ctx := phpApp(t, path)
	subject := al.Reference{Type: "App\\Models\\Article", ID: "4"}
	saved := requireLog(t, ctx, al.From(ctx).Activity().PerformedOn(subject).Event("exported").
		WithProperty("files", []string{"admins.csv", "articles.csv"}), "exported :properties.files.1").ActivityData()
	rows := phpRead(t, path)
	byPHP, byGo := rows[7], rows[saved.ID]
	if *byPHP.SubjectID != 4 || byPHP.Description != "exported articles.csv" || saved.Description != byPHP.Description {
		t.Fatalf("PHP described %q, Go described %q", byPHP.Description, saved.Description)
	}
	if !reflect.DeepEqual(byGo.Properties, byPHP.Properties) {
		t.Fatalf("PHP read %+v, want %+v", byGo.Properties, byPHP.Properties)
	}
}
