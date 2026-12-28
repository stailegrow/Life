package com.stailegrow.lifevpn.tv

import android.view.KeyEvent
import androidx.compose.foundation.layout.*
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.*
import androidx.compose.ui.node.RootForTest
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.semantics.getAllSemanticsNodes
import androidx.compose.ui.input.key.KeyEvent as ComposeKeyEvent
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.stailegrow.lifevpn.ui.theme.LifeVpnPaletteTheme
import com.stailegrow.lifevpn.ui.theme.Palette

@Preview(name="Host TV input probe",widthDp=600,heightDp=280)
@Composable private fun HostInputProbe() {
    LifeVpnPaletteTheme(Palette.life) {
        Surface(Modifier.fillMaxSize(),color=Palette.life.background) {
            val a=remember{FocusRequester()};val b=remember{FocusRequester()};val c=remember{FocusRequester()};val focus=LocalFocusManager.current;val view=LocalView.current
            var clicked by remember{mutableStateOf("")};var result by remember{mutableStateOf("NOT_RUN")};var which by remember{mutableStateOf("NONE")}
            Column(Modifier.fillMaxSize().padding(10.dp)) {
                Row {TvAction(Modifier.onFocusChanged{if(it.isFocused)which="A"},requester=a,right=b,onClick={clicked="A"}){Text("A")};TvAction(Modifier.onFocusChanged{if(it.isFocused)which="B"},requester=b,left=a,onClick={clicked="B"}){Text("B")}}
                TvAction(Modifier.onFocusChanged{if(it.isFocused)which="C"},requester=c,onClick={clicked="C"}){Text("C")}
                Text("RESULT $result FOCUS $which CLICK $clicked")
            }
            LaunchedEffect(Unit) {
                result=runCatching{
                    val root=view as RootForTest;root.measureAndLayoutForTest();val windowFocus=view.requestFocus();val first=a.requestFocus();val right=focus.moveFocus(FocusDirection.Right);val down=focus.moveFocus(FocusDirection.Down);val up=focus.moveFocus(FocusDirection.Up)
                    val enterDown=root.sendKeyEvent(ComposeKeyEvent(KeyEvent(KeyEvent.ACTION_DOWN,KeyEvent.KEYCODE_DPAD_CENTER)));val enterUp=root.sendKeyEvent(ComposeKeyEvent(KeyEvent(KeyEvent.ACTION_UP,KeyEvent.KEYCODE_DPAD_CENTER)))
                    val nodes=root.semanticsOwner.getAllSemanticsNodes(mergingEnabled=true);val target=nodes.firstOrNull{node->node.config.getOrNull(SemanticsProperties.Text)?.any{it.text=="B"}==true&&node.config.getOrNull(SemanticsActions.OnClick)!=null};val action=target?.config?.getOrNull(SemanticsActions.OnClick)?.action?.invoke()
                    "$windowFocus/$first/$right/$down/$up/$enterDown/$enterUp SEM $action NODES ${nodes.size}"
                }.getOrElse{"ERROR "+it.javaClass.simpleName+":"+it.message}
            }
        }
    }
}
