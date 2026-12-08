package dev.kalenda.mobile

import android.os.Bundle
import android.view.SurfaceView
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import dev.kalenda.core.model.*
import dev.kalenda.core.network.KalendaApiClient
import dev.kalenda.core.player.KalendaPlayerFactory
import dev.kalenda.core.storage.KalendaDatabase
import dev.kalenda.core.storage.KalendaPreferences
import dev.kalenda.core.storage.OfflineDownloadEntity
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private val MobileCanvas = Color(0xFF07050E)
private val MobileCard = Color(0xFF130D24)
private val MobilePurple = Color(0xFFA855F7)

class MainMobileActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            MaterialTheme(
                colorScheme = darkColorScheme(
                    primary = MobilePurple,
                    background = MobileCanvas,
                    surface = MobileCard,
                    onBackground = Color.White,
                    onSurface = Color.White
                )
            ) {
                KalendaMobileApp()
            }
        }
    }
}

@Composable
fun KalendaMobileApp() {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val prefs = remember { KalendaPreferences(context) }
    val db = remember { KalendaDatabase.build(context) }

    val serverUrl by prefs.serverUrl.collectAsState(initial = "http://192.168.1.10:8096")
    val maxBitrateBps by prefs.maxBitrateBps.collectAsState(initial = 10_000_000L)
    val downloads by db.offlineDownloadDao().observeDownloads().collectAsState(initial = emptyList())

    val apiClient = remember(serverUrl) { KalendaApiClient(baseUrl = serverUrl) }
    var items by remember { mutableStateOf<List<MediaItemDto>>(emptyList()) }
    var activePlayback by remember { mutableStateOf<Pair<MediaItemDto, NegotiateResponse>?>(null) }

    DisposableEffect(apiClient) {
        onDispose { apiClient.close() }
    }

    val playback = activePlayback
    if (playback != null) {
        MobilePlayerScreen(
            apiClient = apiClient,
            item = playback.first,
            negotiated = playback.second,
            onBack = { activePlayback = null }
        )
        return
    }

    Scaffold(
        containerColor = MobileCanvas,
        topBar = {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(MobileCard)
                    .padding(horizontal = 20.dp, vertical = 16.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Column {
                    Text("Kalenda.", fontSize = 24.sp, fontWeight = FontWeight.Black, color = Color.White)
                    Text(
                        text = "Mobil Bitrate-Cap: ${if (maxBitrateBps == 0L) "Direct Play" else "${maxBitrateBps / 1_000_000} Mbit/s"}",
                        fontSize = 12.sp,
                        color = MobilePurple
                    )
                }
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedButton(onClick = {
                        scope.launch {
                            val next = when (maxBitrateBps) {
                                0L -> 10_000_000L
                                10_000_000L -> 20_000_000L
                                else -> 0L
                            }
                            prefs.setMaxBitrateBps(next)
                        }
                    }) {
                        Text("Cap")
                    }
                    Button(onClick = {
                        scope.launch {
                            runCatching {
                                apiClient.login("admin", "kalenda123")
                                items = apiClient.listLibraryItems()
                            }
                        }
                    }) {
                        Text("Sync")
                    }
                }
            }
        }
    ) { padding ->
        LazyColumn(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            if (downloads.isNotEmpty()) {
                item {
                    Text(
                        text = "Offline-Downloads (${downloads.size})",
                        fontWeight = FontWeight.Bold,
                        color = MobilePurple,
                        fontSize = 14.sp
                    )
                }
                items(downloads, key = { it.mediaId }) { dl ->
                    Card(colors = CardDefaults.cardColors(containerColor = MobileCard)) {
                        Row(
                            modifier = Modifier.fillMaxWidth().padding(14.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            Column {
                                Text(dl.title, fontWeight = FontWeight.Bold, color = Color.White)
                                Text("${dl.qualityLabel} · ${dl.status}", fontSize = 12.sp, color = Color(0xFFB4A9CC))
                            }
                        }
                    }
                }
            }

            item {
                Text("Mediathek", fontWeight = FontWeight.Bold, color = Color.White, fontSize = 18.sp)
            }

            items(items, key = { it.id }) { media ->
                Card(
                    colors = CardDefaults.cardColors(containerColor = MobileCard),
                    shape = RoundedCornerShape(16.dp)
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(16.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(media.title, fontWeight = FontWeight.Bold, color = Color.White)
                            Text(
                                text = "${media.width}x${media.height} · FSK ${media.fskRating}",
                                fontSize = 12.sp,
                                color = Color(0xFFB4A9CC)
                            )
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            OutlinedButton(onClick = {
                                scope.launch {
                                    db.offlineDownloadDao().upsert(
                                        OfflineDownloadEntity(
                                            mediaId = media.id,
                                            title = media.title,
                                            localFilePath = "${context.filesDir}/offline/${media.id}.mkv",
                                            qualityLabel = if (maxBitrateBps == 0L) "Original" else "${maxBitrateBps / 1_000_000} Mbit/s",
                                            fileSizeBytes = media.fileSize,
                                            downloadedBytes = 0L,
                                            status = "QUEUED"
                                        )
                                    )
                                }
                            }) {
                                Text("Offline")
                            }
                            Button(onClick = {
                                scope.launch {
                                    runCatching {
                                        val neg = apiClient.negotiatePlayback(
                                            NegotiateRequest(
                                                mediaId = media.id,
                                                profileId = apiClient.profileState.value.activeProfile?.id.orEmpty(),
                                                startSeconds = media.positionMs / 1000.0,
                                                capabilities = KalendaPlayerFactory.mobileCapabilities(maxBitrateBps)
                                            )
                                        )
                                        activePlayback = media to neg
                                    }
                                }
                            }) {
                                Text("Play")
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
fun MobilePlayerScreen(
    apiClient: KalendaApiClient,
    item: MediaItemDto,
    negotiated: NegotiateResponse,
    onBack: () -> Unit
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val exoPlayer = remember {
        KalendaPlayerFactory.createExoPlayer(context).apply {
            setMediaItem(KalendaPlayerFactory.buildMediaItem(apiClient.resolveAbsoluteUrl(negotiated.streamUrl)))
            prepare()
            playWhenReady = true
        }
    }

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
        AndroidView(
            modifier = Modifier.fillMaxSize(),
            factory = { ctx ->
                SurfaceView(ctx).also { sv ->
                    KalendaPlayerFactory.attachToSurfaceView(exoPlayer, sv)
                }
            }
        )
        Button(
            onClick = onBack,
            modifier = Modifier.align(Alignment.TopStart).padding(16.dp)
        ) {
            Text("← ${item.title} (${negotiated.decision.mode})")
        }
    }
}
