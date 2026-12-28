package com.stailegrow.lifevpn.tv

import androidx.compose.foundation.border
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.composed
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import com.stailegrow.lifevpn.ui.theme.LocalPalette

/** Focus halo for inherited routing/statistics/log controls present on TV. */
internal fun Modifier.tvFocusChrome():Modifier=composed {
    var focused by remember{mutableStateOf(false)};val p=LocalPalette.current
    this.heightIn(min=48.dp).onFocusChanged{focused=it.isFocused}
        .border(if(focused)2.5.dp else 0.dp,if(!focused)Color.Transparent else if(p.isDark)Color(0xFFFFF1DF)else p.textPrimary,RoundedCornerShape(12.dp))
}
