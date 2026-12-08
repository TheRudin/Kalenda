package dev.kalenda.core.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class HealthResponseDto(
    val status: String = "ok",
    val version: String = "",
    @SerialName("hw_accel") val hwAccel: String = "",
    @SerialName("transcode_dir") val transcodeDir: String = ""
)

@Serializable
data class ScanStatsDto(
    val running: Boolean = false,
    @SerialName("total_files") val totalFiles: Int = 0,
    val processed: Int = 0,
    val scanned: Int = 0,
    val skipped: Int = 0,
    val errors: Int = 0,
    val subtitles: Int = 0,
    @SerialName("current_file") val currentFile: String = ""
)

@Serializable
data class LoginRequest(
    val username: String,
    val password: String
)

@Serializable
data class RefreshRequest(
    @SerialName("refresh_token") val refreshToken: String
)

@Serializable
data class UserDto(
    val id: String,
    val username: String,
    val role: String
)

@Serializable
data class ProfileDto(
    val id: String,
    @SerialName("user_id") val userId: String,
    val name: String,
    @SerialName("avatar_color") val avatarColor: String = "#9333EA",
    @SerialName("max_fsk") val maxFsk: Int = 18,
    @SerialName("pref_audio_lang") val prefAudioLang: String = "ger",
    @SerialName("pref_sub_lang") val prefSubLang: String = "ger",
    @SerialName("force_sub_enabled") val forceSubEnabled: Boolean = true
)

@Serializable
data class AuthResponse(
    @SerialName("access_token") val accessToken: String,
    @SerialName("refresh_token") val refreshToken: String,
    @SerialName("expires_at") val expiresAt: String = "",
    val user: UserDto,
    val profiles: List<ProfileDto> = emptyList()
)

@Serializable
data class MediaStreamDto(
    val id: String,
    @SerialName("stream_index") val streamIndex: Int,
    @SerialName("stream_type") val streamType: String,
    val codec: String,
    val profile: String = "",
    val language: String = "und",
    val title: String = "",
    @SerialName("bit_depth") val bitDepth: Int = 8,
    @SerialName("hdr_format") val hdrFormat: String = "SDR",
    val channels: Int = 0,
    @SerialName("is_forced") val isForced: Boolean = false,
    @SerialName("is_default") val isDefault: Boolean = false,
    @SerialName("external_path") val externalPath: String = ""
)

@Serializable
data class MediaItemDto(
    val id: String,
    val type: String,
    val title: String,
    val overview: String = "",
    val year: Int = 0,
    @SerialName("series_id") val seriesId: String = "",
    @SerialName("season_number") val seasonNumber: Int = 0,
    @SerialName("episode_number") val episodeNumber: Int = 0,
    @SerialName("file_size") val fileSize: Long = 0,
    @SerialName("duration_ms") val durationMs: Long = 0,
    @SerialName("bitrate_bps") val bitrateBps: Long = 0,
    val width: Int = 0,
    val height: Int = 0,
    val container: String = "mkv",
    @SerialName("tmdb_id") val tmdbId: Long = 0,
    @SerialName("fsk_rating") val fskRating: Int = 0,
    @SerialName("poster_path") val posterPath: String = "",
    @SerialName("backdrop_path") val backdropPath: String = "",
    @SerialName("intro_start_ms") val introStartMs: Long = 0,
    @SerialName("intro_end_ms") val introEndMs: Long = 0,
    @SerialName("credits_start_ms") val creditsStartMs: Long = 0,
    @SerialName("position_ms") val positionMs: Long = 0,
    @SerialName("is_watched") val isWatched: Boolean = false,
    @SerialName("next_episode_id") val nextEpisodeId: String = "",
    val streams: List<MediaStreamDto> = emptyList()
)

@Serializable
data class ProfilesResponse(
    val profiles: List<ProfileDto> = emptyList()
)

@Serializable
data class LibraryItemsResponse(
    val items: List<MediaItemDto> = emptyList(),
    val total: Int = 0
)

@Serializable
data class SeriesDto(
    val id: String,
    val title: String,
    val overview: String = "",
    val year: Int = 0,
    @SerialName("tmdb_id") val tmdbId: Long = 0,
    @SerialName("fsk_rating") val fskRating: Int = 0,
    @SerialName("poster_path") val posterPath: String = "",
    @SerialName("backdrop_path") val backdropPath: String = "",
    @SerialName("season_count") val seasonCount: Int = 0,
    @SerialName("episode_count") val episodeCount: Int = 0
)

@Serializable
data class ListSeriesResponse(
    val series: List<SeriesDto> = emptyList(),
    val total: Int = 0
)

@Serializable
data class SeasonDto(
    @SerialName("season_number") val seasonNumber: Int,
    val episodes: List<MediaItemDto> = emptyList()
)

@Serializable
data class SeriesDetailDto(
    val id: String,
    val title: String,
    val overview: String = "",
    val year: Int = 0,
    @SerialName("fsk_rating") val fskRating: Int = 0,
    @SerialName("poster_path") val posterPath: String = "",
    @SerialName("backdrop_path") val backdropPath: String = "",
    @SerialName("season_count") val seasonCount: Int = 0,
    @SerialName("episode_count") val episodeCount: Int = 0,
    val seasons: List<SeasonDto> = emptyList(),
    @SerialName("next_episode_id") val nextEpisodeId: String = ""
)

@Serializable
data class ClientCapabilitiesDto(
    val platform: String,
    @SerialName("supported_containers") val supportedContainers: List<String>,
    @SerialName("supported_video") val supportedVideo: List<String>,
    @SerialName("supported_audio") val supportedAudio: List<String>,
    @SerialName("supported_hdr") val supportedHDR: List<String>,
    @SerialName("supports_10bit") val supports10Bit: Boolean,
    @SerialName("max_bitrate_bps") val maxBitrateBps: Long = 0,
    @SerialName("supports_dv_p7_to_p8") val supportsDvP7ToP8: Boolean = false
)

@Serializable
data class NegotiateRequest(
    @SerialName("media_id") val mediaId: String,
    @SerialName("profile_id") val profileId: String,
    @SerialName("start_seconds") val startSeconds: Double = 0.0,
    val capabilities: ClientCapabilitiesDto
)

@Serializable
data class DecisionResultDto(
    val mode: String,
    val stage: Int,
    val reason: String,
    @SerialName("video_copy") val videoCopy: Boolean,
    @SerialName("audio_copy") val audioCopy: Boolean,
    @SerialName("tone_map_hdr_to_sdr") val toneMapHdrToSdr: Boolean,
    @SerialName("target_video_codec") val targetVideoCodec: String = "",
    @SerialName("target_audio_codec") val targetAudioCodec: String = "",
    @SerialName("target_bitrate_bps") val targetBitrateBps: Long = 0
)

@Serializable
data class NegotiateResponse(
    @SerialName("session_id") val sessionId: String,
    @SerialName("stream_url") val streamUrl: String,
    val decision: DecisionResultDto,
    @SerialName("subtitle_url") val subtitleUrl: String = ""
)

@Serializable
data class ProgressRequest(
    @SerialName("profile_id") val profileId: String,
    @SerialName("media_id") val mediaId: String,
    @SerialName("position_ms") val positionMs: Long,
    @SerialName("is_watched") val isWatched: Boolean,
    val event: String = ""
)
