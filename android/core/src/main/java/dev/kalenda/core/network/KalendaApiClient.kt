package dev.kalenda.core.network

import dev.kalenda.core.model.*
import io.ktor.client.*
import io.ktor.client.call.*
import io.ktor.client.engine.*
import io.ktor.client.engine.okhttp.*
import io.ktor.client.plugins.HttpTimeout
import io.ktor.client.plugins.auth.*
import io.ktor.client.plugins.auth.providers.*
import io.ktor.client.plugins.contentnegotiation.*
import io.ktor.client.request.*
import io.ktor.http.*
import io.ktor.serialization.kotlinx.json.*
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import kotlinx.serialization.json.Json
import java.net.Inet4Address
import java.net.NetworkInterface

data class TokenState(
    val accessToken: String = "",
    val refreshToken: String = ""
)

data class DiscoveredServer(
    val url: String,
    val version: String,
    val hwAccel: String
)

data class ProfileSessionState(
    val profiles: List<ProfileDto> = emptyList(),
    val activeProfile: ProfileDto? = null
) {
    fun filterByFsk(items: List<MediaItemDto>): List<MediaItemDto> {
        val maxFsk = activeProfile?.maxFsk ?: 18
        return items.filter { it.fskRating <= maxFsk }
    }
}

class KalendaApiClient(
    baseUrl: String,
    engine: HttpClientEngine = OkHttp.create(),
    initialTokens: TokenState = TokenState()
) {
    private val normalizedBase = normalizeBaseUrl(baseUrl)
    private val json = Json {
        ignoreUnknownKeys = true
        encodeDefaults = true
    }

    private val _tokens = MutableStateFlow(initialTokens)
    val tokens: StateFlow<TokenState> = _tokens.asStateFlow()

    private val _profileState = MutableStateFlow(ProfileSessionState())
    val profileState: StateFlow<ProfileSessionState> = _profileState.asStateFlow()

    private val httpClient = HttpClient(engine) {
        install(ContentNegotiation) {
            json(json)
        }
        install(HttpTimeout) {
            connectTimeoutMillis = 5_000
            requestTimeoutMillis = 12_000
            socketTimeoutMillis = 12_000
        }
        install(Auth) {
            bearer {
                loadTokens {
                    val t = _tokens.value
                    if (t.accessToken.isNotBlank()) {
                        BearerTokens(t.accessToken, t.refreshToken)
                    } else null
                }
                refreshTokens {
                    val currentRefresh = _tokens.value.refreshToken
                    if (currentRefresh.isBlank()) return@refreshTokens null

                    val response = client.post("$normalizedBase/api/v1/auth/refresh") {
                        markAsRefreshTokenRequest()
                        contentType(ContentType.Application.Json)
                        setBody(RefreshRequest(currentRefresh))
                    }
                    if (!response.status.isSuccess()) return@refreshTokens null
                    val auth: AuthResponse = response.body()
                    _tokens.value = TokenState(auth.accessToken, auth.refreshToken)
                    BearerTokens(auth.accessToken, auth.refreshToken)
                }
            }
        }
    }

    suspend fun checkHealth(): HealthResponseDto {
        val resp = httpClient.get("$normalizedBase/api/v1/health")
        if (!resp.status.isSuccess()) {
            throw IllegalStateException("Server antwortete mit HTTP ${resp.status.value}")
        }
        return resp.body()
    }

    suspend fun login(username: String, password: String): AuthResponse {
        val raw = httpClient.post("$normalizedBase/api/v1/auth/login") {
            contentType(ContentType.Application.Json)
            setBody(LoginRequest(username, password))
        }
        if (raw.status == HttpStatusCode.Unauthorized) {
            throw IllegalArgumentException("Benutzername oder Passwort ist falsch.")
        }
        if (!raw.status.isSuccess()) {
            throw IllegalStateException("Login fehlgeschlagen (HTTP ${raw.status.value}).")
        }
        val resp: AuthResponse = raw.body()
        _tokens.value = TokenState(resp.accessToken, resp.refreshToken)
        _profileState.value = ProfileSessionState(
            profiles = resp.profiles,
            activeProfile = resp.profiles.firstOrNull()
        )
        return resp
    }

    suspend fun loadMe(): List<ProfileDto> {
        val raw = httpClient.get("$normalizedBase/api/v1/profiles")
        if (!raw.status.isSuccess()) {
            throw IllegalStateException("Sitzung abgelaufen (HTTP ${raw.status.value}).")
        }
        val wrap: ProfilesResponse = raw.body()
        _profileState.value = ProfileSessionState(
            profiles = wrap.profiles,
            activeProfile = _profileState.value.activeProfile?.let { cur ->
                wrap.profiles.find { it.id == cur.id }
            } ?: wrap.profiles.firstOrNull()
        )
        return wrap.profiles
    }

    fun selectProfile(profile: ProfileDto) {
        _profileState.value = _profileState.value.copy(activeProfile = profile)
    }

    suspend fun listLibraryItems(
        profileId: String? = null,
        type: String? = null,
        query: String? = null
    ): List<MediaItemDto> {
        val resp: LibraryItemsResponse = httpClient.get("$normalizedBase/api/v1/library/items") {
            profileId?.takeIf { it.isNotBlank() }?.let { parameter("profile_id", it) }
            type?.takeIf { it.isNotBlank() }?.let { parameter("type", it) }
            query?.takeIf { it.isNotBlank() }?.let { parameter("q", it) }
            parameter("limit", 120)
        }.body()
        return resp.items
    }

    suspend fun listContinueWatching(profileId: String): List<MediaItemDto> {
        if (profileId.isBlank()) return emptyList()
        val resp: LibraryItemsResponse = httpClient.get("$normalizedBase/api/v1/library/continue-watching") {
            parameter("profile_id", profileId)
            parameter("limit", 20)
        }.body()
        return resp.items
    }

    suspend fun listLibrarySeries(profileId: String? = null, query: String? = null): List<SeriesDto> {
        val resp: ListSeriesResponse = httpClient.get("$normalizedBase/api/v1/library/series") {
            profileId?.takeIf { it.isNotBlank() }?.let { parameter("profile_id", it) }
            query?.takeIf { it.isNotBlank() }?.let { parameter("q", it) }
            parameter("limit", 120)
        }.body()
        return resp.series
    }

    suspend fun getLibrarySeries(seriesId: String, profileId: String? = null): SeriesDetailDto {
        return httpClient.get("$normalizedBase/api/v1/library/series/$seriesId") {
            profileId?.takeIf { it.isNotBlank() }?.let { parameter("profile_id", it) }
        }.body()
    }

    suspend fun triggerLibraryScan(): ScanStatsDto {
        return httpClient.post("$normalizedBase/api/v1/library/scan") {
            parameter("async", true)
        }.body()
    }

    suspend fun negotiatePlayback(request: NegotiateRequest): NegotiateResponse {
        val resp = httpClient.post("$normalizedBase/api/v1/playback/negotiate") {
            contentType(ContentType.Application.Json)
            setBody(request)
        }
        if (!resp.status.isSuccess()) {
            throw IllegalStateException("Wiedergabe konnte nicht gestartet werden (HTTP ${resp.status.value}).")
        }
        return resp.body()
    }

    suspend fun syncProgress(request: ProgressRequest) {
        httpClient.post("$normalizedBase/api/v1/playback/progress") {
            contentType(ContentType.Application.Json)
            setBody(request)
        }
    }

    suspend fun stopHlsSession(sessionId: String) {
        if (sessionId.isBlank() || sessionId.startsWith("dp-")) return
        httpClient.delete("$normalizedBase/stream/hls/$sessionId")
    }

    fun resolveAbsoluteUrl(path: String): String {
        if (path.isBlank()) return ""
        if (path.startsWith("http://") || path.startsWith("https://")) return path
        val token = _tokens.value.accessToken
        val sep = if (path.contains("?")) "&" else "?"
        return if (token.isNotBlank() && path.startsWith("/stream/")) {
            "$normalizedBase$path${sep}token=$token"
        } else {
            "$normalizedBase$path"
        }
    }

    fun close() = httpClient.close()

    companion object {
        fun normalizeBaseUrl(raw: String): String {
            val trimmed = raw.trim().trimEnd('/')
            if (trimmed.isEmpty()) return "http://192.168.1.10:8096"
            return if (trimmed.startsWith("http://") || trimmed.startsWith("https://")) {
                trimmed
            } else {
                "http://$trimmed"
            }
        }

        /**
         * Fast parallel LAN discovery on port 8096 for Kalenda servers (/api/v1/health).
         */
        suspend fun discoverServersOnLan(priorityHosts: List<String> = listOf("192.168.1.10")): List<DiscoveredServer> =
            coroutineScope {
                val probeClient = HttpClient(OkHttp) {
                    install(ContentNegotiation) {
                        json(Json { ignoreUnknownKeys = true })
                    }
                    install(HttpTimeout) {
                        connectTimeoutMillis = 550
                        requestTimeoutMillis = 700
                        socketTimeoutMillis = 700
                    }
                }
                try {
                    val subnet = detectLocalSubnetPrefix() ?: "192.168.1"
                    val candidates = buildList {
                        priorityHosts.forEach { add(it) }
                        for (host in 1..254) {
                            val ip = "$subnet.$host"
                            if (ip !in priorityHosts) add(ip)
                        }
                    }
                    val sem = Semaphore(32)
                    candidates.map { host ->
                        async(Dispatchers.IO) {
                            sem.withPermit {
                                val url = "http://$host:8096"
                                runCatching {
                                    val resp = probeClient.get("$url/api/v1/health")
                                    if (resp.status.isSuccess()) {
                                        val h: HealthResponseDto = resp.body()
                                        if (h.status == "ok") {
                                            DiscoveredServer(url = url, version = h.version, hwAccel = h.hwAccel)
                                        } else null
                                    } else null
                                }.getOrNull()
                            }
                        }
                    }.awaitAll().filterNotNull()
                } finally {
                    probeClient.close()
                }
            }

        private fun detectLocalSubnetPrefix(): String? {
            return runCatching {
                val interfaces = NetworkInterface.getNetworkInterfaces() ?: return null
                for (iface in interfaces) {
                    if (!iface.isUp || iface.isLoopback) continue
                    for (addr in iface.inetAddresses) {
                        if (addr is Inet4Address && !addr.isLoopbackAddress) {
                            val parts = addr.hostAddress?.split(".") ?: continue
                            if (parts.size == 4) return "${parts[0]}.${parts[1]}.${parts[2]}"
                        }
                    }
                }
                null
            }.getOrNull()
        }
    }
}
