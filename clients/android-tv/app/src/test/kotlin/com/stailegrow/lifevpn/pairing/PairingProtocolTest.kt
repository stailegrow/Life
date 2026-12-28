package com.stailegrow.lifevpn.pairing
import org.junit.Assert.*
import org.junit.Test
import java.io.ByteArrayInputStream
import java.io.ByteArrayOutputStream
class PairingProtocolTest {
    private val list=listOf(PairingSubscription("Test","https://example.invalid/sub?token=synthetic-secret"))
    @Test fun qrAndRequestAndAckInteroperateWithoutPlaintext() {
        val offer=PairingProtocol.create("192.168.20.2",45678,100000);val parsed=PairingProtocol.parse(offer.qrText(),100000)
        assertEquals(offer.sid,parsed.sid);assertEquals(45678,parsed.port);assertFalse(offer.qrText().contains("subscription"));assertFalse(offer.qrText().contains("synthetic-secret"))
        val a=PairingProtocol.encodeRequest(parsed,list);val b=PairingProtocol.encodeRequest(parsed,list);assertFalse(a.contentEquals(b));assertFalse(a.toString(Charsets.UTF_8).contains("synthetic-secret"));assertEquals(list,PairingProtocol.decodeRequest(offer,a));assertTrue(PairingProtocol.decodeAck(parsed,PairingProtocol.encodeAck(offer)));assertFalse(PairingProtocol.decodeAck(parsed,a))
        val out=ByteArrayOutputStream();PairingProtocol.writeFrame(out,a);assertArrayEquals(a,PairingProtocol.readFrame(ByteArrayInputStream(out.toByteArray())))
    }
    @Test fun rejectsWrongKeyExpiredPublicHostAndMalformedFrames() {
        val a=PairingProtocol.create("10.0.0.2",34567,100000);val b=PairingProtocol.create("10.0.0.2",34567,100000);val frame=PairingProtocol.encodeRequest(a,list)
        assertThrows(Exception::class.java){PairingProtocol.decodeRequest(b,frame)};frame[frame.lastIndex]=(frame.last().toInt()xor 1).toByte();assertThrows(Exception::class.java){PairingProtocol.decodeRequest(a,frame)}
        assertThrows(Exception::class.java){PairingProtocol.parse(a.qrText(),300000)};assertFalse(PairingProtocol.isPrivateIPv4("8.8.8.8"));assertFalse(PairingProtocol.isPrivateIPv4("127.0.0.1"));assertFalse(PairingProtocol.isPrivateIPv4("192.168.001.2"))
        assertThrows(Exception::class.java){PairingProtocol.readFrame(ByteArrayInputStream(byteArrayOf(127,0,0,0)))}
        assertThrows(Exception::class.java){PairingProtocol.encodeRequest(a,listOf(PairingSubscription("x","file:///etc/hosts")))}
        assertThrows(Exception::class.java){PairingProtocol.encodeRequest(a,List(9){list[0]})}
    }
}
