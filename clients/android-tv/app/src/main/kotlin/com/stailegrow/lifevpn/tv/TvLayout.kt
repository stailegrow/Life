package com.stailegrow.lifevpn.tv

/** Physical density-independent viewport is normalized to a 540dp landscape
 * design, so 720p, 1080p and 4K have similar relative text and target size.
 * All focusable content lives in the central 90% safe area. */
internal enum class TvPage { HOME, SERVERS, ROUTING, STATS, LOGS, SETTINGS }
internal data class TvMetrics(val scale:Float,val logicalWidth:Float,val logicalHeight:Float,val safeX:Float,val safeY:Float,val sidebar:Float,val contentWidth:Float,val nodeColumns:Int)
internal object TvLayout {
    fun measure(width:Float,height:Float):TvMetrics {
        val scale=(height/540f).coerceAtLeast(.5f)
        val w=width/scale;val h=height/scale
        val sx=w*.05f;val sy=h*.05f
        val usable=w-2*sx
        val sidebar=if(usable<690f) 154f else 188f
        val content=(usable-sidebar-12f).coerceAtLeast(0f)
        val columns=when { content>=900f->3;content>=570f->2;else->1 }
        return TvMetrics(scale,w,h,sx,sy,sidebar,content,columns)
    }
    fun back(page:TvPage):TvPage?=if(page==TvPage.HOME)null else TvPage.HOME
}
