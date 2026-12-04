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
use Spatie\Activitylog\Models\Activity;
use Spatie\Activitylog\Models\Concerns\LogsActivity;
use Spatie\Activitylog\Support\LogOptions;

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
        return ['published_at' => 'datetime', 'meta' => 'array'];
    }

    public function getActivitylogOptions(): LogOptions
    {
        return LogOptions::defaults()->logOnly(['title', 'status', 'published_at', 'meta'])->logOnlyDirty();
    }
}

[, $database, $mode] = $argv;

$app = Application::create(options: ['extra' => ['providers' => [ActivitylogServiceProvider::class]]]);
$app['config']->set('database.default', 'roundtrip');
$app['config']->set('database.connections.roundtrip', ['driver' => 'sqlite', 'database' => $database, 'prefix' => '', 'foreign_key_constraints' => false]);
$app['config']->set('auth.providers.users.model', Admin::class);

if ($mode === 'migrate') {
    (require __DIR__.'/vendor/spatie/laravel-activitylog/database/migrations/create_activity_log_table.php.stub')->up();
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
        $table->json('meta')->nullable();
        $table->timestamps();
    });
} elseif ($mode === 'write') {
    Carbon::setTestNow('2026-12-01 12:00:00');
    $admin = Admin::create(['name' => 'Admin', 'email' => 'admin@example.com', 'password' => 'secret']);
    Auth::login($admin);
    $article = Article::create(['title' => 'Draft', 'status' => 'draft', 'meta' => ['tags' => ['go']]]);
    $article->update(['status' => 'published', 'published_at' => '2026-12-01 12:00:00']);
    $article->delete();
    activity()->performedOn($admin)->event('exported')->log('exported');
    activity()->performedOn(Article::withoutEvents(fn () => Article::create(['title' => 'Listed', 'status' => 'draft'])))
        ->event('tagged')->withProperties(['go', 'php'])->withChanges(['attributes' => ['tags' => ['go', 'php']]])->log('tagged');
    activity()->inLog(null)->performedOn(Article::withoutEvents(fn () => Article::create(['title' => 'Unnamed', 'status' => 'draft'])))
        ->withProperties(['ip' => '127.0.0.1'])->withChanges(['attributes' => ['status' => 'draft']])->log('reviewed :subject.title');
    activity()->performedOn(Article::withoutEvents(fn () => Article::create(['title' => 'Exported', 'status' => 'draft'])))
        ->event('exported')->withProperties(['files' => ['admins.csv', 'articles.csv']])->log('exported :properties.files.1');
    activity('auth')->causedByAnonymous()->withProperties(['guard' => 'admins', 'reason' => 'not_found'])->log('password.reset.failed');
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
        'properties' => $activity->properties?->toArray(),
        'attribute_changes' => $activity->attribute_changes?->toArray(),
        'raw_properties' => $activity->getRawOriginal('properties'),
        'raw_attribute_changes' => $activity->getRawOriginal('attribute_changes'),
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
