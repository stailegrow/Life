package com.stailegrow.lifevpn.tv
import androidx.compose.foundation.layout.*
import androidx.compose.material3.Surface
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.tooling.preview.Preview
import androidx.compose.ui.unit.dp
import com.stailegrow.lifevpn.pairing.*
import com.stailegrow.lifevpn.ui.theme.LifeVpnPaletteTheme
import com.stailegrow.lifevpn.ui.theme.Palette
@Preview(name="TV QR demo FHD",device="spec:width=1920px,height=1080px,dpi=320",showBackground=true)
@Composable private fun TvQrScreen(){val offer=remember{PairingProtocol.create("192.168.10.2",45678,100000)};LifeVpnPaletteTheme(Palette.holiday){Surface(Modifier.fillMaxSize(),color=Palette.holiday.background){Box(Modifier.fillMaxSize(),contentAlignment=Alignment.Center){Column(Modifier.width(640.dp)){TvPairingContent(PairUi.Waiting(offer,120),{}, {}, {}, {},preview=true)}}}}}
@Preview(name="TV transfer confirm FHD",device="spec:width=1920px,height=1080px,dpi=320",showBackground=true)
@Composable private fun TvPairReceivedScreen(){val fake=listOf(PairingSubscription("Life VPN","https://example.invalid/sub?token=test-only"));LifeVpnPaletteTheme(Palette.holiday){Surface(Modifier.fillMaxSize(),color=Palette.holiday.background){Box(Modifier.fillMaxSize(),contentAlignment=Alignment.Center){Column(Modifier.width(640.dp)){TvPairingContent(PairUi.Confirm(fake),{}, {}, {}, {},preview=true)}}}}}
