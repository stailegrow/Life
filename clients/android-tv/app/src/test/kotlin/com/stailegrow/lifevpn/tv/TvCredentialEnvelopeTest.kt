package com.stailegrow.lifevpn.tv

import org.junit.Assert.*
import org.junit.Test
import javax.crypto.spec.SecretKeySpec

class TvCredentialEnvelopeTest {
    private val key=SecretKeySpec(ByteArray(32){it.toByte()},"AES")
    @Test fun encryptedEnvelopeRoundTripsAndUsesFreshNonce() {
        val value="synthetic-test-subscription".toByteArray()
        val a=TvCredentialEnvelope.encrypt(value,key); val b=TvCredentialEnvelope.encrypt(value,key)
        assertFalse(a.contentEquals(b));assertFalse(a.toString(Charsets.UTF_8).contains("synthetic-test-subscription"))
        assertArrayEquals(value,TvCredentialEnvelope.decrypt(a,key));assertArrayEquals(value,TvCredentialEnvelope.decrypt(b,key))
    }
    @Test fun tamperingAndInvalidHeaderFailClosed() {
        val bytes=TvCredentialEnvelope.encrypt("fixture".toByteArray(),key)
        bytes[bytes.lastIndex]=(bytes.last().toInt() xor 1).toByte()
        assertThrows(Exception::class.java){TvCredentialEnvelope.decrypt(bytes,key)}
        assertThrows(Exception::class.java){TvCredentialEnvelope.decrypt(ByteArray(12),key)}
    }
}
