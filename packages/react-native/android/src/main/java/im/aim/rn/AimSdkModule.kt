package im.aim.rn

import com.facebook.react.bridge.Arguments
import com.facebook.react.bridge.Promise
import com.facebook.react.bridge.ReactApplicationContext
import com.facebook.react.bridge.ReactContextBaseJavaModule
import com.facebook.react.bridge.ReactMethod
import com.facebook.react.bridge.WritableMap
import com.facebook.react.modules.core.DeviceEventManagerModule
import im.aim.sdk.AimEngineCallback
import im.aim.sdk.AimEventCallback
import im.aim.sdk.AimNative
import im.aim.sdk.AimResultCallback
import org.json.JSONObject

/**
 * React Native 原生模块：把 JS 的 open/call/close 转到 Go Core C ABI。
 *
 * 媒体不走这里：媒体命令通过 "AIMEngineCommand" 事件交给 JS 的
 * @livekit/react-native 适配层执行，再由 engineReply 回灌。
 */
class AimSdkModule(private val context: ReactApplicationContext) :
    ReactContextBaseJavaModule(context) {

    init {
        AimNative.nativeInit(
            AimEventCallback { eventJson -> emit("AIMEvent", eventJson) },
            AimEngineCallback { cmdId, method, paramsJson ->
                val payload = JSONObject()
                    .put("cmdId", cmdId)
                    .put("method", method)
                    .put("params", JSONObject(paramsJson))
                    .toString()
                emit("AIMEngineCommand", payload)
            },
        )
    }

    override fun getName(): String = "AimSdk"

    @ReactMethod
    fun open(configJSON: String, promise: Promise) {
        try {
            promise.resolve(AimNative.nativeOpen(configJSON))
        } catch (t: Throwable) {
            promise.reject("AIM_OPEN_FAILED", t.message, t)
        }
    }

    @ReactMethod
    fun call(handle: String, method: String, argsJSON: String, promise: Promise) {
        try {
            AimNative.nativeCall(handle, method, argsJSON, AimResultCallback { code, data, err ->
                if (code == 0) {
                    promise.resolve(data ?: "{}")
                } else {
                    val error = runCatching { JSONObject(err ?: "{}") }.getOrElse { JSONObject() }
                    val map: WritableMap = Arguments.createMap()
                    map.putInt("code", code)
                    map.putString("kind", error.optString("kind", "internal"))
                    map.putString("message", error.optString("message", err ?: ""))
                    map.putBoolean("retryable", error.optBoolean("retryable", false))
                    promise.reject(code.toString(), error.optString("message", ""), map)
                }
            })
        } catch (t: Throwable) {
            promise.reject("AIM_CALL_FAILED", t.message, t)
        }
    }

    @ReactMethod
    fun close(handle: String, promise: Promise) {
        try {
            AimNative.nativeClose(handle)
            promise.resolve(null)
        } catch (t: Throwable) {
            promise.reject("AIM_CLOSE_FAILED", t.message, t)
        }
    }

    @ReactMethod
    fun engineEvent(handle: String, eventJSON: String) {
        AimNative.nativeEngineEvent(handle, eventJSON)
    }

    @ReactMethod
    fun engineReply(cmdId: Int, resultJSON: String, errMsg: String?) {
        AimNative.nativeEngineReply(cmdId, resultJSON, errMsg)
    }

    @ReactMethod
    fun addListener(eventName: String) = Unit

    @ReactMethod
    fun removeListeners(count: Int) = Unit

    private fun emit(eventName: String, payload: String) {
        context
            .getJSModule(DeviceEventManagerModule.RCTDeviceEventEmitter::class.java)
            .emit(eventName, payload)
    }
}
