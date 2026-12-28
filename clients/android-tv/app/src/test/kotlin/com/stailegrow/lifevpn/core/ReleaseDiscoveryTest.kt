package com.stailegrow.lifevpn.core
import org.junit.Test
import org.junit.Assert.*
import org.json.JSONObject
import org.json.JSONArray
class ReleaseDiscoveryTest {
    private val current = "3.3.2-tv.1"
    private val newer = "3.3.2-tv.2"
    private val canonical = "stailegrow/Life"
    private val prefix = "android-tv-v"
    private val filePrefix = "LifeVPN-TV-"
    private fun release(repo: String, prefix: String, version: String = newer, filePrefix: String = this.filePrefix): JSONObject {
        val tag = prefix + version; val name = "$filePrefix$version.apk"
        return JSONObject().put("tag_name", tag).put("draft", false).put("prerelease", false).put("assets", JSONArray().put(JSONObject().put("name",name).put("size",123L).put("digest","sha256:"+"a".repeat(64)).put("browser_download_url","https://github.com/$repo/releases/download/$tag/$name")))
    }
    @Test fun exactArtifactAndVersionOnly() {
        val r=release(canonical,prefix)
        assertEquals(newer, UpdateChecker.parseRelease(r,canonical,current)?.version)
        assertNull(UpdateChecker.parseRelease(release(canonical,prefix,current),canonical,current))
        assertNull(UpdateChecker.parseRelease(release(canonical,prefix,"999.1.1-other"),canonical,current))
        assertNull(UpdateChecker.parseRelease(release(canonical,"android-v"),canonical,current))
        assertNull(UpdateChecker.parseRelease(release(canonical,prefix,newer,"Wrong-"),canonical,current))
        assertNull(UpdateChecker.parseRelease(release(canonical,prefix).put("draft",true),canonical,current))
        val a=release(canonical,prefix); a.getJSONArray("assets").getJSONObject(0).put("browser_download_url","https://evil.example/evil.apk")
        assertNull(UpdateChecker.parseRelease(a,canonical,current))
        val b=release(canonical,prefix); b.getJSONArray("assets").getJSONObject(0).put("digest","invalid")
        assertNull(UpdateChecker.parseRelease(b,canonical,current))
        assertNull(UpdateChecker.parseRelease(release("stailegrow/lifevpn-android","v",newer,"LifeVPN-"),"stailegrow/lifevpn-android",current))
    }
    @Test fun strictURLAndOtherProduct() {
        val url="https://github.com/$canonical/releases/download/$prefix$newer/$filePrefix$newer.apk"
        assertTrue(UpdateChecker.isOwnReleaseAsset(url)); assertFalse(UpdateChecker.isOwnReleaseAsset(url+"?unexpected=1")); assertFalse(UpdateChecker.isOwnReleaseAsset(url.replace("https://", "http://"))); assertFalse(UpdateChecker.isOwnReleaseAsset(url.replace("github.com", "github.com.evil.example")))
    }
    @Test fun selectSourcesAndAvailability() {
        val good = UpdateChecker.parseRelease(release(canonical,prefix),canonical,current)!!
        val seen = java.util.Collections.synchronizedList(mutableListOf<String>())
        val result = UpdateChecker.discover { repo -> seen.add(repo); if (repo == canonical) good else throw IllegalStateException("legacy offline") }
        assertEquals(good, result)
        assertEquals(listOf(canonical),seen.toList())
        assertThrows(UpdateChecker.UpdateException::class.java) { UpdateChecker.discover { throw IllegalStateException("offline") } }
    }

    @Test fun noPublishedChannelAndProductIndependentVersion() {
        assertNull(UpdateChecker.parseResponse(404,"",current));assertNull(UpdateChecker.parseResponse(200,"[]",current))
        val phone=release(canonical,"android-v","99.0.0","LifeVPN-");val tv=release(canonical,prefix,"3.3.2-tv.3")
        assertEquals("3.3.2-tv.3",UpdateChecker.parseResponse(200,JSONArray().put(phone).put(tv).toString(),newer)?.version)
        assertNull(UpdateChecker.parseRelease(tv,canonical,"3.3.2"))
        assertNotNull(UpdateChecker.parseRelease(release(canonical,prefix,"3.3.2"),canonical,"3.3.2-tv.99"))
        assertThrows(UpdateChecker.UpdateException::class.java){UpdateChecker.parseResponse(403,"",current)}
    }
    @Test fun exactIdentityDigestAndInstalledDebugSigner() {
        val signer="ff745027631964a773b65f1e4f4a71a27e7fd790aafd2c04a63bb29498c91d15"
        val old=UpdateChecker.ApkIdentity("com.stailegrow.lifevpn.tv","3.3.2-tv.2",2,listOf(signer))
        val next=old.copy(version="3.3.2-tv.3",code=3)
        UpdateChecker.verifyIdentity(old,next,"3.3.2-tv.3",null)
        assertThrows(UpdateChecker.UpdateException::class.java){UpdateChecker.verifyIdentity(old,next.copy(packageId="com.stailegrow.lifevpn"),next.version,null)}
        assertThrows(UpdateChecker.UpdateException::class.java){UpdateChecker.verifyIdentity(old,next.copy(signers=listOf("a".repeat(64))),next.version,null)}
        assertThrows(UpdateChecker.UpdateException::class.java){UpdateChecker.verifyIdentity(old,next.copy(code=2),next.version,null)}
        assertThrows(UpdateChecker.UpdateException::class.java){UpdateChecker.verifyIdentity(old,next,"3.3.2-tv.4",null)}
        assertThrows(UpdateChecker.UpdateException::class.java){UpdateChecker.verifyIdentity(old,next,next.version,"")}
        val file=java.io.File.createTempFile("tv-updater-synthetic",".apk");try {file.writeText("fixture");val bytes=file.readBytes();val digest=java.security.MessageDigest.getInstance("SHA-256").digest(bytes).joinToString(""){"%02x".format(it)};UpdateChecker.verifyFileDigest(file,digest,file.length());assertThrows(UpdateChecker.UpdateException::class.java){UpdateChecker.verifyFileDigest(file,"0".repeat(64),file.length())};assertThrows(UpdateChecker.UpdateException::class.java){UpdateChecker.verifyFileDigest(file,digest,file.length()+1)}}finally{file.delete()}
        val info=UpdateChecker.parseRelease(release(canonical,prefix,"3.3.2-tv.3"),canonical,newer)!!;assertTrue(UpdateChecker.validCandidate(info,newer));assertFalse(UpdateChecker.validCandidate(info.copy(sha256=""),newer));assertFalse(UpdateChecker.validCandidate(info.copy(tagName="android-v3.3.2-tv.3"),newer))
    }

    @Test fun staggeredPhoneAndTVReleaseSelection() {
        val phone = release(canonical,"android-v","9.0.0","LifeVPN-")
        val tv = release(canonical,prefix,newer)
        val found=UpdateChecker.discover { repo -> listOf(phone,tv).mapNotNull{UpdateChecker.parseRelease(it,repo,current)}.single() }
        assertEquals(newer,found?.version)
        assertEquals("https://github.com/stailegrow/Life/releases/download/$prefix$newer/LifeVPN-TV-$newer.apk",found?.downloadUrl)
    }

    @Test fun productionTVReleaseAndPublisherIdentity() {
        val stable = release(canonical,prefix,"3.4.0")
        val phone = release(canonical,"android-v","3.4.0","LifeVPN-")
        val found=UpdateChecker.parseResponse(200,JSONArray().put(phone).put(stable).toString(),"3.3.2-tv.5")!!
        assertEquals("3.4.0",found.version)
        assertEquals("https://github.com/stailegrow/Life/releases/download/android-tv-v3.4.0/LifeVPN-TV-3.4.0.apk",found.downloadUrl)
        assertNull(UpdateChecker.parseRelease(stable,canonical,"3.4.0"))
        assertNull(UpdateChecker.parseRelease(phone,canonical,"3.3.2-tv.5"))
        assertNull(UpdateChecker.parseRelease(stable.put("prerelease",true),canonical,"3.3.2-tv.5"))
        val production=IntegrityGuard.EXPECTED_SHA256
        assertEquals("49022fe4a3c4b1bcc5331c0b4393af38c0bff407b6a62f3808489891e096d682",production)
        val installed=UpdateChecker.ApkIdentity("com.stailegrow.lifevpn.tv","3.4.0",6,listOf(production))
        val next=installed.copy(version="3.4.1",code=7)
        UpdateChecker.verifyIdentity(installed,next,next.version,production)
        assertThrows(UpdateChecker.UpdateException::class.java){UpdateChecker.verifyIdentity(installed,next.copy(packageId="com.stailegrow.lifevpn"),next.version,production)}
        assertThrows(UpdateChecker.UpdateException::class.java){UpdateChecker.verifyIdentity(installed.copy(signers=listOf("ff745027631964a773b65f1e4f4a71a27e7fd790aafd2c04a63bb29498c91d15")),next,next.version,production)}
    }

}
