package com.stailegrow.lifevpn.tv

import androidx.compose.foundation.layout.*
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.stailegrow.lifevpn.core.L
import com.stailegrow.lifevpn.core.UpdateChecker
import com.stailegrow.lifevpn.ui.components.HudCard
import com.stailegrow.lifevpn.ui.theme.LocalPalette
import java.io.File

@Composable internal fun TvUpdateCard(){val context=LocalContext.current;val state by UpdateChecker.state.collectAsState()
    TvUpdateSurface(state,{UpdateChecker.checkManually()},{UpdateChecker.startDownload(context,it)},{file->if(UpdateChecker.canInstallPackages(context))UpdateChecker.installUpdate(context,file)else UpdateChecker.openInstallPermissionSettings(context)})
}
@Composable internal fun TvUpdateSurface(state:UpdateChecker.State,onCheck:()->Unit,onDownload:(UpdateChecker.UpdateInfo)->Unit,onInstall:(File)->Unit){
    val p=LocalPalette.current
    val status=when(state){UpdateChecker.State.Idle->L.t("Отдельный канал Android TV","Independent Android TV channel");UpdateChecker.State.Checking->L.t("Проверка…","Checking…");UpdateChecker.State.UpToDate->L.t("Нет опубликованного нового обновления TV","No newer published TV update");is UpdateChecker.State.Available->L.t("Доступна версия ${state.info.version}","Version ${state.info.version} available");is UpdateChecker.State.Downloading->L.t("Скачивание ${state.progress}%","Downloading ${state.progress}%");is UpdateChecker.State.ReadyToInstall->L.t("APK проверен — готов к установке","Verified APK ready to install");is UpdateChecker.State.Failed->state.message}
    HudCard(title=L.t("Обновления TV","TV updates")){Row(Modifier.fillMaxWidth(),verticalAlignment=Alignment.CenterVertically,horizontalArrangement=Arrangement.spacedBy(10.dp)){
        Text(status,fontSize=15.sp,color=if(state is UpdateChecker.State.Failed)p.badText else p.textSecondary,modifier=Modifier.weight(1f))
        when(state){
            UpdateChecker.State.Idle,UpdateChecker.State.UpToDate->TvAction(tag="update-check",onClick=onCheck){Text(L.t("Проверить","Check"),fontSize=15.sp,color=p.textPrimary)}
            is UpdateChecker.State.Available->TvAction(tag="update-download",onClick={onDownload(state.info)}){Text(L.t("Скачать","Download"),fontSize=15.sp,color=p.textPrimary)}
            is UpdateChecker.State.ReadyToInstall->TvAction(tag="update-install",onClick={onInstall(state.apkFile)}){Text(L.t("Установить","Install"),fontSize=15.sp,color=p.textPrimary)}
            is UpdateChecker.State.Failed->TvAction(tag="update-retry",onClick=onCheck){Text(L.t("Проверить снова","Check again"),fontSize=15.sp,color=p.textPrimary)}
            else->Unit
        }
    }}
}
