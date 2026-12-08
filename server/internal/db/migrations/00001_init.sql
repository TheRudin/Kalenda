-- +goose Up
CREATE TABLE IF NOT EXISTS series (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    overview TEXT NOT NULL DEFAULT '',
    tmdb_id INTEGER NOT NULL DEFAULT 0,
    year INTEGER NOT NULL DEFAULT 0,
    fsk_rating INTEGER NOT NULL DEFAULT 0,
    poster_path TEXT NOT NULL DEFAULT '',
    backdrop_path TEXT NOT NULL DEFAULT '',
    collection_name TEXT NOT NULL DEFAULT '',
    added_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS media_items (
    id TEXT PRIMARY KEY,
    type TEXT NOT NULL CHECK (type IN ('movie', 'episode')),
    title TEXT NOT NULL,
    overview TEXT NOT NULL DEFAULT '',
    year INTEGER NOT NULL DEFAULT 0,
    series_id TEXT REFERENCES series(id) ON DELETE SET NULL,
    season_number INTEGER NOT NULL DEFAULT 0,
    episode_number INTEGER NOT NULL DEFAULT 0,
    file_path TEXT NOT NULL UNIQUE,
    file_size INTEGER NOT NULL DEFAULT 0,
    file_mtime INTEGER NOT NULL DEFAULT 0,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    bitrate_bps INTEGER NOT NULL DEFAULT 0,
    width INTEGER NOT NULL DEFAULT 0,
    height INTEGER NOT NULL DEFAULT 0,
    container TEXT NOT NULL DEFAULT '',
    tmdb_id INTEGER NOT NULL DEFAULT 0,
    fsk_rating INTEGER NOT NULL DEFAULT 0,
    poster_path TEXT NOT NULL DEFAULT '',
    backdrop_path TEXT NOT NULL DEFAULT '',
    trickplay_path TEXT NOT NULL DEFAULT '',
    intro_start_ms INTEGER NOT NULL DEFAULT 0,
    intro_end_ms INTEGER NOT NULL DEFAULT 0,
    credits_start_ms INTEGER NOT NULL DEFAULT 0,
    added_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_media_items_type ON media_items(type);
CREATE INDEX IF NOT EXISTS idx_media_items_series ON media_items(series_id, season_number, episode_number);
CREATE INDEX IF NOT EXISTS idx_media_items_fsk ON media_items(fsk_rating);
CREATE INDEX IF NOT EXISTS idx_media_items_added_at ON media_items(added_at DESC);

CREATE TABLE IF NOT EXISTS media_streams (
    id TEXT PRIMARY KEY,
    media_id TEXT NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
    stream_index INTEGER NOT NULL,
    stream_type TEXT NOT NULL CHECK (stream_type IN ('video', 'audio', 'subtitle')),
    codec TEXT NOT NULL,
    profile TEXT NOT NULL DEFAULT '',
    language TEXT NOT NULL DEFAULT 'und',
    title TEXT NOT NULL DEFAULT '',
    bit_depth INTEGER NOT NULL DEFAULT 8,
    hdr_format TEXT NOT NULL DEFAULT 'SDR' CHECK (hdr_format IN ('SDR', 'HDR10', 'HDR10+', 'DV_P7', 'DV_P8')),
    channels INTEGER NOT NULL DEFAULT 0,
    is_forced INTEGER NOT NULL DEFAULT 0,
    is_default INTEGER NOT NULL DEFAULT 0,
    external_path TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_media_streams_media_id ON media_streams(media_id);

CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('admin', 'user')),
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS refresh_tokens (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    expires_at DATETIME NOT NULL,
    revoked_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user ON refresh_tokens(user_id);

CREATE TABLE IF NOT EXISTS profiles (
    id TEXT PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    avatar_color TEXT NOT NULL DEFAULT '#9333EA',
    max_fsk INTEGER NOT NULL DEFAULT 18,
    pref_audio_lang TEXT NOT NULL DEFAULT 'ger',
    pref_sub_lang TEXT NOT NULL DEFAULT 'ger',
    force_sub_enabled INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_profiles_user ON profiles(user_id);

CREATE TABLE IF NOT EXISTS playback_state (
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    media_id TEXT NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
    position_ms INTEGER NOT NULL DEFAULT 0,
    is_watched INTEGER NOT NULL DEFAULT 0,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (profile_id, media_id)
);

CREATE INDEX IF NOT EXISTS idx_playback_state_updated ON playback_state(profile_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS webhooks (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    url TEXT NOT NULL,
    secret TEXT NOT NULL DEFAULT '',
    events TEXT NOT NULL DEFAULT 'playback.start,playback.pause,playback.stop',
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- +goose Down
DROP TABLE IF EXISTS webhooks;
DROP TABLE IF EXISTS playback_state;
DROP TABLE IF EXISTS profiles;
DROP TABLE IF EXISTS refresh_tokens;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS media_streams;
DROP TABLE IF EXISTS media_items;
DROP TABLE IF EXISTS series;
