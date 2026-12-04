package activitylog_test

import (
	"reflect"
	"testing"

	al "github.com/spatie/laravel-activitylog-go"
	"go.laravel.com/db"
)

func TestReadsEmptyAndListJSONWrittenByPHP(t *testing.T) {
	ctx := phpFixture(t)
	logger := al.From(ctx)
	article := al.Reference{Type: "App\\Models\\Article", ID: "1"}
	events := records(t, ctx, logger, al.Filter{Subject: &article})
	if len(events) != 3 {
		t.Fatalf("got %d model events", len(events))
	}
	created := events[0].ActivityData()
	if created.Properties == nil || len(created.Properties) != 0 || created.Property("ip", "none") != "none" {
		t.Fatalf("empty properties: %#v", created.Properties)
	}
	if created.AttributeChanges["attributes"].(map[string]any)["title"] != "Draft" || *created.SubjectID != "1" || *created.CauserType != "App\\Models\\Admin" {
		t.Fatalf("created event: %+v", created)
	}
	admin := al.Reference{Type: "App\\Models\\Admin", ID: "1"}
	exported := records(t, ctx, logger, al.Filter{Subject: &admin})
	if len(exported) != 1 || exported[0].ActivityData().Properties == nil || len(exported[0].ActivityData().AttributeChanges) != 0 {
		t.Fatalf("empty activity: %+v", exported)
	}
	listed := al.Reference{Type: "App\\Models\\Article", ID: "2"}
	tagged := records(t, ctx, logger, al.Filter{Subject: &listed})
	if len(tagged) != 1 || !reflect.DeepEqual(tagged[0].ActivityData().Properties, al.Attributes{"0": "go", "1": "php"}) || tagged[0].ActivityData().Property("1", nil) != "php" {
		t.Fatalf("list properties: %+v", tagged)
	}
}

func TestStoresEmptyJSONAsPHPDoes(t *testing.T) {
	client := newApp(t, al.New())
	ctx := client.Context()
	requireLog(t, ctx, al.From(ctx).Activity(), "plain")
	requireLog(t, ctx, al.From(ctx).Activity().WithProperties(nil).WithChanges(nil), "nil")
	var stored []struct {
		Properties       string
		AttributeChanges string
	}
	if err := db.Table("activity_log").Select("properties", "attribute_changes").OrderBy("id").GetInto(ctx, &stored); err != nil {
		t.Fatal(err)
	}
	for _, row := range stored {
		if row.Properties != "[]" || row.AttributeChanges != "[]" {
			t.Fatalf("stored %+v", row)
		}
	}
	rows := records(t, ctx, al.From(ctx), al.Filter{})
	if len(rows) != 2 || rows[0].ActivityData().Properties == nil || len(rows[0].ActivityData().Properties) != 0 {
		t.Fatalf("read back %+v", rows)
	}
}

func TestPHPRoundTripOfEmptyJSON(t *testing.T) {
	path := phpDatabase(t)
	ctx := phpApp(t, path)
	logger := al.From(ctx)
	admin := al.Reference{Type: "App\\Models\\Admin", ID: "1"}
	exported := records(t, ctx, logger, al.Filter{Subject: &admin})
	if len(exported) != 1 || len(exported[0].ActivityData().Properties) != 0 || len(exported[0].ActivityData().AttributeChanges) != 0 {
		t.Fatalf("Go read %+v", exported)
	}
	listed := al.Reference{Type: "App\\Models\\Article", ID: "2"}
	if tagged := records(t, ctx, logger, al.Filter{Subject: &listed}); len(tagged) != 1 || tagged[0].ActivityData().Property("0", nil) != "go" {
		t.Fatalf("Go read %+v", tagged)
	}
	saved := requireLog(t, ctx, logger.Activity().PerformedOn(admin).CausedBy(admin).Event("viewed"), "viewed").ActivityData()
	read := phpRead(t, path)[saved.ID]
	if *read.RawProperties != "[]" || *read.RawAttributeChanges != "[]" || !reflect.DeepEqual(read.Properties, []any{}) || !reflect.DeepEqual(read.AttributeChanges, []any{}) {
		t.Fatalf("PHP read %+v", read)
	}
	if read.Causer == nil || *read.Causer != 1 || *read.SubjectID != 1 || *read.Event != "viewed" {
		t.Fatalf("PHP read %+v", read)
	}
}
