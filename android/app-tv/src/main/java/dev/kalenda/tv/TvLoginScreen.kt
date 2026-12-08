package dev.kalenda.tv

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.kalenda.core.model.AuthResponse
import dev.kalenda.core.network.DiscoveredServer
import dev.kalenda.core.network.KalendaApiClient
import kotlinx.coroutines.launch

@Composable
fun TvLoginScreen(
    initialServerUrl: String,
    initialUsername: String,
    onAuthenticated: (serverUrl: String, username: String, auth: AuthResponse) -> Unit
) {
    val scope = rememberCoroutineScope()
    var serverUrl by remember(initialServerUrl) { mutableStateOf(initialServerUrl) }
    var username by remember(initialUsername) { mutableStateOf(initialUsername.ifBlank { "admin" }) }
    var password by remember { mutableStateOf("admin") }

    var serverStatus by remember { mutableStateOf<String?>("Prüfe Server…") }
    var serverOnline by remember { mutableStateOf(false) }
    var scanningLan by remember { mutableStateOf(false) }
    var discovered by remember { mutableStateOf<List<DiscoveredServer>>(emptyList()) }

    var loading by remember { mutableStateOf(false) }
    var errorMsg by remember { mutableStateOf<String?>(null) }

    suspend fun probeCurrentServer(urlToTest: String) {
        serverStatus = "Prüfe $urlToTest …"
        serverOnline = false
        val probe = KalendaApiClient(urlToTest)
        try {
            val health = probe.checkHealth()
            serverOnline = true
            serverStatus = "Kalenda v${health.version.ifBlank { "1.0" }} online · ${health.hwAccel.uppercase()}"
        } catch (e: Exception) {
            serverOnline = false
            serverStatus = "Nicht erreichbar (${e.message?.take(60) ?: "Verbindung fehlgeschlagen"})"
        } finally {
            probe.close()
        }
    }

    LaunchedEffect(Unit) {
        probeCurrentServer(serverUrl)
    }

    val fieldColors = OutlinedTextFieldDefaults.colors(
        focusedTextColor = Color.White,
        unfocusedTextColor = KalendaColors.TextPrimary,
        focusedContainerColor = Color(0xFF0C0818),
        unfocusedContainerColor = Color(0xFF0A0714),
        focusedBorderColor = KalendaColors.PurpleLight,
        unfocusedBorderColor = KalendaColors.BorderSubtle,
        focusedLabelColor = KalendaColors.PurpleLight,
        unfocusedLabelColor = KalendaColors.TextSecondary,
        cursorColor = KalendaColors.PurpleLight
    )

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(
                Brush.radialGradient(
                    colors = listOf(Color(0xFF28124D), Color(0xFF0E081D), KalendaColors.Canvas),
                    radius = 1400f
                )
            )
            .padding(horizontal = 52.dp, vertical = 34.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxSize(),
            horizontalArrangement = Arrangement.spacedBy(42.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            // Left Showcase Column: Purple Elephant Brand + Server Discovery
            Column(
                modifier = Modifier.weight(1.05f),
                verticalArrangement = Arrangement.spacedBy(20.dp)
            ) {
                KalendaBrandHeader(
                    iconSize = 72.dp,
                    showWordmark = true,
                    subtitle = "4K HDR Direct-Play Media Server"
                )

                Text(
                    text = "Dein privates 4K-Heimkino.\nZero-Copy Direct Play auf Fire TV & Android TV.",
                    color = KalendaColors.TextSecondary,
                    fontSize = 17.sp,
                    lineHeight = 25.sp
                )

                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    TechBadge("4K HEVC 10-BIT", KalendaColors.Purple, filled = true)
                    TechBadge("HDR10 / DV", KalendaColors.Indigo)
                    TechBadge("ATMOS / DTS:X", KalendaColors.Emerald)
                }

                // Live Server Health Pill
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(14.dp))
                        .background(KalendaColors.SurfaceGlass)
                        .border(
                            1.dp,
                            if (serverOnline) KalendaColors.Emerald.copy(alpha = 0.45f)
                            else KalendaColors.Amber.copy(alpha = 0.35f),
                            RoundedCornerShape(14.dp)
                        )
                        .padding(horizontal = 16.dp, vertical = 12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp)
                ) {
                    Box(
                        modifier = Modifier
                            .size(10.dp)
                            .clip(CircleShape)
                            .background(if (serverOnline) KalendaColors.Emerald else KalendaColors.Amber)
                    )
                    Text(
                        text = serverStatus ?: "",
                        color = KalendaColors.TextPrimary,
                        fontSize = 13.sp,
                        fontWeight = FontWeight.Medium
                    )
                }

                Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    TvActionButton(
                        label = if (scanningLan) "Suche im Heimnetz…" else "Server im LAN suchen",
                        primary = false,
                        enabled = !scanningLan,
                        onClick = {
                            scope.launch {
                                scanningLan = true
                                errorMsg = null
                                discovered = KalendaApiClient.discoverServersOnLan()
                                scanningLan = false
                                if (discovered.isNotEmpty()) {
                                    serverUrl = discovered.first().url
                                    probeCurrentServer(serverUrl)
                                } else {
                                    errorMsg = "Kein Kalenda-Server auf Port 8096 im LAN gefunden. Prüfe, ob der Container in Unraid läuft (Port 8096 TCP)."
                                }
                            }
                        }
                    )
                    TvActionButton(
                        label = "Verbindung testen",
                        primary = false,
                        onClick = {
                            scope.launch { probeCurrentServer(serverUrl) }
                        }
                    )
                }

                if (discovered.isNotEmpty()) {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(
                            text = "Gefundene Server:",
                            color = KalendaColors.PurpleLight,
                            fontSize = 12.sp,
                            fontWeight = FontWeight.Bold
                        )
                        discovered.forEach { srv ->
                            TvActionButton(
                                label = "${srv.url} (v${srv.version})",
                                primary = false,
                                onClick = {
                                    serverUrl = srv.url
                                    scope.launch { probeCurrentServer(srv.url) }
                                }
                            )
                        }
                    }
                }
            }

            // Right Glassmorphism Login Card
            Column(
                modifier = Modifier
                    .weight(0.95f)
                    .clip(RoundedCornerShape(24.dp))
                    .background(KalendaColors.SurfaceGlass)
                    .border(1.dp, KalendaColors.BorderSubtle, RoundedCornerShape(24.dp))
                    .padding(horizontal = 26.dp, vertical = 22.dp)
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                Text(
                    text = "Anmelden",
                    color = Color.White,
                    fontSize = 24.sp,
                    fontWeight = FontWeight.ExtraBold
                )
                Text(
                    text = "Verbinde dich mit deinem Unraid Kalenda-Server.",
                    color = KalendaColors.TextSecondary,
                    fontSize = 13.sp
                )

                OutlinedTextField(
                    value = serverUrl,
                    onValueChange = { serverUrl = it },
                    label = { Text("Server-URL") },
                    singleLine = true,
                    colors = fieldColors,
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier.fillMaxWidth()
                )

                OutlinedTextField(
                    value = username,
                    onValueChange = { username = it },
                    label = { Text("Benutzername") },
                    singleLine = true,
                    colors = fieldColors,
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier.fillMaxWidth()
                )

                OutlinedTextField(
                    value = password,
                    onValueChange = { password = it },
                    label = { Text("Passwort") },
                    singleLine = true,
                    visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                    colors = fieldColors,
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier.fillMaxWidth()
                )

                if (!errorMsg.isNullOrBlank()) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(12.dp))
                            .background(KalendaColors.Rose.copy(alpha = 0.16f))
                            .border(1.dp, KalendaColors.Rose.copy(alpha = 0.45f), RoundedCornerShape(12.dp))
                            .padding(12.dp)
                    ) {
                        Text(
                            text = errorMsg!!,
                            color = Color(0xFFFFD1DC),
                            fontSize = 13.sp,
                            lineHeight = 18.sp
                        )
                    }
                }

                Spacer(modifier = Modifier.height(4.dp))

                if (loading) {
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(vertical = 8.dp),
                        horizontalArrangement = Arrangement.Center,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        CircularProgressIndicator(
                            color = KalendaColors.Purple,
                            strokeWidth = 3.dp,
                            modifier = Modifier.size(26.dp)
                        )
                        Spacer(modifier = Modifier.width(12.dp))
                        Text("Verbinde mit Kalenda…", color = KalendaColors.PurpleLight, fontSize = 14.sp)
                    }
                } else {
                    TvActionButton(
                        label = "Mit Kalenda verbinden →",
                        primary = true,
                        modifier = Modifier.fillMaxWidth(),
                        onClick = {
                            scope.launch {
                                loading = true
                                errorMsg = null
                                val cleanUrl = KalendaApiClient.normalizeBaseUrl(serverUrl)
                                val tempClient = KalendaApiClient(cleanUrl)
                                try {
                                    val auth = tempClient.login(username.trim(), password)
                                    onAuthenticated(cleanUrl, username.trim(), auth)
                                } catch (e: Exception) {
                                    errorMsg = when {
                                        e.message?.contains("falsch", ignoreCase = true) == true -> e.message
                                        else -> "Verbindung zu $cleanUrl fehlgeschlagen: ${e.message ?: "Server nicht erreichbar"}"
                                    }
                                } finally {
                                    tempClient.close()
                                    loading = false
                                }
                            }
                        }
                    )
                }
            }
        }
    }
}
