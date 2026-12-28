package com.stailegrow.lifevpn.pairing
import org.junit.Assert.*
import org.junit.Test
import java.net.Socket
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
class PairingReceiverTest {
    private val sample=listOf(PairingSubscription("Fake","https://example.invalid/sub?token=test-only"))
    @Test fun authenticReceiptThenReplayRejected() {
        val pool=Executors.newSingleThreadExecutor();val r=PairingReceiver.loopbackForTest()
        try{val result=pool.submit<PairingReceiveResult>{r.await()};val offer=PairingProtocol.parse(r.offer.qrText())
            // Wrong key/AAD never earns an ACK; genuine phone can still pair.
            Socket("127.0.0.1",r.localPort).use{sock->sock.soTimeout=1500;val wrong=PairingProtocol.create(offer.host,offer.port);PairingProtocol.writeFrame(sock.getOutputStream(),PairingProtocol.encodeRequest(wrong,sample));assertThrows(Exception::class.java){PairingProtocol.readFrame(sock.getInputStream())}}
            Socket("127.0.0.1",offer.port).use{sock->sock.soTimeout=1500;PairingProtocol.writeFrame(sock.getOutputStream(),PairingProtocol.encodeRequest(offer,sample));assertTrue(PairingProtocol.decodeAck(offer,PairingProtocol.readFrame(sock.getInputStream())))}
            assertEquals(PairingReceiveResult.Received(sample),result.get(3,TimeUnit.SECONDS));assertTrue(r.offer.key.all{it==0.toByte()});assertThrows(Exception::class.java){Socket("127.0.0.1",offer.port).close()}
        }finally{r.close();pool.shutdownNow()}
    }
    @Test fun expiredAndCancelledListenerCannotBeReached() {
        val expired=PairingReceiver.loopbackForTest(30);val port=expired.localPort;assertEquals(PairingReceiveResult.Expired,expired.await());assertTrue(expired.offer.key.all{it==0.toByte()});assertThrows(Exception::class.java){Socket("127.0.0.1",port).close()}
        val r=PairingReceiver.loopbackForTest();val p=r.localPort;val pool=Executors.newSingleThreadExecutor();try{val f=pool.submit<PairingReceiveResult>{r.await()};r.close();assertEquals(PairingReceiveResult.Cancelled,f.get(2,TimeUnit.SECONDS));assertThrows(Exception::class.java){Socket("127.0.0.1",p).close()}}finally{r.close();pool.shutdownNow()}
    }
    @Test fun subnetScopeRejectsPublicOtherSubnetSelfBroadcastAndNetwork() {
        val lan=PairingLan("192.168.10.2",24)
        assertTrue(lan.allows("192.168.10.33"));for(ip in listOf("192.168.11.3","8.8.8.8","192.168.10.2","192.168.10.0","192.168.10.255"))assertFalse(lan.allows(ip))
    }
    @Test fun physicalNetworkChoiceSupportsWiredTvAndIgnoresVpnAndGuestSubnet() {
        val vpn=PairingLanCandidate("10.8.0.2",24,true,false,true,true)
        val ethernet=PairingLanCandidate("192.168.10.2",24,false,true,false,false)
        val wifi=PairingLanCandidate("192.168.20.2",24,true,false,false,false)
        val chosen=choosePairingLan(listOf(vpn,wifi,ethernet))!!
        assertEquals("192.168.10.2",chosen.host)
        assertTrue(chosen.allows("192.168.10.42"));assertFalse(chosen.allows("192.168.20.42"))
        assertEquals("192.168.20.2",choosePairingLan(listOf(ethernet,wifi.copy(active=true)))?.host)
        assertNull(choosePairingLan(listOf(vpn,ethernet.copy(host="8.8.8.8"))))
    }

}
