package com.stailegrow.lifevpn.tv

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.*
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.*
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.stailegrow.lifevpn.BuildConfig
import com.stailegrow.lifevpn.core.*
import com.stailegrow.lifevpn.model.ProxyConfig
import com.stailegrow.lifevpn.model.Subscription
import com.stailegrow.lifevpn.ui.RoutingCard
import com.stailegrow.lifevpn.ui.StatsScreen
import com.stailegrow.lifevpn.ui.LogsScreen
import com.stailegrow.lifevpn.ui.components.*
import com.stailegrow.lifevpn.ui.theme.LocalPalette
import com.stailegrow.lifevpn.ui.theme.LocalOpaqueGlass
import com.stailegrow.lifevpn.ui.theme.Palette
import kotlinx.coroutines.launch

internal data class TvSnapshot(val state:ConnectionState=ConnectionState.Disconnected,val servers:List<ProxyConfig> = emptyList(),val subscriptions:List<Subscription> = emptyList(),val selectedId:String?=null,val active:ProxyConfig?=null,val pings:Map<String,Int?> = emptyMap(),val connectedSince:Long?=null,val externalIP:String?=null,val busy:Boolean=false,val refreshing:Set<String> = emptySet(),val storageError:Boolean=false,val notice:String?=null) {
    val selected get()=servers.firstOrNull{it.id==selectedId}
    val connectNode get()=if(state.isConnected||state.isBusy) active?:selected else selected
}
private fun TvPage.label()=when(this){TvPage.HOME->L.t("Главная","Home");TvPage.SERVERS->L.t("Серверы","Servers");TvPage.ROUTING->L.t("Маршрутизация","Routing");TvPage.STATS->L.t("Статистика","Statistics");TvPage.LOGS->L.t("Журнал","Logs");TvPage.SETTINGS->L.t("Настройки","Settings")}
private fun statusLabel(state:ConnectionState)=when(state){ConnectionState.Connected->L.t("Подключено","Connected");ConnectionState.Connecting->L.t("Подключение…","Connecting…");ConnectionState.Disconnected->L.t("Отключено","Disconnected");is ConnectionState.Failed->L.t("Ошибка подключения","Connection error")}

@Composable fun TvRoot(onToggle:(ProxyConfig)->Unit) {
    val state by ConnectionManager.state.collectAsState();val active by ConnectionManager.activeServer.collectAsState()
    val connectedSince by ConnectionManager.connectedSince.collectAsState();val externalIP by ConnectionManager.externalIP.collectAsState();val notice by ConnectionManager.routingNotice.collectAsState()
    val nodes by ServerStore.servers.collectAsState();val subs by ServerStore.subscriptions.collectAsState();val selected by ServerStore.selectedID.collectAsState();val pings by ServerStore.pings.collectAsState()
    val busy by ServerStore.isPinging.collectAsState();val refreshing by ServerStore.refreshingIDs.collectAsState();val error by ServerStore.storageError.collectAsState()
    val language by SettingsStore.language.collectAsState();val live by SettingsStore.liveBackground.collectAsState();val update by UpdateChecker.state.collectAsState()
    var page by remember{mutableStateOf(TvPage.HOME)};var add by remember{mutableStateOf(false)};var manualAdd by remember{mutableStateOf(false)};var addOrigin by remember{mutableStateOf(TvAddOrigin.SIDEBAR)};var returnToken by remember{mutableIntStateOf(0)};val scope=rememberCoroutineScope()
    LaunchedEffect(Unit){ServerStore.prepareOnLaunch(measureLatency=SettingsStore.pingOnLaunch.value)}
    BackHandler(enabled=!add&&page!=TvPage.HOME){page=TvLayout.back(page)?:TvPage.HOME}
    key(language){TvShell(TvSnapshot(state,nodes,subs,selected,active,pings,connectedSince,externalIP,busy,refreshing,error,notice),page,{page=it},onToggle,{ServerStore.select(it)}, {scope.launch{ServerStore.pingAll()}},{origin->addOrigin=origin;manualAdd=false;add=true},live=live,updateAvailable=update is UpdateChecker.State.Available||update is UpdateChecker.State.ReadyToInstall,restoreOrigin=addOrigin,restoreToken=returnToken,onRefresh={scope.launch{ServerStore.refresh(it)}},onRemove={scope.launch{ServerStore.removeSubscription(it.id)}},onDeleteNode={scope.launch{ServerStore.remove(setOf(it.id))}}){current->when(current){TvPage.ROUTING->Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(4.dp)){RoutingCard()};TvPage.STATS->StatsScreen(Modifier.fillMaxSize());TvPage.LOGS->LogsScreen(Modifier.fillMaxSize());TvPage.SETTINGS->TvSettings();else->Unit}}
      if(add){val dismiss:()->Unit={add=false;returnToken+=1};if(manualAdd)TvAddDialog(dismiss)else TvPairingDialog(onDismiss=dismiss,onManual={manualAdd=true})}
    }
}

/** A named, real clickable target with independent high contrast remote focus. */
@Composable internal fun TvAction(modifier:Modifier=Modifier,selected:Boolean=false,enabled:Boolean=true,requester:FocusRequester?=null,left:FocusRequester?=null,right:FocusRequester?=null,up:FocusRequester?=null,down:FocusRequester?=null,previewFocus:Boolean=false,tag:String?=null,role:Role=Role.Button,checked:Boolean?=null,testInteraction:MutableInteractionSource?=null,onClick:()->Unit,content:@Composable RowScope.()->Unit){
    val p=LocalPalette.current;var focused by remember{mutableStateOf(false)};var heldKey by remember{mutableStateOf<Int?>(null)};val shape=RoundedCornerShape(13.dp);val active=focused||previewFocus
    val interaction=testInteraction?:remember{MutableInteractionSource()};val pressed by interaction.collectIsPressedAsState()
    val base=when{active->p.accent.copy(alpha=if(p.isDark).26f else .14f);selected->p.accent.copy(alpha=.14f);else->p.glassFill(LocalOpaqueGlass.current)}
    val fill=if(heldKey!=null||pressed)p.textPrimary.copy(alpha=.09f).compositeOver(base)else base
    LaunchedEffect(enabled){if(!enabled)heldKey=null}
    Box(contentAlignment=Alignment.CenterStart,propagateMinConstraints=true,modifier=modifier.heightIn(min=48.dp).widthIn(min=48.dp)
        .then(if(tag!=null)Modifier.testTag(tag) else Modifier).then(if(requester!=null)Modifier.focusRequester(requester) else Modifier)
        .focusProperties{if(left!=null)this.left=left;if(right!=null)this.right=right;if(up!=null)this.up=up;if(down!=null)this.down=down}
        .onFocusChanged{focused=it.isFocused;if(!it.isFocused)heldKey=null}
        .onPreviewKeyEvent{event->val native=event.nativeKeyEvent;if(native.action!=android.view.KeyEvent.ACTION_DOWN&&native.action!=android.view.KeyEvent.ACTION_UP)false else {val r=TvRemoteKeys.reduce(heldKey,native.keyCode,native.action==android.view.KeyEvent.ACTION_DOWN,native.repeatCount,native.isCanceled,enabled);heldKey=r.heldKey;if(r.activate)onClick();r.consumed}}
        .clip(shape).background(fill)
        .border(if(active)2.5.dp else if(selected)1.5.dp else 1.dp,when{active->if(p.isDark)Color(0xFFFFF1DF)else p.textPrimary;selected->p.accent;else->p.glassEdge},shape)
        .semantics{if(role==Role.Tab||role==Role.RadioButton)this.selected=selected;if(checked!=null)toggleableState=if(checked)ToggleableState.On else ToggleableState.Off}
        .clickable(interactionSource=interaction,indication=null,enabled=enabled,role=role,onClick=onClick)) {
        Row(verticalAlignment=Alignment.CenterVertically,horizontalArrangement=Arrangement.spacedBy(9.dp),modifier=Modifier.padding(horizontal=10.dp,vertical=7.dp),content=content)
    }
}
@Composable internal fun TvShell(s:TvSnapshot,page:TvPage,onPage:(TvPage)->Unit,onToggle:(ProxyConfig)->Unit,onSelect:(String)->Unit,onPing:()->Unit,onAdd:(TvAddOrigin)->Unit,live:Boolean=false,updateAvailable:Boolean=false,restoreOrigin:TvAddOrigin=TvAddOrigin.SIDEBAR,restoreToken:Int=0,testListState:LazyListState?=null,onRefresh:(Subscription)->Unit={},onRemove:(Subscription)->Unit={},onDeleteNode:(ProxyConfig)->Unit={},previewFocus:Boolean=false,otherContent:@Composable (TvPage)->Unit={}) {
    val p=LocalPalette.current
    BoxWithConstraints(Modifier.fillMaxSize()){
        val m=TvLayout.measure(maxWidth.value,maxHeight.value);val current=LocalDensity.current;val density=Density(current.density*m.scale,current.fontScale)
        AppBackground(animated=live,modifier=Modifier.fillMaxSize(),previewPhaseSeconds=if(LocalInspectionMode.current)8.0 else null)
        CompositionLocalProvider(LocalDensity provides density){
            val nav=remember{TvPage.entries.associateWith{FocusRequester()}};val first=remember(page){FocusRequester()};val addFocus=remember{FocusRequester()};val emptyFocus=remember{FocusRequester()};val preview=LocalInspectionMode.current
            LaunchedEffect(page){if(!preview)runCatching{nav.getValue(page).requestFocus()}}
            LaunchedEffect(restoreToken){if(!preview&&restoreToken>0){withFrameNanos{};val target=when(restoreOrigin){TvAddOrigin.SIDEBAR->addFocus;TvAddOrigin.HERO,TvAddOrigin.SERVER->first;TvAddOrigin.EMPTY->if(s.servers.isEmpty())emptyFocus else first};val ok=runCatching{target.requestFocus()}.getOrDefault(false);if(!ok)runCatching{nav.getValue(page).requestFocus()}}}
            Row(Modifier.fillMaxSize().padding(horizontal=m.safeX.dp,vertical=m.safeY.dp),horizontalArrangement=Arrangement.spacedBy(12.dp)){
                HudCard(modifier=Modifier.width(m.sidebar.dp).fillMaxHeight(),innerPadding=PaddingValues(10.dp)){
                    Column(Modifier.fillMaxHeight().verticalScroll(rememberScrollState()).focusGroup(),verticalArrangement=Arrangement.spacedBy(5.dp)){
                        Row(verticalAlignment=Alignment.CenterVertically,modifier=Modifier.padding(3.dp)){AppMark(p,Modifier.size(26.dp));Spacer(Modifier.width(6.dp));Column{Text("Life VPN",fontSize=19.sp,fontWeight=FontWeight.Black,color=p.textPrimary);Text("TV",fontSize=11.sp,fontWeight=FontWeight.Bold,color=p.accent)}}
                        Text(L.t("МЕНЮ","MENU"),fontSize=11.sp,color=p.textSecondary,modifier=Modifier.padding(start=5.dp))
                        TvPage.entries.forEachIndexed{index,entry->TvAction(Modifier.fillMaxWidth(),selected=entry==page,role=Role.Tab,tag="nav-${entry.name}",requester=nav.getValue(entry),up=TvRemoteKeys.neighbor(index,-1)?.let{nav[TvPage.entries[it]]},down=TvRemoteKeys.neighbor(index,1)?.let{if(it==TvPage.entries.size)addFocus else nav[TvPage.entries[it]]},right=if(entry==page&&(page==TvPage.HOME||page==TvPage.SERVERS))first else null,previewFocus=previewFocus&&entry==page,onClick={onPage(entry)}){
                            val color=if(entry==page)p.accent else p.textSecondary
                            when(entry){TvPage.HOME->HomeIcon(color,Modifier.size(20.dp));TvPage.SERVERS,TvPage.ROUTING->ServersIcon(color,Modifier.size(20.dp));TvPage.STATS->StatsIcon(color,Modifier.size(20.dp));TvPage.LOGS->LogsIcon(color,Modifier.size(20.dp));TvPage.SETTINGS->SettingsIcon(color,Modifier.size(20.dp))}
                            Text(if(m.sidebar<170f && entry==TvPage.ROUTING)L.t("Маршруты","Routing")else entry.label(),fontSize=if(m.sidebar<170f)13.sp else if(entry==TvPage.ROUTING)12.sp else 15.sp,fontWeight=if(entry==page)FontWeight.Bold else FontWeight.Medium,color=p.textPrimary,maxLines=1,overflow=TextOverflow.Ellipsis)
                        }}
                        TvAction(Modifier.fillMaxWidth(),tag="sidebar-add",requester=addFocus,up=nav[TvPage.SETTINGS],onClick={onAdd(TvAddOrigin.SIDEBAR)}){Text("+",fontSize=24.sp,color=p.accent);Text(L.t("Добавить","Add"),fontSize=15.sp,color=p.textPrimary,fontWeight=FontWeight.Bold)}
                    }
                }
                Column(Modifier.weight(1f).fillMaxHeight(),verticalArrangement=Arrangement.spacedBy(8.dp)){
                    Row(Modifier.fillMaxWidth(),verticalAlignment=Alignment.CenterVertically){Text(page.label(),fontSize=24.sp,fontWeight=FontWeight.Bold,color=p.textPrimary,modifier=Modifier.weight(1f));if(updateAvailable&&page!=TvPage.SETTINGS){TvAction(tag="update-banner",onClick={onPage(TvPage.SETTINGS)}){Text(L.t("Обновление","Update"),fontSize=13.sp,color=p.accent)};Spacer(Modifier.width(8.dp))};Text("●  "+statusLabel(s.state),fontSize=14.sp,fontWeight=FontWeight.SemiBold,color=if(s.state.isConnected)p.goodText else p.textSecondary,maxLines=1)}
                    if(s.storageError)NoticeBanner(L.t("Хранилище недоступно. Данные не перезаписаны.","Secure storage unavailable. Existing data was not overwritten."),NoticeTone.ERROR)
                    if(page==TvPage.HOME||page==TvPage.SERVERS)TvHome(s,page,m,first,emptyFocus,nav.getValue(page),onToggle,onSelect,onPing,onAdd,onRefresh,onRemove,onDeleteNode,Modifier.weight(1f),testListState) else Box(Modifier.weight(1f).fillMaxWidth()){otherContent(page)}
                    Text(L.t("↑ ↓ ← →  Навигация    •    OK  Выбрать    •    Назад  Вернуться","↑ ↓ ← → Navigate    •    OK Select    •    Back Return"),fontSize=11.sp,color=p.textSecondary,maxLines=1)
                }
            }
        }
    }
}
@Composable private fun TvHome(s:TvSnapshot,page:TvPage,m:TvMetrics,first:FocusRequester,emptyFocus:FocusRequester,nav:FocusRequester,onToggle:(ProxyConfig)->Unit,onSelect:(String)->Unit,onPing:()->Unit,onAdd:(TvAddOrigin)->Unit,onRefresh:(Subscription)->Unit,onRemove:(Subscription)->Unit,onDeleteNode:(ProxyConfig)->Unit,modifier:Modifier,testListState:LazyListState?){
    val p=LocalPalette.current
    LazyColumn(modifier.fillMaxWidth().testTag("tv-node-list"),state=testListState?:rememberLazyListState(),verticalArrangement=Arrangement.spacedBy(9.dp),contentPadding=PaddingValues(4.dp)){
        if(page==TvPage.HOME)item{TvHero(s,onToggle,{onAdd(TvAddOrigin.HERO)},first,nav)}
        if(page==TvPage.SERVERS)item{TvAction(Modifier.fillMaxWidth(),requester=first,left=nav,tag="server-add",onClick={onAdd(TvAddOrigin.SERVER)}){Text("+",fontSize=22.sp,color=p.accent);Text(L.t("Добавить узел или подписку","Add node or subscription"),fontSize=16.sp,color=p.textPrimary)}}
        if(s.notice!=null)item{NoticeBanner(s.notice,NoticeTone.ERROR)}
        if(s.servers.isEmpty()&&s.subscriptions.isEmpty())item{HudCard{Text(L.t("Нет серверов. Добавьте ссылку или подписку через пульт.","No servers. Add a link or subscription using the remote."),fontSize=16.sp,color=p.textSecondary);Spacer(Modifier.height(8.dp));TvAction(requester=emptyFocus,tag="empty-add",onClick={onAdd(TvAddOrigin.EMPTY)}){Text(L.t("Добавить","Add"),fontSize=16.sp,color=p.textPrimary)}}}
        s.subscriptions.forEach{sub->item(key="sub-${sub.id}"){TvSubscription(sub,s.servers.count{it.subscriptionID==sub.id},sub.id in s.refreshing,page==TvPage.SERVERS,{onRefresh(sub)},{onRemove(sub)})}}
        if(s.servers.isNotEmpty())item{Row(Modifier.fillMaxWidth(),verticalAlignment=Alignment.CenterVertically){Text(L.t("СЕРВЕРЫ · ${s.servers.size}","SERVERS · ${s.servers.size}"),fontSize=13.sp,fontWeight=FontWeight.Bold,color=p.textSecondary,modifier=Modifier.weight(1f));TvAction(tag="ping",onClick=onPing,enabled=!s.busy){Text(if(s.busy)L.t("Замер…","Measuring…")else L.t("Замерить пинг","Measure ping"),fontSize=13.sp,color=p.textPrimary)}}}
        items(s.servers.chunked(m.nodeColumns),key={it.first().id}){row->Row(Modifier.fillMaxWidth(),horizontalArrangement=Arrangement.spacedBy(9.dp)){row.forEach{node->TvNode(node,s,Modifier.weight(1f),{onSelect(node.id)},if(page==TvPage.SERVERS&&node.subscriptionID==null){{onDeleteNode(node)}}else null)};repeat(m.nodeColumns-row.size){Spacer(Modifier.weight(1f))}}}
    }
}
@Composable private fun TvHero(s:TvSnapshot,onToggle:(ProxyConfig)->Unit,onAdd:()->Unit,first:FocusRequester,nav:FocusRequester){
    val p=LocalPalette.current;val node=s.connectNode
    HudCard(innerPadding=PaddingValues(12.dp)){Row(Modifier.fillMaxWidth(),verticalAlignment=Alignment.CenterVertically,horizontalArrangement=Arrangement.spacedBy(12.dp)){
        BlobConnectButton(s.state.isConnected,s.state.isBusy,s.state is ConnectionState.Failed,p,93.dp,false)
        Column(Modifier.weight(1f),verticalArrangement=Arrangement.spacedBy(4.dp)){
            Text(statusLabel(s.state),fontSize=22.sp,fontWeight=FontWeight.Bold,color=if(s.state is ConnectionState.Failed)p.badText else p.textPrimary,maxLines=2)
            Text(node?.let{extractTitle(it.displayName)+" · "+it.kind.rawValue.uppercase()}?:L.t("Выберите сервер","Choose a server"),fontSize=14.sp,color=p.textSecondary,maxLines=2,overflow=TextOverflow.Ellipsis)
            Row(verticalAlignment=Alignment.CenterVertically,horizontalArrangement=Arrangement.spacedBy(10.dp)){if(s.state.isConnected)UptimeText(s.connectedSince,p.textPrimary);node?.let{PingBadge(s.pings.containsKey(it.id),s.pings[it.id])}}
            if(s.state is ConnectionState.Failed)Text(s.state.message,fontSize=12.sp,color=p.badText,maxLines=2,overflow=TextOverflow.Ellipsis)
            if(s.externalIP!=null&&s.state.isConnected)Text("IP · ${s.externalIP}",fontSize=12.sp,color=p.textSecondary,maxLines=1)
        }
        TvAction(tag="hero-connect",requester=first,left=nav,onClick={if(node!=null)onToggle(node)else onAdd()}){Text(if(node==null)L.t("Добавить","Add")else if(s.state.isConnected||s.state.isBusy)L.t("Отключить","Disconnect")else L.t("Подключить","Connect"),fontWeight=FontWeight.Bold,fontSize=14.sp,color=p.textPrimary,maxLines=1)}
    }}
}
@Composable private fun TvNode(node:ProxyConfig,s:TvSnapshot,modifier:Modifier,onSelect:()->Unit,onDelete:(()->Unit)?){val p=LocalPalette.current;val selected=node.id==s.selectedId;val active=s.state.isConnected&&s.active?.id==node.id;var confirm by remember{mutableStateOf(false)}
    Column(modifier){TvAction(Modifier.fillMaxWidth().heightIn(min=68.dp),selected=selected,role=Role.RadioButton,tag="node-${node.id}",onClick=onSelect){FlagBadge(node,Modifier.size(34.dp));Column(Modifier.weight(1f)){Text(extractTitle(node.displayName),fontSize=16.sp,fontWeight=if(selected)FontWeight.Bold else FontWeight.Medium,color=p.textPrimary,maxLines=1,overflow=TextOverflow.Ellipsis);Text(node.kind.rawValue.uppercase()+" · "+node.security.rawValue.uppercase(),fontSize=11.sp,color=p.textSecondary,maxLines=1)};Column(horizontalAlignment=Alignment.End){PingBadge(s.pings.containsKey(node.id),s.pings[node.id]);if(active)Text(L.t("Активен","Active"),fontSize=11.sp,color=p.goodText)}};if(onDelete!=null)TvAction(Modifier.padding(top=4.dp).fillMaxWidth(),tag="remove-node-${node.id}",onClick={confirm=true}){Text(L.t("Удалить","Remove"),fontSize=13.sp,color=p.badText)}}
    if(confirm)TvConfirmDialog(L.t("Удалить сервер?","Remove server?"),extractTitle(node.displayName),{confirm=false;onDelete?.invoke()},{confirm=false})
}
@Composable private fun TvSubscription(sub:Subscription,count:Int,refreshing:Boolean,manage:Boolean,onRefresh:()->Unit,onRemove:()->Unit){val p=LocalPalette.current;var confirm by remember{mutableStateOf(false)}
    HudCard(innerPadding=PaddingValues(10.dp)){Row(verticalAlignment=Alignment.CenterVertically,horizontalArrangement=Arrangement.spacedBy(8.dp)){Column(Modifier.weight(1f)){Text(sub.displayName,fontSize=16.sp,fontWeight=FontWeight.SemiBold,color=p.textPrimary,maxLines=1,overflow=TextOverflow.Ellipsis);Text(L.t("$count узлов","$count nodes")+(sub.trafficSummary?.let{" · $it"}?:""),fontSize=12.sp,color=p.textSecondary,maxLines=1,overflow=TextOverflow.Ellipsis)};TvAction(tag="refresh-${sub.id}",enabled=!refreshing,onClick=onRefresh){Text(if(refreshing)L.t("Обновление…","Refreshing…")else L.t("Обновить","Refresh"),fontSize=13.sp,color=p.textPrimary)};if(manage)TvAction(tag="remove-sub-${sub.id}",onClick={confirm=true}){Text(L.t("Удалить","Remove"),fontSize=13.sp,color=p.badText)}}}
    if(confirm)TvConfirmDialog(L.t("Удалить подписку?","Remove subscription?"),sub.displayName,{confirm=false;onRemove()},{confirm=false})
}
@Composable internal fun TvSettings(){val selected by ThemeStore.paletteId.collectAsState();val lang by SettingsStore.language.collectAsState();val bypass by SettingsStore.bypassLAN.collectAsState();val live by SettingsStore.liveBackground.collectAsState();val ping by SettingsStore.pingOnLaunch.collectAsState()
    TvSettingsSurface(selected,lang,bypass,live,ping,ThemeStore::select,SettingsStore::setLanguage,SettingsStore::setBypassLAN,SettingsStore::setLiveBackground,SettingsStore::setPingOnLaunch,updateContent={TvUpdateCard()})
}
@OptIn(ExperimentalLayoutApi::class)
@Composable internal fun TvSettingsSurface(selected:String,lang:Lang,bypass:Boolean,live:Boolean,ping:Boolean,onTheme:(String)->Unit,onLanguage:(Lang)->Unit,onBypass:(Boolean)->Unit,onLive:(Boolean)->Unit,onPing:(Boolean)->Unit,updateContent:(@Composable ()->Unit)?=null){val p=LocalPalette.current
    LazyColumn(Modifier.fillMaxSize().padding(4.dp),verticalArrangement=Arrangement.spacedBy(9.dp)){
        item{HudCard(title=L.t("Тема","Theme")){FlowRow(horizontalArrangement=Arrangement.spacedBy(8.dp),verticalArrangement=Arrangement.spacedBy(8.dp)){Palette.all.forEach{theme->TvAction(selected=theme.id==selected,role=Role.RadioButton,tag="theme-${theme.id}",onClick={onTheme(theme.id)}){Box(Modifier.size(22.dp).clip(RoundedCornerShape(11.dp)).background(theme.accentStart));Text(L.t(theme.nameRU,theme.nameEN),fontSize=15.sp,color=p.textPrimary)}}}}}
        item{HudCard(title=L.t("Язык","Language")){Row(horizontalArrangement=Arrangement.spacedBy(8.dp)){listOf(Lang.RU,Lang.EN).forEach{value->TvAction(selected=value==lang,role=Role.RadioButton,tag="language-${value.name}",onClick={onLanguage(value)}){Text(value.title,fontSize=15.sp,color=p.textPrimary)}}}}}
        item{HudCard(title=L.t("Поведение","Behavior")){Column(verticalArrangement=Arrangement.spacedBy(6.dp)){TvToggle("bypass",L.t("Обход локальной сети","Bypass local network"),bypass){onBypass(!bypass)};TvToggle("live",L.t("Живой фон","Live background"),live){onLive(!live)};TvToggle("ping-launch",L.t("Замерять пинг при запуске","Measure ping on launch"),ping){onPing(!ping)}}}}
        if(updateContent!=null)item{updateContent()}
        item{HudCard(title=L.t("О программе","About")){Text("Life VPN TV ${BuildConfig.VERSION_NAME}",fontSize=16.sp,color=p.textPrimary);Text(L.t("Отдельный канал обновлений Android TV. Телефонные APK не используются.","Independent Android TV channel. Phone APKs are never used."),fontSize=13.sp,color=p.textSecondary);Text("IP Geolocation by DB-IP · db-ip.com · CC BY 4.0 · flag-icons 7.9.0 MIT",fontSize=11.sp,color=p.textSecondary)}}
    }
}
@Composable private fun TvToggle(tag:String,label:String,checked:Boolean,onClick:()->Unit){val p=LocalPalette.current;TvAction(Modifier.fillMaxWidth(),selected=checked,role=Role.Switch,checked=checked,tag=tag,onClick=onClick){Text(label,fontSize=15.sp,color=p.textPrimary,modifier=Modifier.weight(1f));Text(if(checked)L.t("Вкл","On")else L.t("Выкл","Off"),fontSize=15.sp,color=if(checked)p.goodText else p.textSecondary)}}
@Composable private fun TvAddDialog(onDismiss:()->Unit){
    var raw by remember{mutableStateOf("")};var busy by remember{mutableStateOf(false)};var message by remember{mutableStateOf<String?>(null)};val scope=rememberCoroutineScope();val clipboard=LocalClipboardManager.current;val first=remember{FocusRequester()}
    var job by remember{mutableStateOf<kotlinx.coroutines.Job?>(null)}
    fun cancel(){job?.cancel();onDismiss()}
    Dialog(onDismissRequest={cancel()},properties=DialogProperties(usePlatformDefaultWidth=false)){
        Box(Modifier.fillMaxWidth().padding(30.dp),contentAlignment=Alignment.Center){Column(Modifier.widthIn(max=600.dp).fillMaxWidth()){
            TvImportForm(raw,{raw=it},busy,message,first,{raw=clipboard.getText()?.text.orEmpty().take(TvImportInput.MAX)}, {
                if(!busy&&TvImportInput.canSubmit(raw)){busy=true;job=scope.launch{val result=ServerStore.quickAdd(raw);busy=false;if(result is ServerStore.QuickAddResult.Failure)message=result.message else onDismiss()}}
            },::cancel)
        }}
        LaunchedEffect(Unit){first.requestFocus()}
    }
}
@Composable internal fun TvImportForm(raw:String,onChange:(String)->Unit,busy:Boolean,message:String?,first:FocusRequester?=null,onPaste:()->Unit,onSubmit:()->Unit,onCancel:()->Unit){val p=LocalPalette.current
    HudCard(solid=true,innerPadding=PaddingValues(20.dp)){
        Text(L.t("Добавить сервер или подписку","Add server or subscription"),fontSize=22.sp,fontWeight=FontWeight.Bold,color=p.textPrimary);Spacer(Modifier.height(12.dp))
        OutlinedTextField(raw,{onChange(it.take(TvImportInput.MAX))},enabled=!busy,modifier=Modifier.fillMaxWidth().testTag("import-input").then(if(first!=null)Modifier.focusRequester(first)else Modifier),label={Text(L.t("Ссылка","Link"))},placeholder={Text("vless://…  /  https://…")},minLines=2,maxLines=4)
        if(raw.isNotBlank()&&!TvImportInput.canSubmit(raw))Text(L.t("Поддерживаются ссылки HTTPS/HTTP и VLESS.","HTTPS/HTTP subscriptions and VLESS links are supported."),fontSize=13.sp,color=p.badText,modifier=Modifier.padding(top=8.dp));message?.let{Text(it,fontSize=14.sp,color=p.badText,modifier=Modifier.padding(top=8.dp))};Spacer(Modifier.height(12.dp))
        Row(horizontalArrangement=Arrangement.spacedBy(8.dp)){
            TvAction(tag="import-paste",enabled=!busy,onClick=onPaste){Text(L.t("Вставить","Paste"),fontSize=15.sp,color=p.textPrimary)}
            TvAction(tag="import-confirm",enabled=!busy&&TvImportInput.canSubmit(raw),onClick=onSubmit){Text(if(busy)L.t("Загрузка…","Loading…")else L.t("Добавить","Add"),fontSize=15.sp,color=p.textPrimary)}
            TvAction(tag="import-cancel",onClick=onCancel){Text(L.t("Отмена","Cancel"),fontSize=15.sp,color=p.textPrimary)}
        }
    }
}

@Composable private fun TvConfirmDialog(title:String,detail:String,onConfirm:()->Unit,onCancel:()->Unit){
    val cancelFocus=remember{FocusRequester()}
    Dialog(onDismissRequest=onCancel){TvConfirmContent(title,detail,onConfirm,onCancel,cancelFocus);LaunchedEffect(Unit){cancelFocus.requestFocus()}}
}
@Composable internal fun TvConfirmContent(title:String,detail:String,onConfirm:()->Unit,onCancel:()->Unit,cancelFocus:FocusRequester?=null){val p=LocalPalette.current
    HudCard(solid=true,innerPadding=PaddingValues(20.dp)){
        Text(title,fontSize=22.sp,fontWeight=FontWeight.Bold,color=p.textPrimary);Text(detail,fontSize=16.sp,color=p.textSecondary,modifier=Modifier.padding(vertical=12.dp));Row(horizontalArrangement=Arrangement.spacedBy(12.dp)){
            TvAction(tag="dialog-cancel",requester=cancelFocus,onClick=onCancel){Text(L.t("Отмена","Cancel"),fontSize=15.sp,color=p.textPrimary)}
            TvAction(tag="dialog-confirm",onClick=onConfirm){Text(L.t("Удалить","Remove"),fontSize=15.sp,color=p.badText)}
        }
    }
}
