package com.stailegrow.lifevpn.tv

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import java.io.File
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** Authenticated TV-only storage; no plaintext fallback or mobile key reuse. */
internal object TvCredentialEnvelope {
    private val header=byteArrayOf(76,86,84,1)
    fun encrypt(value:ByteArray,key:SecretKey):ByteArray {
        val cipher=Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE,key)
        require(cipher.iv.size==12)
        cipher.updateAAD(header)
        return header+cipher.iv+cipher.doFinal(value)
    }
    fun decrypt(envelope:ByteArray,key:SecretKey):ByteArray {
        require(envelope.size>=32 && envelope.copyOfRange(0,4).contentEquals(header))
        val cipher=Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE,key,GCMParameterSpec(128,envelope.copyOfRange(4,16)))
        cipher.updateAAD(header)
        return cipher.doFinal(envelope,16,envelope.size-16)
    }
}
internal object TvCredentialFile {
    private const val ALIAS="lifevpn_tv_credentials_v1"
    @Synchronized private fun key():SecretKey {
        val store=KeyStore.getInstance("AndroidKeyStore").apply{load(null)}
        (store.getKey(ALIAS,null) as? SecretKey)?.let{return it}
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES,"AndroidKeyStore").run {
            init(KeyGenParameterSpec.Builder(ALIAS,KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setRandomizedEncryptionRequired(true).build())
            generateKey()
        }
    }
    @Synchronized fun write(file:File,text:String) {
        val bytes=TvCredentialEnvelope.encrypt(text.toByteArray(Charsets.UTF_8),key())
        val atomic=AtomicFile(file);val stream=atomic.startWrite()
        try {stream.write(bytes);atomic.finishWrite(stream)} catch(e:Exception){atomic.failWrite(stream);throw e}
    }
    @Synchronized fun read(file:File):String=TvCredentialEnvelope.decrypt(AtomicFile(file).readFully(),key()).toString(Charsets.UTF_8)
}
