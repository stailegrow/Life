package com.stailegrow.lifevpn.tv

import androidx.compose.runtime.Composable
import androidx.compose.material3.Surface
import androidx.compose.ui.Modifier
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.tooling.preview.Preview
import com.stailegrow.lifevpn.core.ConnectionState
import com.stailegrow.lifevpn.model.ProxyConfig
import com.stailegrow.lifevpn.model.Subscription
import com.stailegrow.lifevpn.model.Security
import com.stailegrow.lifevpn.model.Transport
import com.stailegrow.lifevpn.ui.theme.Palette
import com.stailegrow.lifevpn.ui.theme.LifeVpnPaletteTheme

/** Actual production TV layout with synthetic non-routable example data only. */
@Composable private fun Fixture(p:Palette,connected:Boolean=true,page:TvPage=TvPage.HOME){
    val locations=listOf("🇩🇪 Frankfurt","🇳🇱 Amsterdam","🇫🇮 Helsinki","🇨🇦 Toronto","🇸🇬 Singapore","🇩🇪 Berlin")
    val nodes=locations.mapIndexed{i,name->ProxyConfig(id="sample-$i",name=name,address="example-$i.invalid",security=Security.REALITY,transport=Transport.TCP,subscriptionID="sample")}
    val s=TvSnapshot(if(connected)ConnectionState.Connected else ConnectionState.Disconnected,nodes,listOf(Subscription(id="sample",name="Life VPN",url="https://example.invalid/sub",usedBytes=12L*1024*1024*1024,totalBytes=100L*1024*1024*1024)),nodes.first().id,if(connected)nodes.first()else null,nodes.mapIndexed{i,n->n.id to (48+i*17)}.toMap(),if(connected)System.currentTimeMillis()-112000L else null,if(connected)"192.0.2.1" else null)
    LifeVpnPaletteTheme(p){Surface(Modifier.fillMaxSize(),color=p.background){TvShell(s,page,{}, {}, {}, {}, {},previewFocus=true){if(it==TvPage.SETTINGS) TvSettings()}}}
}
@Preview(name="HD 1280x720",device="spec:width=1280px,height=720px,dpi=213",showBackground=true)
@Composable private fun TvHd()=Fixture(Palette.life)
@Preview(name="FHD 1920x1080",device="spec:width=1920px,height=1080px,dpi=320",showBackground=true)
@Composable private fun TvFhd()=Fixture(Palette.holiday)
@Preview(name="4K 3840x2160",device="spec:width=3840px,height=2160px,dpi=640",showBackground=true)
@Composable private fun Tv4k()=Fixture(Palette.amoled)
@Preview(name="4:3 1440x1080",device="spec:width=1440px,height=1080px,dpi=320",showBackground=true)
@Composable private fun TvClassic()=Fixture(Palette.peach,false)
@Preview(name="16:10 1920x1200",device="spec:width=1920px,height=1200px,dpi=320",showBackground=true)
@Composable private fun TvSixteenTen()=Fixture(Palette.rose)
@Preview(name="21:9 2520x1080",device="spec:width=2520px,height=1080px,dpi=320",showBackground=true)
@Composable private fun TvUltra()=Fixture(Palette.life)
@Preview(name="FHD servers",device="spec:width=1920px,height=1080px,dpi=320",showBackground=true)
@Composable private fun TvServers()=Fixture(Palette.holiday,page=TvPage.SERVERS)

@Preview(name="FHD settings",device="spec:width=1920px,height=1080px,dpi=320",showBackground=true)
@Composable private fun TvSettingsPreview()=Fixture(Palette.holiday,page=TvPage.SETTINGS)
