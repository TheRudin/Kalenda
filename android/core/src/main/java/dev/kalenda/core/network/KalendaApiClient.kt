package dev.kalenda.core.network

import dev.kalenda.core.model.*
import io.ktor.client.*
import io.ktor.client.call.*
import io.ktor.client.engine.*
import io.ktor.client.engine.okhttp.*
import io.ktor.client.plugins.auth.*
import io.ktor.client.plugins.auth.providers.*
import io.ktor.client.plugins.contentnegotiation.*
import io.ktor.client.request.*
import io.ktor.http.*
import io.ktor.serialization.kotlinx.json.*
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.serialization.json.Json

data class TokenState(
    val accessToken: String = "",
    val refreshToken: String = ""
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
    private val baseUrl: String,
    engine: HttpClientEngine = OkHttp.create(),
    initialTokens: TokenState = TokenState()
) {
    private val normalizedBase = baseUrl.trimEnd('/')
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

    suspend fun login(username: String, password: String): AuthResponse {
        val resp: AuthResponse = httpClient.post("$normalizedBase/api/v1/auth/login") {
            contentType(ContentType.Application.Json)
            setBody(LoginRequest(username, password))
        }.body()
        _tokens.value = TokenState(resp.accessToken, resp.refreshToken)
        _profileState.value = ProfileSessionState(
            profiles = resp.profiles,
            activeProfile = resp.profiles.firstOrNull()
        )
        return resp
    }

    fun selectProfile(profile: ProfileDto) {
        _profileState.value = _profileState.value.copy(activeProfile = profile)
    }

    suspend fun listLibraryItems(profileId: String? = null, query: String? = null): List<MediaItemDto> {
        val resp: LibraryItemsResponse = httpClient.get("$normalizedBase/api/v1/library/items") {
            profileId?.let { parameter("profile_id", it) }
            if (!query.isNullOrBlank()) parameter("q", query)
        }.body()
        return resp.items
    }

    suspend fun negotiatePlayback(request: NegotiateRequest): NegotiateResponse {
        return httpClient.post("$normalizedBase/api/v1/playback/negotiate") {
            contentType(ContentType.Application.Json)
            setBody(request)
        }.body()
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
        if (path.startsWith("http://") || path.startsWith("https://")) return path
        val token = _tokens.value.accessToken
        val sep = if (path.contains("?")) "&" else "?"
        return if (token.isNotBlank()) {
            "$normalizedBase$path${sep}token=$token"
        } else {
            "$normalizedBase$path"
        }
    }

    fun close() = httpClient.close()
}
