package com.stailegrow.lifevpn.tv

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.interaction.*
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.node.RootForTest
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.*
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.stailegrow.lifevpn.core.*
import com.stailegrow.lifevpn.model.*
import com.stailegrow.lifevpn.ui.RoutingCard
import com.stailegrow.lifevpn.ui.components.RoutingLogCard
import com.stailegrow.lifevpn.ui.components.SpeedCard
import com.stailegrow.lifevpn.ui.theme.LifeVpnPaletteTheme
import com.stailegrow.lifevpn.ui.theme.Palette
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow

/** Genuine Compose host semantics action runner. The preview has no Android
 * window focus, so this is not physical D-pad/IME instrumentation. */
private class HostDriver(private val root:RootForTest) {
    private fun node(tag:String):SemanticsNode?=root.semanticsOwner.getAllSemanticsNodes(mergingEnabled=true).firstOrNull{it.config.getOrNull(SemanticsProperties.TestTag)==tag}
    fun click(tag:String):Boolean=node(tag)?.config?.let{it.getOrNull(SemanticsProperties.Disabled)==null&&it.getOrNull(SemanticsActions.OnClick)?.action?.invoke()==true}?:false
    fun disabled(tag:String):Boolean=node(tag)?.config?.getOrNull(SemanticsProperties.Disabled)!=null
    fun text(tag:String,value:String):Boolean=node(tag)?.config?.getOrNull(SemanticsActions.SetText)?.action?.invoke(AnnotatedString(value))==true
    fun tags():String=root.semanticsOwner.getAllSemanticsNodes(mergingEnabled=true).mapNotNull{it.config.getOrNull(SemanticsProperties.TestTag)}.joinToString(",")
}
@Composable private fun Harness(steps:List<Pair<String,String>>,check:(HostDriver,MutableList<String>)->Unit={_,_->},content:@Composable (MutableList<String>)->Unit){
    LifeVpnPaletteTheme(Palette.holiday){Surface(Modifier.fillMaxSize(),color=Palette.holiday.background){Box(Modifier.fillMaxSize()){
        val observed=remember{mutableListOf<String>()};val root=LocalView.current as RootForTest;var result by remember{mutableStateOf("QA NOT_RUN")}
        content(observed)
        Text(result,color=Color.White,modifier=Modifier.align(Alignment.BottomCenter))
        LaunchedEffect(Unit){result=runCatching{root.measureAndLayoutForTest();val driver=HostDriver(root);val errors=mutableListOf<String>();for((tag,value) in steps){val before=observed.size;val action=driver.click(tag);if(!action||observed.drop(before)!=listOf(value))errors.add("$tag=$action:${observed.drop(before)}")};check(driver,observed);if(errors.isEmpty())"QA PASS ${steps.size} actions: ${observed.joinToString(";")}"else "QA FAIL ${errors.joinToString(";")} TAGS ${driver.tags()}"}.getOrElse{"QA ERROR "+it.message}}
    }}}
}
private fun nodes(count:Int,subscription:String?="sub")=List(count){i->ProxyConfig(id="sample-$i",name="🇩🇪 Example $i",address="example-$i.invalid",security=Security.REALITY,subscriptionID=subscription)}
private fun navSteps()=TvPage.entries.map{"nav-${it.name}" to "nav:${it.name}"}+listOf("sidebar-add" to "add:SIDEBAR")
@Composable private fun ShellActions(log:MutableList<String>,s:TvSnapshot,page:TvPage,list:androidx.compose.foundation.lazy.LazyListState?=null){
    TvShell(s,page,{log.add("nav:${it.name}")},{log.add("toggle:${it.id}")},{log.add("select:$it")},{log.add("ping")},{log.add("add:$it")},testListState=list,onRefresh={log.add("refresh:${it.id}")},onRemove={log.add("remove:${it.id}")},onDeleteNode={log.add("delete:${it.id}")},previewFocus=true)
}
@Preview(name="actual semantic home connect",widthDp=960,heightDp=540)
@Composable private fun QaHomeConnect(){val n=nodes(2);Harness(navSteps()+listOf("hero-connect" to "toggle:sample-0","refresh-sub" to "refresh:sub","ping" to "ping","node-sample-0" to "select:sample-0","node-sample-1" to "select:sample-1")){log->ShellActions(log,TvSnapshot(servers=n,subscriptions=listOf(Subscription(id="sub",name="Fixture",url="https://example.invalid/sub")),selectedId=n[0].id),TvPage.HOME)}}
@Preview(name="actual semantic disconnect active",widthDp=960,heightDp=540)
@Composable private fun QaDisconnect(){val n=nodes(2);Harness(listOf("hero-connect" to "toggle:sample-0","node-sample-1" to "select:sample-1")){log->ShellActions(log,TvSnapshot(state=ConnectionState.Connected,servers=n,selectedId=n[1].id,active=n[0]),TvPage.HOME)}}
@Preview(name="actual semantic empty add",widthDp=960,heightDp=540)
@Composable private fun QaEmpty(){Harness(listOf("hero-connect" to "add:HERO","empty-add" to "add:EMPTY","sidebar-add" to "add:SIDEBAR")){log->ShellActions(log,TvSnapshot(),TvPage.HOME)}}
@Preview(name="actual semantic servers and end row",widthDp=960,heightDp=540)
@Composable private fun QaLongList(){val n=nodes(40,null);val list=rememberLazyListState(initialFirstVisibleItemIndex=20);Harness(listOf("node-sample-38" to "select:sample-38","node-sample-39" to "select:sample-39")){log->ShellActions(log,TvSnapshot(servers=n,selectedId=n.first().id),TvPage.HOME,list)}}
@Preview(name="actual semantic Servers",widthDp=960,heightDp=540)
@Composable private fun QaServers(){val n=nodes(2,null);Harness(listOf("server-add" to "add:SERVER","refresh-sub" to "refresh:sub","ping" to "ping","node-sample-0" to "select:sample-0"),check={d,_->require(d.click("remove-sub-sub"));require(d.click("remove-node-sample-0"))}){log->ShellActions(log,TvSnapshot(servers=n,subscriptions=listOf(Subscription(id="sub",name="Fixture",url="https://example.invalid/sub")),selectedId=n.first().id),TvPage.SERVERS)}}
@Preview(name="actual theme and settings actions",widthDp=960,heightDp=540)
@Composable private fun QaSettings(){Harness(Palette.all.map{"theme-${it.id}" to "theme:${it.id}"}+listOf("language-RU" to "lang:RU","language-EN" to "lang:EN","bypass" to "bypass:true","live" to "live:true","ping-launch" to "ping:true")){log->TvSettingsSurface("holiday",Lang.RU,false,false,false,{log.add("theme:$it")},{log.add("lang:${it.name}")},{log.add("bypass:$it")},{log.add("live:$it")},{log.add("ping:$it")})}}
@Preview(name="actual import text and cancel",widthDp=680,heightDp=400)
@Composable private fun QaImportEmpty(){Harness(listOf("import-paste" to "paste","import-cancel" to "cancel"),check={d,log->require(d.disabled("import-confirm"));require(d.text("import-input","vless://synthetic"));require(log.last()=="text:vless://synthetic")}){log->TvImportForm("",{log.add("text:$it")},false,null,onPaste={log.add("paste")},onSubmit={log.add("submit")},onCancel={log.add("cancel")})}}
@Preview(name="actual import valid confirm",widthDp=680,heightDp=400)
@Composable private fun QaImportValid(){Harness(listOf("import-confirm" to "submit","import-cancel" to "cancel")){log->TvImportForm("https://example.invalid/sub",{log.add("text:$it")},false,null,onPaste={log.add("paste")},onSubmit={log.add("submit")},onCancel={log.add("cancel")})}}
@Preview(name="actual import loading cancel",widthDp=680,heightDp=400)
@Composable private fun QaImportBusy(){Harness(listOf("import-cancel" to "cancel"),check={d,_->require(d.disabled("import-confirm"));require(d.disabled("import-paste"))}){log->TvImportForm("https://example.invalid/sub",{},true,null,onPaste={log.add("paste")},onSubmit={log.add("submit")},onCancel={log.add("cancel")})}}
@Preview(name="actual confirmation actions",widthDp=600,heightDp=220)
@Composable private fun QaConfirm(){Harness(listOf("dialog-cancel" to "cancel","dialog-confirm" to "confirm")){log->TvConfirmContent("Удалить сервер?","Synthetic example",{log.add("confirm")},{log.add("cancel")})}}
@Preview(name="actual routing callbacks",widthDp=960,heightDp=900)
@Composable private fun QaRouting(){val preset=RoutingPreset.bypassRU.id;Harness(RoutingPreset.all.map{"route-${it.id}" to "preset:${it.id}"}+listOf("route-isolate" to "isolate:false","route-domains" to "domains","route-apps" to "apps","route-geo" to "geo","route-check" to "check")){log->RoutingCard(testAction={log.add(it)},testConnected=true,testPreset=preset)}}
@Preview(name="actual statistics speed callback",widthDp=960,heightDp=280)
@Composable private fun QaSpeed(){Harness(listOf("stats-speed" to "speed")){log->SpeedCard(testMeasure={log.add("speed")})}}
@Preview(name="actual log filters export",widthDp=960,heightDp=540)
@Composable private fun QaLogs(){val entries=RoutingLog.Route.entries.mapIndexed{i,r->RoutingLog.Entry(i.toLong(),"12:00","tcp","example.invalid","443",r,false)};Harness(listOf("log-export" to "export","log-filter-ALL" to "filter:ALL","log-filter-PROXY" to "filter:PROXY","log-filter-DIRECT" to "filter:DIRECT","log-filter-BLOCK" to "filter:BLOCK")){log->RoutingLogCard(testEntries=entries,testExport={log.add("export")},testFilter={log.add("filter:${it?.name?:"ALL"}")})}}
private class TvPressSource(held:Boolean,cancelled:Boolean=false):MutableInteractionSource{
    private val flow=MutableSharedFlow<Interaction>(replay=2,extraBufferCapacity=2);override val interactions:Flow<Interaction> = flow
    init{val down=PressInteraction.Press(Offset(20f,20f));flow.tryEmit(down);if(!held)flow.tryEmit(if(cancelled)PressInteraction.Cancel(down)else PressInteraction.Release(down))}
    override suspend fun emit(interaction:Interaction){flow.emit(interaction)};override fun tryEmit(interaction:Interaction)=flow.tryEmit(interaction)
}
@Composable private fun PressFixture(held:Boolean,cancelled:Boolean=false){LifeVpnPaletteTheme(Palette.holiday){Surface(Modifier.fillMaxSize(),color=Palette.holiday.background){Box(Modifier.fillMaxSize(),contentAlignment=Alignment.Center){TvAction(Modifier.width(220.dp),previewFocus=true,testInteraction=remember{TvPressSource(held,cancelled)},onClick={}){Text("OK  Подключить",color=Palette.holiday.textPrimary)}}}}}
@Preview(name="TV focused rest",widthDp=360,heightDp=160) @Composable private fun QaPressRest()=PressFixture(false)
@Preview(name="TV focused held",widthDp=360,heightDp=160) @Composable private fun QaPressHeld()=PressFixture(true)
@Preview(name="TV focused release",widthDp=360,heightDp=160) @Composable private fun QaPressRelease()=PressFixture(false)
@Preview(name="TV focused cancel",widthDp=360,heightDp=160) @Composable private fun QaPressCancel()=PressFixture(false,true)

@Preview(name="actual TV pairing QR (expired demonstration)",widthDp=960,heightDp=540)
@Composable private fun QaPairQr(){val offer=remember{com.stailegrow.lifevpn.pairing.PairingProtocol.create("192.168.10.2",45678,100000)};Harness(listOf("pair-retry" to "retry","pair-manual" to "manual","pair-cancel" to "cancel")){log->Box(Modifier.fillMaxSize(),contentAlignment=Alignment.Center){Column(Modifier.width(640.dp)){TvPairingContent(PairUi.Waiting(offer,120),{log.add("retry")},{log.add("manual")},{log.add("cancel")},{log.add("confirm")},preview=true)}}}}
@Preview(name="actual TV pairing confirmation",widthDp=960,heightDp=540)
@Composable private fun QaPairConfirm(){val fake=listOf(com.stailegrow.lifevpn.pairing.PairingSubscription("Life VPN","https://example.invalid/sub?token=test-only"));Harness(listOf("pair-confirm" to "confirm:1","pair-cancel" to "cancel")){log->Box(Modifier.fillMaxSize(),contentAlignment=Alignment.Center){Column(Modifier.width(640.dp)){TvPairingContent(PairUi.Confirm(fake),{log.add("retry")},{log.add("manual")},{log.add("cancel")},{log.add("confirm:${it.size}")},preview=true)}}}}

private fun demoUpdate()=UpdateChecker.UpdateInfo("3.3.2-tv.4","android-tv-v3.3.2-tv.4","","https://github.com/stailegrow/Life/releases/download/android-tv-v3.3.2-tv.4/LifeVPN-TV-3.3.2-tv.4.apk",123,"a".repeat(64),"stailegrow/Life")
@Preview(name="actual TV update 404 no published channel",widthDp=960,heightDp=270)
@Composable private fun QaUpdateAbsent(){Harness(listOf("update-check" to "check")){log->TvUpdateSurface(UpdateChecker.State.UpToDate,{log.add("check")},{log.add("download")},{log.add("install")})}}
@Preview(name="actual TV available update",widthDp=960,heightDp=270)
@Composable private fun QaUpdateAvailable(){Harness(listOf("update-download" to "download:3.3.2-tv.4")){log->TvUpdateSurface(UpdateChecker.State.Available(demoUpdate()),{log.add("check")},{log.add("download:${it.version}")},{log.add("install")})}}
@Preview(name="actual TV explicit install",widthDp=960,heightDp=270)
@Composable private fun QaUpdateInstall(){Harness(listOf("update-install" to "install:synthetic.apk")){log->TvUpdateSurface(UpdateChecker.State.ReadyToInstall(demoUpdate(),java.io.File("synthetic.apk")),{log.add("check")},{log.add("download")},{log.add("install:${it.name}")})}}
@Preview(name="actual TV update retry",widthDp=960,heightDp=270)
@Composable private fun QaUpdateRetry(){Harness(listOf("update-retry" to "check")){log->TvUpdateSurface(UpdateChecker.State.Failed(null,"Synthetic error",false),{log.add("check")},{log.add("download")},{log.add("install")})}}
