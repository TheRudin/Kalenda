package dev.kalenda.tv

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.scale
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

object KalendaColors {
    val Canvas = Color(0xFF06040D)
    val SurfaceDeep = Color(0xFF0F0A1E)
    val SurfaceCard = Color(0xFF17102B)
    val SurfaceGlass = Color(0xCC140E26)
    val BorderSubtle = Color(0x33A855F7)
    val BorderFocus = Color(0xFFD8B4FE)
    val PurpleLight = Color(0xFFD8B4FE)
    val Purple = Color(0xFFA855F7)
    val PurpleStrong = Color(0xFF7C3AED)
    val Indigo = Color(0xFF6366F1)
    val TextPrimary = Color(0xFFF8F7FC)
    val TextSecondary = Color(0xFFB8ADD1)
    val TextMuted = Color(0xFF7C7099)
    val Emerald = Color(0xFF34D399)
    val Rose = Color(0xFFFB7185)
    val Amber = Color(0xFFFBBF24)
}

@Composable
fun KalendaBrandHeader(
    iconSize: Dp = 44.dp,
    showWordmark: Boolean = true,
    subtitle: String? = null,
    modifier: Modifier = Modifier
) {
    Row(
        modifier = modifier,
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp)
    ) {
        Image(
            painter = painterResource(id = R.drawable.ic_kalenda_elephant),
            contentDescription = "Kalenda Logo",
            modifier = Modifier
                .size(iconSize)
                .clip(RoundedCornerShape(12.dp))
                .border(1.dp, KalendaColors.BorderSubtle, RoundedCornerShape(12.dp))
        )
        if (showWordmark) {
            Column {
                Row(verticalAlignment = Alignment.Bottom) {
                    Text(
                        text = "Kalenda",
                        fontSize = 26.sp,
                        fontWeight = FontWeight.Black,
                        letterSpacing = (-0.5).sp,
                        color = KalendaColors.TextPrimary
                    )
                    Text(
                        text = ".",
                        fontSize = 28.sp,
                        fontWeight = FontWeight.Black,
                        color = KalendaColors.Purple
                    )
                }
                if (!subtitle.isNullOrBlank()) {
                    Text(
                        text = subtitle.uppercase(),
                        fontSize = 10.sp,
                        fontWeight = FontWeight.Bold,
                        letterSpacing = 2.sp,
                        color = KalendaColors.PurpleLight.copy(alpha = 0.8f)
                    )
                }
            }
        }
    }
}

@Composable
fun TechBadge(
    text: String,
    accent: Color = KalendaColors.Purple,
    filled: Boolean = false
) {
    val bg = if (filled) accent.copy(alpha = 0.88f) else accent.copy(alpha = 0.18f)
    val border = if (filled) Color.White.copy(alpha = 0.25f) else accent.copy(alpha = 0.42f)
    val fg = if (filled) Color.White else KalendaColors.TextPrimary

    Box(
        modifier = Modifier
            .clip(RoundedCornerShape(7.dp))
            .background(bg)
            .border(1.dp, border, RoundedCornerShape(7.dp))
            .padding(horizontal = 8.dp, vertical = 3.dp)
    ) {
        Text(
            text = text,
            color = fg,
            fontSize = 11.sp,
            fontWeight = FontWeight.Bold,
            letterSpacing = 0.6.sp
        )
    }
}

@Composable
fun TvActionButton(
    label: String,
    modifier: Modifier = Modifier,
    primary: Boolean = true,
    enabled: Boolean = true,
    onClick: () -> Unit
) {
    var focused by remember { mutableStateOf(false) }
    val scale by animateFloatAsState(if (focused) 1.05f else 1f, label = "btnScale")
    val borderColor by animateColorAsState(
        targetValue = when {
            focused -> Color.White
            primary -> KalendaColors.PurpleLight.copy(alpha = 0.5f)
            else -> KalendaColors.BorderSubtle
        },
        label = "btnBorder"
    )

    val bgBrush = if (primary) {
        Brush.horizontalGradient(
            if (focused) listOf(Color(0xFFC084FC), Color(0xFF9333EA), Color(0xFF6366F1))
            else listOf(Color(0xFFA855F7), Color(0xFF7C3AED), Color(0xFF6366F1))
        )
    } else {
        Brush.horizontalGradient(
            if (focused) listOf(Color(0xFF2D1E4F), Color(0xFF241740))
            else listOf(Color(0xFF1A1230), Color(0xFF140E26))
        )
    }

    Box(
        modifier = modifier
            .scale(scale)
            .clip(RoundedCornerShape(14.dp))
            .background(bgBrush)
            .border(BorderStroke(if (focused) 2.dp else 1.dp, borderColor), RoundedCornerShape(14.dp))
            .onFocusChanged { focused = it.isFocused }
            .focusable(enabled)
            .clickable(enabled = enabled, onClick = onClick)
            .padding(horizontal = 24.dp, vertical = 13.dp),
        contentAlignment = Alignment.Center
    ) {
        Text(
            text = label,
            color = if (enabled) Color.White else KalendaColors.TextMuted,
            fontSize = 15.sp,
            fontWeight = FontWeight.Bold
        )
    }
}

@Composable
fun TvNavPill(
    icon: String,
    label: String,
    selected: Boolean,
    onClick: () -> Unit
) {
    var focused by remember { mutableStateOf(false) }
    val bg by animateColorAsState(
        targetValue = when {
            focused -> KalendaColors.PurpleStrong
            selected -> KalendaColors.Purple.copy(alpha = 0.24f)
            else -> Color.Transparent
        },
        label = "navBg"
    )
    val border by animateColorAsState(
        targetValue = when {
            focused -> Color.White
            selected -> KalendaColors.PurpleLight.copy(alpha = 0.45f)
            else -> Color.Transparent
        },
        label = "navBorder"
    )

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(bg)
            .border(if (focused) 2.dp else 1.dp, border, RoundedCornerShape(14.dp))
            .onFocusChanged { focused = it.isFocused }
            .focusable()
            .clickable(onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp)
    ) {
        Box(
            modifier = Modifier
                .size(28.dp)
                .clip(CircleShape)
                .background(if (focused || selected) Color.White.copy(alpha = 0.16f) else Color.White.copy(alpha = 0.06f)),
            contentAlignment = Alignment.Center
        ) {
            Text(text = icon, fontSize = 13.sp, color = Color.White)
        }
        Text(
            text = label,
            color = if (focused || selected) Color.White else KalendaColors.TextSecondary,
            fontSize = 14.sp,
            fontWeight = if (focused || selected) FontWeight.Bold else FontWeight.Medium
        )
    }
}

fun formatDuration(ms: Long): String {
    if (ms <= 0L) return ""
    val totalMin = ms / 60_000L
    val h = totalMin / 60
    val m = totalMin % 60
    return if (h > 0) "${h}h ${m}m" else "${m}m"
}

fun resolutionLabel(height: Int): String = when {
    height >= 2000 -> "4K UHD"
    height >= 1000 -> "1080p"
    height >= 700 -> "720p"
    height > 0 -> "${height}p"
    else -> ""
}
