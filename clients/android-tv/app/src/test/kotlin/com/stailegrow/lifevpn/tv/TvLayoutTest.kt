package com.stailegrow.lifevpn.tv

import org.junit.Assert.*
import org.junit.Test

class TvLayoutTest {
    @Test fun physicalResolutionsNormalizeAndRespectFivePercentSafeArea() {
        val inputs=listOf(960f to 540f,1280f to 720f,1920f to 1080f,3840f to 2160f,720f to 540f,864f to 540f,1260f to 540f)
        for((width,height) in inputs) {
            val m=TvLayout.measure(width,height)
            assertEquals(540f,m.logicalHeight,.01f)
            assertTrue(m.safeX*m.scale >= width*.05f-.01f)
            assertTrue(m.safeY*m.scale >= height*.05f-.01f)
            assertTrue(m.sidebar+m.contentWidth+12f <= m.logicalWidth-2*m.safeX+.01f)
            assertTrue(m.contentWidth >= 280f)
        }
        assertEquals(2,TvLayout.measure(960f,540f).nodeColumns)
        assertEquals(1,TvLayout.measure(720f,540f).nodeColumns)
        assertEquals(3,TvLayout.measure(1260f,540f).nodeColumns)
    }
    @Test fun backFromSubpageReturnsHomeAndHomeLeavesToSystem() {
        for(page in TvPage.entries) assertEquals(if(page==TvPage.HOME)null else TvPage.HOME,TvLayout.back(page))
    }
}
