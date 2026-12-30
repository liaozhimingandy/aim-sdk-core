package im.aim.sdk

import android.content.Context
import android.media.AudioDeviceInfo
import android.media.AudioManager
import android.os.Build
import io.livekit.android.LiveKit
import io.livekit.android.room.Room
import io.livekit.android.room.participant.Participant
import io.livekit.android.room.track.LocalVideoTrack
import io.livekit.android.room.track.Track
import io.livekit.android.room.track.TrackPublication
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import org.json.JSONArray
import org.json.JSONObject

/**
 * LiveKit 媒体引擎：执行 Go Core 下发的媒体命令并回灌事件。
 *
 * 媒体采集/渲染全部由 LiveKit Android SDK 完成；Go Core 只决定通话与发布策略。
 */
class AIMMediaEngine(private val context: Context) {

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var room: Room? = null
    private var handle: String? = null
    private val audioManager = context.getSystemService(Context.AUDIO_SERVICE) as AudioManager
    private var previousAudioMode = AudioManager.MODE_NORMAL

    // ---- Public RTC surface (used by host apps to attach native LiveKit video renderers). ----

    /** Whether the underlying LiveKit Room is currently connected. */
    fun isRoomConnected(): Boolean = room?.state == Room.State.CONNECTED

    /** The active LiveKit Room, if any. Hosts may render tracks but should not call connect/disconnect on it. */
    fun currentRoom(): Room? = room

    /** Local participant of the active room. */
    fun localParticipant(): Participant? = room?.localParticipant

    /** Snapshot of remote participants currently known to the room. */
    fun remoteParticipants(): List<Participant> = room?.remoteParticipants?.values?.toList() ?: emptyList()

    /** Local camera video track, when camera publishing is active. */
    fun localVideoTrack(): LocalVideoTrack? =
        room?.localParticipant?.getTrackPublication(Track.Source.CAMERA)?.track as? LocalVideoTrack

    /** Remote camera video tracks paired with their participant identity. */
    fun remoteVideoTracks(): List<Pair<String, io.livekit.android.room.track.VideoTrack>> =
        room?.remoteParticipants?.values?.mapNotNull { p ->
            val track = p.getTrackPublication(Track.Source.CAMERA)?.track as? io.livekit.android.room.track.VideoTrack
            track?.let { p.identity?.toString().orEmpty() to it }
        } ?: emptyList()

    /** Whether the given remote track SID is currently subscribed. */
    fun isTrackSubscribed(trackSID: String): Boolean {
        val r = room ?: return false
        return r.remoteParticipants.values.any { p ->
            p.getTrackPublication(trackSID)?.subscribed == true
        }
    }

    /** Release the engine: disconnect the room, abandon audio focus and clear internal state. */
    suspend fun release() {
        runCatching { disconnect() }
        scope.coroutineContext[Job]?.cancel()
        handle = null
    }
    internal fun attach(coreHandle: String) {
        handle = coreHandle
    }

    internal fun handleCommand(cmdId: Int, method: String, paramsJson: String, reply: (String?, String?) -> Unit) {
        val params = runCatching { JSONObject(paramsJson) }.getOrElse { JSONObject() }
        scope.launch {
            runCatching { execute(method, params) }
                .onSuccess { reply(it, null) }
                .onFailure { reply("{}", it.message ?: it.toString()) }
        }
    }

    private suspend fun execute(method: String, params: JSONObject): String = when (method) {
        "connect" -> connect(params)
        "disconnect" -> disconnect()
        "publishAudio" -> setMicrophone(true)
        "publishVideo" -> setCamera(true)
        "setMicrophoneEnabled" -> setMicrophone(params.optBoolean("enabled"))
        "setCameraEnabled" -> setCamera(params.optBoolean("enabled"))
        "setSpeakerEnabled" -> setSpeaker(params.optBoolean("enabled"))
        "switchCamera" -> switchCamera()
        "setVideoQuality" -> "{}" // 由 LiveKit VideoPreset 在 publish 时应用
        "setAudioOutputDevice" -> "{}" // Android 通过 AudioManager 路由
        "subscribeTrack" -> subscribe(params.optString("trackSID"), true)
        "unsubscribeTrack" -> subscribe(params.optString("trackSID"), false)
        "devices" -> devices()
        else -> throw AIMException(AIMErrorCode.UNKNOWN_METHOD, "unknown_method", "unknown media command: $method")
    }

    private suspend fun connect(params: JSONObject): String {
        val url = params.optString("url")
        val token = params.optString("token")
        if (url.isEmpty() || token.isEmpty()) {
            throw AIMException(AIMErrorCode.RTC_INVALID_ARGS, "rtc_invalid_args", "connect requires url and token")
        }
        requestAudioFocus()
        val room = LiveKit.create(context)
        this.room = room
        room.connect(url, token)
        emit("connected")
        return "{}"
    }

    private suspend fun disconnect(): String {
        room?.disconnect()
        room = null
        abandonAudioFocus()
        emit("disconnected")
        return "{}"
    }

    private suspend fun setMicrophone(enabled: Boolean): String {
        val room = room ?: throw AIMException(AIMErrorCode.MEDIA_NOT_CONNECTED, "rtc_media_not_connected", "media not connected")
        room.localParticipant.setMicrophoneEnabled(enabled)
        return "{}"
    }

    private suspend fun setCamera(enabled: Boolean): String {
        val room = room ?: throw AIMException(AIMErrorCode.MEDIA_NOT_CONNECTED, "rtc_media_not_connected", "media not connected")
        room.localParticipant.setCameraEnabled(enabled)
        return "{}"
    }

    private suspend fun switchCamera(): String {
        val room = room ?: throw AIMException(AIMErrorCode.MEDIA_NOT_CONNECTED, "rtc_media_not_connected", "media not connected")
        val publication = room.localParticipant.getTrackPublication(Track.Source.CAMERA)
        (publication?.track as? LocalVideoTrack)?.switchCamera()
        return "{}"
    }

    private suspend fun subscribe(trackSID: String, subscribed: Boolean): String {
        val room = room ?: throw AIMException(AIMErrorCode.MEDIA_NOT_CONNECTED, "rtc_media_not_connected", "media not connected")
        val publication = room.remoteParticipants.values
            .mapNotNull { it.getTrackPublication(trackSID) }
            .firstOrNull()
        publication?.setSubscribed(subscribed)
        return "{}"
    }

    private fun devices(): String {
        val list = JSONArray()
        audioManager.getDevices(AudioManager.GET_DEVICES_ALL).forEach { device ->
            list.put(
                JSONObject()
                    .put("deviceID", device.id.toString())
                    .put("label", device.productName ?: "audio")
                    .put("kind", if (device.isSource) "audioinput" else "audiooutput"),
            )
        }
        return JSONObject().put("devices", list).toString()
    }

    private fun setSpeaker(enabled: Boolean): String {
        // 通话期间必须保持 MODE_IN_COMMUNICATION；不能把 mode 改回 MODE_NORMAL，
        // 否则系统会回落到听筒/外部路由，直到再次切换才恢复。
        if (audioManager.mode != AudioManager.MODE_IN_COMMUNICATION) {
            audioManager.mode = AudioManager.MODE_IN_COMMUNICATION
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            val devices = audioManager.availableCommunicationDevices
            val target = if (enabled) {
                devices.firstOrNull { it.type == AudioDeviceInfo.TYPE_BUILTIN_SPEAKER }
            } else {
                devices.firstOrNull { it.type == AudioDeviceInfo.TYPE_WIRED_HEADSET }
                    ?: devices.firstOrNull { it.type == AudioDeviceInfo.TYPE_WIRED_HEADPHONES }
                    ?: devices.firstOrNull {
                        it.type == AudioDeviceInfo.TYPE_BLUETOOTH_SCO || it.type == AudioDeviceInfo.TYPE_BLE_HEADSET
                    }
                    ?: devices.firstOrNull { it.type == AudioDeviceInfo.TYPE_BUILTIN_EARPIECE }
            }
            if (target != null) audioManager.setCommunicationDevice(target)
        } else {
            @Suppress("DEPRECATION")
            audioManager.isSpeakerphoneOn = enabled
        }
        return "{}"
    }

    private fun requestAudioFocus() {
        previousAudioMode = audioManager.mode
        audioManager.mode = AudioManager.MODE_IN_COMMUNICATION
        audioManager.isMicrophoneMute = false
        @Suppress("DEPRECATION")
        audioManager.requestAudioFocus(null, AudioManager.STREAM_VOICE_CALL, AudioManager.AUDIOFOCUS_GAIN)
    }

    private fun abandonAudioFocus() {
        @Suppress("DEPRECATION")
        audioManager.abandonAudioFocus(null)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            audioManager.clearCommunicationDevice()
        } else {
            @Suppress("DEPRECATION")
            audioManager.isSpeakerphoneOn = false
        }
        audioManager.mode = previousAudioMode
    }

    private fun emit(kind: String, participant: JSONObject? = null, trackSID: String? = null, reason: String? = null) {
        val h = handle ?: return
        val obj = JSONObject().put("kind", kind)
        participant?.let { obj.put("participant", it) }
        trackSID?.let { obj.put("trackSID", it) }
        reason?.let { obj.put("reason", it) }
        runCatching { AimNative.nativeEngineEvent(h, obj.toString()) }
    }
}


