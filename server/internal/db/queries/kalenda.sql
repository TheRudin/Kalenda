-- name: CreateUser :one
INSERT INTO users (id, username, password_hash, role)
VALUES (?, ?, ?, ?)
RETURNING *;

-- name: GetUserByUsername :one
SELECT * FROM users WHERE username = ? LIMIT 1;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = ? LIMIT 1;

-- name: CountUsers :one
SELECT COUNT(*) FROM users;

-- name: StoreRefreshToken :exec
INSERT INTO refresh_tokens (id, user_id, token_hash, expires_at)
VALUES (?, ?, ?, ?);

-- name: GetRefreshTokenByHash :one
SELECT * FROM refresh_tokens WHERE token_hash = ? LIMIT 1;

-- name: RevokeRefreshToken :exec
UPDATE refresh_tokens SET revoked_at = CURRENT_TIMESTAMP WHERE id = ?;

-- name: CreateProfile :one
INSERT INTO profiles (id, user_id, name, avatar_color, max_fsk, pref_audio_lang, pref_sub_lang, force_sub_enabled)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: ListProfilesByUser :many
SELECT * FROM profiles WHERE user_id = ? ORDER BY created_at ASC;

-- name: GetProfileByID :one
SELECT * FROM profiles WHERE id = ? LIMIT 1;

-- name: UpdateProfile :one
UPDATE profiles
SET name = ?, avatar_color = ?, max_fsk = ?, pref_audio_lang = ?, pref_sub_lang = ?, force_sub_enabled = ?
WHERE id = ? AND user_id = ?
RETURNING *;

-- name: DeleteProfile :exec
DELETE FROM profiles WHERE id = ? AND user_id = ?;

-- name: UpsertSeries :one
INSERT INTO series (id, title, overview, tmdb_id, year, fsk_rating, poster_path, backdrop_path, collection_name)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    title = excluded.title,
    overview = excluded.overview,
    tmdb_id = excluded.tmdb_id,
    year = excluded.year,
    fsk_rating = excluded.fsk_rating,
    poster_path = excluded.poster_path,
    backdrop_path = excluded.backdrop_path,
    collection_name = excluded.collection_name
RETURNING *;

-- name: GetSeriesByTitle :one
SELECT * FROM series WHERE lower(title) = lower(?) LIMIT 1;

-- name: GetMediaItemByFilePath :one
SELECT * FROM media_items WHERE file_path = ? LIMIT 1;

-- name: GetMediaItemByID :one
SELECT * FROM media_items WHERE id = ? LIMIT 1;

-- name: UpsertMediaItem :one
INSERT INTO media_items (
    id, type, title, overview, year, series_id, season_number, episode_number,
    file_path, file_size, file_mtime, duration_ms, bitrate_bps, width, height, container,
    tmdb_id, fsk_rating, poster_path, backdrop_path, trickplay_path,
    intro_start_ms, intro_end_ms, credits_start_ms
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(file_path) DO UPDATE SET
    type = excluded.type,
    title = excluded.title,
    overview = CASE WHEN excluded.overview != '' THEN excluded.overview ELSE media_items.overview END,
    year = CASE WHEN excluded.year > 0 THEN excluded.year ELSE media_items.year END,
    series_id = COALESCE(excluded.series_id, media_items.series_id),
    season_number = excluded.season_number,
    episode_number = excluded.episode_number,
    file_size = excluded.file_size,
    file_mtime = excluded.file_mtime,
    duration_ms = excluded.duration_ms,
    bitrate_bps = excluded.bitrate_bps,
    width = excluded.width,
    height = excluded.height,
    container = excluded.container,
    intro_start_ms = excluded.intro_start_ms,
    intro_end_ms = excluded.intro_end_ms,
    credits_start_ms = excluded.credits_start_ms
RETURNING *;

-- name: UpdateMediaMetadata :one
UPDATE media_items
SET title = ?, overview = ?, year = ?, tmdb_id = ?, fsk_rating = ?, poster_path = ?, backdrop_path = ?
WHERE id = ?
RETURNING *;

-- name: UpdateMediaTrickplay :exec
UPDATE media_items SET trickplay_path = ? WHERE id = ?;

-- name: ListMediaItems :many
SELECT * FROM media_items
WHERE fsk_rating <= ?
  AND (? = '' OR type = ?)
  AND (? = '' OR lower(title) LIKE '%' || lower(?) || '%')
ORDER BY added_at DESC
LIMIT ? OFFSET ?;

-- name: DeleteMediaStreamsByMediaID :exec
DELETE FROM media_streams WHERE media_id = ?;

-- name: InsertMediaStream :one
INSERT INTO media_streams (
    id, media_id, stream_index, stream_type, codec, profile, language, title,
    bit_depth, hdr_format, channels, is_forced, is_default, external_path
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: ListMediaStreamsByMediaID :many
SELECT * FROM media_streams
WHERE media_id = ?
ORDER BY CASE stream_type WHEN 'video' THEN 0 WHEN 'audio' THEN 1 ELSE 2 END ASC, stream_index ASC;

-- name: GetMediaStreamByID :one
SELECT * FROM media_streams WHERE id = ? AND media_id = ? LIMIT 1;

-- name: UpsertPlaybackState :one
INSERT INTO playback_state (profile_id, media_id, position_ms, is_watched, updated_at)
VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(profile_id, media_id) DO UPDATE SET
    position_ms = excluded.position_ms,
    is_watched = excluded.is_watched,
    updated_at = CURRENT_TIMESTAMP
RETURNING *;

-- name: GetPlaybackState :one
SELECT * FROM playback_state WHERE profile_id = ? AND media_id = ? LIMIT 1;

-- name: ListContinueWatching :many
SELECT
    m.id, m.type, m.title, m.overview, m.year, m.series_id, m.season_number, m.episode_number,
    m.file_path, m.file_size, m.duration_ms, m.bitrate_bps, m.width, m.height, m.container,
    m.tmdb_id, m.fsk_rating, m.poster_path, m.backdrop_path, m.trickplay_path,
    m.intro_start_ms, m.intro_end_ms, m.credits_start_ms, m.added_at,
    p.position_ms, p.is_watched, p.updated_at AS progress_updated_at
FROM playback_state p
JOIN media_items m ON m.id = p.media_id
WHERE p.profile_id = ?
  AND p.is_watched = 0
  AND p.position_ms > 0
  AND m.fsk_rating <= ?
ORDER BY p.updated_at DESC
LIMIT ?;

-- name: GetNextEpisode :one
SELECT * FROM media_items
WHERE series_id = ?
  AND ((season_number = ? AND episode_number > ?) OR (season_number > ?))
  AND fsk_rating <= ?
ORDER BY season_number ASC, episode_number ASC
LIMIT 1;

-- name: CreateWebhook :one
INSERT INTO webhooks (id, name, url, secret, events, enabled)
VALUES (?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: ListWebhooks :many
SELECT * FROM webhooks ORDER BY created_at DESC;

-- name: ListEnabledWebhooks :many
SELECT * FROM webhooks WHERE enabled = 1;

-- name: DeleteWebhook :exec
DELETE FROM webhooks WHERE id = ?;

-- name: GetSetting :one
SELECT value FROM app_settings WHERE key = ? LIMIT 1;

-- name: UpsertSetting :exec
INSERT INTO app_settings (key, value, updated_at)
VALUES (?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(key) DO UPDATE SET
    value = excluded.value,
    updated_at = CURRENT_TIMESTAMP;

-- name: ListItemsMissingMetadata :many
SELECT * FROM media_items
WHERE poster_path = '' OR overview = ''
ORDER BY added_at DESC;

-- name: GetSeriesByID :one
SELECT * FROM series WHERE id = ? LIMIT 1;

-- name: UpdateSeriesMetadata :one
UPDATE series
SET title = ?, overview = ?, year = ?, tmdb_id = ?, fsk_rating = ?, poster_path = ?, backdrop_path = ?
WHERE id = ?
RETURNING *;

-- name: ListSeries :many
SELECT
    s.*,
    COUNT(DISTINCT m.season_number) AS season_count,
    COUNT(m.id) AS episode_count
FROM series s
JOIN media_items m ON m.series_id = s.id
WHERE s.fsk_rating <= ?
  AND m.fsk_rating <= ?
  AND (? = '' OR lower(s.title) LIKE '%' || lower(?) || '%')
GROUP BY s.id
ORDER BY MAX(m.added_at) DESC
LIMIT ? OFFSET ?;

-- name: ListEpisodesBySeriesID :many
SELECT * FROM media_items
WHERE series_id = ?
  AND fsk_rating <= ?
ORDER BY season_number ASC, episode_number ASC;


