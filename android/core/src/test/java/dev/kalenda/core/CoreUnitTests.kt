package dev.kalenda.core

import dev.kalenda.core.model.*
import dev.kalenda.core.network.KalendaApiClient
import dev.kalenda.core.network.ProfileSessionState
import dev.kalenda.core.network.TokenState
import dev.kalenda.core.player.SubtitleDelayCalculator
import io.ktor.client.engine.mock.*
import io.ktor.http.*
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class CoreUnitTests {

    private val json = Json { ignoreUnknownKeys = true }

    @Test
    fun apiDtoRoundTripSerialization() {
        val original = NegotiateResponse(
            sessionId = "dp-1234",
            streamUrl = "/stream/direct/movie-1",
            decision = DecisionResultDto(
                mode = "DIRECT_PLAY",
                stage = 1,
                reason = "full client compatibility",
                videoCopy = true,
                audioCopy = true,
                toneMapHdrToSdr = false,
                targetVideoCodec = "hevc",
                targetAudioCodec = "truehd",
                targetBitrateBps = 60_000_000
            )
        )
        val encoded = json.encodeToString(original)
        val decoded = json.decodeFromString<NegotiateResponse>(encoded)
        assertEquals(original, decoded)
    }

    @Test
    fun jwtInterceptorAutoRefreshesOn401() = runTest {
        var libraryCalls = 0
        var refreshCalls = 0

        val mockEngine = MockEngine { request ->
            when (request.url.encodedPath) {
                "/api/v1/auth/refresh" -> {
                    refreshCalls++
                    respond(
                        content = """
                            {
                              "access_token": "fresh-access-jwt",
                              "refresh_token": "fresh-refresh-jwt",
                              "user": {"id":"u1","username":"admin","role":"admin"},
                              "profiles": []
                            }
                        """.trimIndent(),
                        status = HttpStatusCode.OK,
                        headers = headersOf(HttpHeaders.ContentType, ContentType.Application.Json.toString())
                    )
                }
                "/api/v1/library/items" -> {
                    libraryCalls++
                    val authHeader = request.headers[HttpHeaders.Authorization]
                    if (authHeader == "Bearer fresh-access-jwt") {
                        respond(
                            content = """{"items":[{"id":"m1","type":"movie","title":"Dune 4K HDR","fsk_rating":12}],"total":1}""",
                            status = HttpStatusCode.OK,
                            headers = headersOf(HttpHeaders.ContentType, ContentType.Application.Json.toString())
                        )
                    } else {
                        respond(
                            content = """{"detail":"expired token"}""",
                            status = HttpStatusCode.Unauthorized,
                            headers = headersOf(HttpHeaders.ContentType, ContentType.Application.Json.toString())
                        )
                    }
                }
                else -> respondError(HttpStatusCode.NotFound)
            }
        }

        val client = KalendaApiClient(
            baseUrl = "https://kalenda.local",
            engine = mockEngine,
            initialTokens = TokenState(accessToken = "expired-jwt", refreshToken = "valid-refresh-jwt")
        )

        val items = client.listLibraryItems()
        assertEquals(1, refreshCalls)
        assertEquals(2, libraryCalls)
        assertEquals(1, items.size)
        assertEquals("Dune 4K HDR", items.first().title)
        assertEquals("fresh-access-jwt", client.tokens.value.accessToken)
        client.close()
    }

    @Test
    fun subtitleDelayCalculationAndClamping() {
        assertEquals(250L, SubtitleDelayCalculator.adjust(0L, 250L))
        assertEquals(-500L, SubtitleDelayCalculator.adjust(0L, -500L))
        assertEquals(SubtitleDelayCalculator.MAX_DELAY_MS, SubtitleDelayCalculator.adjust(14_900L, 1_000L))
        assertEquals(SubtitleDelayCalculator.MIN_DELAY_MS, SubtitleDelayCalculator.adjust(-14_900L, -1_000L))
        assertEquals(0L, SubtitleDelayCalculator.applyToCueTimestampMs(300L, -500L))
        assertEquals(1250L, SubtitleDelayCalculator.applyToCueTimestampMs(1000L, 250L))
        assertEquals("+250 ms", SubtitleDelayCalculator.formatDelay(250L))
        assertEquals("-100 ms", SubtitleDelayCalculator.formatDelay(-100L))
    }

    @Test
    fun profileStateFiltersByMaxFsk() {
        val kidsProfile = ProfileDto(id = "p-kids", userId = "u1", name = "Kids", maxFsk = 6)
        val state = ProfileSessionState(profiles = listOf(kidsProfile), activeProfile = kidsProfile)
        val library = listOf(
            MediaItemDto(id = "1", type = "movie", title = "Animated Classic", fskRating = 0),
            MediaItemDto(id = "2", type = "movie", title = "Family Adventure", fskRating = 6),
            MediaItemDto(id = "3", type = "movie", title = "Action Thriller", fskRating = 18)
        )
        val filtered = state.filterByFsk(library)
        assertEquals(2, filtered.size)
        assertTrue(filtered.none { it.fskRating > 6 })
    }
}
