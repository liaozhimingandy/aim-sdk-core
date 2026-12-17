package im.aim.sdk

import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/** 初始化配置，字段与 Go `unified.Config` 一致。 */
data class AIMConfig(
    val apiUrl: String,
    val wsUrl: String,
    val platformID: Int = 5,
    val systemType: String = "Android",
    val deviceID: String? = null,
    val dataDir: String? = null,
    val logLevel: Int? = null,
    val logToStdout: Boolean = false,
    /** "remote" 表示媒体由平台（LiveKit）执行；"none" 表示纯 IM。 */
    val engine: String = "remote",
    /** 可选自定义根 CA PEM；为空时使用系统根证书。本地明文 HTTP/WS 联调无需设置。 */
    val tlsCaPem: String? = null,
) {
    fun toJson(): JSONObject {
        val obj = JSONObject()
            .put("apiUrl", apiUrl)
            .put("wsUrl", wsUrl)
            .put("platformID", platformID)
            .put("systemType", systemType)
            .put("logToStdout", logToStdout)
            .put("engine", engine)
        deviceID?.let { obj.put("deviceID", it) }
        dataDir?.let { obj.put("dataDir", it) }
        logLevel?.let { obj.put("logLevel", it) }
        tlsCaPem?.takeIf { it.isNotBlank() }?.let { obj.put("tlsCaPem", it) }
        return obj
    }
}

/** C ABI 句柄：open/call/close 与事件流。业务 API 在 AIMClient 上。 */
class AIMCore private constructor(val handle: String) {

    /** 原始调用，返回结果 JSON；失败抛 AIMException。 */
    suspend fun callRaw(method: String, args: JSONObject = JSONObject()): JSONObject =
        suspendCancellableCoroutine { cont ->
            try {
                AimNative.nativeCall(handle, method, args.toString(), AimResultCallback { code, data, err ->
                    if (code == 0) {
                        cont.resume(runCatching { JSONObject(data ?: "{}") }.getOrElse { JSONObject() })
                    } else {
                        cont.resumeWithException(AIMException.parse(err))
                    }
                })
            } catch (t: Throwable) {
                cont.resumeWithException(t)
            }
        }

    /** 数组结果（conversations/friends/groups 等返回 JSON 数组的方法）。 */
    suspend fun callArray(method: String, args: JSONObject = JSONObject()): JSONArray =
        suspendCancellableCoroutine { cont ->
            try {
                AimNative.nativeCall(handle, method, args.toString(), AimResultCallback { code, data, err ->
                    if (code == 0) {
                        cont.resume(runCatching { JSONArray(data ?: "[]") }.getOrElse { JSONArray() })
                    } else {
                        cont.resumeWithException(AIMException.parse(err))
                    }
                })
            } catch (t: Throwable) {
                cont.resumeWithException(t)
            }
        }

    /** 统一事件流；离开 collect 即退订。 */
    fun events(): Flow<AIMEvent> = AimRuntime.events(handle)

    /** 关闭句柄；幂等。 */
    suspend fun close() {
        withContext(Dispatchers.IO) { AimNative.nativeClose(handle) }
        AimRuntime.clear(handle)
    }

    companion object {
        /** 打开句柄（= initialize，Go 侧 Open 内部已 Start）。 */
        suspend fun open(config: AIMConfig): AIMCore = withContext(Dispatchers.IO) {
            AimRuntime.ensureInit()
            val raw = AimNative.nativeOpen(config.toJson().toString())
            val obj = runCatching { JSONObject(raw ?: "{}") }.getOrElse { JSONObject() }
            if (!obj.optBoolean("ok", false)) {
                throw AIMException.parse(obj.optJSONObject("error")?.toString() ?: raw)
            }
            val handle = obj.optString("handle", "")
            if (handle.isEmpty()) {
                throw AIMException(AIMErrorCode.INTERNAL, "internal", "open returned empty handle")
            }
            AIMCore(handle)
        }
    }
}

/** 全局运行时：只安装一次 JNI 回调，按 handle 分发事件与媒体命令。 */
internal object AimRuntime {
    private val initialized = AtomicBoolean(false)
    private val flows = ConcurrentHashMap<String, MutableSharedFlow<AIMEvent>>()

    var mediaEngine: AIMMediaEngine? = null

    fun ensureInit() {
        if (initialized.compareAndSet(false, true)) {
            AimNative.nativeInit(
                AimEventCallback { json -> dispatchEvent(json) },
                AimEngineCallback { cmdId, method, params -> dispatchEngine(cmdId, method, params) },
            )
        }
    }

    fun events(handle: String): Flow<AIMEvent> = flowFor(handle)

    private fun flowFor(handle: String): MutableSharedFlow<AIMEvent> =
        flows.getOrPut(handle) { MutableSharedFlow(extraBufferCapacity = 256) }

    fun clear(handle: String) {
        flows.remove(handle)
    }

    private fun dispatchEvent(json: String) {
        val obj = runCatching { JSONObject(json) }.getOrNull() ?: return
        val event = AIMEvent(
            protocol = obj.optString("protocol"),
            handle = obj.optString("handle"),
            seq = obj.optLong("seq"),
            category = obj.optString("category"),
            type = obj.optString("type"),
            key = obj.optString("key"),
            at = obj.optLong("at"),
            payload = obj.optJSONObject("payload"),
        )
        flowFor(event.handle).tryEmit(event)
    }

    private fun dispatchEngine(cmdId: Int, method: String, params: String) {
        val engine = mediaEngine
        if (engine == null) {
            AimNative.nativeEngineReply(cmdId, "{}", "no android media engine")
            return
        }
        engine.handleCommand(cmdId, method, params) { result, err ->
            AimNative.nativeEngineReply(cmdId, result ?: "{}", err)
        }
    }
}

