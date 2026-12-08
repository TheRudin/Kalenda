package dev.kalenda.tv

import android.os.Bundle
import android.view.SurfaceView
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.scale
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import coil3.compose.AsyncImage
import dev.kalenda.core.model.*
import dev.kalenda.core.network.KalendaApiClient
import dev.kalenda.core.network.TokenState
import dev.kalenda.core.player.KalendaPlayerFactory
import dev.kalenda.core.player.SubtitleDelayCalculator
import dev.kalenda.core.storage.KalendaPreferences
import dev.kalenda.core.storage.StoredSession
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch

private enum class TvSection { HOME, MOVIES, SERIES, PROFILES, SETTINGS }

class MainTvActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            MaterialTheme(
                colorScheme = darkColorScheme(
                    primary = KalendaColors.Purple,
                    secondary = KalendaColors.Indigo,
                    background = KalendaColors.Canvas,
                    surface = KalendaColors.SurfaceDeep,
                    onBackground = KalendaColors.TextPrimary,
                    onSurface = KalendaColors.TextPrimary
                )
            ) {
                KalendaTvRoot()
            }
        }
    }
}

@Composable
fun KalendaTvRoot() {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val prefs = remember { KalendaPreferences(context) }

    var booted by remember { mutableStateOf(false) }
    var stored by remember { mutableStateOf(StoredSession()) }
    var apiClient by remember { mutableStateOf<KalendaApiClient?>(null) }

    var section by remember { mutableStateOf(TvSection.HOME) }
    var movies by remember { mutableStateOf<List<MediaItemDto>>(emptyList()) }
    var seriesList by remember { mutableStateOf<List<SeriesDto>>(emptyList()) }
    var continueWatching by remember { mutableStateOf<List<MediaItemDto>>(emptyList()) }
    var profiles by remember { mutableStateOf<List<ProfileDto>>(emptyList()) }
    var activeProfile by remember { mutableStateOf<ProfileDto?>(null) }
    var loadingLibrary by remember { mutableStateOf(false) }
    var libraryError by remember { mutableStateOf<String?>(null) }
    var scanMessage by remember { mutableStateOf<String?>(null) }

    var selectedDetail by remember { mutableStateOf<MediaItemDto?>(null) }
    var selectedSeriesDetail by remember { mutableStateOf<SeriesDetailDto?>(null) }
    var activePlayback by remember { mutableStateOf<Pair<MediaItemDto, NegotiateResponse>?>(null) }

    suspend fun refreshLibrary(client: KalendaApiClient, profile: ProfileDto?) {
        loadingLibrary = true
        libraryError = null
        try {
            val pid = profile?.id
            movies = client.listLibraryItems(profileId = pid, type = "movie")
            seriesList = client.listLibrarySeries(profileId = pid)
            continueWatching = if (!pid.isNullOrBlank()) client.listContinueWatching(pid) else emptyList()
        } catch (e: Exception) {
            libraryError = "Bibliothek konnte nicht geladen werden: ${e.message}"
        } finally {
            loadingLibrary = false
        }
    }

    fun openSeries(client: KalendaApiClient, seriesId: String) {
        scope.launch {
            libraryError = null
            runCatching {
                selectedSeriesDetail = client.getLibrarySeries(seriesId, activeProfile?.id)
            }.onFailure {
                libraryError = "Serie konnte nicht geladen werden: ${it.message}"
            }
        }
    }

    fun startPlayback(client: KalendaApiClient, media: MediaItemDto) {
        scope.launch {
            libraryError = null
            try {
                val neg = client.negotiatePlayback(
                    NegotiateRequest(
                        mediaId = media.id,
                        profileId = activeProfile?.id.orEmpty(),
                        startSeconds = if (media.positionMs > 5000 && !media.isWatched) media.positionMs / 1000.0 else 0.0,
                        capabilities = KalendaPlayerFactory.HomaticsTvCapabilities
                    )
                )
                activePlayback = media to neg
            } catch (e: Exception) {
                libraryError = "Playback-Start fehlgeschlagen: ${e.message}"
            }
        }
    }

    LaunchedEffect(Unit) {
        stored = prefs.session.first()
        if (stored.accessToken.isNotBlank()) {
            val client = KalendaApiClient(
                baseUrl = stored.serverUrl,
                initialTokens = TokenState(stored.accessToken, stored.refreshToken)
            )
            try {
                val loadedProfiles = client.loadMe()
                val chosen = loadedProfiles.find { it.id == stored.activeProfileId } ?: loadedProfiles.firstOrNull()
                if (chosen != null) client.selectProfile(chosen)
                profiles = loadedProfiles
                activeProfile = chosen
                apiClient = client
                refreshLibrary(client, chosen)
            } catch (_: Exception) {
                client.close()
                prefs.clearTokens()
                apiClient = null
            }
        }
        booted = true
    }

    DisposableEffect(apiClient) {
        val clientToClose = apiClient
        onDispose { clientToClose?.close() }
    }

    if (!booted) {
        Box(
            modifier = Modifier.fillMaxSize().background(KalendaColors.Canvas),
            contentAlignment = Alignment.Center
        ) {
            Column(
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(18.dp)
            ) {
                KalendaBrandHeader(iconSize = 68.dp, subtitle = "Starte Heimkino…")
                CircularProgressIndicator(color = KalendaColors.Purple, strokeWidth = 3.dp)
            }
        }
        return
    }

    val client = apiClient
    if (client == null) {
        TvLoginScreen(
            initialServerUrl = stored.serverUrl,
            initialUsername = stored.username,
            onAuthenticated = { url, user, auth ->
                scope.launch {
                    val chosen = auth.profiles.firstOrNull()
                    prefs.saveSession(
                        serverUrl = url,
                        accessToken = auth.accessToken,
                        refreshToken = auth.refreshToken,
                        username = user,
                        activeProfileId = chosen?.id.orEmpty()
                    )
                    stored = StoredSession(url, auth.accessToken, auth.refreshToken, user, chosen?.id.orEmpty())
                    val newClient = KalendaApiClient(
                        baseUrl = url,
                        initialTokens = TokenState(auth.accessToken, auth.refreshToken)
                    )
                    if (chosen != null) newClient.selectProfile(chosen)
                    profiles = auth.profiles
                    activeProfile = chosen
                    apiClient = newClient
                    section = TvSection.HOME
                    refreshLibrary(newClient, chosen)
                }
            }
        )
        return
    }

    val playback = activePlayback
    if (playback != null) {
        TvCinemaPlayerScreen(
            apiClient = client,
            profileId = activeProfile?.id.orEmpty(),
            item = playback.first,
            negotiated = playback.second,
            onExit = {
                activePlayback = null
                scope.launch { refreshLibrary(client, activeProfile) }
            }
        )
        return
    }

    val seriesDetail = selectedSeriesDetail
    if (seriesDetail != null) {
        TvSeriesDetailScreen(
            apiClient = client,
            series = seriesDetail,
            onPlayEpisode = { startPlayback(client, it) },
            onBack = { selectedSeriesDetail = null }
        )
        return
    }

    val detail = selectedDetail
    if (detail != null) {
        TvMediaDetailScreen(
            apiClient = client,
            item = detail,
            onPlay = { startPlayback(client, detail) },
            onToggleWatched = {
                scope.launch {
                    val nextWatched = !detail.isWatched
                    runCatching {
                        client.syncProgress(
                            ProgressRequest(
                                profileId = activeProfile?.id.orEmpty(),
                                mediaId = detail.id,
                                positionMs = if (nextWatched) detail.durationMs else 0L,
                                isWatched = nextWatched
                            )
                        )
                        selectedDetail = detail.copy(
                            isWatched = nextWatched,
                            positionMs = if (nextWatched) detail.durationMs else 0L
                        )
                        refreshLibrary(client, activeProfile)
                    }
                }
            },
            onBack = { selectedDetail = null }
        )
        return
    }

    // Main 10-Foot Cinema Shell: Left Glass Nav Rail + Right Content Stage
    Row(
        modifier = Modifier
            .fillMaxSize()
            .background(
                Brush.radialGradient(
                    colors = listOf(Color(0xFF1D0F3A), KalendaColors.Canvas),
                    radius = 1500f
                )
            )
    ) {
        // Left Navigation Rail
        Column(
            modifier = Modifier
                .width(220.dp)
                .fillMaxHeight()
                .background(Color(0xE60B0717))
                .border(1.dp, KalendaColors.BorderSubtle)
                .padding(horizontal = 16.dp, vertical = 24.dp),
            verticalArrangement = Arrangement.SpaceBetween
        ) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                KalendaBrandHeader(
                    iconSize = 38.dp,
                    showWordmark = true,
                    modifier = Modifier.padding(bottom = 18.dp, start = 4.dp)
                )

                TvNavPill("⌂", "Startseite", section == TvSection.HOME) { section = TvSection.HOME }
                TvNavPill("▶", "Filme", section == TvSection.MOVIES) { section = TvSection.MOVIES }
                TvNavPill("▤", "Serien", section == TvSection.SERIES) { section = TvSection.SERIES }
                TvNavPill("●", "Profile", section == TvSection.PROFILES) { section = TvSection.PROFILES }
                TvNavPill("⚙", "Einstellungen", section == TvSection.SETTINGS) { section = TvSection.SETTINGS }
            }

            // Active Profile Chip at bottom of rail
            activeProfile?.let { prof ->
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(14.dp))
                        .background(KalendaColors.SurfaceCard)
                        .border(1.dp, KalendaColors.BorderSubtle, RoundedCornerShape(14.dp))
                        .padding(10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp)
                ) {
                    Box(
                        modifier = Modifier
                            .size(32.dp)
                            .clip(CircleShape)
                            .background(parseHexColor(prof.avatarColor)),
                        contentAlignment = Alignment.Center
                    ) {
                        Text(
                            text = prof.name.take(1).uppercase(),
                            color = Color.White,
                            fontWeight = FontWeight.Black,
                            fontSize = 14.sp
                        )
                    }
                    Column {
                        Text(
                            text = prof.name,
                            color = Color.White,
                            fontSize = 13.sp,
                            fontWeight = FontWeight.Bold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis
                        )
                        Text(
                            text = "FSK ≤ ${prof.maxFsk}",
                            color = KalendaColors.PurpleLight,
                            fontSize = 11.sp
                        )
                    }
                }
            }
        }

        // Right Cinema Stage
        Box(modifier = Modifier.weight(1f).fillMaxHeight()) {
            when (section) {
                TvSection.HOME -> TvHomeStage(
                    apiClient = client,
                    movies = movies,
                    seriesList = seriesList,
                    continueWatching = continueWatching,
                    loading = loadingLibrary,
                    errorMsg = libraryError,
                    onPlay = { startPlayback(client, it) },
                    onOpenDetail = { selectedDetail = it },
                    onOpenSeries = { openSeries(client, it.id) },
                    onTriggerScan = {
                        scope.launch {
                            runCatching {
                                val st = client.triggerLibraryScan()
                                scanMessage = if (st.running) {
                                    "Bibliothek-Scan läuft im Hintergrund…"
                                } else {
                                    "Scan fertig: ${st.scanned} neu, ${st.skipped} unverändert."
                                }
                                refreshLibrary(client, activeProfile)
                            }
                        }
                    }
                )

                TvSection.MOVIES -> TvGridStage(
                    apiClient = client,
                    title = "Filme",
                    items = movies,
                    onOpenDetail = { selectedDetail = it }
                )

                TvSection.SERIES -> TvSeriesGridStage(
                    apiClient = client,
                    seriesList = seriesList,
                    onOpenSeries = { openSeries(client, it.id) }
                )

                TvSection.PROFILES -> TvProfilesStage(
                    profiles = profiles,
                    activeProfile = activeProfile,
                    onSelect = { prof ->
                        scope.launch {
                            activeProfile = prof
                            client.selectProfile(prof)
                            prefs.setActiveProfileId(prof.id)
                            section = TvSection.HOME
                            refreshLibrary(client, prof)
                        }
                    }
                )

                TvSection.SETTINGS -> TvSettingsStage(
                    serverUrl = stored.serverUrl,
                    username = stored.username,
                    scanMessage = scanMessage,
                    onScan = {
                        scope.launch {
                            scanMessage = "Starte Medien-Scan…"
                            runCatching {
                                val st = client.triggerLibraryScan()
                                scanMessage = if (st.running) {
                                    "Scan läuft im Hintergrund (${st.processed}/${st.totalFiles}). Neue Titel erscheinen automatisch."
                                } else {
                                    "Scan abgeschlossen: ${st.scanned} neu, ${st.skipped} unverändert, ${st.subtitles} Untertitel."
                                }
                                refreshLibrary(client, activeProfile)
                            }.onFailure {
                                scanMessage = "Scan fehlgeschlagen: ${it.message}"
                            }
                        }
                    },
                    onRefresh = { scope.launch { refreshLibrary(client, activeProfile) } },
                    onLogout = {
                        scope.launch {
                            prefs.clearTokens()
                            apiClient = null
                            movies = emptyList()
                            seriesList = emptyList()
                            continueWatching = emptyList()
                        }
                    }
                )
            }
        }
    }
}

@Composable
private fun TvHomeStage(
    apiClient: KalendaApiClient,
    movies: List<MediaItemDto>,
    seriesList: List<SeriesDto>,
    continueWatching: List<MediaItemDto>,
    loading: Boolean,
    errorMsg: String?,
    onPlay: (MediaItemDto) -> Unit,
    onOpenDetail: (MediaItemDto) -> Unit,
    onOpenSeries: (SeriesDto) -> Unit,
    onTriggerScan: () -> Unit
) {
    var focusedItem by remember(movies, continueWatching) {
        mutableStateOf(continueWatching.firstOrNull() ?: movies.firstOrNull())
    }

    if (loading && movies.isEmpty() && seriesList.isEmpty()) {
        Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            CircularProgressIndicator(color = KalendaColors.Purple)
        }
        return
    }

    if (movies.isEmpty() && seriesList.isEmpty()) {
        Box(
            modifier = Modifier.fillMaxSize().padding(48.dp),
            contentAlignment = Alignment.Center
        ) {
            Column(
                modifier = Modifier
                    .widthIn(max = 580.dp)
                    .clip(RoundedCornerShape(24.dp))
                    .background(KalendaColors.SurfaceGlass)
                    .border(1.dp, KalendaColors.BorderSubtle, RoundedCornerShape(24.dp))
                    .padding(34.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(16.dp)
            ) {
                Image(
                    painter = painterResource(id = R.drawable.ic_kalenda_elephant),
                    contentDescription = null,
                    modifier = Modifier.size(64.dp)
                )
                Text(
                    text = "Verbunden! Bibliothek ist noch leer",
                    color = Color.White,
                    fontSize = 22.sp,
                    fontWeight = FontWeight.ExtraBold
                )
                Text(
                    text = errorMsg ?: "Lege Filme oder Serien in deinen Medienordner und starte einen Scan.",
                    color = KalendaColors.TextSecondary,
                    fontSize = 14.sp
                )
                TvActionButton(label = "Bibliothek jetzt scannen", primary = true, onClick = onTriggerScan)
            }
        }
        return
    }

    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(bottom = 42.dp),
        verticalArrangement = Arrangement.spacedBy(26.dp)
    ) {
        focusedItem?.let { hero ->
            item(key = "hero") {
                TvHeroBanner(
                    apiClient = apiClient,
                    item = hero,
                    onPlay = { onPlay(hero) },
                    onDetails = { onOpenDetail(hero) }
                )
            }
        }

        if (!errorMsg.isNullOrBlank()) {
            item {
                Text(
                    text = errorMsg,
                    color = KalendaColors.Rose,
                    fontSize = 13.sp,
                    modifier = Modifier.padding(horizontal = 36.dp)
                )
            }
        }

        if (continueWatching.isNotEmpty()) {
            item(key = "rail_cw") {
                TvMediaRail(
                    apiClient = apiClient,
                    title = "Weiterschauen",
                    items = continueWatching,
                    onFocusItem = { focusedItem = it },
                    onClickItem = onOpenDetail
                )
            }
        }

        if (movies.isNotEmpty()) {
            item(key = "rail_movies") {
                TvMediaRail(
                    apiClient = apiClient,
                    title = "Filme (${movies.size})",
                    items = movies,
                    onFocusItem = { focusedItem = it },
                    onClickItem = onOpenDetail
                )
            }
        }

        if (seriesList.isNotEmpty()) {
            item(key = "rail_series") {
                TvSeriesRail(
                    apiClient = apiClient,
                    title = "Serien (${seriesList.size})",
                    seriesList = seriesList,
                    onClickSeries = onOpenSeries
                )
            }
        }
    }
}

@Composable
private fun TvSeriesRail(
    apiClient: KalendaApiClient,
    title: String,
    seriesList: List<SeriesDto>,
    onClickSeries: (SeriesDto) -> Unit
) {
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(
            modifier = Modifier.padding(horizontal = 36.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            Box(modifier = Modifier.size(8.dp).clip(CircleShape).background(KalendaColors.Indigo))
            Text(text = title, color = Color.White, fontSize = 19.sp, fontWeight = FontWeight.Bold)
        }
        LazyRow(
            contentPadding = PaddingValues(horizontal = 36.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(18.dp)
        ) {
            items(seriesList, key = { it.id }) { ser ->
                TvSeriesCard(apiClient = apiClient, series = ser, onClick = { onClickSeries(ser) })
            }
        }
    }
}

@Composable
private fun TvSeriesCard(
    apiClient: KalendaApiClient,
    series: SeriesDto,
    onClick: () -> Unit
) {
    var focused by remember { mutableStateOf(false) }
    val scale by animateFloatAsState(if (focused) 1.07f else 1f, label = "serScale")
    val borderColor by animateColorAsState(
        targetValue = if (focused) KalendaColors.BorderFocus else KalendaColors.BorderSubtle,
        label = "serBorder"
    )
    val posterUrl = apiClient.resolveAbsoluteUrl(series.posterPath)

    Column(
        modifier = Modifier
            .width(164.dp)
            .scale(scale)
            .clip(RoundedCornerShape(16.dp))
            .background(KalendaColors.SurfaceCard)
            .border(if (focused) 2.5.dp else 1.dp, borderColor, RoundedCornerShape(16.dp))
            .onFocusChanged { focused = it.isFocused }
            .focusable()
            .clickable(onClick = onClick)
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(226.dp)
                .background(Brush.verticalGradient(listOf(Color(0xFF241345), Color(0xFF100A20))))
        ) {
            if (posterUrl.isNotBlank()) {
                AsyncImage(
                    model = posterUrl,
                    contentDescription = series.title,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxSize()
                )
            } else {
                Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    Image(
                        painter = painterResource(id = R.drawable.ic_kalenda_elephant),
                        contentDescription = null,
                        modifier = Modifier.size(54.dp)
                    )
                }
            }
            if (series.fskRating > 0) {
                Box(modifier = Modifier.align(Alignment.TopEnd).padding(8.dp)) {
                    TechBadge("FSK ${series.fskRating}", Color.Black, filled = true)
                }
            }
        }
        Column(modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp)) {
            Text(
                text = series.title,
                color = Color.White,
                fontSize = 13.sp,
                fontWeight = FontWeight.Bold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
            Text(
                text = "${series.seasonCount} ${if (series.seasonCount == 1) "Staffel" else "Staffeln"} · ${series.episodeCount} Folgen",
                color = KalendaColors.TextSecondary,
                fontSize = 11.sp,
                maxLines = 1
            )
        }
    }
}

@Composable
private fun TvSeriesGridStage(
    apiClient: KalendaApiClient,
    seriesList: List<SeriesDto>,
    onOpenSeries: (SeriesDto) -> Unit
) {
    Column(
        modifier = Modifier.fillMaxSize().padding(horizontal = 36.dp, vertical = 28.dp),
        verticalArrangement = Arrangement.spacedBy(18.dp)
    ) {
        Text(text = "Serien", color = Color.White, fontSize = 28.sp, fontWeight = FontWeight.Black)
        if (seriesList.isEmpty()) {
            Text("Keine Serien vorhanden.", color = KalendaColors.TextSecondary, fontSize = 15.sp)
        } else {
            LazyVerticalGrid(
                columns = GridCells.Adaptive(minSize = 166.dp),
                horizontalArrangement = Arrangement.spacedBy(18.dp),
                verticalArrangement = Arrangement.spacedBy(18.dp),
                contentPadding = PaddingValues(bottom = 36.dp)
            ) {
                items(seriesList, key = { it.id }) { ser ->
                    TvSeriesCard(apiClient = apiClient, series = ser, onClick = { onOpenSeries(ser) })
                }
            }
        }
    }
}

@Composable
private fun TvSeriesDetailScreen(
    apiClient: KalendaApiClient,
    series: SeriesDetailDto,
    onPlayEpisode: (MediaItemDto) -> Unit,
    onBack: () -> Unit
) {
    BackHandler(onBack = onBack)
    var selectedSeason by remember(series.id) {
        mutableIntStateOf(series.seasons.firstOrNull()?.seasonNumber ?: 1)
    }
    val activeSeason = series.seasons.find { it.seasonNumber == selectedSeason } ?: series.seasons.firstOrNull()
    val backdropUrl = apiClient.resolveAbsoluteUrl(series.backdropPath.ifBlank { series.posterPath })

    Box(modifier = Modifier.fillMaxSize().background(KalendaColors.Canvas)) {
        if (backdropUrl.isNotBlank()) {
            AsyncImage(
                model = backdropUrl,
                contentDescription = null,
                contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxSize()
            )
        }
        Box(
            modifier = Modifier.fillMaxSize().background(
                Brush.verticalGradient(listOf(Color(0xD9080512), Color(0xF2080512), KalendaColors.Canvas))
            )
        )

        LazyColumn(
            modifier = Modifier.fillMaxSize().padding(horizontal = 44.dp, vertical = 30.dp),
            verticalArrangement = Arrangement.spacedBy(18.dp)
        ) {
            item {
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                        TvActionButton(label = "← Zurück", primary = false, onClick = onBack)
                        if (series.year > 0) {
                            Text("${series.year} · ${series.seasonCount} ${if (series.seasonCount == 1) "Staffel" else "Staffeln"}", color = KalendaColors.PurpleLight, fontSize = 14.sp)
                        }
                        if (series.fskRating > 0) TechBadge("FSK ${series.fskRating}", KalendaColors.TextMuted)
                    }
                    Text(series.title, color = Color.White, fontSize = 36.sp, fontWeight = FontWeight.Black)
                    if (series.overview.isNotBlank()) {
                        Text(series.overview, color = KalendaColors.TextSecondary, fontSize = 14.sp, lineHeight = 20.sp, maxLines = 3, overflow = TextOverflow.Ellipsis)
                    }
                }
            }

            if (series.seasons.isNotEmpty()) {
                item {
                    LazyRow(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        items(series.seasons, key = { it.seasonNumber }) { s ->
                            TvActionButton(
                                label = if (s.seasonNumber == 0) "Specials" else "Staffel ${s.seasonNumber}",
                                primary = selectedSeason == s.seasonNumber,
                                onClick = { selectedSeason = s.seasonNumber }
                            )
                        }
                    }
                }
            }

            items(activeSeason?.episodes.orEmpty(), key = { it.id }) { ep ->
                var focused by remember { mutableStateOf(false) }
                val thumbUrl = apiClient.resolveAbsoluteUrl(ep.backdropPath.ifBlank { ep.posterPath })
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(16.dp))
                        .background(if (focused) Color(0xFF241642) else KalendaColors.SurfaceGlass)
                        .border(if (focused) 2.dp else 1.dp, if (focused) Color.White else KalendaColors.BorderSubtle, RoundedCornerShape(16.dp))
                        .onFocusChanged { focused = it.isFocused }
                        .focusable()
                        .clickable { onPlayEpisode(ep) }
                        .padding(14.dp),
                    horizontalArrangement = Arrangement.spacedBy(16.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Box(
                        modifier = Modifier
                            .width(170.dp)
                            .height(96.dp)
                            .clip(RoundedCornerShape(10.dp))
                            .background(KalendaColors.SurfaceCard)
                    ) {
                        if (thumbUrl.isNotBlank()) {
                            AsyncImage(
                                model = thumbUrl,
                                contentDescription = ep.title,
                                contentScale = ContentScale.Crop,
                                modifier = Modifier.fillMaxSize()
                            )
                        }
                    }
                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(
                            text = "E${ep.episodeNumber.toString().padStart(2, '0')} · ${ep.title.substringAfter("–", ep.title).trim()}",
                            color = Color.White,
                            fontSize = 16.sp,
                            fontWeight = FontWeight.Bold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis
                        )
                        Text(
                            text = formatDuration(ep.durationMs),
                            color = KalendaColors.PurpleLight,
                            fontSize = 12.sp
                        )
                        if (ep.overview.isNotBlank()) {
                            Text(
                                text = ep.overview,
                                color = KalendaColors.TextSecondary,
                                fontSize = 13.sp,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun TvHeroBanner(
    apiClient: KalendaApiClient,
    item: MediaItemDto,
    onPlay: () -> Unit,
    onDetails: () -> Unit
) {
    val backdropUrl = apiClient.resolveAbsoluteUrl(item.backdropPath.ifBlank { item.posterPath })

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .height(310.dp)
            .background(KalendaColors.SurfaceDeep)
    ) {
        if (backdropUrl.isNotBlank()) {
            AsyncImage(
                model = backdropUrl,
                contentDescription = item.title,
                contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxSize()
            )
        }
        // Cinematic Left & Bottom Gradient Vignette
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(
                    Brush.horizontalGradient(
                        colors = listOf(KalendaColors.Canvas, Color(0xCC090612), Color(0x22090612))
                    )
                )
        )
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(
                    Brush.verticalGradient(
                        colors = listOf(Color.Transparent, Color(0x6606040D), KalendaColors.Canvas)
                    )
                )
        )

        Column(
            modifier = Modifier
                .align(Alignment.BottomStart)
                .fillMaxWidth(0.75f)
                .padding(horizontal = 36.dp, vertical = 26.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            val metaLine = buildList {
                if (item.year > 0) add(item.year.toString())
                val dur = formatDuration(item.durationMs)
                if (dur.isNotBlank()) add(dur)
            }.joinToString("  ·  ")

            Row(
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                if (metaLine.isNotBlank()) {
                    Text(text = metaLine, color = KalendaColors.PurpleLight, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                }
                if (item.fskRating > 0) TechBadge("FSK ${item.fskRating}", KalendaColors.TextMuted)
            }

            Text(
                text = item.title,
                color = Color.White,
                fontSize = 36.sp,
                fontWeight = FontWeight.Black,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )

            if (item.overview.isNotBlank()) {
                Text(
                    text = item.overview,
                    color = KalendaColors.TextSecondary,
                    fontSize = 14.sp,
                    lineHeight = 20.sp,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis
                )
            }

            Row(
                horizontalArrangement = Arrangement.spacedBy(14.dp),
                modifier = Modifier.padding(top = 4.dp)
            ) {
                TvActionButton(
                    label = if (item.positionMs > 5000 && !item.isWatched) "▶  Weiterschauen" else "▶  Jetzt abspielen",
                    primary = true,
                    onClick = onPlay
                )
                TvActionButton(
                    label = "Mehr Infos",
                    primary = false,
                    onClick = onDetails
                )
            }
        }
    }
}

@Composable
private fun TvMediaRail(
    apiClient: KalendaApiClient,
    title: String,
    items: List<MediaItemDto>,
    onFocusItem: (MediaItemDto) -> Unit,
    onClickItem: (MediaItemDto) -> Unit
) {
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(
            modifier = Modifier.padding(horizontal = 36.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            Box(modifier = Modifier.size(8.dp).clip(CircleShape).background(KalendaColors.Purple))
            Text(
                text = title,
                color = Color.White,
                fontSize = 19.sp,
                fontWeight = FontWeight.Bold
            )
        }

        LazyRow(
            contentPadding = PaddingValues(horizontal = 36.dp, vertical = 6.dp),
            horizontalArrangement = Arrangement.spacedBy(18.dp)
        ) {
            items(items, key = { it.id }) { media ->
                TvPosterCard(
                    apiClient = apiClient,
                    item = media,
                    onFocused = { onFocusItem(media) },
                    onClick = { onClickItem(media) }
                )
            }
        }
    }
}

@Composable
private fun TvPosterCard(
    apiClient: KalendaApiClient,
    item: MediaItemDto,
    onFocused: () -> Unit,
    onClick: () -> Unit
) {
    var focused by remember { mutableStateOf(false) }
    val scale by animateFloatAsState(if (focused) 1.07f else 1f, label = "cardScale")
    val borderColor by animateColorAsState(
        targetValue = if (focused) KalendaColors.BorderFocus else KalendaColors.BorderSubtle,
        label = "cardBorder"
    )
    val posterUrl = apiClient.resolveAbsoluteUrl(item.posterPath)
    val progress = if (item.durationMs > 0 && item.positionMs > 0) {
        (item.positionMs.toFloat() / item.durationMs.toFloat()).coerceIn(0f, 1f)
    } else 0f

    Column(
        modifier = Modifier
            .width(164.dp)
            .scale(scale)
            .clip(RoundedCornerShape(16.dp))
            .background(KalendaColors.SurfaceCard)
            .border(if (focused) 2.5.dp else 1.dp, borderColor, RoundedCornerShape(16.dp))
            .onFocusChanged {
                focused = it.isFocused
                if (it.isFocused) onFocused()
            }
            .focusable()
            .clickable(onClick = onClick)
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(226.dp)
                .background(
                    Brush.verticalGradient(listOf(Color(0xFF241345), Color(0xFF100A20)))
                )
        ) {
            if (posterUrl.isNotBlank()) {
                AsyncImage(
                    model = posterUrl,
                    contentDescription = item.title,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxSize()
                )
            } else {
                Column(
                    modifier = Modifier.fillMaxSize().padding(14.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.Center
                ) {
                    Image(
                        painter = painterResource(id = R.drawable.ic_kalenda_elephant),
                        contentDescription = null,
                        modifier = Modifier.size(54.dp)
                    )
                }
            }

            if (item.fskRating > 0) {
                Box(modifier = Modifier.align(Alignment.TopEnd).padding(8.dp)) {
                    TechBadge("FSK ${item.fskRating}", Color.Black, filled = true)
                }
            }

            if (progress > 0f) {
                Box(
                    modifier = Modifier
                        .align(Alignment.BottomStart)
                        .fillMaxWidth()
                        .height(4.dp)
                        .background(Color.White.copy(alpha = 0.2f))
                ) {
                    Box(
                        modifier = Modifier
                            .fillMaxHeight()
                            .fillMaxWidth(progress)
                            .background(Brush.horizontalGradient(listOf(KalendaColors.PurpleLight, KalendaColors.Indigo)))
                    )
                }
            }
        }

        Column(modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp)) {
            Text(
                text = item.title,
                color = Color.White,
                fontSize = 13.sp,
                fontWeight = FontWeight.Bold,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
            Text(
                text = listOfNotNull(
                    item.year.takeIf { it > 0 }?.toString(),
                    formatDuration(item.durationMs).takeIf { it.isNotBlank() }
                ).joinToString(" · "),
                color = KalendaColors.TextSecondary,
                fontSize = 11.sp,
                maxLines = 1
            )
        }
    }
}

@Composable
private fun TvGridStage(
    apiClient: KalendaApiClient,
    title: String,
    items: List<MediaItemDto>,
    onOpenDetail: (MediaItemDto) -> Unit
) {
    Column(
        modifier = Modifier.fillMaxSize().padding(horizontal = 36.dp, vertical = 28.dp),
        verticalArrangement = Arrangement.spacedBy(18.dp)
    ) {
        Text(text = title, color = Color.White, fontSize = 28.sp, fontWeight = FontWeight.Black)
        if (items.isEmpty()) {
            Text("Keine Einträge in dieser Kategorie.", color = KalendaColors.TextSecondary, fontSize = 15.sp)
        } else {
            LazyVerticalGrid(
                columns = GridCells.Adaptive(minSize = 166.dp),
                horizontalArrangement = Arrangement.spacedBy(18.dp),
                verticalArrangement = Arrangement.spacedBy(18.dp),
                contentPadding = PaddingValues(bottom = 36.dp)
            ) {
                items(items, key = { it.id }) { media ->
                    TvPosterCard(
                        apiClient = apiClient,
                        item = media,
                        onFocused = {},
                        onClick = { onOpenDetail(media) }
                    )
                }
            }
        }
    }
}

@Composable
private fun TvProfilesStage(
    profiles: List<ProfileDto>,
    activeProfile: ProfileDto?,
    onSelect: (ProfileDto) -> Unit
) {
    Column(
        modifier = Modifier.fillMaxSize().padding(36.dp),
        verticalArrangement = Arrangement.spacedBy(20.dp)
    ) {
        Text("Wer schaut gerade?", color = Color.White, fontSize = 30.sp, fontWeight = FontWeight.Black)
        Text(
            "Jedes Profil steuert FSK-Freigabe, Weiterschauen-Fortschritt und automatische Tonspur-/Untertitel-Auswahl.",
            color = KalendaColors.TextSecondary,
            fontSize = 14.sp
        )
        LazyRow(horizontalArrangement = Arrangement.spacedBy(20.dp)) {
            items(profiles, key = { it.id }) { prof ->
                var focused by remember { mutableStateOf(false) }
                val isCurrent = activeProfile?.id == prof.id
                Column(
                    modifier = Modifier
                        .width(210.dp)
                        .clip(RoundedCornerShape(20.dp))
                        .background(KalendaColors.SurfaceCard)
                        .border(
                            if (focused) 2.5.dp else 1.5.dp,
                            when {
                                focused -> Color.White
                                isCurrent -> KalendaColors.Purple
                                else -> KalendaColors.BorderSubtle
                            },
                            RoundedCornerShape(20.dp)
                        )
                        .onFocusChanged { focused = it.isFocused }
                        .focusable()
                        .clickable { onSelect(prof) }
                        .padding(22.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(12.dp)
                ) {
                    Box(
                        modifier = Modifier
                            .size(70.dp)
                            .clip(CircleShape)
                            .background(parseHexColor(prof.avatarColor)),
                        contentAlignment = Alignment.Center
                    ) {
                        Text(prof.name.take(1).uppercase(), color = Color.White, fontSize = 30.sp, fontWeight = FontWeight.Black)
                    }
                    Text(prof.name, color = Color.White, fontSize = 18.sp, fontWeight = FontWeight.Bold)
                    TechBadge("FSK ≤ ${prof.maxFsk}", if (isCurrent) KalendaColors.Purple else KalendaColors.Indigo, filled = isCurrent)
                    Text(
                        "Audio: ${prof.prefAudioLang.uppercase()} · Sub: ${prof.prefSubLang.uppercase()}",
                        color = KalendaColors.TextSecondary,
                        fontSize = 12.sp
                    )
                }
            }
        }
    }
}

@Composable
private fun TvSettingsStage(
    serverUrl: String,
    username: String,
    scanMessage: String?,
    onScan: () -> Unit,
    onRefresh: () -> Unit,
    onLogout: () -> Unit
) {
    Column(
        modifier = Modifier.fillMaxSize().padding(36.dp),
        verticalArrangement = Arrangement.spacedBy(18.dp)
    ) {
        Text("Einstellungen & Server", color = Color.White, fontSize = 28.sp, fontWeight = FontWeight.Black)

        Column(
            modifier = Modifier
                .fillMaxWidth(0.75f)
                .clip(RoundedCornerShape(20.dp))
                .background(KalendaColors.SurfaceGlass)
                .border(1.dp, KalendaColors.BorderSubtle, RoundedCornerShape(20.dp))
                .padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            Text("Verbundener Server", color = KalendaColors.PurpleLight, fontSize = 12.sp, fontWeight = FontWeight.Bold)
            Text(serverUrl, color = Color.White, fontSize = 18.sp, fontFamily = FontFamily.Monospace)
            Text("Angemeldet als: $username", color = KalendaColors.TextSecondary, fontSize = 13.sp)
        }

        if (!scanMessage.isNullOrBlank()) {
            Text(scanMessage, color = KalendaColors.Emerald, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
        }

        Row(horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            TvActionButton(label = "Bibliothek scannen", primary = true, onClick = onScan)
            TvActionButton(label = "Neu laden", primary = false, onClick = onRefresh)
            TvActionButton(label = "Server wechseln / Abmelden", primary = false, onClick = onLogout)
        }
    }
}

@Composable
private fun TvMediaDetailScreen(
    apiClient: KalendaApiClient,
    item: MediaItemDto,
    onPlay: () -> Unit,
    onToggleWatched: () -> Unit,
    onBack: () -> Unit
) {
    BackHandler(onBack = onBack)

    val backdropUrl = apiClient.resolveAbsoluteUrl(item.backdropPath.ifBlank { item.posterPath })
    val posterUrl = apiClient.resolveAbsoluteUrl(item.posterPath)

    Box(modifier = Modifier.fillMaxSize().background(KalendaColors.Canvas)) {
        if (backdropUrl.isNotBlank()) {
            AsyncImage(
                model = backdropUrl,
                contentDescription = null,
                contentScale = ContentScale.Crop,
                modifier = Modifier.fillMaxSize()
            )
        }
        Box(
            modifier = Modifier.fillMaxSize().background(
                Brush.horizontalGradient(listOf(KalendaColors.Canvas, Color(0xE6080512), Color(0x99080512)))
            )
        )

        Row(
            modifier = Modifier.fillMaxSize().padding(48.dp),
            horizontalArrangement = Arrangement.spacedBy(36.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            // Poster
            Box(
                modifier = Modifier
                    .width(230.dp)
                    .height(340.dp)
                    .clip(RoundedCornerShape(20.dp))
                    .background(KalendaColors.SurfaceCard)
                    .border(1.dp, KalendaColors.BorderSubtle, RoundedCornerShape(20.dp)),
                contentAlignment = Alignment.Center
            ) {
                if (posterUrl.isNotBlank()) {
                    AsyncImage(
                        model = posterUrl,
                        contentDescription = item.title,
                        contentScale = ContentScale.Crop,
                        modifier = Modifier.fillMaxSize()
                    )
                } else {
                    Image(
                        painter = painterResource(id = R.drawable.ic_kalenda_elephant),
                        contentDescription = null,
                        modifier = Modifier.size(88.dp)
                    )
                }
            }

            // Metadata
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(14.dp)
            ) {
                val detailMeta = listOfNotNull(
                    item.year.takeIf { it > 0 }?.toString(),
                    formatDuration(item.durationMs).takeIf { it.isNotBlank() }
                ).joinToString("  ·  ")

                Row(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                    if (detailMeta.isNotBlank()) {
                        Text(detailMeta, color = KalendaColors.PurpleLight, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                    }
                    if (item.fskRating > 0) TechBadge("FSK ${item.fskRating}", KalendaColors.TextMuted)
                }

                Text(text = item.title, color = Color.White, fontSize = 36.sp, fontWeight = FontWeight.Black)

                Text(
                    text = item.overview.ifBlank { "Keine Beschreibung hinterlegt." },
                    color = KalendaColors.TextSecondary,
                    fontSize = 15.sp,
                    lineHeight = 22.sp,
                    maxLines = 5,
                    overflow = TextOverflow.Ellipsis
                )

                Row(
                    horizontalArrangement = Arrangement.spacedBy(14.dp),
                    modifier = Modifier.padding(top = 8.dp)
                ) {
                    TvActionButton(
                        label = if (item.positionMs > 5000 && !item.isWatched) "▶  Weiterschauen" else "▶  Jetzt abspielen",
                        primary = true,
                        onClick = onPlay
                    )
                    TvActionButton(
                        label = if (item.isWatched) "✓ Gesehen" else "Als gesehen markieren",
                        primary = false,
                        onClick = onToggleWatched
                    )
                    TvActionButton(label = "← Zurück", primary = false, onClick = onBack)
                }
            }
        }
    }
}

@Composable
fun TvCinemaPlayerScreen(
    apiClient: KalendaApiClient,
    profileId: String,
    item: MediaItemDto,
    negotiated: NegotiateResponse,
    onExit: () -> Unit
) {
    BackHandler(onBack = onExit)

    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val initialStartMs = remember(item.id) {
        if (item.positionMs > 5000 && !item.isWatched) item.positionMs else 0L
    }

    var currentNegotiated by remember(negotiated.sessionId) { mutableStateOf(negotiated) }
    var isDirectPlay by remember(negotiated.sessionId) { mutableStateOf(negotiated.decision.mode == "DIRECT_PLAY") }
    var seekOffsetMs by remember(negotiated.sessionId) {
        mutableLongStateOf(if (negotiated.decision.mode == "DIRECT_PLAY") 0L else initialStartMs)
    }

    var showHud by remember { mutableStateOf(true) }
    var hudPing by remember { mutableIntStateOf(0) }
    var isPlaying by remember { mutableStateOf(true) }
    var isSeekingServer by remember { mutableStateOf(false) }
    var absolutePositionMs by remember { mutableLongStateOf(initialStartMs) }
    // True full movie/episode duration from metadata — never shrinks or recalculates during HLS playback
    var totalDurationMs by remember { mutableLongStateOf(item.durationMs.coerceAtLeast(1L)) }
    var subtitleDelayMs by remember { mutableLongStateOf(0L) }

    val exoPlayer = remember {
        KalendaPlayerFactory.createExoPlayer(context).apply {
            setMediaItem(KalendaPlayerFactory.buildMediaItem(apiClient.resolveAbsoluteUrl(negotiated.streamUrl)))
            prepare()
            if (initialStartMs > 5000L && negotiated.decision.mode == "DIRECT_PLAY") {
                seekTo(initialStartMs)
            }
            playWhenReady = true
        }
    }

    fun bumpHud() {
        showHud = true
        hudPing++
    }

    fun seekToAbsolute(targetMs: Long) {
        val maxMs = (totalDurationMs - 1_000L).coerceAtLeast(0L)
        val clamped = targetMs.coerceIn(0L, maxMs)
        bumpHud()

        if (isDirectPlay) {
            exoPlayer.seekTo(clamped)
            absolutePositionMs = clamped
            return
        }

        // For HLS: seek instantly inside already-transcoded range if available
        val hlsDur = exoPlayer.duration.coerceAtLeast(0L)
        if (clamped >= seekOffsetMs && clamped <= seekOffsetMs + (hlsDur - 1_000L).coerceAtLeast(0L)) {
            exoPlayer.seekTo((clamped - seekOffsetMs).coerceAtLeast(0L))
            absolutePositionMs = clamped
            return
        }

        // Otherwise trigger Server Fast-Seek (-ss before -i)
        scope.launch {
            isSeekingServer = true
            absolutePositionMs = clamped
            runCatching {
                val neg = apiClient.negotiatePlayback(
                    NegotiateRequest(
                        mediaId = item.id,
                        profileId = profileId,
                        startSeconds = clamped / 1000.0,
                        capabilities = KalendaPlayerFactory.HomaticsTvCapabilities
                    )
                )
                currentNegotiated = neg
                isDirectPlay = neg.decision.mode == "DIRECT_PLAY"
                seekOffsetMs = if (isDirectPlay) 0L else clamped
                exoPlayer.setMediaItem(KalendaPlayerFactory.buildMediaItem(apiClient.resolveAbsoluteUrl(neg.streamUrl)))
                exoPlayer.prepare()
                if (isDirectPlay) exoPlayer.seekTo(clamped)
                exoPlayer.playWhenReady = true
            }
            isSeekingServer = false
        }
    }

    // Auto-hide Cinema HUD after 5 seconds while playing
    LaunchedEffect(showHud, isPlaying, hudPing) {
        if (showHud && isPlaying) {
            delay(5_000L)
            if (isPlaying) showHud = false
        }
    }

    // 1-second UI position update & 10-second server progress sync
    LaunchedEffect(item.id) {
        var tick = 0
        while (true) {
            delay(1_000L)
            if (!isSeekingServer) {
                val playerPos = exoPlayer.currentPosition.coerceAtLeast(0L)
                val abs = if (isDirectPlay) playerPos else seekOffsetMs + playerPos
                absolutePositionMs = abs.coerceAtMost(totalDurationMs)
                if (item.durationMs <= 0L && isDirectPlay && exoPlayer.duration > 0L) {
                    totalDurationMs = exoPlayer.duration
                }
            }
            isPlaying = exoPlayer.isPlaying
            tick++
            if (tick % 10 == 0) {
                runCatching {
                    apiClient.syncProgress(
                        ProgressRequest(
                            profileId = profileId,
                            mediaId = item.id,
                            positionMs = absolutePositionMs,
                            isWatched = totalDurationMs > 0 && absolutePositionMs.toDouble() / totalDurationMs.toDouble() >= 0.92
                        )
                    )
                }
            }
        }
    }

    DisposableEffect(item.id) {
        onDispose {
            val finalPos = absolutePositionMs
            val finalDur = totalDurationMs
            val sid = currentNegotiated.sessionId
            exoPlayer.release()
            // Detach cleanup scope so it finishes reliably even after leaving TvCinemaPlayerScreen
            CoroutineScope(SupervisorJob() + Dispatchers.IO).launch {
                runCatching {
                    apiClient.syncProgress(
                        ProgressRequest(
                            profileId = profileId,
                            mediaId = item.id,
                            positionMs = finalPos,
                            isWatched = finalDur > 0 && finalPos.toDouble() / finalDur.toDouble() >= 0.92,
                            event = "playback.stop"
                        )
                    )
                    apiClient.stopHlsSession(sid)
                }
            }
        }
    }

    val inIntro = item.introEndMs > item.introStartMs && absolutePositionMs in item.introStartMs until item.introEndMs
    val episodeSubtitle = if (item.type == "episode" && item.seasonNumber > 0) {
        "Staffel ${item.seasonNumber} · Folge ${item.episodeNumber}"
    } else ""

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(Color.Black)
            .onPreviewKeyEvent { ev ->
                if (ev.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                when (ev.key) {
                    Key.MediaPlayPause, Key.Spacebar -> {
                        if (exoPlayer.isPlaying) exoPlayer.pause() else exoPlayer.play()
                        bumpHud()
                        true
                    }
                    Key.MediaRewind -> {
                        seekToAbsolute(absolutePositionMs - 15_000L)
                        true
                    }
                    Key.MediaFastForward -> {
                        seekToAbsolute(absolutePositionMs + 15_000L)
                        true
                    }
                    Key.DirectionLeft -> {
                        if (!showHud) {
                            seekToAbsolute(absolutePositionMs - 10_000L)
                            true
                        } else {
                            bumpHud()
                            false
                        }
                    }
                    Key.DirectionRight -> {
                        if (!showHud) {
                            seekToAbsolute(absolutePositionMs + 10_000L)
                            true
                        } else {
                            bumpHud()
                            false
                        }
                    }
                    Key.DirectionCenter, Key.Enter, Key.DirectionUp, Key.DirectionDown -> {
                        if (!showHud) {
                            bumpHud()
                            true
                        } else {
                            bumpHud()
                            false
                        }
                    }
                    else -> false
                }
            }
    ) {
        // Mandatory SurfaceView for HDR10/HDR10+/Dolby Vision & 24p Frame-Rate-Matching
        AndroidView(
            modifier = Modifier.fillMaxSize(),
            factory = { ctx ->
                SurfaceView(ctx).also { sv ->
                    KalendaPlayerFactory.attachToSurfaceView(exoPlayer, sv, targetFps = 23.976f)
                }
            }
        )

        // Fast-Seek Loading Pill
        if (isSeekingServer) {
            Row(
                modifier = Modifier
                    .align(Alignment.Center)
                    .clip(RoundedCornerShape(18.dp))
                    .background(KalendaColors.SurfaceGlass)
                    .border(1.dp, KalendaColors.BorderFocus, RoundedCornerShape(18.dp))
                    .padding(horizontal = 24.dp, vertical = 16.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(14.dp)
            ) {
                CircularProgressIndicator(
                    color = KalendaColors.PurpleLight,
                    strokeWidth = 3.dp,
                    modifier = Modifier.size(22.dp)
                )
                Text(
                    text = "Springe zu ${formatTimecodeMs(absolutePositionMs)}…",
                    color = Color.White,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.SemiBold
                )
            }
        }

        if (showHud) {
            // Top Kalenda Cinema Bar
            Row(
                modifier = Modifier
                    .align(Alignment.TopStart)
                    .fillMaxWidth()
                    .background(Brush.verticalGradient(listOf(Color(0xE6080512), Color(0x80080512), Color.Transparent)))
                    .padding(horizontal = 32.dp, vertical = 24.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(14.dp)
                ) {
                    Box(
                        modifier = Modifier
                            .size(40.dp)
                            .clip(RoundedCornerShape(12.dp))
                            .background(KalendaColors.SurfaceGlass)
                            .border(1.dp, KalendaColors.BorderSubtle, RoundedCornerShape(12.dp)),
                        contentAlignment = Alignment.Center
                    ) {
                        Image(
                            painter = painterResource(id = R.drawable.ic_kalenda_elephant),
                            contentDescription = "Kalenda",
                            modifier = Modifier.size(28.dp)
                        )
                    }
                    Column {
                        Text(
                            text = item.title,
                            color = Color.White,
                            fontSize = 21.sp,
                            fontWeight = FontWeight.ExtraBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis
                        )
                        if (episodeSubtitle.isNotBlank()) {
                            Text(
                                text = episodeSubtitle,
                                color = KalendaColors.PurpleLight,
                                fontSize = 13.sp,
                                fontWeight = FontWeight.SemiBold
                            )
                        }
                    }
                }
                Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    TvActionButton(label = "Ausblenden", primary = false) { showHud = false }
                    TvActionButton(label = "← Zurück", primary = false, onClick = onExit)
                }
            }

            // Bottom Kalenda Cinema Control Dock
            Column(
                modifier = Modifier
                    .align(Alignment.BottomStart)
                    .fillMaxWidth()
                    .background(Brush.verticalGradient(listOf(Color.Transparent, Color(0xCC080512), Color(0xF5080512))))
                    .padding(horizontal = 32.dp, vertical = 26.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp)
            ) {
                // True Full-Duration Scrubber Bar (never recalculates!)
                val ratio = (absolutePositionMs.toFloat() / totalDurationMs.toFloat()).coerceIn(0f, 1f)
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(8.dp)
                            .clip(RoundedCornerShape(4.dp))
                            .background(Color.White.copy(alpha = 0.18f))
                    ) {
                        Box(
                            modifier = Modifier
                                .fillMaxHeight()
                                .fillMaxWidth(ratio)
                                .clip(RoundedCornerShape(4.dp))
                                .background(
                                    Brush.horizontalGradient(
                                        listOf(KalendaColors.Purple, KalendaColors.PurpleLight, KalendaColors.Indigo)
                                    )
                                )
                        )
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween
                    ) {
                        Text(
                            text = formatTimecodeMs(absolutePositionMs),
                            color = Color.White,
                            fontFamily = FontFamily.Monospace,
                            fontSize = 13.sp,
                            fontWeight = FontWeight.Bold
                        )
                        Text(
                            text = formatTimecodeMs(totalDurationMs),
                            color = KalendaColors.TextSecondary,
                            fontFamily = FontFamily.Monospace,
                            fontSize = 13.sp,
                            fontWeight = FontWeight.SemiBold
                        )
                    }
                }

                // Transport Controls Row
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        TvActionButton(label = "⏪ -30s", primary = false) {
                            seekToAbsolute(absolutePositionMs - 30_000L)
                        }
                        TvActionButton(label = "⏪ -10s", primary = false) {
                            seekToAbsolute(absolutePositionMs - 10_000L)
                        }
                        TvActionButton(label = if (isPlaying) "❚❚ Pause" else "▶ Weiter", primary = true) {
                            if (exoPlayer.isPlaying) exoPlayer.pause() else exoPlayer.play()
                            bumpHud()
                        }
                        TvActionButton(label = "+10s ⏩", primary = false) {
                            seekToAbsolute(absolutePositionMs + 10_000L)
                        }
                        TvActionButton(label = "+30s ⏩", primary = false) {
                            seekToAbsolute(absolutePositionMs + 30_000L)
                        }
                    }

                    if (currentNegotiated.subtitleUrl.isNotBlank()) {
                        Row(
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            TvActionButton(label = "Sub -100ms", primary = false) {
                                subtitleDelayMs = SubtitleDelayCalculator.adjust(subtitleDelayMs, -100)
                                bumpHud()
                            }
                            Text(
                                text = SubtitleDelayCalculator.formatDelay(subtitleDelayMs),
                                color = KalendaColors.PurpleLight,
                                fontFamily = FontFamily.Monospace,
                                fontSize = 12.sp
                            )
                            TvActionButton(label = "Sub +100ms", primary = false) {
                                subtitleDelayMs = SubtitleDelayCalculator.adjust(subtitleDelayMs, 100)
                                bumpHud()
                            }
                        }
                    }
                }
            }
        } else {
            // Invisible focusable target so pressing OK always wakes up the Cinema HUD
            Box(
                modifier = Modifier
                    .align(Alignment.BottomEnd)
                    .size(1.dp)
                    .focusable()
                    .clickable { bumpHud() }
            )
        }

        if (inIntro) {
            Box(modifier = Modifier.align(Alignment.BottomEnd).padding(end = 36.dp, bottom = 148.dp)) {
                TvActionButton(label = "Intro überspringen →", primary = true) {
                    seekToAbsolute(item.introEndMs)
                }
            }
        }
    }
}

private fun formatTimecodeMs(ms: Long): String {
    val totalSec = (ms / 1000L).coerceAtLeast(0L)
    val h = totalSec / 3600L
    val m = (totalSec % 3600L) / 60L
    val s = totalSec % 60L
    return if (h > 0L) "%d:%02d:%02d".format(h, m, s) else "%d:%02d".format(m, s)
}

private fun parseHexColor(hex: String): Color {
    return runCatching {
        val clean = hex.removePrefix("#")
        Color(android.graphics.Color.parseColor("#$clean"))
    }.getOrDefault(KalendaColors.Purple)
}
