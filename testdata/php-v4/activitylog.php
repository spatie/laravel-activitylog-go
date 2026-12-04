<?php

namespace App\Models;

require __DIR__.'/vendor/autoload.php';

use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Foundation\Auth\User as Authenticatable;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Orchestra\Testbench\Foundation\Application;
use Spatie\Activitylog\ActivitylogServiceProvider;
use Spatie\Activitylog\Facades\LogBatch;
use Spatie\Activitylog\LogOptions;
use Spatie\Activitylog\Models\Activity;
use Spatie\Activitylog\Traits\LogsActivity;

class Admin extends Authenticatable
{
    protected $guarded = [];
}

class Article extends Model
{
    use LogsActivity;

    protected $guarded = [];

    protected function casts(): array
    {
        return ['published_at' => 'datetime'];
    }

    public function getActivitylogOptions(): LogOptions
    {
        return LogOptions::defaults()->logOnly(['title', 'status', 'published_at'])->logOnlyDirty();
    }
}

[, $database, $mode] = $argv;

$app = Application::create(options: ['extra' => ['providers' => [ActivitylogServiceProvider::class]]]);
$app['config']->set('database.default', 'roundtrip');
$app['config']->set('database.connections.roundtrip', ['driver' => 'sqlite', 'database' => $database, 'prefix' => '', 'foreign_key_constraints' => false]);
$app['config']->set('auth.providers.users.model', Admin::class);

if ($mode === 'migrate') {
    foreach (['create_activity_log_table', 'add_event_column_to_activity_log_table', 'add_batch_uuid_column_to_activity_log_table'] as $stub) {
        require __DIR__."/vendor/spatie/laravel-activitylog/database/migrations/{$stub}.php.stub";
    }
    (new \CreateActivityLogTable)->up();
    (new \AddEventColumnToActivityLogTable)->up();
    (new \AddBatchUuidColumnToActivityLogTable)->up();
    Schema::create('admins', function (Blueprint $table) {
        $table->id();
        $table->string('name');
        $table->string('email');
        $table->string('password');
        $table->timestamps();
    });
    Schema::create('articles', function (Blueprint $table) {
        $table->id();
        $table->string('title');
        $table->string('status');
        $table->timestamp('published_at')->nullable();
        $table->timestamps();
    });
} elseif ($mode === 'write') {
    Carbon::setTestNow('2026-12-01 12:00:00');
    $admin = Admin::create(['name' => 'Admin', 'email' => 'admin@example.com', 'password' => 'secret']);
    Auth::login($admin);
    LogBatch::setBatch('7d2f5f0e-6c55-4c4b-9b5e-2f1d9c3a8e10');
    $article = Article::create(['title' => 'Draft', 'status' => 'draft']);
    $article->update(['status' => 'published', 'published_at' => '2026-12-01 12:00:00']);
    activity()->performedOn($article)->withProperties(['ip' => '127.0.0.1'])->log('reviewed :subject.title');
    LogBatch::endBatch();
    $article->delete();
    activity('auth')->causedByAnonymous()->withProperties(['guard' => 'admins', 'reason' => 'not_found'])->log('password.reset.failed');
    activity()->performedOn($admin)->event('exported')->log('exported');
} elseif ($mode === 'read') {
    echo json_encode(Activity::query()->orderBy('id')->get()->map(fn (Activity $activity) => [
        'id' => $activity->id,
        'log_name' => $activity->log_name,
        'description' => $activity->description,
        'event' => $activity->event,
        'subject_type' => $activity->subject_type,
        'subject_id' => $activity->subject_id,
        'causer_type' => $activity->causer_type,
        'causer_id' => $activity->causer_id,
        'causer' => $activity->causer?->getKey(),
        'batch_uuid' => $activity->batch_uuid,
        'properties' => $activity->properties?->toArray(),
        'changes' => $activity->changes()->toArray(),
        'raw_properties' => $activity->getRawOriginal('properties'),
    ]), JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
} elseif ($mode === 'fixture') {
    echo json_encode([
        'schema' => DB::selectOne("select sql from sqlite_master where name = 'activity_log'")->sql,
        'rows' => DB::table('activity_log')->orderBy('id')->get(),
    ], JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE).PHP_EOL;
} else {
    fwrite(STDERR, "Unknown mode {$mode}\n");
    exit(1);
}
