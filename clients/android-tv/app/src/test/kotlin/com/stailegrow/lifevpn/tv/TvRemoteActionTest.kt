package com.stailegrow.lifevpn.tv

import org.junit.Assert.*
import org.junit.Test

class TvRemoteActionTest {
    @Test fun okDownHoldUpActivatesExactlyOnce() {
        for(key in listOf(23,66,160,96)) {
            var held:Int?=null;var actions=0
            for((down,repeat) in listOf(true to 0,true to 1,true to 2,false to 0,false to 0)) {
                val r=TvRemoteKeys.reduce(held,key,down,repeat,false,true);held=r.heldKey;if(r.activate)actions++
                assertTrue(r.consumed)
            }
            assertEquals(1,actions);assertNull(held)
        }
    }
    @Test fun arrowsBackCancelledAndDisabledNeverActivate() {
        for(key in listOf(19,20,21,22,4)) {
            val r=TvRemoteKeys.reduce(null,key,true,0,false,true);assertFalse(r.consumed);assertFalse(r.activate)
        }
        assertFalse(TvRemoteKeys.reduce(23,23,false,0,true,true).activate)
        assertFalse(TvRemoteKeys.reduce(23,23,false,0,false,false).activate)
        assertFalse(TvRemoteKeys.reduce(null,23,true,4,false,true).held)
        assertFalse(TvRemoteKeys.reduce(null,23,false,0,false,true).activate)
        val mismatch=TvRemoteKeys.reduce(23,66,false,0,false,true)
        assertFalse(mismatch.activate);assertEquals(23,mismatch.heldKey)
    }
    @Test fun navigationTopologyHasAllPagesAndReturnsToOrigin() {
        assertEquals(TvPage.entries.map{it.name}+"ADD",TvRemoteKeys.sidebarOrder)
        for(i in TvRemoteKeys.sidebarOrder.indices) {
            val up=TvRemoteKeys.neighbor(i,-1);val down=TvRemoteKeys.neighbor(i,1)
            if(i==0)assertNull(up)else assertEquals(i-1,up)
            if(i==TvRemoteKeys.sidebarOrder.lastIndex)assertNull(down)else assertEquals(i+1,down)
        }
    }
    @Test fun importValidationBlocksBlankOversizedAndUnknownSchemes() {
        assertFalse(TvImportInput.canSubmit(""));assertFalse(TvImportInput.canSubmit("invalid"));assertFalse(TvImportInput.canSubmit("file:///tmp/x"));assertFalse(TvImportInput.canSubmit("https://"+"a".repeat(70000)))
        assertTrue(TvImportInput.canSubmit("  https://example.invalid/sub "));assertTrue(TvImportInput.canSubmit("vless://synthetic"));assertFalse(TvImportInput.canSubmit("ss://synthetic"));assertTrue(TvImportInput.canSubmit("# note\nvless://synthetic"))
    }
}
