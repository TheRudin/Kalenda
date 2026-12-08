package dev.kalenda.tv

import android.os.Bundle
import android.view.SurfaceView
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.tv.material3.*
import dev.kalenda.core.model.*
import dev.kalenda.core.network.KalendaApiClient
import dev.kalenda.core.player.KalendaPlayerFactory
import dev.kalenda.core.player.SubtitleDelayCalculator
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private val KalendaObsidian = Color(0xFF07050E)
private val KalendaSurface = Color(0xFF130D24)
private val KalendaPurple = Color(0xFFA855F7)

class MainTvActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            MaterialTheme(
                colorScheme = darkColorScheme(
                    primary = KalendaPurple,
                    background = KalendaObsidian,
                    surface = KalendaSurface,
                    onBackground = Color.White,
                    onSurface = Color.White
                )
            ) {
                KalendaTvApp()
            }
        }
    }
}

@Composable
fun KalendaTvApp() {
    val scope = rememberCoroutineScope()
    val apiClient = remember { KalendaApiClient(baseUrl = "http://192.168.1.10:8096") }
    var items by remember { mutableStateOf<List<MediaItemDto>>(emptyList()) }
    var activePlayback by remember { mutableStateOf<Pair<MediaItemDto, NegotiateResponse>?>(null) }

    DisposableEffect(Unit) {
        onDispose { apiClient.close() }
    }

    val playback = activePlayback
    if (playback != null) {
        TvCinemaPlayerScreen(
            apiClient = apiClient,
            item = playback.first,
            negotiated = playback.second,
            onExit = { activePlayback = null }
        )
    } else {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .background(
                    Brush.radialGradient(
                        colors = listOf(Color(0xFF21113F), KalendaObsidian),
                        radius = 1200f
                    )
                )
                .padding(horizontal = 48.dp, vertical = 32.dp),
            verticalArrangement = Arrangement.spacedBy(24.dp)
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(16.dp)
            ) {
                Text(
                    text = "Kalenda.",
                    fontSize = 36.sp,
                    fontWeight = FontWeight.Black,
                    color = Color.White
                )
                Text(
                    text = "4K HDR DIRECT-PLAY · ANDROID TV",
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Bold,
                    color = KalendaPurple
                )
            }

            if (items.isEmpty()) {
                Text(
                    text = "Homatics Box R 4K Plus Ready · HEVC 10-Bit · HDR10/DV · TrueHD Atmos / DTS:X Passthrough",
                    color = Color(0xFFB4A9CC),
                    fontSize = 16.sp
                )
                Button(onClick = {
                    scope.launch {
                        runCatching {
                            apiClient.login("admin", "kalenda123")
                            items = apiClient.listLibraryItems()
                        }
                    }
                }) {
                    Text("Mit Kalenda-Server verbinden")
                }
            } else {
                Text(
                    text = "Bibliothek",
                    fontSize = 22.sp,
                    fontWeight = FontWeight.Bold,
                    color = Color.White
                )
                LazyRow(horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                    items(items, key = { it.id }) { media ->
                        Card(
                            onClick = {
                                scope.launch {
                                    runCatching {
                                        val neg = apiClient.negotiatePlayback(
                                            NegotiateRequest(
                                                mediaId = media.id,
                                                profileId = apiClient.profileState.value.activeProfile?.id.orEmpty(),
                                                startSeconds = media.positionMs / 1000.0,
                                                capabilities = KalendaPlayerFactory.HomaticsTvCapabilities
                                            )
                                        )
                                        activePlayback = media to neg
                                    }
                                }
                            },
                            modifier = Modifier.size(width = 210.dp, height = 300.dp)
                        ) {
                            Box(
                                modifier = Modifier
                                    .fillMaxSize()
                                    .background(KalendaSurface)
                                    .padding(16.dp),
                                contentAlignment = Alignment.BottomStart
                            ) {
                                Column {
                                    Text(
                                        text = media.title,
                                        fontWeight = FontWeight.Bold,
                                        color = Color.White,
                                        maxLines = 2
                                    )
                                    Text(
                                        text = "${media.width}x${media.height} · ${media.container.uppercase()}",
                                        fontSize = 12.sp,
                                        color = KalendaPurple
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
fun TvCinemaPlayerScreen(
    apiClient: KalendaApiClient,
    item: MediaItemDto,
    negotiated: NegotiateResponse,
    onExit: () -> Unit
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var showStats by remember { mutableStateOf(true) }
    var subtitleDelayMs by remember { mutableLongStateOf(0L) }

    val exoPlayer = remember {
        KalendaPlayerFactory.createExoPlayer(context).apply {
            setMediaItem(KalendaPlayerFactory.buildMediaItem(apiClient.resolveAbsoluteUrl(negotiated.streamUrl)))
            prepare()
            playWhenReady = true
        }
    }

    // 10-second Progress Sync Loop
    LaunchedEffect(item.id) {
        while (true) {
            delay(10_000L)
            val pos = exoPlayer.currentPosition.coerceAtLeast(0L)
            val dur = exoPlayer.duration.coerceAtLeast(1L)
            runCatching {
                apiClient.syncProgress(
                    ProgressRequest(
                        profileId = apiClient.profileState.value.activeProfile?.id.orEmpty(),
                        mediaId = item.id,
                        positionMs = pos,
                        isWatched = pos.toDouble() / dur.toDouble() >= 0.92
                    )
                )
            }
        }
    }

    DisposableEffect(negotiated.sessionId) {
        onDispose {
            exoPlayer.release()
            scope.launch { runCatching { apiClient.stopHlsSession(negotiated.sessionId) } }
        }
    }

    Box(modifier = Modifier.fillMaxSize().background(Color.Black)) {
        // Mandatory SurfaceView for HDR10/HDR10+/Dolby Vision & 24p Frame-Rate-Matching
        AndroidView(
            modifier = Modifier.fillMaxSize(),
            factory = { ctx ->
                SurfaceView(ctx).also { sv ->
                    KalendaPlayerFactory.attachToSurfaceView(exoPlayer, sv, targetFps = 23.976f)
                }
            }
        )

        Row(
            modifier = Modifier
                .align(Alignment.TopStart)
                .padding(24.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            Button(onClick = onExit) { Text("Beenden") }
            Button(onClick = { showStats = !showStats }) { Text("Stats for Nerds") }
            Button(onClick = { subtitleDelayMs = SubtitleDelayCalculator.adjust(subtitleDelayMs, -100) }) {
                Text("Sub -100ms")
            }
            Button(onClick = { subtitleDelayMs = SubtitleDelayCalculator.adjust(subtitleDelayMs, 100) }) {
                Text("Sub +100ms")
            }
        }

        if (showStats) {
            Column(
                modifier = Modifier
                    .align(Alignment.TopEnd)
                    .padding(24.dp)
                    .background(Color(0xCC090612), RoundedCornerShape(16.dp))
                    .padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                Text("KALENDA STATS FOR NERDS", color = KalendaPurple, fontWeight = FontWeight.Bold, fontSize = 12.sp)
                Text("Mode: ${negotiated.decision.mode} (Stage ${negotiated.decision.stage}/4)", color = Color.White, fontFamily = FontFamily.Monospace, fontSize = 12.sp)
                Text("Surface: SurfaceView (HDR/24p)", color = Color.White, fontFamily = FontFamily.Monospace, fontSize = 12.sp)
                Text("Video: ${if (negotiated.decision.videoCopy) "DIRECT COPY" else negotiated.decision.targetVideoCodec}", color = Color.White, fontFamily = FontFamily.Monospace, fontSize = 12.sp)
                Text("Audio: ${if (negotiated.decision.audioCopy) "PASSTHROUGH" else negotiated.decision.targetAudioCodec}", color = Color.White, fontFamily = FontFamily.Monospace, fontSize = 12.sp)
                Text("Sub Delay: ${SubtitleDelayCalculator.formatDelay(subtitleDelayMs)}", color = Color.White, fontFamily = FontFamily.Monospace, fontSize = 12.sp)
            }
        }
    }
}
