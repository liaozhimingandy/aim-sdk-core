package im.aim.sdk

/** C ABI 声明层：与 platforms/android/aim-sdk/src/main/cpp/aim_jni.c 一一对应。 */
object AimNative {
    init {
        // JNI 入口在 libaim_jni.so；它通过 DT_NEEDED 自动加载 libaim_sdk.so（Go Core）。
        System.loadLibrary("aim_jni")
    }

    external fun nativeInit(eventCb: AimEventCallback, engineCb: AimEngineCallback)
    /** 读取当前链接的 libaim_sdk.so 版本号（C ABI aim_sdk_version），不依赖 Core 初始化。 */
    external fun nativeVersion(): String
    external fun nativeOpen(configJson: String): String
    external fun nativeClose(handle: String): String
    external fun nativeCall(handle: String, method: String, argsJson: String, callback: AimResultCallback)
    external fun nativeEngineEvent(handle: String, eventJson: String): String
    external fun nativeEngineReply(cmdId: Int, resultJson: String, errMsg: String?)
}

/** 单次调用结果回调（由 JNI 直接调用，必须是 public 方法）。 */
class AimResultCallback(private val onDone: (Int, String?, String?) -> Unit) {
    @Suppress("unused")
    fun onResult(code: Int, data: String?, errMsg: String?) {
        onDone(code, data, errMsg)
    }
}

fun interface AimEventCallback {
    @Suppress("unused")
    fun onEvent(eventJson: String)
}

fun interface AimEngineCallback {
    @Suppress("unused")
    fun onCommand(cmdId: Int, method: String, paramsJson: String)
}
