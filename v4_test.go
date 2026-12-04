package activitylog_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	al "github.com/spatie/laravel-activitylog-go"
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
)

const v4Batch = "7d2f5f0e-6c55-4c4b-9b5e-2f1d9c3a8e10"

func v4App(t *testing.T, path string) context.Context {
	t.Helper()
	client := laraveltest.New(t, laravel.Options{Drivers: []db.Driver{sqlite.Driver}, Packages: []laravel.Package{al.New(func(c *al.Config) {
		c.SkipMigrations = true
		c.Store = al.V4Store{}
	})}}, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite://" + filepath.ToSlash(path)}))
	return client.Context()
}

func v4Fixture(t *testing.T) context.Context {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "php-v4", "activity_log.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Schema string
		Rows   []map[string]any
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&fixture); err != nil {
		t.Fatal(err)
	}
	ctx := v4App(t, filepath.Join(t.TempDir(), "php.sqlite"))
	if _, err := db.From(ctx).Exec(ctx, fixture.Schema); err != nil {
		t.Fatal(err)
	}
	for _, row := range fixture.Rows {
		values := db.Values{}
		for column, value := range row {
			if number, ok := value.(json.Number); ok {
				if value, err = strconv.ParseInt(number.String(), 10, 64); err != nil {
					t.Fatal(err)
				}
			}
			values[column] = value
		}
		if err := db.Table("activity_log").Insert(ctx, values); err != nil {
			t.Fatal(err)
		}
	}
	return ctx
}

func phpV4(t *testing.T, path, mode string) []byte {
	t.Helper()
	dir := filepath.Join("testdata", "php-v4")
	if _, err := os.Stat(filepath.Join(dir, "vendor", "autoload.php")); err != nil {
		if os.Getenv("ACTIVITYLOG_PHP") == "required" {
			t.Fatal("run composer install in testdata/php-v4")
		}
		t.Skip("run composer install in testdata/php-v4 to test against version 4 of the PHP package")
	}
	command := exec.CommandContext(t.Context(), "php", "activitylog.php", path, mode)
	command.Dir = dir
	var stderr bytes.Buffer
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		t.Fatalf("php %s: %v\n%s", mode, err, stderr.String())
	}
	return out
}

type v4PHPActivity struct {
	ID            int64   `json:"id"`
	LogName       *string `json:"log_name"`
	Description   string  `json:"description"`
	Event         *string `json:"event"`
	SubjectID     *int64  `json:"subject_id"`
	Causer        *int64  `json:"causer"`
	BatchUUID     *string `json:"batch_uuid"`
	Properties    any     `json:"properties"`
	Changes       any     `json:"changes"`
	RawProperties *string `json:"raw_properties"`
}

func TestV4StoreReadsRowsWrittenByPHP(t *testing.T) {
	ctx := v4Fixture(t)
	rows := records(t, ctx, al.From(ctx), al.Filter{})
	if len(rows) != 6 {
		t.Fatalf("got %d rows", len(rows))
	}
	created, updated, reviewed, deleted, auth, exported := rows[0].ActivityData(), rows[1].ActivityData(), rows[2].ActivityData(), rows[3].ActivityData(), rows[4].ActivityData(), rows[5].ActivityData()
	if created.Event != "created" || created.AttributeChanges["attributes"].(map[string]any)["title"] != "Draft" || len(created.Properties) != 0 || created.Extra["batch_uuid"] != v4Batch {
		t.Fatalf("created %+v", created)
	}
	if updated.AttributeChanges["old"].(map[string]any)["status"] != "draft" || updated.AttributeChanges["attributes"].(map[string]any)["status"] != "published" {
		t.Fatalf("updated %+v", updated)
	}
	if reviewed.Event != "" || reviewed.Description != "reviewed Draft" || reviewed.Property("ip", nil) != "127.0.0.1" || len(reviewed.AttributeChanges) != 0 || reviewed.Extra["batch_uuid"] != v4Batch {
		t.Fatalf("reviewed %+v", reviewed)
	}
	if _, ok := deleted.AttributeChanges["old"]; !ok || deleted.Extra["batch_uuid"] != nil {
		t.Fatalf("deleted %+v", deleted)
	}
	if auth.LogName != "auth" || auth.CauserID != nil || auth.Property("reason", nil) != "not_found" {
		t.Fatalf("auth %+v", auth)
	}
	if len(exported.Properties) != 0 || len(exported.AttributeChanges) != 0 || *exported.SubjectType != "App\\Models\\Admin" {
		t.Fatalf("exported %+v", exported)
	}
}

func logV4Change(t *testing.T, ctx context.Context, logger *al.Logger) al.Record {
	t.Helper()
	p := logger.Activity().PerformedOn(al.Reference{Type: "App\\Models\\Article", ID: "1"}).Event("updated").WithProperty("ip", "10.0.0.1").
		WithChanges(al.Attributes{"attributes": al.Attributes{"status": "archived"}, "old": al.Attributes{"status": "published"}})
	if err := p.Tap(ctx, func(_ context.Context, a *al.Activity) error { a.Extra["batch_uuid"] = v4Batch; return nil }); err != nil {
		t.Fatal(err)
	}
	return requireLog(t, ctx, p, "updated")
}

func TestV4StoreSavesChangesInsideProperties(t *testing.T) {
	ctx := v4Fixture(t)
	saved := logV4Change(t, ctx, al.From(ctx)).ActivityData()
	buffered := al.From(ctx).Buffered()
	logV4Change(t, ctx, buffered)
	if err := buffered.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var stored []struct {
		Properties string
		BatchUUID  string
	}
	if err := db.Table("activity_log").Select("properties", "batch_uuid").Where("id", ">=", saved.ID).OrderBy("id").GetInto(ctx, &stored); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"ip": "10.0.0.1", "attributes": map[string]any{"status": "archived"}, "old": map[string]any{"status": "published"}}
	for _, row := range stored {
		var properties map[string]any
		if err := json.Unmarshal([]byte(row.Properties), &properties); err != nil || !reflect.DeepEqual(properties, want) || row.BatchUUID != v4Batch {
			t.Fatalf("stored %+v", row)
		}
	}
	if len(stored) != 2 {
		t.Fatalf("stored %d rows", len(stored))
	}
	read := records(t, ctx, al.From(ctx), al.Filter{Event: &saved.Event})
	last := read[len(read)-1].ActivityData()
	if last.Property("ip", nil) != "10.0.0.1" || last.AttributeChanges["old"].(map[string]any)["status"] != "published" || last.Extra["batch_uuid"] != v4Batch {
		t.Fatalf("read back %+v", last)
	}
}

func TestPHPRoundTripOfV4Table(t *testing.T) {
	path, err := filepath.Abs(filepath.Join(t.TempDir(), "php.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	phpV4(t, path, "migrate")
	phpV4(t, path, "write")
	ctx := v4App(t, path)
	rows := records(t, ctx, al.From(ctx), al.Filter{})
	if len(rows) != 6 || rows[1].ActivityData().AttributeChanges["old"] == nil || rows[2].ActivityData().Extra["batch_uuid"] != v4Batch {
		t.Fatalf("Go read %+v", rows)
	}
	saved := logV4Change(t, ctx, al.From(ctx)).ActivityData()
	var read []v4PHPActivity
	if err := json.Unmarshal(phpV4(t, path, "read"), &read); err != nil {
		t.Fatal(err)
	}
	last := read[len(read)-1]
	wantChanges := map[string]any{"attributes": map[string]any{"status": "archived"}, "old": map[string]any{"status": "published"}}
	if last.ID != saved.ID || *last.Event != "updated" || *last.SubjectID != 1 || *last.BatchUUID != v4Batch || !reflect.DeepEqual(last.Changes, wantChanges) {
		t.Fatalf("PHP read %+v", last)
	}
	if last.Properties.(map[string]any)["ip"] != "10.0.0.1" {
		t.Fatalf("PHP properties %+v", last.Properties)
	}
	batched := 0
	for _, row := range read {
		if row.BatchUUID != nil && *row.BatchUUID == v4Batch {
			batched++
		}
	}
	if batched != 4 {
		t.Fatalf("PHP found %d activities in the batch", batched)
	}
}
