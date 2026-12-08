package dev.kalenda.core.player

import android.content.Context
import android.os.Build
import android.view.Surface
import android.view.SurfaceView
import androidx.annotation.OptIn
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import dev.kalenda.core.model.ClientCapabilitiesDto

/**
 * Pure Kotlin subtitle delay calculator (± ms) supporting step adjustments and safe clamping.
 */
object SubtitleDelayCalculator {
    const val MIN_DELAY_MS: Long = -15_000L
    const val MAX_DELAY_MS: Long = 15_000L

    fun adjust(currentDelayMs: Long, deltaMs: Long): Long {
        return (currentDelayMs + deltaMs).coerceIn(MIN_DELAY_MS, MAX_DELAY_MS)
    }

    fun applyToCueTimestampMs(originalTimeMs: Long, delayMs: Long): Long {
        return (originalTimeMs + delayMs).coerceAtLeast(0L)
    }

    fun formatDelay(delayMs: Long): String {
        return if (delayMs >= 0) "+${delayMs} ms" else "$delayMs ms"
    }
}

/**
 * Builds AndroidX Media3 (ExoPlayer) instances tuned for Kalenda:
 * - Mandatory SurfaceView rendering for true HDR10 / HDR10+ / Dolby Vision & 24p frame-rate matching
 * - Audio passthrough (TrueHD Atmos / DTS:X / E-AC-3) on Android TV (Homatics Box R 4K Plus)
 * - Native PGS / ASS / SRT subtitle support
 */
object KalendaPlayerFactory {

    val HomaticsTvCapabilities = ClientCapabilitiesDto(
        platform = "android_tv",
        supportedContainers = listOf("mkv", "mp4", "m4v", "webm"),
        supportedVideo = listOf("hevc", "h264", "av1", "vp9"),
        supportedAudio = listOf("truehd", "dts", "eac3", "ac3", "aac", "opus", "flac"),
        supportedHDR = listOf("SDR", "HDR10", "HDR10+", "DV_P8"),
        supports10Bit = true,
        maxBitrateBps = 0, // LAN Direct-Play-First
        supportsDvP7ToP8 = true
    )

    fun mobileCapabilities(maxBitrateBps: Long): ClientCapabilitiesDto = ClientCapabilitiesDto(
        platform = "android_mobile",
        supportedContainers = listOf("mkv", "mp4", "fmp4"),
        supportedVideo = listOf("hevc", "h264", "av1"),
        supportedAudio = listOf("aac", "eac3", "ac3", "opus"),
        supportedHDR = listOf("SDR", "HDR10", "HDR10+"),
        supports10Bit = true,
        maxBitrateBps = maxBitrateBps,
        supportsDvP7ToP8 = false
    )

    @OptIn(UnstableApi::class)
    fun createExoPlayer(context: Context): ExoPlayer {
        val renderersFactory = DefaultRenderersFactory(context)
            .setExtensionRendererMode(DefaultRenderersFactory.EXTENSION_RENDERER_MODE_PREFER)
            .setEnableDecoderFallback(true)

        val audioAttributes = AudioAttributes.Builder()
            .setUsage(C.USAGE_MEDIA)
            .setContentType(C.AUDIO_CONTENT_TYPE_MOVIE)
            .build()

        return ExoPlayer.Builder(context, renderersFactory)
            .setAudioAttributes(audioAttributes, true)
            .setHandleAudioBecomingNoisy(true)
            .setVideoChangeFrameRateStrategy(C.VIDEO_CHANGE_FRAME_RATE_STRATEGY_ONLY_IF_SEAMLESS)
            .build()
    }

    /**
     * Attaches ExoPlayer strictly to a SurfaceView and requests native 24p frame-rate matching on Android 11+.
     */
    fun attachToSurfaceView(player: ExoPlayer, surfaceView: SurfaceView, targetFps: Float = 23.976f) {
        player.setVideoSurfaceView(surfaceView)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R && targetFps > 0f) {
            surfaceView.holder.surface?.let { surface ->
                if (surface.isValid) {
                    surface.setFrameRate(targetFps, Surface.FRAME_RATE_COMPATIBILITY_FIXED_SOURCE)
                }
            }
        }
    }

    fun buildMediaItem(streamUrl: String): MediaItem = MediaItem.fromUri(streamUrl)
}
