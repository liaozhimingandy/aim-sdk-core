package im.aim.sdk

import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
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

    @Volatile
    private var closed = false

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

    /** 关闭句柄；幂等（重复调用不会二次释放原生句柄）。 */
    suspend fun close() {
        if (closed) return
        closed = true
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
    private const val QUEUE_LIMIT = 4096
    private val initialized = AtomicBoolean(false)
    private val states = ConcurrentHashMap<String, HandleEvents>()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    @Volatile
    var mediaEngine: AIMMediaEngine? = null

    fun ensureInit() {
        if (initialized.compareAndSet(false, true)) {
            AimNative.nativeInit(
                AimEventCallback { json -> dispatchEvent(json) },
                AimEngineCallback { cmdId, method, params -> dispatchEngine(cmdId, method, params) },
            )
        }
    }

    fun events(handle: String): Flow<AIMEvent> = stateFor(handle).flow

    private fun stateFor(handle: String): HandleEvents =
        states[handle] ?: synchronized(states) {
            states[handle] ?: HandleEvents(handle).also { states[handle] = it }
        }

    fun clear(handle: String) {
        states.remove(handle)?.close()
    }

    /** 供测试/诊断：关键事件因队列溢出被丢弃的次数（应为 0 或极小）。 */
    fun droppedCritical(handle: String): Long = states[handle]?.droppedCritical?.get() ?: 0L
    fun droppedDroppable(handle: String): Long = states[handle]?.droppedDroppable?.get() ?: 0L

    private fun dispatchEvent(json: String) {
        val obj = runCatching { JSONObject(json) }.getOrNull() ?: return
        val rawPayload = obj.opt("payload")
        val errObj = obj.optJSONObject("error")
        val event = AIMEvent(
            protocol = obj.optString("protocol"),
            handle = obj.optString("handle"),
            seq = obj.optLong("seq"),
            category = obj.optString("category"),
            type = obj.optString("type"),
            key = obj.optString("key"),
            at = obj.optLong("at"),
            payload = rawPayload as? JSONObject,
            payloadJson = when (rawPayload) {
                null, JSONObject.NULL -> null
                is JSONObject -> rawPayload.toString()
                is JSONArray -> rawPayload.toString()
                is String -> rawPayload
                else -> rawPayload.toString()
            },
            eventId = obj.optString("eventId"),
            accountId = obj.optString("accountId"),
            conversationId = obj.optString("conversationId"),
            clientMsgId = obj.optString("clientMsgID"),
            serverMsgId = obj.optString("serverMsgID"),
            correlationId = obj.optString("correlationId"),
            error = errObj?.let {
                AIMEventError(it.optInt("code", 0), it.optString("message"), it.optString("source"))
            },
        )
        if (event.handle.isNotEmpty()) stateFor(event.handle).offer(event)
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

    /** 进度/输入态/媒体状态可合并或重拉，队列满时优先淘汰；消息/关系/账号等关键事件保留。 */
    internal fun isDroppableType(type: String): Boolean =
        type.endsWith("_progress") || type.endsWith("typing_changed") ||
            type.startsWith("rtc.media.") || type.startsWith("rtc.group.media.") ||
            type.endsWith("token.expiring") || type == "rtc.call.track_subscribed" ||
            type == "rtc.group.call.participant_track_subscribed" ||
            type == "rtc.call.reconnecting" || type == "rtc.call.reconnected" ||
            type == "rtc.group.call.state_changed"

    /**
     * 单 handle 事件队列：JNI 回调只入队，不阻塞 SDK 内部线程；
     * 有订阅者时由 pump 顺序 emit（SharedFlow onBufferOverflow=SUSPEND，不静默丢事件）。
     * 打开后、适配器 attach 前的事件也会保留在队列中，直到出现第一个订阅者。
     */
    private class HandleEvents(val handle: String) {
        val flow = MutableSharedFlow<AIMEvent>(
            replay = 0,
            extraBufferCapacity = 256,
            onBufferOverflow = kotlinx.coroutines.channels.BufferOverflow.SUSPEND,
        )
        val droppedCritical = AtomicLong(0)
        val droppedDroppable = AtomicLong(0)
        private val lock = Any()
        private val queue = ArrayDeque<AIMEvent>()
        private val signal = Channel<Unit>(Channel.CONFLATED)
        @Volatile
        private var closed = false
        private val pumpJob = scope.launch { pump() }

        fun offer(evt: AIMEvent) {
            synchronized(lock) {
                if (closed) return
                if (queue.size >= QUEUE_LIMIT) {
                    val idx = queue.indexOfFirst { isDroppableType(it.type) }
                    if (idx >= 0) {
                        queue.removeAt(idx)
                        droppedDroppable.incrementAndGet()
                    } else {
                        queue.removeFirst()
                        droppedCritical.incrementAndGet()
                    }
                }
                queue.addLast(evt)
            }
            signal.trySend(Unit)
        }

        private suspend fun pump() {
            while (true) {
                if (closed) return
                flow.subscriptionCount.first { it > 0 }
                val evt = synchronized(lock) {
                    if (closed || flow.subscriptionCount.value == 0) null else queue.removeFirstOrNull()
                }
                if (evt == null) {
                    // 关闭时 signal 会被 close()：这里必须用 receiveCatching，
                    // 否则挂起中的 receive() 会抛 ClosedReceiveChannelException（进程级崩溃）。
                    val signalled = withTimeoutOrNull(50) { signal.receiveCatching().getOrNull() }
                    if (signalled == null && (closed || signal.isClosedForReceive)) return
                    continue
                }
                if (flow.subscriptionCount.value > 0) {
                    flow.emit(evt)
                } else {
                    synchronized(lock) { if (!closed) queue.addFirst(evt) }
                }
            }
        }

        fun close() {
            val alreadyClosed = synchronized(lock) {
                if (closed) true else {
                    closed = true
                    queue.clear()
                    false
                }
            }
            if (alreadyClosed) return
            // 先取消 pump 再关信号量：pump 已被取消，不会再有人挂在 receive 上。
            pumpJob.cancel()
            runCatching { signal.close() }
        }
    }
}

