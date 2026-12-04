package activitylog_test

import (
	"testing"

	al "github.com/spatie/laravel-activitylog-go"
)

func TestReadsNullLogNameAndEventWrittenByPHP(t *testing.T) {
	ctx := phpFixture(t)
	subject := al.Reference{Type: "App\\Models\\Article", ID: "3"}
	rows := records(t, ctx, al.From(ctx), al.Filter{Subject: &subject})
	if len(rows) != 1 {
		t.Fatalf("got %d rows", len(rows))
	}
	a := rows[0].ActivityData()
	if a.LogName != "" || a.Event != "" || a.Description != "reviewed Unnamed" || a.Property("ip", nil) != "127.0.0.1" || a.CreatedAt.IsZero() {
		t.Fatalf("read %+v", a)
	}
}

func TestPHPRoundTripOfNullLogNameAndEvent(t *testing.T) {
	path := phpDatabase(t)
	ctx := phpApp(t, path)
	logger := al.From(ctx)
	subject := al.Reference{Type: "App\\Models\\Article", ID: "3"}
	rows := records(t, ctx, logger, al.Filter{Subject: &subject})
	if len(rows) != 1 || rows[0].ActivityData().LogName != "" || rows[0].ActivityData().Event != "" || *rows[0].ActivityData().CauserID != "1" {
		t.Fatalf("Go read %+v", rows)
	}
	saved := requireLog(t, ctx, logger.Activity().PerformedOn(subject).WithProperty("ip", "10.0.0.1").WithChanges(al.Attributes{"attributes": al.Attributes{"status": "published"}}), "published").ActivityData()
	read := phpRead(t, path)[saved.ID]
	if read.LogName == nil || *read.LogName != "default" || read.Description != "published" || *read.SubjectID != 3 || read.Properties.(map[string]any)["ip"] != "10.0.0.1" {
		t.Fatalf("PHP read %+v", read)
	}
	if again := records(t, ctx, logger, al.Filter{Subject: &subject}); len(again) != 2 || again[1].ActivityData().ID != saved.ID {
		t.Fatalf("Go read %+v", again)
	}
}
