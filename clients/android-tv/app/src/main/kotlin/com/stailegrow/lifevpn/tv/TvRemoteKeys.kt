package com.stailegrow.lifevpn.tv

/** Android key codes: DPAD_CENTER=23, ENTER=66, NUMPAD_ENTER=160, BUTTON_A=96.
 * Do not intercept directional arrows or system Back. Consume both activation
 * edges but activate only on the matching, non-cancelled UP; held/repeated
 * keys cannot accidentally toggle a connection more than once. */
internal data class TvKeyResult(val heldKey:Int?,val activate:Boolean,val consumed:Boolean){val held get()=heldKey!=null}
internal object TvRemoteKeys {
    private val activation=setOf(23,66,160,96)
    val sidebarOrder=TvPage.entries.map{it.name}+"ADD"
    fun neighbor(index:Int,delta:Int)= (index+delta).takeIf{it in sidebarOrder.indices}
    fun reduce(heldKey:Int?,key:Int,down:Boolean,repeat:Int,cancelled:Boolean,enabled:Boolean):TvKeyResult {
        if(key !in activation)return TvKeyResult(heldKey,false,false)
        if(cancelled||!enabled)return TvKeyResult(null,false,true)
        if(down)return TvKeyResult(heldKey?:key.takeIf{repeat==0},false,true)
        if(heldKey!=key)return TvKeyResult(heldKey,false,true)
        return TvKeyResult(null,true,true)
    }
}
internal object TvImportInput {
    const val MAX=65536
    fun canSubmit(raw:String):Boolean {
        if(raw.length>MAX)return false
        val text=raw.trim()
        if(listOf("http://","https://").any{text.startsWith(it,true)&&text.length>it.length})return true
        // The existing Life parser supports VLESS. Preserve pasted lists with comments.
        return text.lineSequence().map{it.trim()}.any{it.startsWith("vless://",true)&&it.length>8}
    }
}
internal enum class TvAddOrigin { SIDEBAR, HERO, SERVER, EMPTY }
