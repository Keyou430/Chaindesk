package dev.chaindesk.android.ui

import androidx.compose.foundation.border
import androidx.compose.foundation.focusable
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.unit.dp

/**
 * Android TV D-Pad Remote Focus Ring & OK/Center Key Activator.
 */
@Composable
fun Modifier.dpadFocusable(onActivate: (() -> Unit)? = null): Modifier {
    var focused by remember { mutableStateOf(false) }
    val ringColor = if (focused) MaterialTheme.colorScheme.primary else Color.Transparent
    return this
        .onFocusChanged { focused = it.isFocused }
        .border(width = if (focused) 2.5.dp else 0.dp, color = ringColor, shape = MaterialTheme.shapes.medium)
        .onKeyEvent { event ->
            if (onActivate != null &&
                event.type == KeyEventType.KeyUp &&
                (event.key == Key.DirectionCenter || event.key == Key.Enter || event.key == Key.NumPadEnter)
            ) {
                onActivate()
                true
            } else {
                false
            }
        }
        .focusable()
}
