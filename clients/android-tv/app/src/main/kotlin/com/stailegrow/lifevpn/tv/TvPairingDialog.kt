package com.stailegrow.lifevpn.tv

import android.content.Context
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.Build
import android.os.SystemClock
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalInspectionMode
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.qrcode.QRCodeWriter
import com.google.zxing.qrcode.decoder.ErrorCorrectionLevel
import com.stailegrow.lifevpn.core.L
import com.stailegrow.lifevpn.core.ServerStore
import com.stailegrow.lifevpn.pairing.*
import com.stailegrow.lifevpn.ui.components.HudCard
import com.stailegrow.lifevpn.ui.theme.LocalPalette
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.net.Inet4Address
import java.net.URI

internal sealed class PairUi {
    data object Starting:PairUi()
    data class Waiting(val offer:PairingOffer,val seconds:Int):PairUi()
    data class Confirm(val subscriptions:List<PairingSubscription>):PairUi()
    data object Importing:PairUi()
    data class Done(val added:Int,val skipped:Int,val failed:Int):PairUi()
    data class Error(val label:String):PairUi()
}
private const val LOCAL_NETWORK="android.permission.ACCESS_LOCAL_NETWORK"
/** Choose only a physical private Wi-Fi/Ethernet connection, never a VPN or
 * wildcard listener. The receiver separately verifies the peer subnet. */
private fun localLan(context:Context):PairingLan? {
    val cm=context.getSystemService(ConnectivityManager::class.java)?:return null
    val active=cm.activeNetwork
    val ordered=(listOfNotNull(active)+cm.allNetworks.toList()).distinct()
    return choosePairingLan(ordered.flatMap{network->
        val cap=cm.getNetworkCapabilities(network)?:return@flatMap emptyList()
        cm.getLinkProperties(network)?.linkAddresses.orEmpty().mapNotNull{link->
            val address=link.address as? Inet4Address?:return@mapNotNull null
            PairingLanCandidate(address.hostAddress.orEmpty(),link.prefixLength,cap.hasTransport(NetworkCapabilities.TRANSPORT_WIFI),cap.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET),cap.hasTransport(NetworkCapabilities.TRANSPORT_VPN),network==active)
        }
    })
}
/** Local consent precedes *any* subscription fetch. Existing URLs are skipped,
 * no credentials or failed URL tokens are written to UI/log output. */
private suspend fun importReceived(subscriptions:List<PairingSubscription>):PairUi.Done {
    if(ServerStore.storageError.value)return PairUi.Done(0,0,subscriptions.size)
    var added=0;var skipped=0;var failed=0
    for(item in subscriptions){
        if(ServerStore.subscriptions.value.any{it.url==item.url}){skipped++;continue}
        val sub=ServerStore.addSubscription(item.url,item.name)
        try{if(ServerStore.refresh(sub))added++ else {ServerStore.removeSubscription(sub.id);failed++}}
        catch(e:CancellationException){ServerStore.removeSubscription(sub.id);throw e}
        catch(_:Exception){ServerStore.removeSubscription(sub.id);failed++}
    }
    return PairUi.Done(added,skipped,failed)
}
@Composable internal fun TvPairingDialog(onDismiss:()->Unit,onManual:()->Unit){
    val context=LocalContext.current;val scope=rememberCoroutineScope();val lifecycle=LocalLifecycleOwner.current.lifecycle
    var ui by remember{mutableStateOf<PairUi>(PairUi.Starting)};var receiver by remember{mutableStateOf<PairingReceiver?>(null)}
    var work by remember{mutableStateOf<Job?>(null)};var clock by remember{mutableStateOf<Job?>(null)}
    fun closeSession(){receiver?.close();receiver=null;work?.cancel();work=null;clock?.cancel();clock=null}
    fun start(){
        closeSession()
        val lan=runCatching{localLan(context)}.getOrNull()
        if(lan==null){ui=PairUi.Error(L.t("Телевизор не подключён к локальной сети Wi-Fi/Ethernet.","TV is not connected to a private Wi-Fi/Ethernet network."));return}
        val r=runCatching{PairingReceiver.open(lan)}.getOrNull()
        if(r==null){ui=PairUi.Error(L.t("Не удалось открыть локальное подключение.","Could not open a local connection."));return}
        receiver=r;val start=SystemClock.elapsedRealtime();ui=PairUi.Waiting(r.offer,120)
        clock=scope.launch{while(receiver===r){delay(1000);val seconds=((PairingProtocol.TTL_MS-(SystemClock.elapsedRealtime()-start)).coerceAtLeast(0)+999)/1000;if(receiver===r)ui=PairUi.Waiting(r.offer,seconds.toInt())}}
        work=scope.launch{
            val result=withContext(Dispatchers.IO){r.await()}
            if(receiver!==r)return@launch
            receiver=null;clock?.cancel();clock=null
            ui=when(result){is PairingReceiveResult.Received->PairUi.Confirm(result.subscriptions);PairingReceiveResult.Expired->PairUi.Error(L.t("Код истёк. Проверьте, что телефон и ТВ в одной домашней сети: гостевой Wi-Fi может блокировать устройства. Создайте новый код или введите ссылку вручную.","Code expired. Check that the phone and TV share a home network: guest Wi-Fi can isolate devices. Create a new code or enter the link manually."));else->PairUi.Error(L.t("Подключение завершилось. Проверьте одну домашнюю сеть (гостевой Wi-Fi может блокировать устройства), повторите или введите ссылку.","Connection closed. Check the same home network (guest Wi-Fi can block devices), retry or enter the link."))}
        }
    }
    val permission=rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()){granted->if(granted)start()else ui=PairUi.Error(L.t("Доступ к локальной сети не предоставлен. Можно ввести ссылку вручную.","Local network access denied. You can enter the link manually."))}
    fun request(){if(Build.VERSION.SDK_INT>=37&&context.checkSelfPermission(LOCAL_NETWORK)!=PackageManager.PERMISSION_GRANTED)permission.launch(LOCAL_NETWORK)else start()}
    val liveReceiver by rememberUpdatedState(receiver);val liveWork by rememberUpdatedState(work);val liveClock by rememberUpdatedState(clock)
    DisposableEffect(lifecycle){val observer=LifecycleEventObserver{_,event->if(event==Lifecycle.Event.ON_STOP){liveReceiver?.close();liveWork?.cancel();liveClock?.cancel();receiver=null;ui=PairUi.Error(L.t("Сеанс закрыт, пока приложение было неактивно.","Session closed while app was inactive."))}};lifecycle.addObserver(observer);onDispose{lifecycle.removeObserver(observer);liveReceiver?.close();liveWork?.cancel();liveClock?.cancel()}}
    LaunchedEffect(Unit){request()}
    Dialog(onDismissRequest={closeSession();onDismiss()},properties=DialogProperties(usePlatformDefaultWidth=false)){
        Box(Modifier.fillMaxSize().padding(24.dp),contentAlignment=Alignment.Center){Column(Modifier.widthIn(max=640.dp).fillMaxWidth().verticalScroll(rememberScrollState())){
            TvPairingContent(ui,onRetry={request()},onManual={closeSession();onManual()},onCancel={closeSession();onDismiss()},onConfirm={subs->
                // No network fetch before this explicit TV action.
                ui=PairUi.Importing;work=scope.launch{ui=importReceived(subs)}
            },preview=false)
        }}
    }
}
@Composable internal fun TvPairingContent(ui:PairUi,onRetry:()->Unit,onManual:()->Unit,onCancel:()->Unit,onConfirm:(List<PairingSubscription>)->Unit,preview:Boolean=false){
    val p=LocalPalette.current;val safeFocus=remember{FocusRequester()};val inspection=LocalInspectionMode.current
    HudCard(solid=true,innerPadding=PaddingValues(18.dp)){
        Text(L.t("Передать подписку с телефона","Transfer subscription from phone"),fontSize=22.sp,fontWeight=FontWeight.Bold,color=p.textPrimary)
        Spacer(Modifier.height(10.dp))
        when(ui){
            PairUi.Starting->Text(L.t("Подготавливаем локальное подключение…","Preparing local connection…"),fontSize=16.sp,color=p.textSecondary)
            is PairUi.Waiting->Row(verticalAlignment=Alignment.CenterVertically,horizontalArrangement=Arrangement.spacedBy(20.dp)){
                val bitmap=remember(ui.offer){val matrix=QRCodeWriter().encode(ui.offer.qrText(),BarcodeFormat.QR_CODE,456,456,mapOf(EncodeHintType.MARGIN to 4,EncodeHintType.ERROR_CORRECTION to ErrorCorrectionLevel.M));val pixels=IntArray(matrix.width*matrix.height){i->if(matrix[i%matrix.width,i/matrix.width])android.graphics.Color.BLACK else android.graphics.Color.WHITE};Bitmap.createBitmap(pixels,matrix.width,matrix.height,Bitmap.Config.ARGB_8888).asImageBitmap()}
                Image(bitmap=bitmap,contentDescription=L.t("Одноразовый QR-код локального подключения","One-time LAN pairing QR code"),modifier=Modifier.size(205.dp).background(Color.White))
                Column(Modifier.weight(1f),verticalArrangement=Arrangement.spacedBy(10.dp)){
                    Text(L.t("1. Телефон и ТВ должны быть в одной домашней сети (ТВ может быть по кабелю).","1. Phone and TV must share the same home network (TV can be wired)."),fontSize=16.sp,color=p.textPrimary)
                    Text(L.t("2. Откройте Life VPN на телефоне и отсканируйте код в программе.","2. Open Life VPN on the phone and scan the code in the app."),fontSize=16.sp,color=p.textPrimary)
                    Text(L.t("3. Выберите подписку и подтвердите передачу. Здесь подтвердите импорт.","3. Choose a subscription and send. Confirm import on this TV."),fontSize=16.sp,color=p.textPrimary)
                    Text(L.t("Код действует ${ui.seconds} сек. • Один сеанс • Шифрование","Code valid ${ui.seconds}s · Single use · Encrypted"),fontSize=13.sp,color=p.goodText)
                    if(preview)Text(L.t("ДЕМОНСТРАЦИЯ — код недействителен","DEMO — code is not valid"),fontSize=11.sp,color=p.warnText)
                }
            }
            is PairUi.Confirm->{Text(L.t("Телефон передал подписки. Добавить их на телевизор?","Phone sent subscriptions. Add them to this TV?"),fontSize=16.sp,color=p.textPrimary);Spacer(Modifier.height(8.dp));ui.subscriptions.forEach{sub->Text("• ${sub.name.ifBlank{L.t("Подписка","Subscription")}} · ${runCatching{URI(sub.url).host}.getOrNull().orEmpty()}",fontSize=15.sp,color=p.textSecondary,maxLines=2,overflow=TextOverflow.Ellipsis)};if(ui.subscriptions.any{it.url.startsWith("http://",true)})Text(L.t("Есть HTTP-ссылка: загрузка с источника не будет защищена HTTPS.","An HTTP subscription is present: source fetch will not be protected by HTTPS."),fontSize=13.sp,color=p.warnText)}
            PairUi.Importing->Text(L.t("Загрузка подписок…","Importing subscriptions…"),fontSize=16.sp,color=p.textSecondary)
            is PairUi.Done->Text(L.t("Добавлено: ${ui.added} · Уже было: ${ui.skipped} · Ошибок: ${ui.failed}","Added: ${ui.added} · Already present: ${ui.skipped} · Failed: ${ui.failed}"),fontSize=16.sp,color=if(ui.failed==0)p.goodText else p.warnText)
            is PairUi.Error->Text(ui.label,fontSize=16.sp,color=p.badText)
        }
        Spacer(Modifier.height(16.dp))
        Row(horizontalArrangement=Arrangement.spacedBy(9.dp)){
            TvAction(tag="pair-cancel",requester=safeFocus,onClick=onCancel){Text(if(ui is PairUi.Done)L.t("Готово","Done")else L.t("Отмена","Cancel"),fontSize=15.sp,color=p.textPrimary)}
            if(ui is PairUi.Confirm)TvAction(tag="pair-confirm",onClick={onConfirm(ui.subscriptions)}){Text(L.t("Подтвердить импорт","Confirm import"),fontSize=15.sp,color=p.goodText)}
            if(ui is PairUi.Error||ui is PairUi.Waiting)TvAction(tag="pair-retry",onClick=onRetry){Text(L.t("Новый код","New code"),fontSize=15.sp,color=p.textPrimary)}
            if(ui !is PairUi.Importing&&ui !is PairUi.Done&&ui !is PairUi.Confirm)TvAction(tag="pair-manual",onClick=onManual){Text(L.t("Ввести ссылку","Enter link"),fontSize=15.sp,color=p.textPrimary)}
        }
    }
    LaunchedEffect(ui::class){if(!inspection)runCatching{safeFocus.requestFocus()}}
}
